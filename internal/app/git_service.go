package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"codementor/internal/gitremote"
	"codementor/internal/handoff"
	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/workspace"
)

const ErrCodeLegacyMigrationPartial = "ERR_LEGACY_MIGRATION_PARTIAL"

// ErrPartialLegacyMigration indicates that automatic or explicit legacy remote history migration
// transferred only part of the items while leaving remaining items that require retry (IMP-F016).
var ErrPartialLegacyMigration = errors.New(ErrCodeLegacyMigrationPartial)

// GitService exposes remote Git repository diagnostics, host-bound credentials,
// Read-Only Shallow Mirror mounting, branch switching, and cache management to the UI.
type GitService struct {
	rt *Runtime
}

// DiagnoseGitEnv performs a 5s read-only 3-tier diagnosis across git.exe, gh/glab CLIs, SSH Agent, and Vault slots.
func (s *GitService) DiagnoseGitEnv() (gitremote.EnvDiagnosis, error) {
	s.emitProgress(gitremote.ProgressStageDiagnosing, "Git 및 CLI 인증 환경 진단 중...", 20)
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return gitremote.EnvDiagnosis{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.rt.GitManager.DiagnoseEnv(ctx, cfg.Git)
}

// SaveGitConfig validates and persists customGitPath, maxRepoSizeMiB (100..2048), and host auth configurations.
func (s *GitService) SaveGitConfig(gitCfg session.GitConfig) (session.AppConfig, error) {
	if strings.TrimSpace(gitCfg.CustomGitPath) != "" {
		cleanGit, err := gitremote.ValidateCustomGitPath(gitCfg.CustomGitPath)
		if err != nil {
			return session.AppConfig{}, err
		}
		gitCfg.CustomGitPath = cleanGit
	}
	hostsCopy := make([]session.GitHostConfig, len(gitCfg.Hosts))
	copy(hostsCopy, gitCfg.Hosts)
	for i := range hostsCopy {
		if strings.TrimSpace(hostsCopy[i].SSHKeyPath) != "" {
			cleanKey, err := gitremote.ValidateSSHKeyPath(hostsCopy[i].SSHKeyPath)
			if err != nil {
				return session.AppConfig{}, fmt.Errorf("%s 호스트 SSH 키 경로 오류: %w", hostsCopy[i].Host, err)
			}
			hostsCopy[i].SSHKeyPath = cleanKey
		}
	}
	gitCfg.Hosts = hostsCopy

	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return session.AppConfig{}, err
	}
	cfg.Git = session.NormalizeGitConfig(gitCfg)
	if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
		return session.AppConfig{}, err
	}
	return cfg, nil
}

// SetGitHostPAT encrypts a host-bound PAT into vault.bin (`git:pat:<host>`) via DPAPI and wipes plaintext bytes.
func (s *GitService) SetGitHostPAT(host string, rawPAT string) (secret.SlotStatus, error) {
	raw := []byte(rawPAT)
	defer secret.ZeroBytes(raw)
	normHost := strings.ToLower(strings.TrimSpace(host))
	if normHost == "" {
		return secret.SlotStatus{}, errors.New("호스트명을 입력하세요")
	}
	return s.rt.Vault.SetSlot(secret.GitPATSlot(normHost), raw)
}

// DeleteGitHostPAT removes the DPAPI-stored PAT for host from vault.bin.
func (s *GitService) DeleteGitHostPAT(host string) (secret.SlotStatus, error) {
	normHost := strings.ToLower(strings.TrimSpace(host))
	return s.rt.Vault.DeleteSlot(secret.GitPATSlot(normHost))
}

// SetSSHKeyPassphrase encrypts an optional SSH key passphrase for host into vault.bin and wipes plaintext bytes.
func (s *GitService) SetSSHKeyPassphrase(host string, rawPass string) (secret.SlotStatus, error) {
	raw := []byte(rawPass)
	defer secret.ZeroBytes(raw)
	normHost := strings.ToLower(strings.TrimSpace(host))
	if normHost == "" {
		return secret.SlotStatus{}, errors.New("호스트명을 입력하세요")
	}
	return s.rt.Vault.SetSlot(secret.GitSSHPassphraseSlot(normHost), raw)
}

// DeleteSSHKeyPassphrase removes the DPAPI-stored SSH passphrase for host from vault.bin.
func (s *GitService) DeleteSSHKeyPassphrase(host string) (secret.SlotStatus, error) {
	normHost := strings.ToLower(strings.TrimSpace(host))
	return s.rt.Vault.DeleteSlot(secret.GitSSHPassphraseSlot(normHost))
}

// TestGitHostConnection performs one bounded `git ls-remote --heads` test against sampleURL using host-bound auth.
func (s *GitService) TestGitHostConnection(host string, sampleURL string) (gitremote.TestResult, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return gitremote.TestResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.rt.GitManager.TestHostConnection(ctx, cfg.Git, host, sampleURL)
}

// OpenRemoteRepo parses rawURL, enforces host binding & SSH TOFU, performs shallow mirror clone (`--depth 1`),
// mounts via os.OpenRoot (`OpenWithGrounding`), and isolates handoffs in remote_handoffs/.
func (s *GitService) OpenRemoteRepo(rawURL string, branch string) (workspace.WorkspaceSummary, error) {
	endTrans, err := s.rt.tryBeginWorkspaceTransition(
		"실행 중인 대화가 완료되거나 중지된 후 원격 저장소를 전환할 수 있습니다",
		"다른 워크스페이스 전환 또는 동기화 작업이 진행 중입니다",
	)
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	defer endTrans()
	return s.openRemoteRepoUnlocked(rawURL, branch)
}

func (s *GitService) openRemoteRepoUnlocked(rawURL string, branch string) (workspace.WorkspaceSummary, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	parsed, err := gitremote.ParseRepoURL(rawURL, branch, cfg.Git.Hosts)
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
	defer cancel()

	prevWS, prevMeta := s.rt.currentRemoteState()
	releasedActive := false

	meta, err := s.rt.GitManager.CloneOrOpenWithHooks(ctx, cfg.Git, parsed, func(u gitremote.ProgressUpdate) {
		s.emitProgress(u.Stage, u.Message, u.Percent)
	}, func(targetKey, targetDir string) {
		curWS, curMeta := s.rt.currentRemoteState()
		if curWS == nil {
			return
		}
		matchesKey := curMeta != nil && curMeta.RepoKey == targetKey
		matchesPath := targetDir != "" && strings.EqualFold(filepath.Clean(curWS.RootPath()), filepath.Clean(targetDir))
		if matchesKey || matchesPath {
			// DBG-F012: Release Windows os.Root directory handle cleanly before replacing same cache dir.
			s.rt.setWorkspace(nil)
			releasedActive = true
		}
	})
	if err != nil {
		if releasedActive && prevWS != nil && prevMeta != nil {
			if errors.Is(err, gitremote.ErrCacheRollbackFailed) {
				s.rt.setWorkspace(nil)
				return workspace.WorkspaceSummary{}, fmt.Errorf("캐시 교체 실패 후 이전 상태(%s)를 안전하게 복원하지 못해 연결을 해제했습니다: %w", prevMeta.CommitSHA, err)
			}
			if vErr := s.rt.GitManager.VerifyCachedMetaVersion(prevMeta.RepoKey, prevMeta.CleanURL, prevMeta.CommitSHA); vErr != nil {
				s.rt.setWorkspace(nil)
				return workspace.WorkspaceSummary{}, fmt.Errorf("이전 원격 워크스페이스 정합성 검증 실패(%v)로 연결을 해제했습니다: %w", vErr, err)
			}
			if _, remountErr := s.mountRemoteMirror(*prevMeta); remountErr != nil {
				s.rt.setWorkspace(nil)
				return workspace.WorkspaceSummary{}, fmt.Errorf("이전 원격 워크스페이스 재마운트 실패(%v): %w", remountErr, err)
			}
		}
		return workspace.WorkspaceSummary{}, err
	}
	return s.mountRemoteMirror(meta)
}

// ConfirmSSHHostKey persists a user-approved SSH host key fingerprint into Paths.KnownHostsFile (TOFU).
func (s *GitService) ConfirmSSHHostKey(host string, port int, fingerprint string) error {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.rt.GitManager.ConfirmSSHHostKeyWithGitPath(ctx, cfg.Git.CustomGitPath, host, port, fingerprint)
}

// SyncCurrentRemoteRepo runs `git fetch --depth 1` + `reset --hard FETCH_HEAD` and rescans without breaking open sessions' Prefix Cache.
func (s *GitService) SyncCurrentRemoteRepo() (workspace.WorkspaceSummary, error) {
	endTrans, err := s.rt.tryBeginWorkspaceTransition(
		"실행 중인 대화가 완료되거나 중지된 후 원격 동기화를 실행할 수 있습니다",
		"다른 워크스페이스 전환 또는 동기화 작업이 진행 중입니다",
	)
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	defer endTrans()

	ws, meta := s.rt.currentRemoteState()
	if ws == nil || meta == nil || !ws.IsRemote() {
		return workspace.WorkspaceSummary{}, errors.New("현재 열린 원격 저장소가 없습니다")
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
	defer cancel()

	updatedMeta, err := s.rt.GitManager.SyncRepo(ctx, cfg.Git, *meta, func(u gitremote.ProgressUpdate) {
		s.emitProgress(u.Stage, u.Message, u.Percent)
	})
	if err != nil {
		if errors.Is(err, gitremote.ErrCacheRollbackFailed) {
			s.rt.setWorkspace(nil)
		} else if strings.Contains(err.Error(), gitremote.ErrCodeGitRepoTooLarge) {
			s.rt.setWorkspace(nil)
			_ = s.rt.GitManager.DeleteCachedRepo(meta.RepoKey)
		} else if vErr := s.rt.GitManager.VerifyCachedMetaVersion(meta.RepoKey, meta.CleanURL, meta.CommitSHA); vErr != nil {
			s.rt.setWorkspace(nil)
		} else {
			_ = ws.Rescan()
		}
		return workspace.WorkspaceSummary{}, err
	}

	if err := ws.UpdateRemoteMeta(updatedMeta.Branch, updatedMeta.CommitSHA, updatedMeta.SyncedAt); err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	s.rt.setRemoteWorkspace(ws, updatedMeta)
	sum := ws.Summary()
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: sum})
	s.emitProgress(gitremote.ProgressStageScanning, "동기화 완료", 100)
	return sum, nil
}

// ListRemoteBranches queries remote head branches for the currently mounted remote repository.
func (s *GitService) ListRemoteBranches() ([]string, error) {
	ws, meta := s.rt.currentRemoteState()
	if ws == nil || meta == nil || !ws.IsRemote() {
		return nil, errors.New("현재 열린 원격 저장소가 없습니다")
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return nil, err
	}
	parsed, err := gitremote.ParseRepoURL(meta.CleanURL, "", cfg.Git.Hosts)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.rt.GitManager.ListRemoteBranches(ctx, cfg.Git, parsed)
}

// SwitchRemoteBranch checks out or activates a cached shallow mirror for branch on the current remote repository.
// If a cached mirror already exists for the target branch, it syncs via `fetch --depth 1` + `reset --hard` first
// and propagates any sync error without silently remounting stale/oversized caches (SEC-F011 / XPF-F004).
func (s *GitService) SwitchRemoteBranch(branch string) (workspace.WorkspaceSummary, error) {
	endTrans, err := s.rt.tryBeginWorkspaceTransition(
		"실행 중인 대화가 완료되거나 중지된 후 브랜치를 전환할 수 있습니다",
		"다른 워크스페이스 전환 또는 동기화 작업이 진행 중입니다",
	)
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	defer endTrans()

	if err := gitremote.ValidateBranchName(branch); err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	ws, meta := s.rt.currentRemoteState()
	if ws == nil || meta == nil || !ws.IsRemote() {
		return workspace.WorkspaceSummary{}, errors.New("현재 열린 원격 저장소가 없습니다")
	}

	targetKey := gitremote.ComputeRepoKeyForURL(meta.CleanURL, branch)
	if cached, lErr := s.rt.GitManager.ListCachedRepos(); lErr == nil {
		for _, item := range cached {
			if item.RepoKey == targetKey &&
				gitremote.CanonicalRemoteEndpoint(item.CleanURL) == gitremote.CanonicalRemoteEndpoint(meta.CleanURL) {
				cfg, cfgErr := s.rt.ConfigStore.LoadConfig()
				if cfgErr != nil {
					return workspace.WorkspaceSummary{}, cfgErr
				}
				ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
				defer cancel()
				syncedMeta, sErr := s.rt.GitManager.SyncRepo(ctx, cfg.Git, item, func(u gitremote.ProgressUpdate) {
					s.emitProgress(u.Stage, u.Message, u.Percent)
				})
				if sErr != nil {
					if errors.Is(sErr, gitremote.ErrCacheRollbackFailed) {
						if meta.RepoKey == targetKey {
							s.rt.setWorkspace(nil)
						}
					} else if strings.Contains(sErr.Error(), gitremote.ErrCodeGitRepoTooLarge) {
						if meta.RepoKey == targetKey {
							s.rt.setWorkspace(nil)
						}
						_ = s.rt.GitManager.DeleteCachedRepo(targetKey)
					}
					return workspace.WorkspaceSummary{}, sErr
				}
				if meta.RepoKey == targetKey {
					if uErr := ws.UpdateRemoteMeta(syncedMeta.Branch, syncedMeta.CommitSHA, syncedMeta.SyncedAt); uErr != nil {
						return workspace.WorkspaceSummary{}, uErr
					}
					s.rt.setRemoteWorkspace(ws, syncedMeta)
					sum := ws.Summary()
					s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: sum})
					s.emitProgress(gitremote.ProgressStageScanning, "동기화 완료", 100)
					return sum, nil
				}
				return s.mountRemoteMirror(syncedMeta)
			}
		}
	}
	return s.openRemoteRepoUnlocked(meta.CleanURL, branch)
}

// ListCachedRepos returns disk usage metadata for all shallow mirrors under %LOCALAPPDATA%\CodeMentor\repos\.
func (s *GitService) ListCachedRepos() ([]gitremote.CachedRepoMeta, error) {
	return s.rt.GitManager.ListCachedRepos()
}

// DeleteCachedRepo removes a shallow mirror cache directory; if currently open, disconnects it cleanly first.
func (s *GitService) DeleteCachedRepo(repoKey string) error {
	endTrans, err := s.rt.tryBeginWorkspaceTransition(
		"실행 중인 대화가 있는 동안 원격 저장소 캐시를 삭제할 수 없습니다",
		"다른 워크스페이스 전환 또는 동기화 작업이 진행 중입니다",
	)
	if err != nil {
		return err
	}
	defer endTrans()

	ws, meta := s.rt.currentRemoteState()
	if ws != nil && meta != nil && meta.RepoKey == repoKey {
		s.rt.setWorkspace(nil)
	}
	return s.rt.GitManager.DeleteCachedRepo(repoKey)
}

func (s *GitService) mountRemoteMirror(meta gitremote.CachedRepoMeta) (workspace.WorkspaceSummary, error) {
	newWsHash := workspace.ComputeRemoteWorkspaceHashForURL(meta.CleanURL, meta.Host, meta.RepoSlug, meta.Branch)
	migWarn, migErr := s.migrateIdentifiableLegacyHistory(meta, newWsHash)

	grounding := &workspace.GroundingContext{
		Kind:           meta.GroundingKind,
		DisplayLabel:   gitremote.DisplayLabelForKind(meta.GroundingKind),
		TargetPath:     meta.CleanURL,
		GitBranch:      meta.Branch,
		RemoteHost:     meta.Host,
		RemoteRepoSlug: meta.RepoSlug,
		CommitSHA:      meta.CommitSHA,
		SyncedAt:       meta.SyncedAt,
	}
	ws, err := workspace.OpenWithGrounding(meta.CachePath, grounding, s.rt.Paths.RemoteHandoffsDir)
	if err != nil {
		return workspace.WorkspaceSummary{}, fmt.Errorf("mount remote workspace: %w", err)
	}
	ws.SetLegacyMigrationWarning(migWarn)

	s.rt.setRemoteWorkspace(ws, meta)
	// Keep local auto-restore clean (do not store internal repos/<hash> cache dir in local LastWorkspace).
	_, _ = s.rt.ConfigStore.SetLastWorkspace("")
	_, _ = s.rt.ConfigStore.AddRecentRemoteRepo(session.RecentRemoteEntry{
		URL:          meta.CleanURL,
		Host:         meta.Host,
		RepoSlug:     meta.RepoSlug,
		Branch:       meta.Branch,
		Platform:     meta.Platform,
		LastOpenedAt: meta.SyncedAt,
	})

	sum := ws.Summary()
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: sum})
	if docs, herr := s.rt.HandoffStore.ListForTarget(ws.RootPath(), ws.WorkspaceHash(), true); herr == nil {
		s.rt.emit(EventHandoffUpdated, HandoffUpdatedEvent{
			WorkspaceHash: ws.WorkspaceHash(),
			Docs:          docs,
		})
	} else {
		s.rt.emit(EventHandoffUpdated, HandoffUpdatedEvent{
			WorkspaceHash: ws.WorkspaceHash(),
			Docs:          []handoff.HandoffDocMeta{},
		})
	}
	s.emitProgress(gitremote.ProgressStageScanning, "원격 저장소 연결 완료", 100)
	if migErr != nil {
		return sum, migErr
	}
	return sum, nil
}

func (s *GitService) emitProgress(stage, msg string, pct int) {
	s.rt.emit(EventGitProgress, GitProgressEvent{
		Stage:   stage,
		Message: msg,
		Percent: pct,
	})
}

// LegacyRemoteHistoryCandidate describes pre-v0.6.0-port-isolation remote chat/handoff buckets
// that could not be automatically verified or remain orphaned for explicit user recovery (IMP-F016).
type LegacyRemoteHistoryCandidate struct {
	LegacyHash     string `json:"legacyHash"`
	SessionCount   int    `json:"sessionCount"`
	HandoffCount   int    `json:"handoffCount"`
	RecordedURL    string `json:"recordedUrl,omitempty"`
	RecordedBranch string `json:"recordedBranch,omitempty"`
	Ambiguous      bool   `json:"ambiguous"`
}

func (s *GitService) migrateIdentifiableLegacyHistory(meta gitremote.CachedRepoMeta, newWsHash string) (*workspace.LegacyMigrationWarning, error) {
	if newWsHash == "" || strings.TrimSpace(meta.CleanURL) == "" {
		return nil, nil
	}
	oldKey := gitremote.ComputeRepoKey(meta.Host, meta.RepoSlug, meta.Branch)
	oldHash := workspace.ComputeRemoteWorkspaceHash(meta.Host, meta.RepoSlug, meta.Branch)
	if oldHash == "" || oldHash == newWsHash {
		return nil, nil
	}

	// Only auto-inherit when legacy sidecar metadata affirmatively proves BOTH canonical endpoint URL and branch.
	legacyMeta, err := s.rt.GitManager.LoadCachedMetaByKey(oldKey)
	if err != nil ||
		strings.TrimSpace(legacyMeta.CleanURL) == "" ||
		strings.TrimSpace(legacyMeta.Branch) == "" ||
		gitremote.CanonicalRemoteEndpoint(legacyMeta.CleanURL) != gitremote.CanonicalRemoteEndpoint(meta.CleanURL) ||
		legacyMeta.Branch != meta.Branch {
		return nil, nil
	}

	return s.migrateLegacyBucket(oldHash, newWsHash)
}

func (s *GitService) migrateLegacyBucket(oldHash, newWsHash string) (*workspace.LegacyMigrationWarning, error) {
	movedSess, sessErr := s.rt.SessionStore.MigrateWorkspace(oldHash, newWsHash)
	movedDocs, docErr := s.rt.HandoffStore.MigrateRemoteWorkspace(oldHash, newWsHash)
	if sessErr == nil && docErr == nil {
		return nil, nil
	}

	remSess := s.rt.SessionStore.Count(oldHash)
	remDocsList, listErr := s.rt.HandoffStore.ListForTarget("", oldHash, true)
	remDocs := len(remDocsList)

	var causes []string
	if sessErr != nil {
		causes = append(causes, fmt.Sprintf("대화 승계 실패: %s", secret.Sanitize(sessErr.Error())))
	}
	if docErr != nil {
		causes = append(causes, fmt.Sprintf("인계 문서 승계 실패: %s", secret.Sanitize(docErr.Error())))
	}
	if listErr != nil {
		causes = append(causes, fmt.Sprintf("남은 인계 문서 확인 실패: %s", secret.Sanitize(listErr.Error())))
	}

	retryHint := "잠긴 파일이나 프로세스를 해제한 뒤 배너의 [승계 재시도]를 누르거나 같은 원격 저장소를 다시 열거나 [설정 > Git > 구버전 원격 기록 복구]에서 [승계]로 재시도하세요."
	msg := fmt.Sprintf(
		"구버전 원격 기록 일부 승계 미완료 (완료: 대화 %d개·인계 문서 %d개 / 남음: 대화 %d개·인계 문서 %d개) — %s %s",
		movedSess, movedDocs, remSess, remDocs, strings.Join(causes, "; "), retryHint,
	)
	warn := &workspace.LegacyMigrationWarning{
		LegacyHash:        oldHash,
		MigratedSessions:  movedSess,
		MigratedHandoffs:  movedDocs,
		RemainingSessions: remSess,
		RemainingHandoffs: remDocs,
		Message:           msg,
		RetryHint:         retryHint,
	}
	return warn, fmt.Errorf("%w: %s", ErrPartialLegacyMigration, msg)
}

func (s *GitService) isKnownLocalWorkspaceHash(cfg session.AppConfig, wsHash string) bool {
	if wsHash == "" {
		return false
	}
	if strings.TrimSpace(cfg.LastWorkspace) != "" && workspace.ComputeWorkspaceHash(cfg.LastWorkspace) == wsHash {
		return true
	}
	for _, rw := range cfg.RecentWorkspaces {
		if strings.TrimSpace(rw) != "" && workspace.ComputeWorkspaceHash(rw) == wsHash {
			return true
		}
	}
	return false
}

// ListLegacyRemoteHistories returns legacy pre-port remote session/handoff buckets whose ownership
// is ambiguous or orphaned and ready for explicit user recovery into the active remote repository (IMP-F016).
func (s *GitService) ListLegacyRemoteHistories() ([]LegacyRemoteHistoryCandidate, error) {
	cfg, _ := s.rt.ConfigStore.LoadConfig()
	ws, activeMeta := s.rt.currentRemoteState()

	canonicalHashes := make(map[string]bool)
	candidateHashes := make(map[string]bool)

	if ws != nil && activeMeta != nil && ws.IsRemote() {
		canonicalHashes[ws.WorkspaceHash()] = true
		if oldHash := workspace.ComputeRemoteWorkspaceHash(activeMeta.Host, activeMeta.RepoSlug, activeMeta.Branch); oldHash != "" && oldHash != ws.WorkspaceHash() {
			candidateHashes[oldHash] = true
		}
	}
	if cached, err := s.rt.GitManager.ListCachedRepos(); err == nil {
		for _, item := range cached {
			if cHash := workspace.ComputeRemoteWorkspaceHashForURL(item.CleanURL, item.Host, item.RepoSlug, item.Branch); cHash != "" {
				canonicalHashes[cHash] = true
			}
			if oldHash := workspace.ComputeRemoteWorkspaceHash(item.Host, item.RepoSlug, item.Branch); oldHash != "" {
				candidateHashes[oldHash] = true
			}
		}
	}
	for _, rr := range cfg.RecentRemoteRepos {
		if cHash := workspace.ComputeRemoteWorkspaceHashForURL(rr.URL, rr.Host, rr.RepoSlug, rr.Branch); cHash != "" {
			canonicalHashes[cHash] = true
		}
		if oldHash := workspace.ComputeRemoteWorkspaceHash(rr.Host, rr.RepoSlug, rr.Branch); oldHash != "" {
			candidateHashes[oldHash] = true
		}
	}
	if entries, err := os.ReadDir(s.rt.Paths.RemoteHandoffsDir); err == nil {
		for _, ent := range entries {
			if ent.IsDir() && handoff.ValidateWorkspaceHash(ent.Name()) == nil {
				candidateHashes[ent.Name()] = true
			}
		}
	}
	if regCounts, err := s.rt.HandoffStore.RemoteRegistryHashCounts(); err == nil {
		for h := range regCounts {
			candidateHashes[h] = true
		}
	}

	var out []LegacyRemoteHistoryCandidate
	for h := range candidateHashes {
		if canonicalHashes[h] || s.isKnownLocalWorkspaceHash(cfg, h) {
			continue
		}
		sessCnt := s.rt.SessionStore.Count(h)
		hoDocs, _ := s.rt.HandoffStore.ListForTarget("", h, true)
		hoCnt := len(hoDocs)
		if sessCnt == 0 && hoCnt == 0 {
			continue
		}

		cand := LegacyRemoteHistoryCandidate{
			LegacyHash:   h,
			SessionCount: sessCnt,
			HandoffCount: hoCnt,
			Ambiguous:    true,
		}
		if legacyMeta, err := s.rt.GitManager.LoadCachedMetaByKey(h); err == nil {
			cand.RecordedURL = legacyMeta.CleanURL
			cand.RecordedBranch = legacyMeta.Branch
			if strings.TrimSpace(legacyMeta.CleanURL) != "" && strings.TrimSpace(legacyMeta.Branch) != "" {
				cand.Ambiguous = false
				// If a different repository/port/branch is active, do not surface another endpoint's legacy history here.
				if activeMeta != nil &&
					(gitremote.CanonicalRemoteEndpoint(legacyMeta.CleanURL) != gitremote.CanonicalRemoteEndpoint(activeMeta.CleanURL) ||
						legacyMeta.Branch != activeMeta.Branch) {
					continue
				}
			}
		}
		out = append(out, cand)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].LegacyHash < out[j].LegacyHash
	})
	return out, nil
}

// AdoptLegacyRemoteHistory explicitly migrates an ambiguous or orphaned legacy remote history bucket
// into the currently mounted remote workspace after verifying it does not belong to a different endpoint (IMP-F016).
func (s *GitService) AdoptLegacyRemoteHistory(legacyHash string) (workspace.WorkspaceSummary, error) {
	endTrans, err := s.rt.tryBeginWorkspaceTransition(
		"실행 중인 대화가 완료되거나 중지된 후 구버전 기록을 승계할 수 있습니다",
		"다른 워크스페이스 전환 또는 동기화 작업이 진행 중입니다",
	)
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	defer endTrans()

	cleanHash := strings.TrimSpace(legacyHash)
	if err := handoff.ValidateWorkspaceHash(cleanHash); err != nil {
		return workspace.WorkspaceSummary{}, fmt.Errorf("유효하지 않은 구버전 기록 식별자입니다: %w", err)
	}

	ws, activeMeta := s.rt.currentRemoteState()
	if ws == nil || activeMeta == nil || !ws.IsRemote() {
		return workspace.WorkspaceSummary{}, errors.New("먼저 구버전 기록을 승계할 원격 저장소를 열어주세요")
	}
	if cleanHash == ws.WorkspaceHash() {
		return workspace.WorkspaceSummary{}, errors.New("이미 현재 열린 원격 저장소의 기록입니다")
	}

	cfg, _ := s.rt.ConfigStore.LoadConfig()
	if s.isKnownLocalWorkspaceHash(cfg, cleanHash) {
		return workspace.WorkspaceSummary{}, errors.New("로컬 워크스페이스 대화 기록은 원격 저장소로 승계할 수 없습니다")
	}

	if legacyMeta, err := s.rt.GitManager.LoadCachedMetaByKey(cleanHash); err == nil {
		if strings.TrimSpace(legacyMeta.CleanURL) != "" &&
			gitremote.CanonicalRemoteEndpoint(legacyMeta.CleanURL) != gitremote.CanonicalRemoteEndpoint(activeMeta.CleanURL) {
			return workspace.WorkspaceSummary{}, fmt.Errorf("선택한 구버전 기록(%s)은 다른 원격 저장소/포트 소속이므로 승계할 수 없습니다", legacyMeta.CleanURL)
		}
		if strings.TrimSpace(legacyMeta.Branch) != "" && legacyMeta.Branch != activeMeta.Branch {
			return workspace.WorkspaceSummary{}, fmt.Errorf("선택한 구버전 기록(%s)은 다른 브랜치 소속이므로 승계할 수 없습니다", legacyMeta.Branch)
		}
	}

	sessCnt := s.rt.SessionStore.Count(cleanHash)
	hoDocs, _ := s.rt.HandoffStore.ListForTarget("", cleanHash, true)
	if sessCnt == 0 && len(hoDocs) == 0 {
		return workspace.WorkspaceSummary{}, errors.New("승계할 구버전 대화 또는 인계 문서가 없습니다")
	}

	migWarn, migErr := s.migrateLegacyBucket(cleanHash, ws.WorkspaceHash())
	ws.SetLegacyMigrationWarning(migWarn)

	_ = ws.Rescan()
	sum := ws.Summary()
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: sum})
	if docs, herr := s.rt.HandoffStore.ListForTarget(ws.RootPath(), ws.WorkspaceHash(), true); herr == nil {
		s.rt.emit(EventHandoffUpdated, HandoffUpdatedEvent{
			WorkspaceHash: ws.WorkspaceHash(),
			Docs:          docs,
		})
	}
	if migErr != nil {
		return sum, migErr
	}
	return sum, nil
}
