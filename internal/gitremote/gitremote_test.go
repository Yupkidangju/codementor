package gitremote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/workspace"
)

type fakeProtector struct{}

func (fakeProtector) Protect(plain []byte) ([]byte, error) {
	out := make([]byte, len(plain))
	for i, b := range plain {
		out[i] = b ^ 0x5A
	}
	return out, nil
}

func (fakeProtector) Unprotect(cipher []byte) ([]byte, error) {
	out := make([]byte, len(cipher))
	for i, b := range cipher {
		out[i] = b ^ 0x5A
	}
	return out, nil
}

type recordedCall struct {
	Exe  string
	Args []string
	Env  []string
	Dir  string
}

type mockRunner struct {
	mu    sync.Mutex
	calls []recordedCall
	fn    func(ctx context.Context, exe string, args []string, env []string, dir string) (CmdResult, error)
}

func (r *mockRunner) Run(ctx context.Context, exe string, args []string, env []string, dir string) (CmdResult, error) {
	r.mu.Lock()
	r.calls = append(r.calls, recordedCall{
		Exe:  exe,
		Args: append([]string(nil), args...),
		Env:  append([]string(nil), env...),
		Dir:  dir,
	})
	r.mu.Unlock()
	if r.fn != nil {
		return r.fn(ctx, exe, args, env, dir)
	}
	return CmdResult{}, nil
}

func (r *mockRunner) Calls() []recordedCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]recordedCall, len(r.calls))
	copy(out, r.calls)
	return out
}

func dummyStatExisting(path string) (os.FileInfo, error) {
	return fakeDirOrFileInfo{name: filepath.Base(path), isDir: false}, nil
}

type fakeDirOrFileInfo struct {
	os.FileInfo
	name  string
	isDir bool
}

func (f fakeDirOrFileInfo) Name() string { return f.name }
func (f fakeDirOrFileInfo) IsDir() bool  { return f.isDir }
func (f fakeDirOrFileInfo) Mode() os.FileMode {
	if f.isDir {
		return os.ModeDir | 0o755
	}
	return 0o755
}
func (f fakeDirOrFileInfo) Sys() any { return nil }

func TestParseRepoURLMatrixAndSecurityRejections(t *testing.T) {
	hosts := []session.GitHostConfig{
		{Host: "github.com", Platform: "github", AuthMode: "auto"},
		{Host: "gitlab.com", Platform: "gitlab", AuthMode: "auto"},
		{Host: "gitlab.company.com", Platform: "gitlab", AuthMode: "vault_pat"},
	}

	validCases := []struct {
		name         string
		raw          string
		branchOver   string
		wantScheme   string
		wantHost     string
		wantPort     int
		wantSlug     string
		wantBranch   string
		wantPlatform string
		wantKind     workspace.GroundingKind
		wantClean    string
	}{
		{
			name:         "github_https",
			raw:          "https://github.com/Owner/Repo",
			wantScheme:   "https",
			wantHost:     "github.com",
			wantPort:     443,
			wantSlug:     "Owner/Repo",
			wantPlatform: "github",
			wantKind:     workspace.GroundingGitHub,
			wantClean:    "https://github.com/Owner/Repo.git",
		},
		{
			name:         "github_browser_tree_slash_branch",
			raw:          "https://github.com/org/repo/tree/feature/x",
			wantScheme:   "https",
			wantHost:     "github.com",
			wantPort:     443,
			wantSlug:     "org/repo",
			wantBranch:   "feature/x",
			wantPlatform: "github",
			wantKind:     workspace.GroundingGitHub,
			wantClean:    "https://github.com/org/repo.git",
		},
		{
			name:         "gitlab_nested_subgroups_git",
			raw:          "https://gitlab.com/group/sub1/sub2/repo.git",
			wantScheme:   "https",
			wantHost:     "gitlab.com",
			wantPort:     443,
			wantSlug:     "group/sub1/sub2/repo",
			wantPlatform: "gitlab",
			wantKind:     workspace.GroundingGitLab,
			wantClean:    "https://gitlab.com/group/sub1/sub2/repo.git",
		},
		{
			name:         "gitlab_enterprise_browser_tree",
			raw:          "https://gitlab.company.com/team/sub/repo/-/tree/main",
			wantScheme:   "https",
			wantHost:     "gitlab.company.com",
			wantPort:     443,
			wantSlug:     "team/sub/repo",
			wantBranch:   "main",
			wantPlatform: "gitlab",
			wantKind:     workspace.GroundingGitLab,
			wantClean:    "https://gitlab.company.com/team/sub/repo.git",
		},
		{
			name:         "ssh_scp_like",
			raw:          "git@github.com:owner/repo.git",
			wantScheme:   "ssh",
			wantHost:     "github.com",
			wantPort:     22,
			wantSlug:     "owner/repo",
			wantPlatform: "github",
			wantKind:     workspace.GroundingGitHub,
			wantClean:    "git@github.com:owner/repo.git",
		},
		{
			name:         "ssh_explicit_port",
			raw:          "ssh://git@gitlab.company.com:2222/group/repo.git",
			branchOver:   "release/v1",
			wantScheme:   "ssh",
			wantHost:     "gitlab.company.com",
			wantPort:     2222,
			wantSlug:     "group/repo",
			wantBranch:   "release/v1",
			wantPlatform: "gitlab",
			wantKind:     workspace.GroundingGitLab,
			wantClean:    "ssh://git@gitlab.company.com:2222/group/repo.git",
		},
		{
			name:         "unknown_custom_host",
			raw:          "https://git.internal.dev/core/engine.git",
			wantScheme:   "https",
			wantHost:     "git.internal.dev",
			wantPort:     443,
			wantSlug:     "core/engine",
			wantPlatform: "custom",
			wantKind:     workspace.GroundingGitCustom,
			wantClean:    "https://git.internal.dev/core/engine.git",
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRepoURL(tc.raw, tc.branchOver, hosts)
			if err != nil {
				t.Fatalf("ParseRepoURL(%q) error: %v", tc.raw, err)
			}
			if got.Scheme != tc.wantScheme || got.Host != tc.wantHost || got.Port != tc.wantPort ||
				got.RepoSlug != tc.wantSlug || got.Branch != tc.wantBranch ||
				got.Platform != tc.wantPlatform || got.GroundingKind != tc.wantKind || got.CleanURL != tc.wantClean {
				t.Fatalf("mismatch:\ngot:  %+v\nwant: scheme=%s host=%s port=%d slug=%s branch=%s plat=%s kind=%s clean=%s",
					got, tc.wantScheme, tc.wantHost, tc.wantPort, tc.wantSlug, tc.wantBranch, tc.wantPlatform, tc.wantKind, tc.wantClean)
			}
		})
	}

	rejected := []struct {
		name string
		raw  string
		br   string
	}{
		{"empty", "", ""},
		{"http_plain", "http://github.com/org/repo.git", ""},
		{"embedded_user_pass", "https://user:secret@github.com/org/repo.git", ""},
		{"embedded_token", "https://ghp_1234567890abcdef@github.com/org/repo.git", ""},
		{"file_scheme", "file:///C:/repo.git", ""},
		{"ext_scheme", "ext::sh -c calc", ""},
		{"leading_dash_option_injection", "--upload-pack=evil", ""},
		{"space_in_url", "https://github.com/org/repo name.git", ""},
		{"traversal_dotdot", "https://github.com/org/../repo.git", ""},
		{"query_string", "https://github.com/org/repo?foo=bar", ""},
		{"missing_repo_segment", "https://github.com/onlyowner", ""},
		{"bad_branch_option_injection", "https://github.com/org/repo.git", "--upload-pack=bad"},
		{"bad_branch_dotdot", "https://github.com/org/repo.git", "feat/../main"},
	}
	for _, rc := range rejected {
		t.Run("reject_"+rc.name, func(t *testing.T) {
			if got, err := ParseRepoURL(rc.raw, rc.br, hosts); err == nil {
				t.Fatalf("expected ParseRepoURL(%q, %q) to fail, got %+v", rc.raw, rc.br, got)
			}
		})
	}
}

func TestDiagnoseEnv3TierAndStrictNoShowToken(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()
	vault := secret.NewVault(paths.VaultFile, fakeProtector{})
	if _, err := vault.SetSlot(secret.GitPATSlot("gitlab.internal.corp"), []byte("glpat-supersecretvalue123456")); err != nil {
		t.Fatal(err)
	}

	fakeHome := t.TempDir()
	_ = os.MkdirAll(filepath.Join(fakeHome, ".ssh"), 0o700)
	_ = os.WriteFile(filepath.Join(fakeHome, ".ssh", "id_ed25519"), []byte("dummy"), 0o600)

	runner := &mockRunner{
		fn: func(_ context.Context, exe string, args []string, _ []string, _ string) (CmdResult, error) {
			base := strings.ToLower(filepath.Base(exe))
			argJoined := strings.Join(args, " ")
			if strings.Contains(argJoined, "--show-token") {
				t.Fatalf("CLI diagnosis must NEVER invoke --show-token: %s %s", exe, argJoined)
			}
			switch {
			case strings.Contains(base, "git") && len(args) > 0 && args[0] == "--version":
				return CmdResult{Stdout: "git version 2.47.1.windows.1\n"}, nil
			case strings.Contains(base, "gh") && len(args) > 0 && args[0] == "--version":
				return CmdResult{Stdout: "gh version 2.60.0\n"}, nil
			case strings.Contains(base, "gh") && strings.Contains(argJoined, "auth status"):
				if strings.Contains(argJoined, "github.com") {
					return CmdResult{Stdout: "github.com\n  ✓ Logged in to github.com account codementor-dev (keyring)\n"}, nil
				}
				return CmdResult{ExitCode: 1}, errors.New("not logged in")
			case strings.Contains(base, "glab") && len(args) > 0 && args[0] == "--version":
				return CmdResult{Stdout: "glab version 1.49.0\n"}, nil
			case strings.Contains(base, "glab") && strings.Contains(argJoined, "auth status"):
				return CmdResult{Stderr: "not authenticated", ExitCode: 1}, errors.New("exit 1")
			case strings.Contains(base, "ssh-add"):
				return CmdResult{Stdout: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDummyKey user@pc\n"}, nil
			default:
				return CmdResult{}, nil
			}
		},
	}

	mgr := NewManager(paths, vault)
	mgr.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			switch bin {
			case "git":
				return `C:\Program Files\Git\cmd\git.exe`, nil
			case "gh":
				return `C:\Tools\gh.exe`, nil
			case "glab":
				return `C:\Tools\glab.exe`, nil
			case "ssh-add":
				return `C:\Windows\System32\OpenSSH\ssh-add.exe`, nil
			default:
				return "", errors.New("not found")
			}
		},
		func(p string) (os.FileInfo, error) {
			if p == filepath.Join(fakeHome, ".ssh", "id_ed25519") {
				return fakeDirOrFileInfo{name: "id_ed25519", isDir: false}, nil
			}
			return os.Stat(p)
		},
		func() (string, error) { return fakeHome, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	cfg := session.NormalizeGitConfig(session.GitConfig{
		MaxRepoSizeMiB: 500,
		Hosts: []session.GitHostConfig{
			{Host: "github.com", Platform: "github", AuthMode: "auto"},
			{Host: "gitlab.com", Platform: "gitlab", AuthMode: "auto"},
			{Host: "gitlab.internal.corp", Platform: "gitlab", AuthMode: "vault_pat"},
		},
	})
	diag, err := mgr.DiagnoseEnv(context.Background(), cfg)
	if err != nil {
		t.Fatalf("DiagnoseEnv: %v", err)
	}
	if !diag.Git.Installed || diag.Git.Version != "2.47.1.windows.1" {
		t.Fatalf("unexpected Git status: %+v", diag.Git)
	}
	if !diag.GH.Installed || !diag.GH.Authenticated || diag.GH.Account != "codementor-dev" {
		t.Fatalf("unexpected GH status: %+v", diag.GH)
	}
	if !diag.GLab.Installed || diag.GLab.Authenticated {
		t.Fatalf("unexpected GLab status: %+v", diag.GLab)
	}
	if !diag.SSHAgent.Available || diag.SSHAgent.KeyCount != 1 || len(diag.SSHAgent.DefaultKeys) != 1 {
		t.Fatalf("unexpected SSHAgent status: %+v", diag.SSHAgent)
	}
	if len(diag.Hosts) != 3 {
		t.Fatalf("expected 3 host diagnostics, got %+v", diag.Hosts)
	}
	if diag.Hosts[0].Host != "github.com" || diag.Hosts[0].EffectiveAuth != "cli" || !diag.Hosts[0].Ready {
		t.Fatalf("expected github.com effective=cli ready=true, got %+v", diag.Hosts[0])
	}
	if diag.Hosts[1].Host != "gitlab.com" || diag.Hosts[1].EffectiveAuth != "system" || !diag.Hosts[1].Ready {
		t.Fatalf("expected gitlab.com fallback to system SSH, got %+v", diag.Hosts[1])
	}
	if diag.Hosts[2].Host != "gitlab.internal.corp" || diag.Hosts[2].EffectiveAuth != "vault_pat" || !diag.Hosts[2].PATConfigured || !diag.Hosts[2].Ready {
		t.Fatalf("expected gitlab.internal.corp vault_pat ready=true, got %+v", diag.Hosts[2])
	}
}

func TestAskPassLoopbackClientAndHostBinding(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()
	vault := secret.NewVault(paths.VaultFile, fakeProtector{})
	const secretPAT = "ghp_TopSecretTokenValueForAskPass987654"
	if _, err := vault.SetSlot(secret.GitPATSlot("github.com"), []byte(secretPAT)); err != nil {
		t.Fatal(err)
	}

	srv, err := StartAskPassServer(vault, secret.GitPATSlot("github.com"), AskPassModeGitPAT, "github.com", 443, "x-access-token")
	if err != nil {
		t.Fatalf("StartAskPassServer: %v", err)
	}
	defer srv.Close()

	// Reject wrong nonce (403)
	badReq, _ := http.NewRequest(http.MethodPost, srv.URL(), strings.NewReader("Password"))
	badReq.Header.Set("X-CodeMentor-Nonce", "wrong-nonce")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil || badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid nonce, got resp=%v err=%v", badResp, err)
	}
	_ = badResp.Body.Close()

	// Valid Username + Password delivery via RunAskPassClient helper
	t.Setenv(EnvAskPassURL, srv.URL())
	t.Setenv(EnvAskPassNonce, srv.Nonce())

	var userOut bytes.Buffer
	if code := runAskPassClientWithWriter([]string{"Username for 'https://github.com':"}, &userOut); code != 0 {
		t.Fatalf("expected exit 0 for username prompt, got %d", code)
	}
	if strings.TrimSpace(userOut.String()) != "x-access-token" {
		t.Fatalf("expected username x-access-token, got %q", userOut.String())
	}

	var passOut bytes.Buffer
	if code := runAskPassClientWithWriter([]string{"Password for 'https://x-access-token@github.com':"}, &passOut); code != 0 {
		t.Fatalf("expected exit 0 for password prompt, got %d", code)
	}
	if strings.TrimSpace(passOut.String()) != secretPAT {
		t.Fatalf("expected decrypted PAT from AskPass, got %q", passOut.String())
	}

	// Verify strict host binding: opening gitlab.com MUST NOT receive github.com's PAT or gh helper.
	mgr := NewManager(paths, vault)
	mgr.SetTestHooks(
		&mockRunner{},
		func(bin string) (string, error) {
			if bin == "git" {
				return `C:\Git\git.exe`, nil
			}
			return "", errors.New("not installed")
		},
		dummyStatExisting,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	cfg := session.NormalizeGitConfig(session.GitConfig{
		Hosts: []session.GitHostConfig{
			{Host: "github.com", Platform: "github", AuthMode: "vault_pat"},
			{Host: "gitlab.com", Platform: "gitlab", AuthMode: "auto"},
		},
	})
	evilParsed, err := ParseRepoURL("https://gitlab.com/other/repo.git", "", cfg.Hosts)
	if err != nil {
		t.Fatal(err)
	}
	prepMismatch, err := mgr.prepareHostBoundAuth(context.Background(), cfg, evilParsed)
	if err != nil {
		t.Fatalf("prepareHostBoundAuth mismatch: %v", err)
	}
	defer prepMismatch.cleanup()
	if prepMismatch.effectiveAuth != "anonymous" || len(prepMismatch.extraEnv) != 0 {
		t.Fatalf("expected anonymous + zero askpass env for non-PAT host, got %+v", prepMismatch)
	}

	// Verify PAT host gets GIT_ASKPASS env and ZERO PAT substring in args/env!
	ghParsed, err := ParseRepoURL("https://github.com/org/private.git", "", cfg.Hosts)
	if err != nil {
		t.Fatal(err)
	}
	prepMatch, err := mgr.prepareHostBoundAuth(context.Background(), cfg, ghParsed)
	if err != nil {
		t.Fatalf("prepareHostBoundAuth match: %v", err)
	}
	defer prepMatch.cleanup()
	if prepMatch.effectiveAuth != "vault_pat" {
		t.Fatalf("expected vault_pat effective auth, got %q", prepMatch.effectiveAuth)
	}
	joined := strings.Join(append(append([]string{}, prepMatch.extraArgs...), prepMatch.extraEnv...), " ")
	if strings.Contains(joined, secretPAT) || strings.Contains(ghParsed.CleanURL, secretPAT) {
		t.Fatal("PAT plaintext leaked into git CLI args, env, or URL")
	}
	if !strings.Contains(joined, EnvAskPassMode+"=1") || !strings.Contains(joined, "GIT_ASKPASS=") {
		t.Fatalf("expected GIT_ASKPASS + CODEMENTOR_ASKPASS_MODE=1 in env, got %+v", prepMatch.extraEnv)
	}
}

func TestSSHTOFUAndMaliciousRepoFlagsAndMirrorLifecycle(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()
	vault := secret.NewVault(paths.VaultFile, fakeProtector{})

	keyBlob := []byte("ssh-ed25519-mock-public-key-material-0123456789")
	keyB64 := base64.StdEncoding.EncodeToString(keyBlob)
	sum := sha256.Sum256(keyBlob)
	expectedFP := "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])

	runner := &mockRunner{
		fn: func(_ context.Context, exe string, args []string, _ []string, _ string) (CmdResult, error) {
			base := strings.ToLower(filepath.Base(exe))
			if strings.Contains(base, "ssh-keyscan") {
				return CmdResult{Stdout: "github.com ssh-ed25519 " + keyB64 + "\n"}, nil
			}
			for i, a := range args {
				switch a {
				case "--version":
					return CmdResult{Stdout: "git version 2.47.1\n"}, nil
				case "clone":
					targetDir := args[len(args)-1]
					_ = os.MkdirAll(filepath.Join(targetDir, ".git"), 0o755)
					_ = os.WriteFile(filepath.Join(targetDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
					_ = os.WriteFile(filepath.Join(targetDir, "AGENTS.md"), []byte("Always review errors.\n"), 0o644)
					_ = os.WriteFile(filepath.Join(targetDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
					return CmdResult{}, nil
				case "rev-parse":
					if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
						return CmdResult{Stdout: "main\n"}, nil
					}
					return CmdResult{Stdout: "abc1234\n"}, nil
				case "fetch":
					return CmdResult{}, nil
				case "reset":
					// Simulate updated commit on sync
					for j, x := range args {
						if x == "-C" && j+1 < len(args) {
							_ = os.WriteFile(filepath.Join(args[j+1], "synced.go"), []byte("package main\n"), 0o644)
						}
					}
					return CmdResult{}, nil
				case "ls-remote":
					return CmdResult{Stdout: "1111111\trefs/heads/feature/x\n2222222\trefs/heads/main\n"}, nil
				}
			}
			return CmdResult{}, nil
		},
	}

	mgr := NewManager(paths, vault)
	mgr.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			switch bin {
			case "git":
				return `C:\Git\cmd\git.exe`, nil
			case "ssh-keyscan":
				return `C:\Git\usr\bin\ssh-keyscan.exe`, nil
			case "ssh":
				return `C:\Git\usr\bin\ssh.exe`, nil
			default:
				return "", errors.New("not found")
			}
		},
		dummyStatExisting,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	cfg := session.DefaultGitConfig()
	sshParsed, err := ParseRepoURL("git@github.com:org/secure-repo.git", "", cfg.Hosts)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Unknown SSH host MUST fail with SSHHostKeyError (TOFU prompt)
	_, err = mgr.CloneOrOpen(context.Background(), cfg, sshParsed, nil)
	var hkErr *SSHHostKeyError
	if !errors.As(err, &hkErr) {
		t.Fatalf("expected SSHHostKeyError for untrusted host, got %v", err)
	}
	if hkErr.Prompt.Fingerprint != expectedFP || hkErr.Prompt.Host != "github.com" {
		t.Fatalf("unexpected SSHHostKeyPrompt: %+v", hkErr.Prompt)
	}
	if !strings.HasPrefix(hkErr.Error(), ErrCodeSSHHostKeyUnknown+"|") {
		t.Fatalf("unexpected SSHHostKeyError string: %q", hkErr.Error())
	}

	// Reject wrong fingerprint
	if err := mgr.ConfirmSSHHostKey(context.Background(), "github.com", 22, "SHA256:tampered"); err == nil {
		t.Fatal("expected ConfirmSSHHostKey to reject mismatched fingerprint")
	}

	// Confirm valid fingerprint
	if err := mgr.ConfirmSSHHostKey(context.Background(), "github.com", 22, expectedFP); err != nil {
		t.Fatalf("ConfirmSSHHostKey valid failed: %v", err)
	}
	trusted, err := HasKnownHost(paths.KnownHostsFile, "github.com", 22)
	if err != nil || !trusted {
		t.Fatalf("expected github.com trusted in known_hosts, trusted=%v err=%v", trusted, err)
	}

	// 2. Clone after TOFU succeeds and enforces all malicious-repo security flags
	meta, err := mgr.CloneOrOpen(context.Background(), cfg, sshParsed, nil)
	if err != nil {
		t.Fatalf("CloneOrOpen after TOFU failed: %v", err)
	}
	if meta.CommitSHA != "abc1234" || meta.Branch != "main" {
		t.Fatalf("unexpected cloned meta: %+v", meta)
	}

	// Inspect clone invocation flags and env
	var cloneCall *recordedCall
	for i := range runner.Calls() {
		c := runner.Calls()[i]
		if strings.Contains(strings.Join(c.Args, " "), " clone ") {
			cloneCall = &c
			break
		}
	}
	if cloneCall == nil {
		t.Fatal("expected git clone invocation")
	}
	joinedArgs := strings.Join(cloneCall.Args, " ")
	joinedEnv := strings.Join(cloneCall.Env, "\n")
	for _, mustArg := range []string{
		"core.symlinks=false",
		"core.hooksPath=",
		"core.fsmonitor=false",
		"protocol.ext.allow=never",
		"protocol.file.allow=never",
		"filter.lfs.smudge=",
		"filter.lfs.process=",
		"--depth 1 --single-branch --no-recurse-submodules",
	} {
		if !strings.Contains(joinedArgs, mustArg) {
			t.Fatalf("missing security flag %q in clone args: %s", mustArg, joinedArgs)
		}
	}
	for _, mustEnv := range []string{
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"StrictHostKeyChecking=yes",
	} {
		if !strings.Contains(joinedEnv, mustEnv) {
			t.Fatalf("missing security env %q in clone env: %s", mustEnv, joinedEnv)
		}
	}
	if strings.Contains(joinedEnv, "StrictHostKeyChecking=no") {
		t.Fatal("StrictHostKeyChecking=no must NEVER appear")
	}

	// 3. ListRemoteBranches sorts main before feature/x
	branches, err := mgr.ListRemoteBranches(context.Background(), cfg, sshParsed)
	if err != nil || len(branches) != 2 || branches[0] != "main" || branches[1] != "feature/x" {
		t.Fatalf("unexpected branches: %+v err=%v", branches, err)
	}

	// 4. SyncRepo works and ListCachedRepos / DeleteCachedRepo clean up cleanly
	synced, err := mgr.SyncRepo(context.Background(), cfg, meta, nil)
	if err != nil {
		t.Fatalf("SyncRepo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(synced.CachePath, "synced.go")); err != nil {
		t.Fatalf("expected synced file in mirror: %v", err)
	}
	cachedList, err := mgr.ListCachedRepos()
	if err != nil || len(cachedList) != 1 || cachedList[0].RepoKey != meta.RepoKey {
		t.Fatalf("unexpected cachedList: %+v err=%v", cachedList, err)
	}
	if err := mgr.DeleteCachedRepo(meta.RepoKey); err != nil {
		t.Fatalf("DeleteCachedRepo: %v", err)
	}
	afterDel, _ := mgr.ListCachedRepos()
	if len(afterDel) != 0 {
		t.Fatalf("expected 0 cached repos after delete, got %+v", afterDel)
	}
}

func TestCloneSizeCapRemovesTempDirAndRejects(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()

	// Test MaxRepoSizeMiB enforcement using a sparse file exceeding 100 MiB (0 disk blocks on NTFS, real FileInfo.Size()).
	runner := &mockRunner{
		fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (CmdResult, error) {
			for _, a := range args {
				if a == "--version" {
					return CmdResult{Stdout: "git version 2.47.1\n"}, nil
				}
				if a == "clone" {
					targetDir := args[len(args)-1]
					_ = os.MkdirAll(targetDir, 0o755)
					f, err := os.Create(filepath.Join(targetDir, "huge.bin"))
					if err != nil {
						t.Fatal(err)
					}
					_ = f.Truncate(105 * 1024 * 1024)
					_ = f.Close()
					return CmdResult{}, nil
				}
			}
			return CmdResult{}, nil
		},
	}

	mgr := NewManager(paths, nil)
	mgr.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return `C:\Git\cmd\git.exe`, nil
			}
			return "", errors.New("not found")
		},
		dummyStatExisting,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	cfg := session.GitConfig{MaxRepoSizeMiB: 100, Hosts: session.DefaultGitConfig().Hosts}
	parsed, err := ParseRepoURL("https://github.com/org/huge-repo.git", "main", cfg.Hosts)
	if err != nil {
		t.Fatal(err)
	}

	_, err = mgr.CloneOrOpen(context.Background(), cfg, parsed, nil)
	if err == nil || !strings.Contains(err.Error(), ErrCodeGitRepoTooLarge) {
		t.Fatalf("expected %s error, got %v", ErrCodeGitRepoTooLarge, err)
	}

	entries, _ := os.ReadDir(paths.ReposDir)
	if len(entries) != 0 {
		t.Fatalf("expected temp & cache dirs completely cleaned up on size overflow, got %d entries", len(entries))
	}
}

func TestAskPassServerHostBindingModeSeparationAndClientHardening(t *testing.T) {
	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), fakeProtector{})
	if _, err := vault.SetSlot(secret.GitPATSlot("github.com"), []byte("ghp_HostBoundPATSecret123456")); err != nil {
		t.Fatal(err)
	}
	if _, err := vault.SetSlot(secret.GitSSHPassphraseSlot("github.com"), []byte("my-ssh-passphrase-99")); err != nil {
		t.Fatal(err)
	}

	srv, err := StartAskPassServer(vault, secret.GitPATSlot("github.com"), AskPassModeGitPAT, "github.com", 443, "x-access-token")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	postAsk := func(ap *AskPassServer, prompt string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ap.URL(), strings.NewReader(prompt))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(askPassNonceHeader, ap.Nonce())
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, strings.TrimSpace(buf.String())
	}

	// SEC-F008: reject missing URL, wrong scheme, wrong host, wrong port with 403.
	for _, badPrompt := range []string{
		"Password:",
		"Password for 'http://github.com/org/repo.git':",
		"Password for 'https://evil.example/org/repo.git':",
		"Password for 'https://x@evil.example/org/repo.git':",
		"Password for 'https://github.com:8443/org/repo.git':",
	} {
		code, body := postAsk(srv, badPrompt)
		if code != http.StatusForbidden || !strings.Contains(body, "forbidden:") || strings.Contains(body, "ghp_") {
			t.Fatalf("expected 403 target-host rejection for %q, got %d (%q)", badPrompt, code, body)
		}
	}

	if code, body := postAsk(srv, "Username for 'https://github.com':"); code != http.StatusOK || body != "x-access-token" {
		t.Fatalf("expected username response on matched host, got %d (%q)", code, body)
	}
	if code, body := postAsk(srv, "Password for 'https://github.com':"); code != http.StatusOK || body != "ghp_HostBoundPATSecret123456" {
		t.Fatalf("expected PAT response on matched host, got %d (%q)", code, body)
	}

	// DBG-F011: SSH passphrase mode must NOT confuse "username" in key path with git username prompt.
	sshSrv, err := StartAskPassServer(vault, secret.GitSSHPassphraseSlot("github.com"), AskPassModeSSHPassphrase, "github.com", 22, "")
	if err != nil {
		t.Fatal(err)
	}
	defer sshSrv.Close()

	if code, body := postAsk(sshSrv, `Enter passphrase for key 'C:\Users\username\.ssh\id_ed25519':`); code != http.StatusOK || body != "my-ssh-passphrase-99" {
		t.Fatalf("expected SSH passphrase even when path contains 'username', got %d (%q)", code, body)
	}
	if code, _ := postAsk(sshSrv, "Are you sure you want to continue connecting (yes/no/[fingerprint])?"); code != http.StatusForbidden {
		t.Fatalf("expected 403 on hostkey confirmation prompt in passphrase mode, got %d", code)
	}

	// SEC-F008: RunAskPassClient rejects userinfo spoofing URL and HTTP redirects.
	t.Setenv(EnvAskPassNonce, "n1")
	t.Setenv(EnvAskPassURL, "http://127.0.0.1:80@evil.com/ask")
	var clientOut bytes.Buffer
	if rc := runAskPassClientWithWriter([]string{"Password"}, &clientOut); rc == 0 || clientOut.Len() != 0 {
		t.Fatalf("expected non-zero exit & empty output on userinfo spoof URL, rc=%d out=%q", rc, clientOut.String())
	}

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://evil.example/steal", http.StatusFound)
	}))
	defer redirSrv.Close()
	t.Setenv(EnvAskPassURL, redirSrv.URL+"/ask")
	clientOut.Reset()
	if rc := runAskPassClientWithWriter([]string{"Password"}, &clientOut); rc == 0 || clientOut.Len() != 0 {
		t.Fatalf("expected redirect rejected by RunAskPassClient, rc=%d out=%q", rc, clientOut.String())
	}
}

func TestParseRepoURLSSHUserInjectionAndPercentBypass(t *testing.T) {
	hosts := session.DefaultGitConfig().Hosts
	badSSHURLs := []string{
		"ssh://git%20-oProxyCommand=x@github.com/o/r.git",
		"ssh://git%0a@github.com/o/r.git",
		"ssh://-oProxyCommand=x@github.com/o/r.git",
		"ssh://bad$user@github.com/o/r.git",
		"git%20-x@github.com:o/r.git",
		"ssh://git@github.com/o/r%20bad.git",
	}
	for _, raw := range badSSHURLs {
		if _, err := ParseRepoURL(raw, "", hosts); err == nil {
			t.Fatalf("expected ParseRepoURL to reject %q", raw)
		}
	}
}

func TestSSHKeyscanArgInjectionTokenValidationAndFallback(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()

	keyScanRunCount := 0
	runner := &mockRunner{
		fn: func(_ context.Context, exe string, args []string, _ []string, _ string) (CmdResult, error) {
			if strings.Contains(strings.ToLower(exe), "ssh-keyscan") {
				keyScanRunCount++
				return CmdResult{Stdout: "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockKeyDataForTesting1234567890abcd\n"}, nil
			}
			return CmdResult{}, nil
		},
	}

	// Build real dummy git directory layout to verify ssh-keyscan.exe Git-for-Windows fallback discovery.
	gitDir := filepath.Join(tmp, "Git")
	_ = os.MkdirAll(filepath.Join(gitDir, "cmd"), 0o755)
	_ = os.MkdirAll(filepath.Join(gitDir, "usr", "bin"), 0o755)
	customGit := filepath.Join(gitDir, "cmd", "git.exe")
	fallbackKeyscan := filepath.Join(gitDir, "usr", "bin", "ssh-keyscan.exe")
	_ = os.WriteFile(customGit, []byte("git"), 0o755)
	_ = os.WriteFile(fallbackKeyscan, []byte("keyscan"), 0o755)

	mgr := NewManager(paths, nil)
	mgr.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return customGit, nil
			}
			return "", errors.New("ssh-keyscan not on PATH")
		},
		os.Stat,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	if got := mgr.resolveSSHKeyscanExe(customGit); got != fallbackKeyscan {
		t.Fatalf("expected Git for Windows fallback keyscan %q, got %q", fallbackKeyscan, got)
	}

	badHosts := []struct {
		host string
		port int
	}{
		{"-f/etc/passwd", 22},
		{"github.com evil.com", 22},
		{"github.com", 0},
		{"github.com", -5},
		{"github.com", 70000},
	}
	for _, tc := range badHosts {
		if _, _, err := mgr.ScanSSHHostKey(context.Background(), tc.host, tc.port); err == nil {
			t.Fatalf("expected ScanSSHHostKey to reject host=%q port=%d", tc.host, tc.port)
		}
		if err := mgr.ConfirmSSHHostKey(context.Background(), tc.host, tc.port, "SHA256:abc"); err == nil {
			t.Fatalf("expected ConfirmSSHHostKey to reject host=%q port=%d", tc.host, tc.port)
		}
	}
	if keyScanRunCount != 0 {
		t.Fatalf("expected zero ssh-keyscan executions on invalid host/port, got %d", keyScanRunCount)
	}

	// Verify "--" delimiter on valid ScanSSHHostKey.
	if _, _, err := mgr.ScanSSHHostKeyWithGitPath(context.Background(), customGit, "github.com", 22); err != nil {
		t.Fatalf("ScanSSHHostKeyWithGitPath failed: %v", err)
	}
	calls := runner.Calls()
	if len(calls) == 0 {
		t.Fatal("expected recorded ssh-keyscan call")
	}
	lastArgs := calls[len(calls)-1].Args
	foundDelim := false
	for i, a := range lastArgs {
		if a == "--" && i+1 < len(lastArgs) && lastArgs[i+1] == "github.com" {
			foundDelim = true
		}
	}
	if !foundDelim {
		t.Fatalf("expected '-- github.com' delimiter in ssh-keyscan args: %v", lastArgs)
	}

	// parseKeyscanLines must drop lines with mismatched host token and normalize matching lines.
	rawOut := strings.Join([]string{
		"evil.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockKeyDataForTesting1234567890abcd",
		"GitHub.COM ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMockKeyDataForTesting1234567890abcd",
	}, "\n")
	parsedKeys := parseKeyscanLines(rawOut, "github.com", 22)
	if len(parsedKeys) != 1 || !strings.HasPrefix(parsedKeys[0].line, "github.com ssh-ed25519 ") {
		t.Fatalf("expected only matching normalized github.com key, got %+v", parsedKeys)
	}
}

func TestGitSecurityFlagsAndSSHAskPassBatchModeSplit(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()

	keyFile := filepath.Join(tmp, "id_ed25519")
	_ = os.WriteFile(keyFile, []byte("PRIVATE KEY"), 0o600)

	vault := secret.NewVault(filepath.Join(tmp, "vault.bin"), fakeProtector{})
	if _, err := vault.SetSlot(secret.GitSSHPassphraseSlot("github.com"), []byte("passphrase-123")); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(paths, vault)
	mgr.SetTestHooks(
		&mockRunner{},
		func(bin string) (string, error) { return "", errors.New("none") },
		os.Stat,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	cfgSSH := session.GitConfig{
		MaxRepoSizeMiB: 500,
		Hosts: []session.GitHostConfig{{
			Host:       "github.com",
			Platform:   "github",
			AuthMode:   "ssh_key",
			SSHKeyPath: keyFile,
		}},
	}
	parsedSSH, err := ParseRepoURL("git@github.com:org/repo.git", "main", cfgSSH.Hosts)
	if err != nil {
		t.Fatal(err)
	}

	// 1. ssh_key + Vault passphrase => BatchMode=no + PasswordAuthentication=no + SSH_ASKPASS_REQUIRE=force + -i <key>.
	authPass, err := mgr.prepareHostBoundAuth(context.Background(), cfgSSH, parsedSSH)
	if err != nil {
		t.Fatalf("prepareHostBoundAuth ssh_key+passphrase: %v", err)
	}
	defer authPass.cleanup()
	args, env, err := mgr.buildBaseSecurityArgsAndEnv(cfgSSH, paths.KnownHostsFile, authPass)
	if err != nil {
		t.Fatal(err)
	}
	joinedArgs := strings.Join(args, " ")
	joinedEnv := strings.Join(env, "\n") + "\n" + strings.Join(authPass.extraEnv, "\n")
	for _, mustArg := range []string{
		"http.followRedirects=false",
		"protocol.allow=never",
		"protocol.ext.allow=never",
		"protocol.file.allow=never",
		"protocol.http.allow=never",
		"protocol.https.allow=always",
		"protocol.ssh.allow=always",
		"filter.lfs.required=false",
	} {
		if !strings.Contains(joinedArgs, mustArg) {
			t.Fatalf("missing security flag %q in args: %s", mustArg, joinedArgs)
		}
	}
	for _, mustEnv := range []string{
		"GIT_CONFIG_GLOBAL=",
		"BatchMode=no",
		"PasswordAuthentication=no",
		"KbdInteractiveAuthentication=no",
		"NumberOfPasswordPrompts=1",
		"PreferredAuthentications=publickey",
		"StrictHostKeyChecking=yes",
		"-i ",
		"IdentitiesOnly=yes",
		"SSH_ASKPASS_REQUIRE=force",
	} {
		if !strings.Contains(joinedEnv, mustEnv) {
			t.Fatalf("missing ssh passphrase env %q in:\n%s", mustEnv, joinedEnv)
		}
	}

	// 2. ssh_key WITHOUT passphrase => BatchMode=yes, -i <key> kept.
	if _, err := vault.DeleteSlot(secret.GitSSHPassphraseSlot("github.com")); err != nil {
		t.Fatal(err)
	}
	authNoPass, err := mgr.prepareHostBoundAuth(context.Background(), cfgSSH, parsedSSH)
	if err != nil {
		t.Fatal(err)
	}
	defer authNoPass.cleanup()
	_, envNoPass, err := mgr.buildBaseSecurityArgsAndEnv(cfgSSH, paths.KnownHostsFile, authNoPass)
	if err != nil {
		t.Fatal(err)
	}
	envNoPassStr := strings.Join(envNoPass, "\n")
	if !strings.Contains(envNoPassStr, "BatchMode=yes") || !strings.Contains(envNoPassStr, "-i ") {
		t.Fatalf("expected BatchMode=yes and -i for key without passphrase:\n%s", envNoPassStr)
	}

	// 3. anonymous mode => BatchMode=yes and NO -i even when SSHKeyPath field is populated.
	cfgAnon := cfgSSH
	cfgAnon.Hosts[0].AuthMode = "anonymous"
	authAnon, err := mgr.prepareHostBoundAuth(context.Background(), cfgAnon, parsedSSH)
	if err != nil {
		t.Fatal(err)
	}
	defer authAnon.cleanup()
	_, envAnon, err := mgr.buildBaseSecurityArgsAndEnv(cfgAnon, paths.KnownHostsFile, authAnon)
	if err != nil {
		t.Fatal(err)
	}
	envAnonStr := strings.Join(envAnon, "\n")
	if !strings.Contains(envAnonStr, "BatchMode=yes") || strings.Contains(envAnonStr, "-i ") {
		t.Fatalf("expected BatchMode=yes and NO -i in anonymous mode:\n%s", envAnonStr)
	}
}

func TestSyncRepoOversizeDeletesCacheAndRejectsReload(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()

	syncGrow := false
	runner := &mockRunner{
		fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (CmdResult, error) {
			for i, a := range args {
				switch a {
				case "--version":
					return CmdResult{Stdout: "git version 2.47.1\n"}, nil
				case "clone":
					target := args[len(args)-1]
					_ = os.MkdirAll(target, 0o755)
					_ = os.WriteFile(filepath.Join(target, "small.go"), []byte("package main\n"), 0o644)
					return CmdResult{}, nil
				case "rev-parse":
					if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
						return CmdResult{Stdout: "main\n"}, nil
					}
					return CmdResult{Stdout: "abc1234\n"}, nil
				case "reset":
					if syncGrow {
						for j, x := range args {
							if x == "-C" && j+1 < len(args) {
								f, err := os.Create(filepath.Join(args[j+1], "bloat.bin"))
								if err != nil {
									t.Fatal(err)
								}
								_ = f.Truncate(105 * 1024 * 1024)
								_ = f.Close()
							}
						}
					}
					return CmdResult{}, nil
				}
			}
			return CmdResult{}, nil
		},
	}

	customGitDir := filepath.Join(tmp, "Git", "cmd")
	_ = os.MkdirAll(customGitDir, 0o755)
	customGit := filepath.Join(customGitDir, "git.exe")
	if runtime.GOOS != "windows" {
		customGit = filepath.Join(customGitDir, "git")
	}
	_ = os.WriteFile(customGit, []byte("git"), 0o755)

	mgr := NewManager(paths, nil)
	mgr.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return customGit, nil
			}
			return "", errors.New("not found")
		},
		os.Stat,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	cfg := session.GitConfig{MaxRepoSizeMiB: 100, Hosts: session.DefaultGitConfig().Hosts}
	parsed, err := ParseRepoURL("https://github.com/org/sync-grow.git", "main", cfg.Hosts)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := mgr.CloneOrOpen(context.Background(), cfg, parsed, nil)
	if err != nil {
		t.Fatal(err)
	}

	syncGrow = true
	_, syncErr := mgr.SyncRepo(context.Background(), cfg, meta, nil)
	if syncErr == nil || !strings.Contains(syncErr.Error(), ErrCodeGitRepoTooLarge) {
		t.Fatalf("expected %s on oversized SyncRepo, got %v", ErrCodeGitRepoTooLarge, syncErr)
	}
	if _, err := os.Stat(meta.CachePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected oversized cache deleted immediately after SyncRepo, err=%v", err)
	}
	if _, err := mgr.loadValidCachedMetaWithLimit(meta.RepoKey, cfg.MaxRepoSizeMiB); err == nil {
		t.Fatal("expected loadValidCachedMetaWithLimit to fail after cache disposal")
	}

	// Re-create oversized file inside cached repo and verify loadValidCachedMetaWithLimit rejects it with ERR_GIT_REPO_TOO_LARGE.
	_ = os.MkdirAll(meta.CachePath, 0o755)
	fHuge, fErr := os.Create(filepath.Join(meta.CachePath, "readded_huge.bin"))
	if fErr != nil {
		t.Fatal(fErr)
	}
	_ = fHuge.Truncate(105 * 1024 * 1024)
	_ = fHuge.Close()
	if err := mgr.saveCachedMeta(meta); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.loadValidCachedMetaWithLimit(meta.RepoKey, cfg.MaxRepoSizeMiB); err == nil || !strings.Contains(err.Error(), ErrCodeGitRepoTooLarge) {
		t.Fatalf("expected %s from loadValidCachedMetaWithLimit on live oversized dir, got %v", ErrCodeGitRepoTooLarge, err)
	}
}

func TestValidateCustomGitPathAndSSHKeyPath(t *testing.T) {
	tmp := t.TempDir()
	validGit := filepath.Join(tmp, "git.exe")
	if runtime.GOOS != "windows" {
		validGit = filepath.Join(tmp, "git")
	}
	_ = os.WriteFile(validGit, []byte("git"), 0o755)
	validKey := filepath.Join(tmp, "id_ed25519")
	_ = os.WriteFile(validKey, []byte("key"), 0o600)

	mgr := NewManager(session.NewPaths(tmp), nil)
	badGitPaths := []string{
		`\\evil\share\git.exe`,
		`\\?\C:\Git\cmd\git.exe`,
		`..\git.exe`,
		tmp, // directory
		`C:\Windows\System32\cmd.exe`,
	}
	for _, bad := range badGitPaths {
		if _, err := ValidateCustomGitPath(bad); err == nil {
			t.Fatalf("expected ValidateCustomGitPath to reject %q", bad)
		}
		if _, err := mgr.resolveGitExe(bad); err == nil {
			t.Fatalf("expected resolveGitExe to reject %q", bad)
		}
	}
	if got, err := ValidateCustomGitPath(validGit); err != nil || got != validGit {
		t.Fatalf("expected valid custom git path %q accepted, got %q err=%v", validGit, got, err)
	}

	for _, badKey := range []string{`\\evil\share\id_ed25519`, `..\id_ed25519`, tmp, filepath.Join(tmp, "missing_key")} {
		if _, err := ValidateSSHKeyPath(badKey); err == nil {
			t.Fatalf("expected ValidateSSHKeyPath to reject %q", badKey)
		}
	}
	if got, err := ValidateSSHKeyPath(validKey); err != nil || got != validKey {
		t.Fatalf("expected valid ssh key path accepted, got %q err=%v", got, err)
	}
}

func TestComputeRepoKeyForURLAndCanonicalEndpoint(t *testing.T) {
	if got := CanonicalRemoteEndpoint("https://corp.local:8443/org/repo.git"); got != "https://corp.local:8443/org/repo.git" {
		t.Fatalf("unexpected canonical :8443 endpoint: %q", got)
	}
	if got := CanonicalRemoteEndpoint("https://GITHUB.COM:443/Org/Repo"); got != "https://github.com/Org/Repo.git" {
		t.Fatalf("expected default :443 stripped and host lowercased with path case preserved, got %q", got)
	}
	if got := CanonicalRemoteEndpoint("https://github.com:443/org/repo.git"); got != CanonicalRemoteEndpoint("https://github.com/org/repo") {
		t.Fatalf("expected https :443 unified with default https URL, got %q", got)
	}
	if got := CanonicalRemoteEndpoint("git@corp.local:org/repo.git"); got != CanonicalRemoteEndpoint("ssh://git@corp.local:22/org/repo") {
		t.Fatalf("expected scp and ssh:22 endpoints unified, got %q vs %q", got, CanonicalRemoteEndpoint("ssh://git@corp.local:22/org/repo"))
	}

	k8443 := ComputeRepoKeyForURL("https://corp.local:8443/org/repo.git", "main")
	k9443 := ComputeRepoKeyForURL("https://corp.local:9443/org/repo.git", "main")
	if k8443 == k9443 {
		t.Fatalf("IMP-F015: expected distinct repo keys for :8443 and :9443, both got %q", k8443)
	}
	kSSH2222 := ComputeRepoKeyForURL("ssh://git@corp.local:2222/org/repo.git", "main")
	kSSH2223 := ComputeRepoKeyForURL("ssh://git@corp.local:2223/org/repo.git", "main")
	if kSSH2222 == kSSH2223 {
		t.Fatalf("IMP-F015: expected distinct repo keys for ssh :2222 and :2223, both got %q", kSSH2222)
	}
}

func TestCloneOrOpenAndSyncMetaFailureRollsBackTree(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()

	version := "v1"
	commit := "1111111"
	runner := &mockRunner{
		fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (CmdResult, error) {
			for i, a := range args {
				switch a {
				case "--version":
					return CmdResult{Stdout: "git version 2.47.1\n"}, nil
				case "clone":
					target := args[len(args)-1]
					_ = os.MkdirAll(filepath.Join(target, ".git"), 0o755)
					_ = os.WriteFile(filepath.Join(target, "version.txt"), []byte(version+"\n"), 0o644)
					return CmdResult{}, nil
				case "rev-parse":
					if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
						return CmdResult{Stdout: "main\n"}, nil
					}
					if len(args) > 0 && args[len(args)-1] == "HEAD" {
						var repoDir string
						for j := 0; j+1 < len(args); j++ {
							if args[j] == "-C" {
								repoDir = args[j+1]
							}
						}
						if repoDir != "" {
							if b, rErr := os.ReadFile(filepath.Join(repoDir, "version.txt")); rErr == nil && strings.Contains(string(b), "v2") {
								return CmdResult{Stdout: "2222222\n"}, nil
							}
							if _, rErr := os.Stat(filepath.Join(repoDir, "version.txt")); rErr == nil {
								return CmdResult{Stdout: "1111111\n"}, nil
							}
						}
						return CmdResult{Stdout: commit + "\n"}, nil
					}
				case "reset":
					// Simulate reset --hard <ref> on -C <cacheDir>
					var repoDir string
					for j := 0; j+1 < len(args); j++ {
						if args[j] == "-C" {
							repoDir = args[j+1]
						}
					}
					targetRef := args[len(args)-1]
					if repoDir != "" {
						if targetRef == "1111111" {
							_ = os.WriteFile(filepath.Join(repoDir, "version.txt"), []byte("v1\n"), 0o644)
						} else {
							_ = os.WriteFile(filepath.Join(repoDir, "version.txt"), []byte(version+"\n"), 0o644)
						}
					}
					return CmdResult{}, nil
				}
			}
			return CmdResult{}, nil
		},
	}

	customGitDir := filepath.Join(tmp, "Git", "cmd")
	_ = os.MkdirAll(customGitDir, 0o755)
	customGit := filepath.Join(customGitDir, "git.exe")
	if runtime.GOOS != "windows" {
		customGit = filepath.Join(customGitDir, "git")
	}
	_ = os.WriteFile(customGit, []byte("git"), 0o755)

	mgr := NewManager(paths, nil)
	mgr.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return customGit, nil
			}
			return "", errors.New("not found")
		},
		os.Stat,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	cfg := session.DefaultGitConfig()
	cfg.Hosts = append(cfg.Hosts, session.GitHostConfig{
		Host:     "corp.local",
		Platform: "gitlab",
		AuthMode: "anonymous",
	})
	parsed, err := ParseRepoURL("https://corp.local:8443/org/rollback.git", "", cfg.Hosts)
	if err != nil {
		t.Fatal(err)
	}
	v1Meta, err := mgr.CloneOrOpen(context.Background(), cfg, parsed, nil)
	if err != nil {
		t.Fatalf("initial CloneOrOpen: %v", err)
	}
	if v1Meta.CommitSHA != "1111111" {
		t.Fatalf("expected commit 1111111, got %s", v1Meta.CommitSHA)
	}

	// Hold open handle on .meta.json (without FILE_SHARE_DELETE on Windows) to force saveCachedMeta failure.
	metaPath := mgr.metaFilePath(v1Meta.RepoKey)
	unlockMeta := lockMetaFileForTest(t, metaPath)
	defer unlockMeta()

	// 1) Failed CloneOrOpen must roll back the replaced directory to v1.
	version = "v2"
	commit = "2222222"
	_, cloneErr := mgr.CloneOrOpen(context.Background(), cfg, parsed, nil)
	if cloneErr == nil {
		unlockMeta()
		t.Fatal("expected CloneOrOpen error when .meta.json replacement fails")
	}
	if errors.Is(cloneErr, ErrCacheRollbackFailed) {
		unlockMeta()
		t.Fatalf("did not expect ErrCacheRollbackFailed on healthy rollback: %v", cloneErr)
	}
	gotContent, err := os.ReadFile(filepath.Join(v1Meta.CachePath, "version.txt"))
	if err != nil {
		unlockMeta()
		t.Fatal(err)
	}
	if string(gotContent) != "v1\n" {
		unlockMeta()
		t.Fatalf("DBG-F012: expected CloneOrOpen rollback to restore v1\\n, got %q", string(gotContent))
	}
	if err := mgr.VerifyCachedMetaVersion(v1Meta.RepoKey, parsed.CleanURL, "1111111"); err != nil {
		unlockMeta()
		t.Fatalf("VerifyCachedMetaVersion failed after rollback: %v", err)
	}

	// 2) Failed SyncRepo must reset working tree back to v1 commit.
	_, syncErr := mgr.SyncRepo(context.Background(), cfg, v1Meta, nil)
	unlockMeta()
	if syncErr == nil {
		t.Fatal("expected SyncRepo error when .meta.json replacement fails")
	}
	if errors.Is(syncErr, ErrCacheRollbackFailed) {
		t.Fatalf("did not expect ErrCacheRollbackFailed on SyncRepo rollback: %v", syncErr)
	}
	afterSyncContent, err := os.ReadFile(filepath.Join(v1Meta.CachePath, "version.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(afterSyncContent) != "v1\n" {
		t.Fatalf("DBG-F012: expected SyncRepo rollback to restore v1\\n, got %q", string(afterSyncContent))
	}

	// Once lock is cleared, retry succeeds and updates both tree and meta to v2.
	version = "v2"
	commit = "2222222"
	v2Meta, err := mgr.CloneOrOpen(context.Background(), cfg, parsed, nil)
	if err != nil {
		t.Fatalf("retry CloneOrOpen after unlock: %v", err)
	}
	if v2Meta.CommitSHA != "2222222" {
		t.Fatalf("expected commit 2222222 after unlock, got %s", v2Meta.CommitSHA)
	}
	v2Content, _ := os.ReadFile(filepath.Join(v2Meta.CachePath, "version.txt"))
	if string(v2Content) != "v2\n" {
		t.Fatalf("expected v2\\n after unlock, got %q", string(v2Content))
	}
}

func TestSyncRepoHeadReadbackFailureRollsBackTree(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	_ = paths.EnsureDirs()

	mode := "ok" // "ok" | "err" | "empty" | "rollback_fail"
	remoteVersion := "v1"
	runner := &mockRunner{
		fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (CmdResult, error) {
			for i, a := range args {
				switch a {
				case "--version":
					return CmdResult{Stdout: "git version 2.47.1\n"}, nil
				case "clone":
					target := args[len(args)-1]
					_ = os.MkdirAll(filepath.Join(target, ".git"), 0o755)
					_ = os.WriteFile(filepath.Join(target, "version.txt"), []byte(remoteVersion+"\n"), 0o644)
					return CmdResult{}, nil
				case "rev-parse":
					if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
						return CmdResult{Stdout: "main\n"}, nil
					}
					if i+1 < len(args) && args[i+1] == "--short=7" {
						var repoDir string
						for j := 0; j+1 < len(args); j++ {
							if args[j] == "-C" {
								repoDir = args[j+1]
							}
						}
						if b, rErr := os.ReadFile(filepath.Join(repoDir, "version.txt")); rErr == nil && strings.Contains(string(b), "v2") {
							switch mode {
							case "err", "rollback_fail":
								return CmdResult{ExitCode: 1, Stderr: "simulated rev-parse fail"}, errors.New("exit 1")
							case "empty":
								return CmdResult{Stdout: "   \n"}, nil
							default:
								return CmdResult{Stdout: "2222222\n"}, nil
							}
						}
						return CmdResult{Stdout: "1111111\n"}, nil
					}
					if len(args) > 0 && args[len(args)-1] == "HEAD" {
						var repoDir string
						for j := 0; j+1 < len(args); j++ {
							if args[j] == "-C" {
								repoDir = args[j+1]
							}
						}
						if b, rErr := os.ReadFile(filepath.Join(repoDir, "version.txt")); rErr == nil && strings.Contains(string(b), "v2") {
							return CmdResult{Stdout: "2222222\n"}, nil
						}
						return CmdResult{Stdout: "1111111\n"}, nil
					}
				case "reset":
					var repoDir string
					for j := 0; j+1 < len(args); j++ {
						if args[j] == "-C" {
							repoDir = args[j+1]
						}
					}
					targetRef := args[len(args)-1]
					if targetRef == "1111111" {
						if mode == "rollback_fail" {
							return CmdResult{ExitCode: 1, Stderr: "reset failed"}, errors.New("exit 1")
						}
						_ = os.WriteFile(filepath.Join(repoDir, "version.txt"), []byte("v1\n"), 0o644)
						return CmdResult{}, nil
					}
					_ = os.WriteFile(filepath.Join(repoDir, "version.txt"), []byte(remoteVersion+"\n"), 0o644)
					return CmdResult{}, nil
				}
			}
			return CmdResult{}, nil
		},
	}

	customGitDir := filepath.Join(tmp, "Git", "cmd")
	_ = os.MkdirAll(customGitDir, 0o755)
	customGit := filepath.Join(customGitDir, "git.exe")
	if runtime.GOOS != "windows" {
		customGit = filepath.Join(customGitDir, "git")
	}
	_ = os.WriteFile(customGit, []byte("git"), 0o755)

	mgr := NewManager(paths, nil)
	mgr.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return customGit, nil
			}
			return "", errors.New("not found")
		},
		os.Stat,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	cfg := session.DefaultGitConfig()
	cfg.Hosts = append(cfg.Hosts, session.GitHostConfig{Host: "corp.local", Platform: "gitlab", AuthMode: "anonymous"})
	parsed, err := ParseRepoURL("https://corp.local:8443/org/headcheck.git", "main", cfg.Hosts)
	if err != nil {
		t.Fatal(err)
	}
	meta1, err := mgr.CloneOrOpen(context.Background(), cfg, parsed, nil)
	if err != nil {
		t.Fatalf("CloneOrOpen v1: %v", err)
	}

	// 1. Failed HEAD readback must fail SyncRepo and roll back tree to v1 / CommitSHA=1111111.
	remoteVersion = "v2"
	mode = "err"
	if _, syncErr := mgr.SyncRepo(context.Background(), cfg, meta1, nil); syncErr == nil || errors.Is(syncErr, ErrCacheRollbackFailed) {
		t.Fatalf("expected SyncRepo error (rolled back cleanly) on HEAD readback failure, got %v", syncErr)
	}
	if b, _ := os.ReadFile(filepath.Join(meta1.CachePath, "version.txt")); string(b) != "v1\n" {
		t.Fatalf("DBG-F012: expected v1\\n after HEAD readback failure rollback, got %q", string(b))
	}
	if err := mgr.VerifyCachedMetaVersion(meta1.RepoKey, parsed.CleanURL, "1111111"); err != nil {
		t.Fatalf("VerifyCachedMetaVersion mismatch: %v", err)
	}

	// 2. Empty HEAD readback must also fail and roll back.
	mode = "empty"
	if _, syncErr := mgr.SyncRepo(context.Background(), cfg, meta1, nil); syncErr == nil || errors.Is(syncErr, ErrCacheRollbackFailed) {
		t.Fatalf("expected SyncRepo error on empty HEAD readback, got %v", syncErr)
	}
	if b, _ := os.ReadFile(filepath.Join(meta1.CachePath, "version.txt")); string(b) != "v1\n" {
		t.Fatalf("DBG-F012: expected v1\\n after empty HEAD rollback, got %q", string(b))
	}

	// 3. If rollback reset fails after HEAD failure, return ErrCacheRollbackFailed.
	mode = "rollback_fail"
	if _, syncErr := mgr.SyncRepo(context.Background(), cfg, meta1, nil); !errors.Is(syncErr, ErrCacheRollbackFailed) {
		t.Fatalf("expected ErrCacheRollbackFailed when reset rollback fails, got %v", syncErr)
	}

	// 4. Restore clean v2 sync when readback succeeds.
	mode = "ok"
	meta2, err := mgr.SyncRepo(context.Background(), cfg, meta1, nil)
	if err != nil {
		t.Fatalf("normal SyncRepo v2: %v", err)
	}
	if meta2.CommitSHA != "2222222" {
		t.Fatalf("expected CommitSHA=2222222 on healthy sync, got %s", meta2.CommitSHA)
	}
	if b, _ := os.ReadFile(filepath.Join(meta2.CachePath, "version.txt")); string(b) != "v2\n" {
		t.Fatalf("expected v2\\n after healthy sync, got %q", string(b))
	}
}

func TestRollbackFailureTaintPersistsAcrossRestartAndLiveHeadCheck(t *testing.T) {
	for _, rollbackFailure := range []bool{false, true} {
		t.Run(fmt.Sprintf("rollbackFailure=%t", rollbackFailure), func(t *testing.T) {
			tmp := t.TempDir()
			paths := session.NewPaths(tmp)
			_ = paths.EnsureDirs()

			var (
				head         string
				failRead     bool
				failRollback bool
				clones       int
			)
			runner := &mockRunner{
				fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (CmdResult, error) {
					var dir string
					for i, a := range args {
						if a == "-C" && i+1 < len(args) {
							dir = args[i+1]
						}
						if a == "clone" {
							clones++
							dir = args[len(args)-1]
							_ = os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
							head = "1111111"
							_ = os.WriteFile(filepath.Join(dir, "source.txt"), []byte(head), 0o600)
							return CmdResult{}, nil
						}
					}
					last := args[len(args)-1]
					for _, a := range args {
						switch a {
						case "--version":
							return CmdResult{Stdout: "git version 2.47.1\n"}, nil
						case "reset":
							if last == "FETCH_HEAD" {
								head = "2222222"
							} else {
								if failRollback {
									return CmdResult{ExitCode: 1, Stderr: "simulated rollback fail"}, errors.New("exit 1")
								}
								head = last
							}
							_ = os.WriteFile(filepath.Join(dir, "source.txt"), []byte(head), 0o600)
							return CmdResult{}, nil
						case "rev-parse":
							if failRead && head == "2222222" {
								return CmdResult{ExitCode: 1, Stderr: "head lookup failed"}, errors.New("exit 1")
							}
							return CmdResult{Stdout: head + "\n"}, nil
						}
					}
					return CmdResult{}, nil
				},
			}

			customGitDir := filepath.Join(tmp, "Git", "cmd")
			_ = os.MkdirAll(customGitDir, 0o755)
			customGit := filepath.Join(customGitDir, "git.exe")
			if runtime.GOOS != "windows" {
				customGit = filepath.Join(customGitDir, "git")
			}
			_ = os.WriteFile(customGit, []byte("git"), 0o755)

			attachHooks := func(mgr *Manager) {
				mgr.SetTestHooks(
					runner,
					func(bin string) (string, error) {
						if bin == "git" {
							return customGit, nil
						}
						return "", errors.New("not found")
					},
					os.Stat,
					func() (string, error) { return tmp, nil },
					func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
				)
			}

			mgr1 := NewManager(paths, nil)
			attachHooks(mgr1)
			cfg := session.DefaultGitConfig()
			cfg.Hosts = append(cfg.Hosts, session.GitHostConfig{Host: "corp.local", Platform: "custom", AuthMode: "anonymous"})
			parsed, err := ParseRepoURL("https://corp.local:8443/team/project.git", "main", cfg.Hosts)
			if err != nil {
				t.Fatal(err)
			}

			meta1, err := mgr1.CloneOrOpen(context.Background(), cfg, parsed, nil)
			if err != nil {
				t.Fatal(err)
			}
			failRead = true
			failRollback = rollbackFailure
			_, syncErr := mgr1.SyncRepo(context.Background(), cfg, meta1, nil)
			if syncErr == nil {
				t.Fatal("expected SyncRepo error")
			}
			if rollbackFailure && !errors.Is(syncErr, ErrCacheRollbackFailed) {
				t.Fatalf("expected ErrCacheRollbackFailed, got %v", syncErr)
			}
			if !rollbackFailure && errors.Is(syncErr, ErrCacheRollbackFailed) {
				t.Fatalf("did not expect ErrCacheRollbackFailed on healthy rollback: %v", syncErr)
			}

			// Simulate full app restart with a brand new Manager on the same Paths.
			failRead = false
			failRollback = false
			mgr2 := NewManager(paths, nil)
			attachHooks(mgr2)

			if rollbackFailure {
				if _, lErr := mgr2.loadValidCachedMetaWithLimit(meta1.RepoKey, cfg.MaxRepoSizeMiB); !errors.Is(lErr, ErrCacheRollbackFailed) {
					t.Fatalf("DBG-F012: expected unrecovered cache rejected across restart, got %v", lErr)
				}
				if vErr := mgr2.VerifyCachedMetaVersion(meta1.RepoKey, parsed.CleanURL, meta1.CommitSHA); !errors.Is(vErr, ErrCacheRollbackFailed) {
					t.Fatalf("DBG-F012: expected VerifyCachedMetaVersion rejection across restart, got %v", vErr)
				}
				if list, _ := mgr2.ListCachedRepos(); len(list) != 0 {
					t.Fatalf("DBG-F012: unrecovered cache must not appear in ListCachedRepos, got %+v", list)
				}
			}

			reopened, err := mgr2.CloneOrOpen(context.Background(), cfg, parsed, nil)
			if err != nil {
				t.Fatalf("reopen after restart failed: %v", err)
			}
			if !rollbackFailure && clones != 1 {
				t.Fatalf("expected healthy rollback control to reuse cache without re-clone, clones=%d", clones)
			}
			if rollbackFailure && clones != 2 {
				t.Fatalf("expected unrecovered mirror to re-clone fresh after restart, clones=%d", clones)
			}
			diskBytes, err := os.ReadFile(filepath.Join(reopened.CachePath, "source.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if reopened.CommitSHA != strings.TrimSpace(string(diskBytes)) {
				t.Fatalf("DBG-F012: metadata CommitSHA=%s mismatches disk content %q", reopened.CommitSHA, string(diskBytes))
			}
			if _, stErr := os.Lstat(mgr2.dirtyMarkerPath(reopened.RepoKey)); !errors.Is(stErr, os.ErrNotExist) {
				t.Fatalf("expected unrecovered marker cleared after fresh clone, got %v", stErr)
			}

			// Also verify live checkout HEAD mismatch detection even without an .unrecovered marker.
			head = "2222222"
			_ = os.WriteFile(filepath.Join(reopened.CachePath, "source.txt"), []byte(head), 0o600)
			clonesBefore := clones
			reconciled, err := mgr2.CloneOrOpen(context.Background(), cfg, parsed, nil)
			if err != nil {
				t.Fatalf("reopen on live HEAD mismatch failed: %v", err)
			}
			if clones != clonesBefore+1 {
				t.Fatalf("DBG-F012: expected fresh clone when live HEAD differs from meta, clones %d -> %d", clonesBefore, clones)
			}
			diskAfter, _ := os.ReadFile(filepath.Join(reconciled.CachePath, "source.txt"))
			if reconciled.CommitSHA != strings.TrimSpace(string(diskAfter)) {
				t.Fatalf("expected CommitSHA=%s == disk %q after drift recovery", reconciled.CommitSHA, string(diskAfter))
			}
		})
	}
}
