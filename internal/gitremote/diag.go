package gitremote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"codementor/internal/secret"
	"codementor/internal/session"
)

const (
	diagCommandTimeout    = 5 * time.Second
	maxCapturedOutputSize = 512 * 1024
)

var (
	reGitVersion = regexp.MustCompile(`git version\s+([^\s\r\n]+)`)
	reGHAccount  = regexp.MustCompile(`(?i)account\s+([^\s()]+)`)
	reGLabUser   = regexp.MustCompile(`(?i)\bas\s+([^\s(),]+)`)
)

// CmdResult holds bounded stdout/stderr output from an external CLI invocation.
type CmdResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// CmdRunner abstracts external command execution for deterministic unit tests and production safety.
type CmdRunner interface {
	Run(ctx context.Context, exe string, args []string, env []string, dir string) (CmdResult, error)
}

// ExecRunner executes OS commands cleanly without flashing console windows on Windows.
type ExecRunner struct{}

// Run executes exe with args, extra/overridden env pairs, and bounded stdout/stderr buffers.
func (ExecRunner) Run(ctx context.Context, exe string, args []string, env []string, dir string) (CmdResult, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	hideCommandWindow(cmd)
	if strings.TrimSpace(dir) != "" {
		cmd.Dir = dir
	}
	if len(env) > 0 {
		cmd.Env = mergeEnv(os.Environ(), env)
	}

	outBuf := &limitedBuffer{max: maxCapturedOutputSize}
	errBuf := &limitedBuffer{max: maxCapturedOutputSize}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return CmdResult{
		Stdout:   outBuf.String(),
		Stderr:   errBuf.String(),
		ExitCode: exitCode,
	}, err
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len() >= b.max {
		return len(p), nil
	}
	rem := b.max - b.buf.Len()
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) String() string {
	return b.buf.String()
}

func mergeEnv(base, overrides []string) []string {
	merged := make([]string, 0, len(base)+len(overrides))
	overrideKeys := make(map[string]bool, len(overrides))
	for _, kv := range overrides {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			overrideKeys[strings.ToUpper(kv[:idx])] = true
		}
	}
	for _, kv := range base {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			if overrideKeys[strings.ToUpper(kv[:idx])] {
				continue
			}
		}
		merged = append(merged, kv)
	}
	merged = append(merged, overrides...)
	return merged
}

// DiagnoseEnv performs non-destructive 3-tier read-only Git, gh/glab CLI, SSH Agent, and Vault diagnostics.
// It never fetches or returns plaintext tokens (never passes --show-token to gh/glab).
func (m *Manager) DiagnoseEnv(ctx context.Context, cfg session.GitConfig) (EnvDiagnosis, error) {
	cfg = session.NormalizeGitConfig(cfg)
	var out EnvDiagnosis

	// Tier 1: git.exe
	gitExe, gitErr := m.resolveGitExe(cfg.CustomGitPath)
	if gitErr == nil && gitExe != "" {
		res, runErr := m.runWithTimeout(ctx, diagCommandTimeout, gitExe, []string{"--version"}, []string{"GIT_TERMINAL_PROMPT=0"}, "")
		if runErr == nil && res.ExitCode == 0 {
			out.Git = GitToolStatus{
				Installed: true,
				Version:   parseGitVersion(res.Stdout + "\n" + res.Stderr),
				Path:      gitExe,
			}
		}
	}

	// Tier 2: gh & glab (strictly read-only status, never --show-token)
	ghPath, ghErr := m.lookPath("gh")
	ghHost := firstHostForPlatform(cfg.Hosts, "github", "github.com")
	if ghErr == nil && ghPath != "" {
		if verRes, vErr := m.runWithTimeout(ctx, diagCommandTimeout, ghPath, []string{"--version"}, nil, ""); vErr == nil && verRes.ExitCode == 0 {
			out.GH.Installed = true
			out.GH.Path = ghPath
			out.GH.Host = ghHost
		}
	}
	glabPath, glabErr := m.lookPath("glab")
	glabHost := firstHostForPlatform(cfg.Hosts, "gitlab", "gitlab.com")
	if glabErr == nil && glabPath != "" {
		if verRes, vErr := m.runWithTimeout(ctx, diagCommandTimeout, glabPath, []string{"--version"}, nil, ""); vErr == nil && verRes.ExitCode == 0 {
			out.GLab.Installed = true
			out.GLab.Path = glabPath
			out.GLab.Host = glabHost
		}
	}

	// Check gh/glab per host in one pass and cache host-scoped auth results.
	ghHostAuth := make(map[string]cliHostAuth)
	glabHostAuth := make(map[string]cliHostAuth)
	for _, h := range cfg.Hosts {
		switch h.Platform {
		case "github":
			if out.GH.Installed {
				auth := m.checkGHAuth(ctx, out.GH.Path, h.Host)
				ghHostAuth[h.Host] = auth
				if h.Host == ghHost {
					out.GH.Authenticated = auth.authenticated
					out.GH.Account = auth.account
				}
			}
		case "gitlab":
			if out.GLab.Installed {
				auth := m.checkGLabAuth(ctx, out.GLab.Path, h.Host)
				glabHostAuth[h.Host] = auth
				if h.Host == glabHost {
					out.GLab.Authenticated = auth.authenticated
					out.GLab.Account = auth.account
				}
			}
		}
	}

	// Tier 3: SSH Agent + ~/.ssh default key files + Vault v2 git slot metadata (no decryption)
	out.SSHAgent = m.inspectSSHAgentAndKeys(ctx)

	slots := make([]string, 0, len(cfg.Hosts)*2)
	for _, h := range cfg.Hosts {
		slots = append(slots, secret.GitPATSlot(h.Host), secret.GitSSHPassphraseSlot(h.Host))
	}
	slotMap := make(map[string]bool, len(slots))
	if m.vault != nil && len(slots) > 0 {
		if statuses, err := m.vault.GetSlotStatuses(slots); err == nil {
			for _, st := range statuses {
				slotMap[st.Slot] = st.Configured
			}
		}
	}

	hostsDiag := make([]HostDiagStatus, 0, len(cfg.Hosts))
	for _, h := range cfg.Hosts {
		patConfigured := slotMap[secret.GitPATSlot(h.Host)]
		passConfigured := slotMap[secret.GitSSHPassphraseSlot(h.Host)]

		var cliAuth cliHostAuth
		switch h.Platform {
		case "github":
			cliAuth = ghHostAuth[h.Host]
		case "gitlab":
			cliAuth = glabHostAuth[h.Host]
		}

		sshKeyExists := false
		if strings.TrimSpace(h.SSHKeyPath) != "" {
			if _, kErr := validateSSHKeyPathWith(h.SSHKeyPath, m.lstatFn, m.usesRealOSStat()); kErr == nil {
				sshKeyExists = true
			}
		}
		hasSystemSSH := out.SSHAgent.KeyCount > 0 || len(out.SSHAgent.DefaultKeys) > 0

		eff, ready := resolveHostEffectiveAuth(h.AuthMode, cliAuth.authenticated, patConfigured, sshKeyExists, hasSystemSSH)
		hostsDiag = append(hostsDiag, HostDiagStatus{
			Host:                    h.Host,
			Platform:                h.Platform,
			AuthMode:                h.AuthMode,
			EffectiveAuth:           eff,
			Ready:                   ready,
			PATConfigured:           patConfigured,
			SSHPassphraseConfigured: passConfigured,
			CLIAccount:              cliAuth.account,
		})
	}
	out.Hosts = hostsDiag
	return out, nil
}

type cliHostAuth struct {
	authenticated bool
	account       string
}

func (m *Manager) checkGHAuth(ctx context.Context, ghExe, host string) cliHostAuth {
	// Never pass --show-token or expose token material.
	res, err := m.runWithTimeout(ctx, diagCommandTimeout, ghExe, []string{"auth", "status", "--hostname", host}, nil, "")
	if err != nil || res.ExitCode != 0 {
		return cliHostAuth{}
	}
	acc := parseCLIAccount(res.Stdout+"\n"+res.Stderr, reGHAccount)
	return cliHostAuth{authenticated: true, account: acc}
}

func (m *Manager) checkGLabAuth(ctx context.Context, glabExe, host string) cliHostAuth {
	res, err := m.runWithTimeout(ctx, diagCommandTimeout, glabExe, []string{"auth", "status", "--hostname", host}, nil, "")
	if err != nil || res.ExitCode != 0 {
		return cliHostAuth{}
	}
	acc := parseCLIAccount(res.Stdout+"\n"+res.Stderr, reGLabUser)
	if acc == "" {
		acc = parseCLIAccount(res.Stdout+"\n"+res.Stderr, reGHAccount)
	}
	return cliHostAuth{authenticated: true, account: acc}
}

func (m *Manager) inspectSSHAgentAndKeys(ctx context.Context) SSHAgentStatus {
	var st SSHAgentStatus
	if sshAdd, err := m.lookPath("ssh-add"); err == nil && sshAdd != "" {
		res, rErr := m.runWithTimeout(ctx, diagCommandTimeout, sshAdd, []string{"-L"}, []string{"SSH_ASKPASS_REQUIRE=never"}, "")
		if rErr == nil && res.ExitCode == 0 {
			count := 0
			for _, line := range strings.Split(res.Stdout, "\n") {
				t := strings.TrimSpace(line)
				if t != "" && !strings.HasPrefix(t, "#") && !strings.Contains(strings.ToLower(t), "no identities") {
					count++
				}
			}
			st.Available = true
			st.KeyCount = count
		}
	}

	if home, err := m.homeDirFn(); err == nil && strings.TrimSpace(home) != "" {
		for _, name := range []string{"id_ed25519", "id_rsa", "id_ecdsa"} {
			p := filepath.Join(home, ".ssh", name)
			if info, sErr := m.statFn(p); sErr == nil && !info.IsDir() {
				st.DefaultKeys = append(st.DefaultKeys, p)
			}
		}
	}
	if len(st.DefaultKeys) > 0 {
		st.Available = true
	}
	return st
}

// ValidateCustomGitPath validates an optional custom git executable path against UNC/device/relative
// paths, reparse points/symlinks, non-regular files, and arbitrary binary names (only git.exe on Windows).
func ValidateCustomGitPath(p string) (string, error) {
	return validateCustomGitPathWith(p, os.Lstat, true)
}

// ValidateSSHKeyPath validates an optional SSH private key path against UNC/device/relative paths,
// reparse points/symlinks, and non-regular files.
func ValidateSSHKeyPath(p string) (string, error) {
	return validateSSHKeyPathWith(p, os.Lstat, true)
}

func validateLocalRegularFilePath(raw, label string, expectedBase string, lstatFn func(string) (os.FileInfo, error), evalSymlinks bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", fmt.Errorf("%s 경로에 NUL 문자를 포함할 수 없습니다", label)
	}
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, `//`) {
		return "", fmt.Errorf("%s에 UNC 또는 디바이스 경로(\\\\...)를 사용할 수 없습니다", label)
	}
	if !filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("%s는 로컬 절대 경로여야 합니다", label)
	}
	clean := filepath.Clean(trimmed)
	if strings.HasPrefix(clean, `\\`) || strings.HasPrefix(clean, `//`) {
		return "", fmt.Errorf("%s에 UNC 경로를 사용할 수 없습니다", label)
	}
	if runtime.GOOS == "windows" {
		if len(clean) < 3 || clean[1] != ':' || !((clean[0] >= 'a' && clean[0] <= 'z') || (clean[0] >= 'A' && clean[0] <= 'Z')) {
			return "", fmt.Errorf("%s는 드라이브 문자가 포함된 로컬 경로여야 합니다", label)
		}
	}
	if expectedBase != "" {
		if !strings.EqualFold(filepath.Base(clean), expectedBase) {
			return "", fmt.Errorf("%s 파일명은 %s여야 합니다", label, expectedBase)
		}
	}
	if lstatFn == nil {
		lstatFn = os.Lstat
	}
	info, err := lstatFn(clean)
	if err != nil {
		return "", fmt.Errorf("%s 파일을 찾을 수 없습니다 (%s): %w", label, clean, err)
	}
	if isReparseOrSymlink(info) || info.IsDir() || !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s 경로는 심볼릭 링크·리파스 포인트가 아닌 정규 파일이어야 합니다 (%s)", label, clean)
	}
	if evalSymlinks {
		resolved, rErr := filepath.EvalSymlinks(clean)
		if rErr != nil {
			return "", fmt.Errorf("%s 정식 경로 검증 실패: %w", label, rErr)
		}
		if strings.HasPrefix(resolved, `\\`) || strings.HasPrefix(resolved, `//`) {
			return "", fmt.Errorf("%s 정식 경로가 UNC 위치를 가리킬 수 없습니다", label)
		}
		if expectedBase != "" && !strings.EqualFold(filepath.Base(resolved), expectedBase) {
			return "", fmt.Errorf("%s 실제 파일명이 %s여야 합니다", label, expectedBase)
		}
	}
	return clean, nil
}

func validateCustomGitPathWith(p string, lstatFn func(string) (os.FileInfo, error), evalSymlinks bool) (string, error) {
	expected := "git.exe"
	if runtime.GOOS != "windows" {
		expected = "git"
	}
	return validateLocalRegularFilePath(p, "사용자 지정 Git 경로", expected, lstatFn, evalSymlinks)
}

func validateSSHKeyPathWith(p string, lstatFn func(string) (os.FileInfo, error), evalSymlinks bool) (string, error) {
	return validateLocalRegularFilePath(p, "SSH 개인키 경로", "", lstatFn, evalSymlinks)
}

func (m *Manager) resolveGitExe(customPath string) (string, error) {
	if custom := strings.TrimSpace(customPath); custom != "" {
		clean, err := validateCustomGitPathWith(custom, m.lstatFn, m.usesRealOSStat())
		if err != nil {
			return "", fmt.Errorf("%s: %v", ErrCodeGitNotInstalled, err)
		}
		return clean, nil
	}
	if p, err := m.lookPath("git"); err == nil && p != "" {
		return p, nil
	}
	for _, candidate := range []string{
		`C:\Program Files\Git\cmd\git.exe`,
		`C:\Program Files (x86)\Git\cmd\git.exe`,
	} {
		if info, err := m.statFn(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s: 시스템에서 Git(git.exe)을 찾지 못했습니다. Git for Windows를 설치하거나 경로를 지정하세요", ErrCodeGitNotInstalled)
}

func (m *Manager) runWithTimeout(ctx context.Context, timeout time.Duration, exe string, args []string, env []string, dir string) (CmdResult, error) {
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return m.runner.Run(tctx, exe, args, env, dir)
}

func firstHostForPlatform(hosts []session.GitHostConfig, platform, fallback string) string {
	for _, h := range hosts {
		if h.Platform == platform {
			return h.Host
		}
	}
	return fallback
}

func parseGitVersion(text string) string {
	if m := reGitVersion.FindStringSubmatch(text); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	line := strings.TrimSpace(strings.Split(text, "\n")[0])
	return secret.Sanitize(line)
}

func parseCLIAccount(text string, rx *regexp.Regexp) string {
	if m := rx.FindStringSubmatch(text); len(m) == 2 {
		return secret.Sanitize(strings.TrimSpace(m[1]))
	}
	return ""
}

func resolveHostEffectiveAuth(authMode string, cliAuthed, patConfigured, sshKeyExists, hasSystemSSH bool) (effective string, ready bool) {
	switch strings.ToLower(strings.TrimSpace(authMode)) {
	case "cli":
		return "cli", cliAuthed
	case "vault_pat":
		return "vault_pat", patConfigured
	case "ssh_key":
		return "ssh_key", sshKeyExists
	case "anonymous":
		return "anonymous", true
	default: // "auto"
		switch {
		case cliAuthed:
			return "cli", true
		case patConfigured:
			return "vault_pat", true
		case sshKeyExists:
			return "ssh_key", true
		case hasSystemSSH:
			return "system", true
		default:
			return "anonymous", false
		}
	}
}
