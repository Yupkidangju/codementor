package gitremote

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"codementor/internal/secret"
	"codementor/internal/session"
)

var reKeyType = regexp.MustCompile(`^[A-Za-z0-9@._-]+$`)

type preparedGitAuth struct {
	extraArgs           []string
	extraEnv            []string
	effectiveAuth       string
	sshKeyPath          string
	useSSHAskPassForced bool
	cleanup             func()
}

func (m *Manager) buildBaseSecurityArgsAndEnv(cfg session.GitConfig, knownHostsFile string, auth preparedGitAuth) ([]string, []string, error) {
	emptyHooksDir := filepath.Join(m.paths.BaseDir, ".empty_hooks")
	emptyGlobalConfig := os.DevNull
	if strings.TrimSpace(m.paths.BaseDir) != "" {
		if err := os.MkdirAll(emptyHooksDir, 0o700); err != nil {
			return nil, nil, fmt.Errorf("prepare empty hooks dir: %w", err)
		}
		cfgPath := filepath.Join(m.paths.BaseDir, ".empty_gitconfig")
		if _, serr := os.Stat(cfgPath); errors.Is(serr, os.ErrNotExist) {
			if werr := session.AtomicWriteFile(cfgPath, []byte{}, 0o600); werr != nil {
				return nil, nil, fmt.Errorf("prepare empty global gitconfig: %w", werr)
			}
		}
		emptyGlobalConfig = cfgPath
	}

	sshExe := m.resolveSSHExe(cfg.CustomGitPath)
	sshCmdParts := []string{shSingleQuote(sshExe)}
	if auth.useSSHAskPassForced {
		// XPF-F003 / DBG-F011: OpenSSH disables SSH_ASKPASS under BatchMode=yes.
		// Only enable BatchMode=no alongside non-interactive password blockers and StrictHostKeyChecking=yes
		// when supplying a Vault SSH key passphrase via SSH_ASKPASS_REQUIRE=force.
		sshCmdParts = append(sshCmdParts,
			"-o BatchMode=no",
			"-o PasswordAuthentication=no",
			"-o KbdInteractiveAuthentication=no",
			"-o NumberOfPasswordPrompts=1",
			"-o PreferredAuthentications=publickey",
		)
	} else {
		sshCmdParts = append(sshCmdParts, "-o BatchMode=yes")
	}
	sshCmdParts = append(sshCmdParts,
		"-o StrictHostKeyChecking=yes",
		"-o UserKnownHostsFile="+shSingleQuote(knownHostsFile),
	)
	if auth.effectiveAuth == "ssh_key" && strings.TrimSpace(auth.sshKeyPath) != "" {
		sshCmdParts = append(sshCmdParts, "-i "+shSingleQuote(auth.sshKeyPath), "-o IdentitiesOnly=yes")
	}

	args := []string{
		"-c", "core.symlinks=false",
		"-c", "core.hooksPath=" + filepath.ToSlash(emptyHooksDir),
		"-c", "core.fsmonitor=false",
		"-c", "http.followRedirects=false",
		"-c", "protocol.allow=never",
		"-c", "protocol.ext.allow=never",
		"-c", "protocol.file.allow=never",
		"-c", "protocol.http.allow=never",
		"-c", "protocol.https.allow=always",
		"-c", "protocol.ssh.allow=always",
		"-c", "filter.lfs.smudge=",
		"-c", "filter.lfs.process=",
		"-c", "filter.lfs.required=false",
	}
	env := []string{
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + emptyGlobalConfig,
		"GIT_SSH_COMMAND=" + strings.Join(sshCmdParts, " "),
	}
	return args, env, nil
}

// prepareHostBoundAuth resolves host-bound credentials ONLY when cfg matches parsed.Host exactly.
// PAT secrets are NEVER placed into URLs, CLI flags, or plaintext files.
func (m *Manager) prepareHostBoundAuth(ctx context.Context, cfg session.GitConfig, parsed ParsedRepoURL) (preparedGitAuth, error) {
	cfg = session.NormalizeGitConfig(cfg)
	var hostCfg *session.GitHostConfig
	for i := range cfg.Hosts {
		if strings.EqualFold(cfg.Hosts[i].Host, parsed.Host) {
			c := cfg.Hosts[i]
			hostCfg = &c
			break
		}
	}
	if hostCfg == nil {
		// Unregistered host gets no credentials (anonymous only).
		return preparedGitAuth{
			extraArgs:     []string{"-c", "credential.helper="},
			effectiveAuth: "anonymous",
			cleanup:       func() {},
		}, nil
	}

	patSlot := secret.GitPATSlot(hostCfg.Host)
	passSlot := secret.GitSSHPassphraseSlot(hostCfg.Host)
	slotStatusMap := map[string]bool{}
	if m.vault != nil {
		if sts, err := m.vault.GetSlotStatuses([]string{patSlot, passSlot}); err == nil {
			for _, st := range sts {
				slotStatusMap[st.Slot] = st.Configured
			}
		}
	}
	hasPAT := slotStatusMap[patSlot]
	hasPassphrase := slotStatusMap[passSlot]

	var cliPath string
	var cliAuthed bool
	switch hostCfg.Platform {
	case "github":
		if p, err := m.lookPath("gh"); err == nil && p != "" {
			cliPath = p
			if hostCfg.AuthMode == "cli" || hostCfg.AuthMode == "auto" {
				cliAuthed = m.checkGHAuth(ctx, p, hostCfg.Host).authenticated
			}
		}
	case "gitlab":
		if p, err := m.lookPath("glab"); err == nil && p != "" {
			cliPath = p
			if hostCfg.AuthMode == "cli" || hostCfg.AuthMode == "auto" {
				cliAuthed = m.checkGLabAuth(ctx, p, hostCfg.Host).authenticated
			}
		}
	}

	cleanSSHKeyPath := ""
	sshKeyExists := false
	var sshKeyErr error
	if strings.TrimSpace(hostCfg.SSHKeyPath) != "" {
		kp, kErr := validateSSHKeyPathWith(hostCfg.SSHKeyPath, m.lstatFn, m.usesRealOSStat())
		if kErr == nil && kp != "" {
			cleanSSHKeyPath = kp
			sshKeyExists = true
		} else {
			sshKeyErr = kErr
		}
	}

	mode := strings.ToLower(strings.TrimSpace(hostCfg.AuthMode))
	if mode == "auto" {
		switch {
		case parsed.Scheme == "ssh" && sshKeyExists:
			mode = "ssh_key"
		case parsed.Scheme == "https" && cliAuthed:
			mode = "cli"
		case parsed.Scheme == "https" && hasPAT:
			mode = "vault_pat"
		case sshKeyExists:
			mode = "ssh_key"
		case cliAuthed:
			mode = "cli"
		case hasPAT:
			mode = "vault_pat"
		default:
			mode = "anonymous"
		}
	}

	switch mode {
	case "cli":
		if cliPath == "" || !cliAuthed {
			return preparedGitAuth{}, fmt.Errorf("%s 호스트의 CLI(%s) 인증이 준비되지 않았습니다", hostCfg.Host, hostCfg.Platform)
		}
		if parsed.Scheme != "https" {
			return preparedGitAuth{effectiveAuth: "system", cleanup: func() {}}, nil
		}
		helperSpec := fmt.Sprintf("!%s auth git-credential", shSingleQuote(cliPath))
		return preparedGitAuth{
			extraArgs:     []string{"-c", "credential.helper=", "-c", "credential.helper=" + helperSpec},
			effectiveAuth: "cli",
			cleanup:       func() {},
		}, nil

	case "vault_pat":
		if !hasPAT {
			return preparedGitAuth{}, fmt.Errorf("%s 호스트의 자체 PAT가 Vault에 등록되지 않았습니다", hostCfg.Host)
		}
		if parsed.Scheme != "https" {
			return preparedGitAuth{}, fmt.Errorf("vault_pat 인증 모드는 HTTPS 저장소 URL에만 사용할 수 있습니다")
		}
		exePath, err := m.exePathFn()
		if err != nil || strings.TrimSpace(exePath) == "" {
			return preparedGitAuth{}, errors.New("실행 파일 경로를 확인할 수 없어 GIT_ASKPASS를 시작할 수 없습니다")
		}
		username := "oauth2"
		if hostCfg.Platform == "github" {
			username = "x-access-token"
		}
		srv, err := StartAskPassServer(m.vault, patSlot, AskPassModeGitPAT, parsed.Host, parsed.Port, username)
		if err != nil {
			return preparedGitAuth{}, err
		}
		return preparedGitAuth{
			extraArgs: []string{"-c", "credential.helper="},
			extraEnv: []string{
				"GIT_ASKPASS=" + exePath,
				EnvAskPassMode + "=1",
				EnvAskPassURL + "=" + srv.URL(),
				EnvAskPassNonce + "=" + srv.Nonce(),
			},
			effectiveAuth: "vault_pat",
			cleanup:       srv.Close,
		}, nil

	case "ssh_key":
		if !sshKeyExists {
			if sshKeyErr != nil {
				return preparedGitAuth{}, fmt.Errorf("%s 호스트의 SSH 개인키 경로가 안전하지 않거나 접근할 수 없습니다: %w", hostCfg.Host, sshKeyErr)
			}
			return preparedGitAuth{}, fmt.Errorf("%s 호스트의 지정 SSH 키 파일을 찾을 수 없습니다", hostCfg.Host)
		}
		var cleanups []func()
		var extraEnv []string
		useAskPass := false
		if hasPassphrase {
			if m.vault == nil {
				return preparedGitAuth{}, errors.New("SSH 패스프레이즈 복호화를 위한 Vault가 초기화되지 않았습니다")
			}
			exePath, err := m.exePathFn()
			if err != nil || strings.TrimSpace(exePath) == "" {
				return preparedGitAuth{}, errors.New("실행 파일 경로를 확인할 수 없어 SSH_ASKPASS를 시작할 수 없습니다")
			}
			srv, err := StartAskPassServer(m.vault, passSlot, AskPassModeSSHPassphrase, parsed.Host, parsed.Port, "")
			if err != nil {
				return preparedGitAuth{}, fmt.Errorf("SSH_ASKPASS 서버 시작 실패: %w", err)
			}
			cleanups = append(cleanups, srv.Close)
			useAskPass = true
			extraEnv = append(extraEnv,
				"SSH_ASKPASS="+exePath,
				"SSH_ASKPASS_REQUIRE=force",
				"DISPLAY=codementor:0",
				EnvAskPassMode+"=1",
				EnvAskPassURL+"="+srv.URL(),
				EnvAskPassNonce+"="+srv.Nonce(),
			)
		}
		return preparedGitAuth{
			extraArgs:           []string{"-c", "credential.helper="},
			extraEnv:            extraEnv,
			effectiveAuth:       "ssh_key",
			sshKeyPath:          cleanSSHKeyPath,
			useSSHAskPassForced: useAskPass,
			cleanup: func() {
				for _, fn := range cleanups {
					fn()
				}
			},
		}, nil

	default: // "anonymous"
		return preparedGitAuth{
			extraArgs:     []string{"-c", "credential.helper="},
			effectiveAuth: "anonymous",
			cleanup:       func() {},
		}, nil
	}
}

func (m *Manager) resolveSSHExe(customGitPath string) string {
	gitDir := ""
	if g, err := m.resolveGitExe(customGitPath); err == nil && g != "" {
		gitDir = filepath.Dir(g)
	}
	if gitDir != "" {
		// Git for Windows typically places usr/bin/ssh.exe next to cmd/../usr/bin/ssh.exe
		cand := filepath.Clean(filepath.Join(gitDir, "..", "usr", "bin", "ssh.exe"))
		if info, err := m.statFn(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	if p, err := m.lookPath("ssh"); err == nil && p != "" {
		return p
	}
	return "ssh"
}

func shSingleQuote(s string) string {
	slash := filepath.ToSlash(strings.TrimSpace(s))
	return "'" + strings.ReplaceAll(slash, "'", `'\''`) + "'"
}

// HasKnownHost reports whether Paths.KnownHostsFile already trusts host[:port].
func HasKnownHost(knownHostsFile, host string, port int) (bool, error) {
	raw, err := os.ReadFile(knownHostsFile)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read known_hosts: %w", err)
	}
	expected := knownHostToken(host, port)
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		fields := strings.Fields(trim)
		if len(fields) < 3 {
			continue
		}
		for _, tok := range strings.Split(fields[0], ",") {
			if strings.EqualFold(strings.TrimSpace(tok), expected) {
				return true, nil
			}
		}
	}
	return false, nil
}

func knownHostToken(host string, port int) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if port <= 0 || port == 22 {
		return h
	}
	return fmt.Sprintf("[%s]:%d", h, port)
}

type scannedHostKey struct {
	line        string
	keyType     string
	fingerprint string
}

func (m *Manager) resolveSSHKeyscanExe(customGitPath string) string {
	gitDir := ""
	if g, err := m.resolveGitExe(customGitPath); err == nil && g != "" {
		gitDir = filepath.Dir(g)
	}
	if gitDir != "" {
		cand := filepath.Clean(filepath.Join(gitDir, "..", "usr", "bin", "ssh-keyscan.exe"))
		if info, err := m.statFn(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	if p, err := m.lookPath("ssh-keyscan"); err == nil && p != "" {
		return p
	}
	return "ssh-keyscan"
}

func validateSSHHostPort(host string, port int) (string, int, error) {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" || strings.HasPrefix(trimmed, "-") || strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, " \t\r\n\x00/\\:@") {
		return "", 0, fmt.Errorf("%s: 유효하지 않은 SSH 호스트명입니다 (%q)", ErrCodeGitInvalidURL, host)
	}
	norm := strings.ToLower(trimmed)
	if !reSafeHost.MatchString(norm) {
		return "", 0, fmt.Errorf("%s: 허용되지 않은 SSH 호스트 형식입니다 (%q)", ErrCodeGitInvalidURL, host)
	}
	if port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("%s: SSH 포트 번호는 1..65535 범위여야 합니다 (%d)", ErrCodeGitInvalidURL, port)
	}
	return norm, port, nil
}

// ScanSSHHostKey queries ssh-keyscan with strict host/port validation and computes SHA-256 fingerprints.
func (m *Manager) ScanSSHHostKey(ctx context.Context, host string, port int) (SSHHostKeyPrompt, []string, error) {
	return m.ScanSSHHostKeyWithGitPath(ctx, "", host, port)
}

// ScanSSHHostKeyWithGitPath queries ssh-keyscan using customGitPath's usr/bin fallback when present.
func (m *Manager) ScanSSHHostKeyWithGitPath(ctx context.Context, customGitPath, host string, port int) (SSHHostKeyPrompt, []string, error) {
	normHost, validPort, err := validateSSHHostPort(host, port)
	if err != nil {
		return SSHHostKeyPrompt{}, nil, err
	}
	keyscanExe := m.resolveSSHKeyscanExe(customGitPath)
	res, runErr := m.runWithTimeout(ctx, diagCommandTimeout, keyscanExe, []string{"-p", strconv.Itoa(validPort), "-T", "5", "--", normHost}, nil, "")
	if runErr != nil && strings.TrimSpace(res.Stdout) == "" {
		return SSHHostKeyPrompt{}, nil, fmt.Errorf("SSH 호스트 키 스캔 실패 (%s:%d): %s", normHost, validPort, secret.Sanitize(res.Stderr))
	}

	keys := parseKeyscanLines(res.Stdout, normHost, validPort)
	if len(keys) == 0 {
		return SSHHostKeyPrompt{}, nil, fmt.Errorf("SSH 호스트 키를 수신하지 못했습니다 (%s:%d)", normHost, validPort)
	}

	best := selectPreferredHostKey(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k.line)
	}
	return SSHHostKeyPrompt{
		Host:        normHost,
		Port:        validPort,
		Fingerprint: best.fingerprint,
		KeyType:     best.keyType,
	}, lines, nil
}

// ConfirmSSHHostKey verifies the live ssh-keyscan fingerprint matches expectedFingerprint
// and stores the trusted host entry in Paths.KnownHostsFile (TOFU).
func (m *Manager) ConfirmSSHHostKey(ctx context.Context, host string, port int, expectedFingerprint string) error {
	return m.ConfirmSSHHostKeyWithGitPath(ctx, "", host, port, expectedFingerprint)
}

// ConfirmSSHHostKeyWithGitPath verifies and stores the trusted host key using customGitPath's usr/bin fallback.
func (m *Manager) ConfirmSSHHostKeyWithGitPath(ctx context.Context, customGitPath, host string, port int, expectedFingerprint string) error {
	normHost, validPort, err := validateSSHHostPort(host, port)
	if err != nil {
		return err
	}
	if strings.TrimSpace(expectedFingerprint) == "" {
		return errors.New("expected SSH fingerprint is required")
	}
	if err := m.ensureKnownHostsFile(); err != nil {
		return err
	}

	keyscanExe := m.resolveSSHKeyscanExe(customGitPath)
	res, runErr := m.runWithTimeout(ctx, diagCommandTimeout, keyscanExe, []string{"-p", strconv.Itoa(validPort), "-T", "5", "--", normHost}, nil, "")
	if runErr != nil && strings.TrimSpace(res.Stdout) == "" {
		return fmt.Errorf("SSH 호스트 키 재검증 실패 (%s:%d): %s", normHost, validPort, secret.Sanitize(res.Stderr))
	}

	keys := parseKeyscanLines(res.Stdout, normHost, validPort)
	var matchedLine string
	for _, k := range keys {
		if k.fingerprint == expectedFingerprint {
			matchedLine = k.line
			break
		}
	}
	if matchedLine == "" {
		return fmt.Errorf("SSH 호스트 키 핑거프린트가 일치하지 않습니다 (MITM 의심 또는 키 변경): expected=%s", expectedFingerprint)
	}

	existingRaw, _ := os.ReadFile(m.paths.KnownHostsFile)
	existingLines := make([]string, 0)
	alreadyHas := false
	for _, line := range strings.Split(strings.TrimSpace(string(existingRaw)), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		if trim == matchedLine {
			alreadyHas = true
		}
		existingLines = append(existingLines, trim)
	}
	if !alreadyHas {
		existingLines = append(existingLines, matchedLine)
	}
	content := strings.Join(existingLines, "\n") + "\n"
	return session.AtomicWriteFile(m.paths.KnownHostsFile, []byte(content), 0o600)
}

func (m *Manager) ensureKnownHostsFile() error {
	if strings.TrimSpace(m.paths.KnownHostsFile) == "" {
		return errors.New("known_hosts path is not configured")
	}
	if _, err := os.Stat(m.paths.KnownHostsFile); err == nil {
		return nil
	}
	return session.AtomicWriteFile(m.paths.KnownHostsFile, []byte{}, 0o600)
}

func parseKeyscanLines(stdout, normHost string, port int) []scannedHostKey {
	expectedTok := knownHostToken(normHost, port)
	var keys []scannedHostKey
	for _, line := range strings.Split(stdout, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		fields := strings.Fields(trim)
		if len(fields) < 3 {
			continue
		}
		tokenMatched := false
		for _, tok := range strings.Split(fields[0], ",") {
			if strings.EqualFold(strings.TrimSpace(tok), expectedTok) {
				tokenMatched = true
				break
			}
		}
		if !tokenMatched {
			continue
		}
		keyType := fields[1]
		if !reKeyType.MatchString(keyType) {
			continue
		}
		blob, err := base64.StdEncoding.DecodeString(fields[2])
		if err != nil || len(blob) == 0 {
			continue
		}
		sum := sha256.Sum256(blob)
		fp := "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
		keys = append(keys, scannedHostKey{
			line:        fmt.Sprintf("%s %s %s", expectedTok, keyType, fields[2]),
			keyType:     keyType,
			fingerprint: fp,
		})
	}
	return keys
}

func selectPreferredHostKey(keys []scannedHostKey) scannedHostKey {
	rank := func(kt string) int {
		switch {
		case kt == "ssh-ed25519":
			return 0
		case strings.HasPrefix(kt, "ecdsa-sha2-"):
			return 1
		case kt == "ssh-rsa":
			return 2
		default:
			return 3
		}
	}
	best := keys[0]
	for _, k := range keys[1:] {
		if rank(k.keyType) < rank(best.keyType) {
			best = k
		}
	}
	return best
}
