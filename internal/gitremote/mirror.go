package gitremote

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"codementor/internal/secret"
	"codementor/internal/session"
)

const (
	cloneSyncTimeout = 120 * time.Second
	lsRemoteTimeout  = 15 * time.Second
)

var reRepoKey = regexp.MustCompile(`^[a-f0-9]{16}$`)

// Manager orchestrates safe Read-Only Shallow Mirror operations, diagnostics, SSH TOFU,
// and cache management under %LOCALAPPDATA%\CodeMentor\repos\.
type Manager struct {
	paths       session.Paths
	vault       *secret.Vault
	runner      CmdRunner
	lookPath    func(string) (string, error)
	statFn      func(string) (os.FileInfo, error)
	lstatFn     func(string) (os.FileInfo, error)
	customLstat bool
	homeDirFn   func() (string, error)
	exePathFn   func() (string, error)
	nowFn       func() time.Time
}

// NewManager creates a production Manager using real OS execution and paths.
func NewManager(paths session.Paths, vault *secret.Vault) *Manager {
	return &Manager{
		paths:     paths,
		vault:     vault,
		runner:    ExecRunner{},
		lookPath:  exec.LookPath,
		statFn:    os.Stat,
		lstatFn:   os.Lstat,
		homeDirFn: os.UserHomeDir,
		exePathFn: os.Executable,
		nowFn:     time.Now,
	}
}

// SetTestHooks overrides external CLI runner and OS probes for unit/integration tests.
func (m *Manager) SetTestHooks(
	runner CmdRunner,
	lookPath func(string) (string, error),
	statFn func(string) (os.FileInfo, error),
	homeDirFn func() (string, error),
	exePathFn func() (string, error),
) {
	if runner != nil {
		m.runner = runner
	}
	if lookPath != nil {
		m.lookPath = lookPath
	}
	if statFn != nil {
		m.statFn = statFn
		m.lstatFn = statFn
		m.customLstat = true
	}
	if homeDirFn != nil {
		m.homeDirFn = homeDirFn
	}
	if exePathFn != nil {
		m.exePathFn = exePathFn
	}
}

func (m *Manager) usesRealOSStat() bool {
	return !m.customLstat
}

// TestHostConnection runs a single bounded `git ls-remote --heads` against sampleURL (strictly host-matched).
func (m *Manager) TestHostConnection(ctx context.Context, cfg session.GitConfig, host, sampleURL string) (TestResult, error) {
	start := time.Now()
	normHost := strings.ToLower(strings.TrimSpace(host))
	if strings.TrimSpace(sampleURL) == "" {
		return TestResult{}, fmt.Errorf("%s: 연결 테스트할 샘플 저장소 URL을 입력하세요", ErrCodeGitInvalidURL)
	}
	parsed, err := ParseRepoURL(sampleURL, "", cfg.Hosts)
	if err != nil {
		return TestResult{}, err
	}
	if !strings.EqualFold(parsed.Host, normHost) {
		return TestResult{}, fmt.Errorf("%s: 테스트 URL 호스트(%s)가 선택된 호스트(%s)와 일치하지 않습니다", ErrCodeGitInvalidURL, parsed.Host, normHost)
	}

	effAuth, err := m.preflightAndRunLSRemote(ctx, cfg, parsed)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return TestResult{
			OK:            false,
			Host:          parsed.Host,
			EffectiveAuth: effAuth,
			Message:       secret.Sanitize(err.Error()),
			LatencyMs:     latency,
		}, nil
	}
	return TestResult{
		OK:            true,
		Host:          parsed.Host,
		EffectiveAuth: effAuth,
		Message:       fmt.Sprintf("연결 성공 (%s)", effAuth),
		LatencyMs:     latency,
	}, nil
}

// ListRemoteBranches returns sorted head branches for parsed using a 15s ls-remote check.
func (m *Manager) ListRemoteBranches(ctx context.Context, cfg session.GitConfig, parsed ParsedRepoURL) ([]string, error) {
	cfg = session.NormalizeGitConfig(cfg)
	gitExe, err := m.resolveGitExe(cfg.CustomGitPath)
	if err != nil {
		return nil, err
	}
	if err := m.ensureSSHHostTrustedIfNeeded(ctx, cfg.CustomGitPath, parsed); err != nil {
		return nil, err
	}
	authPrep, err := m.prepareHostBoundAuth(ctx, cfg, parsed)
	if err != nil {
		return nil, err
	}
	defer authPrep.cleanup()

	baseArgs, baseEnv, err := m.buildBaseSecurityArgsAndEnv(cfg, m.paths.KnownHostsFile, authPrep)
	if err != nil {
		return nil, err
	}

	args := append(append([]string{}, baseArgs...), authPrep.extraArgs...)
	args = append(args, "ls-remote", "--heads", "--", parsed.CleanURL)
	env := append(append([]string{}, baseEnv...), authPrep.extraEnv...)

	res, runErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, args, env, "")
	if runErr != nil || res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("원격 브랜치 조회 실패: %s", secret.Sanitize(msg))
	}

	seen := map[string]bool{}
	var branches []string
	for _, line := range strings.Split(res.Stdout, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		const prefix = "refs/heads/"
		if !strings.HasPrefix(fields[1], prefix) {
			continue
		}
		br := strings.TrimPrefix(fields[1], prefix)
		if br != "" && !seen[br] {
			seen[br] = true
			branches = append(branches, br)
		}
	}
	sortBranches(branches)
	return branches, nil
}

// CloneOrOpen returns an existing valid shallow mirror for parsed+branch or performs an atomic
// `--depth 1 --single-branch --no-recurse-submodules` clone guarded by MaxRepoSizeMiB.
func (m *Manager) CloneOrOpen(
	ctx context.Context,
	cfg session.GitConfig,
	parsed ParsedRepoURL,
	onProgress func(ProgressUpdate),
) (CachedRepoMeta, error) {
	return m.CloneOrOpenWithHooks(ctx, cfg, parsed, onProgress, nil)
}

// CloneOrOpenWithHooks mirrors CloneOrOpen while invoking onBeforeReplace before replacing or
// disposing an existing cache directory (allowing callers on Windows to release open os.Root handles).
func (m *Manager) CloneOrOpenWithHooks(
	ctx context.Context,
	cfg session.GitConfig,
	parsed ParsedRepoURL,
	onProgress func(ProgressUpdate),
	onBeforeReplace func(repoKey, finalDir string),
) (CachedRepoMeta, error) {
	cfg = session.NormalizeGitConfig(cfg)
	emit := func(stage, msg string, pct int) {
		if onProgress != nil {
			onProgress(ProgressUpdate{Stage: stage, Message: msg, Percent: pct})
		}
	}

	if err := os.MkdirAll(m.paths.ReposDir, 0o700); err != nil {
		return CachedRepoMeta{}, fmt.Errorf("ensure repos dir: %w", err)
	}
	if info, lerr := os.Lstat(m.paths.ReposDir); lerr != nil || isReparseOrSymlink(info) || !info.IsDir() {
		return CachedRepoMeta{}, errors.New("repos cache directory is not a safe regular directory")
	}

	// Reuse existing cached mirror ONLY when canonical endpoint (scheme+host+port+path) & branch match,
	// no unrecovered rollback marker exists, live checkout HEAD matches sidecar CommitSHA,
	// and live cache stays within MaxRepoSizeMiB (IMP-F015 / SEC-F011 / DBG-F012).
	if parsed.Branch != "" {
		existingKey := ComputeRepoKeyForURL(parsed.CleanURL, parsed.Branch)
		meta, err := m.loadValidCachedMetaWithLimit(existingKey, cfg.MaxRepoSizeMiB)
		if err == nil &&
			CanonicalRemoteEndpoint(meta.CleanURL) == CanonicalRemoteEndpoint(parsed.CleanURL) &&
			meta.Branch == parsed.Branch {
			if headErr := m.verifyLiveCheckoutHead(ctx, cfg, meta); headErr == nil {
				emit(ProgressStageScanning, "캐시된 원격 미러 스캔 중...", 85)
				return meta, nil
			}
			// Live checkout HEAD mismatch or unreadable -> fall through to fresh clone.
		}
		if err != nil && strings.Contains(err.Error(), ErrCodeGitRepoTooLarge) {
			if onBeforeReplace != nil {
				onBeforeReplace(existingKey, filepath.Join(m.paths.ReposDir, existingKey))
			}
			_ = m.DeleteCachedRepo(existingKey)
			return CachedRepoMeta{}, err
		}
	}

	gitExe, err := m.resolveGitExe(cfg.CustomGitPath)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	if err := m.ensureSSHHostTrustedIfNeeded(ctx, cfg.CustomGitPath, parsed); err != nil {
		return CachedRepoMeta{}, err
	}
	if err := m.ensureKnownHostsFile(); err != nil {
		return CachedRepoMeta{}, err
	}

	authPrep, err := m.prepareHostBoundAuth(ctx, cfg, parsed)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	defer authPrep.cleanup()

	baseArgs, baseEnv, err := m.buildBaseSecurityArgsAndEnv(cfg, m.paths.KnownHostsFile, authPrep)
	if err != nil {
		return CachedRepoMeta{}, err
	}

	randSuffix := randomHex(4)
	tmpDir := filepath.Join(m.paths.ReposDir, ".tmp-"+randSuffix)
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	emit(ProgressStageCloning, fmt.Sprintf("%s 얕은 클론 진행 중 (--depth 1)...", parsed.RepoSlug), 25)

	args := append(append([]string{}, baseArgs...), authPrep.extraArgs...)
	args = append(args, "clone", "--depth", "1", "--single-branch", "--no-recurse-submodules")
	if parsed.Branch != "" {
		args = append(args, "--branch", parsed.Branch)
	}
	args = append(args, "--", parsed.CleanURL, tmpDir)
	env := append(append([]string{}, baseEnv...), authPrep.extraEnv...)

	res, runErr := m.runWithTimeout(ctx, cloneSyncTimeout, gitExe, args, env, "")
	if runErr != nil || res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return CachedRepoMeta{}, fmt.Errorf("원격 저장소 클론 실패: %s", secret.Sanitize(msg))
	}

	emit(ProgressStageScanning, "체크아웃 용량 및 커밋 검증 중...", 70)

	sizeBytes, err := measureDirBytes(tmpDir)
	if err != nil {
		return CachedRepoMeta{}, fmt.Errorf("measure cloned repo size: %w", err)
	}
	maxBytes := int64(cfg.MaxRepoSizeMiB) * 1024 * 1024
	if sizeBytes > maxBytes {
		return CachedRepoMeta{}, fmt.Errorf("%s: 체크아웃 크기(%.1f MiB)가 설정된 상한(%d MiB)을 초과하여 캐시를 폐기했습니다",
			ErrCodeGitRepoTooLarge, float64(sizeBytes)/(1024*1024), cfg.MaxRepoSizeMiB)
	}

	resolvedBranch := parsed.Branch
	if resolvedBranch == "" {
		brRes, bErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, append(append([]string{}, baseArgs...), "-C", tmpDir, "rev-parse", "--abbrev-ref", "HEAD"), baseEnv, "")
		if bErr == nil && brRes.ExitCode == 0 {
			b := strings.TrimSpace(brRes.Stdout)
			if b != "" && b != "HEAD" {
				resolvedBranch = b
			}
		}
		if resolvedBranch == "" {
			resolvedBranch = "HEAD"
		}
	}

	commitSHA := ""
	shaRes, sErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, append(append([]string{}, baseArgs...), "-C", tmpDir, "rev-parse", "--short=7", "HEAD"), baseEnv, "")
	if sErr == nil && shaRes.ExitCode == 0 {
		commitSHA = strings.TrimSpace(shaRes.Stdout)
	}
	if commitSHA == "" || commitSHA == "HEAD" {
		msg := strings.TrimSpace(shaRes.Stderr)
		if msg == "" && sErr != nil {
			msg = sErr.Error()
		}
		if msg == "" {
			msg = "empty revision from rev-parse HEAD"
		}
		return CachedRepoMeta{}, fmt.Errorf("클론 후 커밋(HEAD) 식별 실패: %s", secret.Sanitize(msg))
	}

	repoKey := ComputeRepoKeyForURL(parsed.CleanURL, resolvedBranch)
	finalDir := filepath.Join(m.paths.ReposDir, repoKey)

	if onBeforeReplace != nil {
		onBeforeReplace(repoKey, finalDir)
	}

	wasUnrecovered := m.isCacheUnrecovered(repoKey)
	backupDir := ""
	if _, serr := os.Lstat(finalDir); serr == nil {
		candBackup := filepath.Join(m.paths.ReposDir, ".old-"+repoKey+"-"+randomHex(3))
		if rerr := os.Rename(finalDir, candBackup); rerr != nil {
			// Keep existing cache directory and metadata untouched if atomic swap cannot move old dir aside.
			if wasUnrecovered {
				return CachedRepoMeta{}, fmt.Errorf("%w: 기존 미복구 캐시 교체 실패(%v)", ErrCacheRollbackFailed, rerr)
			}
			return CachedRepoMeta{}, fmt.Errorf("replace existing repo cache: %w", rerr)
		}
		backupDir = candBackup
	}
	if err := os.Rename(tmpDir, finalDir); err != nil {
		if backupDir != "" {
			if rbErr := os.Rename(backupDir, finalDir); rbErr != nil {
				m.markCacheUnrecovered(repoKey, fmt.Sprintf("restore backup failed after swap error: %v", rbErr))
				return CachedRepoMeta{}, fmt.Errorf("%w: 새 캐시 이동 실패(%v) 후 이전 캐시 복원 실패(%v)", ErrCacheRollbackFailed, err, rbErr)
			}
			if wasUnrecovered {
				m.markCacheUnrecovered(repoKey, fmt.Sprintf("restored unrecovered backup after swap error: %v", err))
				return CachedRepoMeta{}, fmt.Errorf("%w: 미복구 캐시 복구 클론 이동 실패(%v)", ErrCacheRollbackFailed, err)
			}
		}
		return CachedRepoMeta{}, fmt.Errorf("commit repo cache directory: %w", err)
	}

	meta := CachedRepoMeta{
		RepoKey:       repoKey,
		Host:          parsed.Host,
		RepoSlug:      parsed.RepoSlug,
		Branch:        resolvedBranch,
		CleanURL:      parsed.CleanURL,
		Platform:      parsed.Platform,
		GroundingKind: parsed.GroundingKind,
		CommitSHA:     commitSHA,
		SyncedAt:      m.nowFn().Format(time.RFC3339),
		CachePath:     finalDir,
		SizeBytes:     sizeBytes,
	}
	if err := m.saveCachedMeta(meta); err != nil {
		// DBG-F012: Roll back new directory and restore prior backup BEFORE returning so tree + meta stay matched.
		var rbErrs []string
		failedDir := filepath.Join(m.paths.ReposDir, ".failed-"+repoKey+"-"+randomHex(3))
		if moveErr := os.Rename(finalDir, failedDir); moveErr != nil {
			if remErr := os.RemoveAll(finalDir); remErr != nil {
				rbErrs = append(rbErrs, fmt.Sprintf("remove partial cache dir: %v", remErr))
			}
		} else {
			_ = os.RemoveAll(failedDir)
		}
		if backupDir != "" {
			if restoreErr := os.Rename(backupDir, finalDir); restoreErr != nil {
				rbErrs = append(rbErrs, fmt.Sprintf("restore backup cache dir: %v", restoreErr))
			}
		}
		if len(rbErrs) > 0 {
			m.markCacheUnrecovered(repoKey, strings.Join(rbErrs, "; "))
			return CachedRepoMeta{}, fmt.Errorf("%w: 메타데이터 저장 실패(%v) 및 캐시 롤백 실패(%s)", ErrCacheRollbackFailed, err, strings.Join(rbErrs, "; "))
		}
		if wasUnrecovered {
			m.markCacheUnrecovered(repoKey, fmt.Sprintf("restored unrecovered backup after saveCachedMeta failure: %v", err))
			return CachedRepoMeta{}, fmt.Errorf("%w: 미복구 캐시 재클론 메타데이터 저장 실패(%v)", ErrCacheRollbackFailed, err)
		}
		return CachedRepoMeta{}, err
	}
	m.clearCacheUnrecovered(repoKey)
	cleanupTmp = false
	if backupDir != "" {
		_ = os.RemoveAll(backupDir)
	}
	emit(ProgressStageScanning, "워크스페이스 인덱싱 준비 완료", 95)
	return meta, nil
}

// SyncRepo executes shallow `fetch --depth 1` + `reset --hard FETCH_HEAD` inside an existing cached mirror
// and enforces MaxRepoSizeMiB afterwards (disposing oversized caches immediately).
func (m *Manager) SyncRepo(
	ctx context.Context,
	cfg session.GitConfig,
	meta CachedRepoMeta,
	onProgress func(ProgressUpdate),
) (CachedRepoMeta, error) {
	cfg = session.NormalizeGitConfig(cfg)
	if !reRepoKey.MatchString(meta.RepoKey) {
		return CachedRepoMeta{}, errors.New("invalid repository cache key")
	}
	cacheDir, err := m.verifyCacheSubdir(meta.RepoKey)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	parsed, err := ParseRepoURL(meta.CleanURL, meta.Branch, cfg.Hosts)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	gitExe, err := m.resolveGitExe(cfg.CustomGitPath)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	if err := m.ensureSSHHostTrustedIfNeeded(ctx, cfg.CustomGitPath, parsed); err != nil {
		return CachedRepoMeta{}, err
	}

	authPrep, err := m.prepareHostBoundAuth(ctx, cfg, parsed)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	defer authPrep.cleanup()

	baseArgs, baseEnv, err := m.buildBaseSecurityArgsAndEnv(cfg, m.paths.KnownHostsFile, authPrep)
	if err != nil {
		return CachedRepoMeta{}, err
	}

	if onProgress != nil {
		onProgress(ProgressUpdate{Stage: ProgressStageSyncing, Message: fmt.Sprintf("%s@%s 최신 커밋 동기화 중...", meta.RepoSlug, meta.Branch), Percent: 35})
	}

	wasUnrecovered := m.isCacheUnrecovered(meta.RepoKey)
	origCommitSHA := strings.TrimSpace(meta.CommitSHA)

	prevHead := ""
	if phRes, phErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, append(append([]string{}, baseArgs...), "-C", cacheDir, "rev-parse", "HEAD"), baseEnv, ""); phErr == nil && phRes.ExitCode == 0 {
		cand := strings.TrimSpace(phRes.Stdout)
		if len(cand) >= 7 && !strings.HasPrefix(cand, "-") {
			prevHead = cand
		}
	}

	rollbackWorkingTree := func(cause error) error {
		prevMismatch := origCommitSHA != "" && !strings.HasPrefix(strings.ToLower(prevHead), strings.ToLower(origCommitSHA))
		if wasUnrecovered || prevHead == "" || prevHead == "HEAD" || prevMismatch {
			m.markCacheUnrecovered(meta.RepoKey, cause.Error())
			return fmt.Errorf("%w: %v (이전 HEAD 미확인 또는 미복구 상태)", ErrCacheRollbackFailed, cause)
		}
		rbArgs := append(append([]string{}, baseArgs...), "-C", cacheDir, "reset", "--hard", prevHead)
		if rbRes, rbErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, rbArgs, baseEnv, ""); rbErr != nil || rbRes.ExitCode != 0 {
			m.markCacheUnrecovered(meta.RepoKey, cause.Error())
			return fmt.Errorf("%w: %v 후 작업 트리 롤백 실패", ErrCacheRollbackFailed, cause)
		}
		return cause
	}

	fetchArgs := append(append([]string{}, baseArgs...), authPrep.extraArgs...)
	fetchArgs = append(fetchArgs, "-C", cacheDir, "fetch", "--depth", "1", "origin")
	if meta.Branch != "" && meta.Branch != "HEAD" {
		fetchArgs = append(fetchArgs, meta.Branch)
	}
	env := append(append([]string{}, baseEnv...), authPrep.extraEnv...)
	fRes, fErr := m.runWithTimeout(ctx, cloneSyncTimeout, gitExe, fetchArgs, env, "")
	if fErr != nil || fRes.ExitCode != 0 {
		msg := strings.TrimSpace(fRes.Stderr)
		if msg == "" && fErr != nil {
			msg = fErr.Error()
		}
		return CachedRepoMeta{}, fmt.Errorf("원격 동기화(fetch) 실패: %s", secret.Sanitize(msg))
	}

	resetArgs := append(append([]string{}, baseArgs...), "-C", cacheDir, "reset", "--hard", "FETCH_HEAD")
	rRes, rErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, resetArgs, baseEnv, "")
	if rErr != nil || rRes.ExitCode != 0 {
		msg := strings.TrimSpace(rRes.Stderr)
		if msg == "" && rErr != nil {
			msg = rErr.Error()
		}
		return CachedRepoMeta{}, rollbackWorkingTree(fmt.Errorf("체크아웃 갱신(reset) 실패: %s", secret.Sanitize(msg)))
	}

	sizeBytes, err := measureDirBytes(cacheDir)
	if err != nil {
		return CachedRepoMeta{}, rollbackWorkingTree(err)
	}
	maxBytes := int64(cfg.MaxRepoSizeMiB) * 1024 * 1024
	if sizeBytes > maxBytes {
		_ = m.DeleteCachedRepo(meta.RepoKey)
		return CachedRepoMeta{}, fmt.Errorf("%s: 동기화 후 용량(%.1f MiB)이 상한(%d MiB)을 초과하여 캐시를 폐기했습니다",
			ErrCodeGitRepoTooLarge, float64(sizeBytes)/(1024*1024), cfg.MaxRepoSizeMiB)
	}

	commitSHA := ""
	shaRes, sErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, append(append([]string{}, baseArgs...), "-C", cacheDir, "rev-parse", "--short=7", "HEAD"), baseEnv, "")
	if sErr == nil && shaRes.ExitCode == 0 {
		commitSHA = strings.TrimSpace(shaRes.Stdout)
	}
	if commitSHA == "" || commitSHA == "HEAD" {
		msg := strings.TrimSpace(shaRes.Stderr)
		if msg == "" && sErr != nil {
			msg = sErr.Error()
		}
		if msg == "" {
			msg = "empty revision from rev-parse HEAD"
		}
		return CachedRepoMeta{}, rollbackWorkingTree(fmt.Errorf("동기화 후 커밋(HEAD) 식별 실패: %s", secret.Sanitize(msg)))
	}

	meta.CommitSHA = commitSHA
	meta.SizeBytes = sizeBytes
	meta.SyncedAt = m.nowFn().Format(time.RFC3339)
	meta.CachePath = cacheDir
	if err := m.saveCachedMeta(meta); err != nil {
		return CachedRepoMeta{}, rollbackWorkingTree(err)
	}
	m.clearCacheUnrecovered(meta.RepoKey)
	if onProgress != nil {
		onProgress(ProgressUpdate{Stage: ProgressStageScanning, Message: "변경 파일 재스캔 중...", Percent: 90})
	}
	return meta, nil
}

// ListCachedRepos returns metadata for all valid shallow mirrors under Paths.ReposDir.
func (m *Manager) ListCachedRepos() ([]CachedRepoMeta, error) {
	entries, err := os.ReadDir(m.paths.ReposDir)
	if errors.Is(err, os.ErrNotExist) {
		return []CachedRepoMeta{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read repos cache dir: %w", err)
	}

	var out []CachedRepoMeta
	for _, ent := range entries {
		name := ent.Name()
		if !ent.IsDir() || !reRepoKey.MatchString(name) {
			continue
		}
		meta, lErr := m.loadValidCachedMeta(name)
		if lErr != nil {
			continue
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SyncedAt > out[j].SyncedAt
	})
	return out, nil
}

// DeleteCachedRepo safely removes a cached shallow mirror directory and its sibling metadata JSON.
func (m *Manager) DeleteCachedRepo(repoKey string) error {
	if !reRepoKey.MatchString(repoKey) {
		return errors.New("invalid repository cache key")
	}
	cacheDir, err := m.verifyCacheSubdir(repoKey)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if cacheDir != "" {
		if err := os.RemoveAll(cacheDir); err != nil {
			return fmt.Errorf("remove cached repository: %w", err)
		}
	}
	metaPath := m.metaFilePath(repoKey)
	if err := os.Remove(metaPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove repo metadata: %w", err)
	}
	if err := os.Remove(m.dirtyMarkerPath(repoKey)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove repo unrecovered marker: %w", err)
	}
	return nil
}

func (m *Manager) preflightAndRunLSRemote(ctx context.Context, cfg session.GitConfig, parsed ParsedRepoURL) (string, error) {
	cfg = session.NormalizeGitConfig(cfg)
	gitExe, err := m.resolveGitExe(cfg.CustomGitPath)
	if err != nil {
		return "", err
	}
	if err := m.ensureSSHHostTrustedIfNeeded(ctx, cfg.CustomGitPath, parsed); err != nil {
		return "ssh", err
	}
	authPrep, err := m.prepareHostBoundAuth(ctx, cfg, parsed)
	if err != nil {
		return "", err
	}
	defer authPrep.cleanup()

	baseArgs, baseEnv, err := m.buildBaseSecurityArgsAndEnv(cfg, m.paths.KnownHostsFile, authPrep)
	if err != nil {
		return "", err
	}

	args := append(append([]string{}, baseArgs...), authPrep.extraArgs...)
	args = append(args, "ls-remote", "--heads", "--", parsed.CleanURL)
	env := append(append([]string{}, baseEnv...), authPrep.extraEnv...)

	res, runErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, args, env, "")
	if runErr != nil || res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return authPrep.effectiveAuth, errors.New(secret.Sanitize(msg))
	}
	return authPrep.effectiveAuth, nil
}

func (m *Manager) ensureSSHHostTrustedIfNeeded(ctx context.Context, customGitPath string, parsed ParsedRepoURL) error {
	if parsed.Scheme != "ssh" {
		return nil
	}
	trusted, err := HasKnownHost(m.paths.KnownHostsFile, parsed.Host, parsed.Port)
	if err != nil {
		return err
	}
	if trusted {
		return nil
	}
	prompt, _, scanErr := m.ScanSSHHostKeyWithGitPath(ctx, customGitPath, parsed.Host, parsed.Port)
	if scanErr != nil {
		return scanErr
	}
	return &SSHHostKeyError{Prompt: prompt}
}

func (m *Manager) verifyCacheSubdir(repoKey string) (string, error) {
	absRepos, err := filepath.Abs(m.paths.ReposDir)
	if err != nil {
		return "", err
	}
	absRepos = filepath.Clean(absRepos)
	target := filepath.Join(absRepos, repoKey)
	rel, err := filepath.Rel(absRepos, target)
	if err != nil || rel != repoKey || strings.ContainsAny(rel, `/\`) {
		return "", errors.New("repository cache path escapes ReposDir")
	}
	info, lerr := os.Lstat(target)
	if lerr != nil {
		return "", lerr
	}
	if isReparseOrSymlink(info) || !info.IsDir() {
		return "", errors.New("repository cache target is a reparse point or non-directory")
	}
	return target, nil
}

func (m *Manager) metaFilePath(repoKey string) string {
	return filepath.Join(m.paths.ReposDir, repoKey+".meta.json")
}

func (m *Manager) dirtyMarkerPath(repoKey string) string {
	return filepath.Join(m.paths.ReposDir, repoKey+".unrecovered")
}

func (m *Manager) isCacheUnrecovered(repoKey string) bool {
	if !reRepoKey.MatchString(repoKey) {
		return true
	}
	_, err := os.Lstat(m.dirtyMarkerPath(repoKey))
	return err == nil || !errors.Is(err, os.ErrNotExist)
}

func (m *Manager) markCacheUnrecovered(repoKey, reason string) {
	if !reRepoKey.MatchString(repoKey) {
		return
	}
	_ = os.MkdirAll(m.paths.ReposDir, 0o700)
	payload := fmt.Sprintf("unrecovered_at=%s\nreason=%s\n", m.nowFn().Format(time.RFC3339), strings.TrimSpace(secret.Sanitize(reason)))
	p := m.dirtyMarkerPath(repoKey)
	if err := session.AtomicWriteFile(p, []byte(payload), 0o600); err != nil {
		_ = os.WriteFile(p, []byte(payload), 0o600)
	}
}

func (m *Manager) clearCacheUnrecovered(repoKey string) {
	if !reRepoKey.MatchString(repoKey) {
		return
	}
	_ = os.Remove(m.dirtyMarkerPath(repoKey))
}

func (m *Manager) verifyLiveCheckoutHead(ctx context.Context, cfg session.GitConfig, meta CachedRepoMeta) error {
	expected := strings.TrimSpace(meta.CommitSHA)
	if expected == "" || strings.EqualFold(expected, "HEAD") {
		return fmt.Errorf("%w: empty cached CommitSHA for %s", ErrCacheRollbackFailed, meta.RepoKey)
	}
	gitExe, err := m.resolveGitExe(cfg.CustomGitPath)
	if err != nil {
		return err
	}
	baseArgs, baseEnv, err := m.buildBaseSecurityArgsAndEnv(cfg, m.paths.KnownHostsFile, preparedGitAuth{})
	if err != nil {
		return err
	}
	args := append(append([]string{}, baseArgs...), "-C", meta.CachePath, "rev-parse", "--short=7", "HEAD")
	res, runErr := m.runWithTimeout(ctx, lsRemoteTimeout, gitExe, args, baseEnv, "")
	if runErr != nil || res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		return fmt.Errorf("%w: live checkout HEAD lookup failed (%s)", ErrCacheRollbackFailed, secret.Sanitize(msg))
	}
	actual := strings.TrimSpace(res.Stdout)
	if actual == "" || strings.EqualFold(actual, "HEAD") || !strings.EqualFold(actual, expected) {
		return fmt.Errorf("%w: live checkout HEAD mismatch (disk=%s meta=%s)", ErrCacheRollbackFailed, actual, expected)
	}
	return nil
}

func (m *Manager) saveCachedMeta(meta CachedRepoMeta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal repo metadata: %w", err)
	}
	return session.AtomicWriteFile(m.metaFilePath(meta.RepoKey), data, 0o600)
}

func (m *Manager) loadValidCachedMeta(repoKey string) (CachedRepoMeta, error) {
	return m.loadValidCachedMetaWithLimit(repoKey, 0)
}

// LoadCachedMetaByKey reads sidecar <repoKey>.meta.json directly if it is a safe non-reparse regular file,
// even when its checkout directory lives under a legacy key or is absent (IMP-F016).
func (m *Manager) LoadCachedMetaByKey(repoKey string) (CachedRepoMeta, error) {
	if !reRepoKey.MatchString(repoKey) {
		return CachedRepoMeta{}, errors.New("invalid repo key")
	}
	metaPath := m.metaFilePath(repoKey)
	info, err := os.Lstat(metaPath)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	if isReparseOrSymlink(info) || !info.Mode().IsRegular() {
		return CachedRepoMeta{}, errors.New("repository metadata file is not a regular file")
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	var meta CachedRepoMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return CachedRepoMeta{}, err
	}
	return meta, nil
}

// VerifyCachedMetaVersion verifies that cached metadata on disk matches the expected CleanURL and CommitSHA,
// no unrecovered rollback marker is present, and the cache directory itself still exists safely (DBG-F012).
func (m *Manager) VerifyCachedMetaVersion(repoKey, expectedCleanURL, expectedCommitSHA string) error {
	meta, err := m.loadValidCachedMeta(repoKey)
	if err != nil {
		return err
	}
	if expectedCleanURL != "" && CanonicalRemoteEndpoint(meta.CleanURL) != CanonicalRemoteEndpoint(expectedCleanURL) {
		return fmt.Errorf("%w: cached endpoint mismatch (disk=%s expected=%s)", ErrCacheRollbackFailed, meta.CleanURL, expectedCleanURL)
	}
	if expectedCommitSHA != "" && meta.CommitSHA != expectedCommitSHA {
		return fmt.Errorf("%w: cached commit mismatch (disk=%s expected=%s)", ErrCacheRollbackFailed, meta.CommitSHA, expectedCommitSHA)
	}
	return nil
}

func (m *Manager) loadValidCachedMetaWithLimit(repoKey string, maxRepoSizeMiB int) (CachedRepoMeta, error) {
	if !reRepoKey.MatchString(repoKey) {
		return CachedRepoMeta{}, errors.New("invalid repo key")
	}
	if m.isCacheUnrecovered(repoKey) {
		return CachedRepoMeta{}, fmt.Errorf("%w: 이전 동기화/교체 롤백 실패로 미복구 표시된 캐시(%s)는 재사용할 수 없습니다", ErrCacheRollbackFailed, repoKey)
	}
	cacheDir, err := m.verifyCacheSubdir(repoKey)
	if err != nil {
		return CachedRepoMeta{}, err
	}
	raw, err := os.ReadFile(m.metaFilePath(repoKey))
	if err != nil {
		return CachedRepoMeta{}, err
	}
	var meta CachedRepoMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return CachedRepoMeta{}, err
	}
	if strings.TrimSpace(meta.CommitSHA) == "" || strings.EqualFold(strings.TrimSpace(meta.CommitSHA), "HEAD") {
		return CachedRepoMeta{}, fmt.Errorf("%w: cached metadata CommitSHA is empty (%s)", ErrCacheRollbackFailed, repoKey)
	}
	if maxRepoSizeMiB > 0 {
		maxBytes := int64(maxRepoSizeMiB) * 1024 * 1024
		if meta.SizeBytes > maxBytes {
			return CachedRepoMeta{}, fmt.Errorf("%s: 캐시된 저장소 메타 크기(%.1f MiB)가 상한(%d MiB)을 초과했습니다",
				ErrCodeGitRepoTooLarge, float64(meta.SizeBytes)/(1024*1024), maxRepoSizeMiB)
		}
		liveBytes, mErr := measureDirBytes(cacheDir)
		if mErr != nil {
			return CachedRepoMeta{}, fmt.Errorf("measure cached repo size: %w", mErr)
		}
		if liveBytes > maxBytes {
			return CachedRepoMeta{}, fmt.Errorf("%s: 캐시된 저장소 크기(%.1f MiB)가 상한(%d MiB)을 초과했습니다",
				ErrCodeGitRepoTooLarge, float64(liveBytes)/(1024*1024), maxRepoSizeMiB)
		}
		meta.SizeBytes = liveBytes
	}
	meta.CachePath = cacheDir
	return meta, nil
}

func findHostConfig(cfg session.GitConfig, host string) session.GitHostConfig {
	for _, h := range cfg.Hosts {
		if strings.EqualFold(h.Host, host) {
			return h
		}
	}
	return session.GitHostConfig{Host: strings.ToLower(host), Platform: "custom", AuthMode: "anonymous"}
}

func measureDirBytes(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil || isReparseOrSymlink(info) {
			if info != nil && info.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sortBranches(branches []string) {
	priority := func(b string) int {
		switch b {
		case "main":
			return 0
		case "master":
			return 1
		case "develop", "dev":
			return 2
		default:
			return 3
		}
	}
	sort.Slice(branches, func(i, j int) bool {
		pi, pj := priority(branches[i]), priority(branches[j])
		if pi != pj {
			return pi < pj
		}
		return branches[i] < branches[j]
	})
}
