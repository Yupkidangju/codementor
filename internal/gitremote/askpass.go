package gitremote

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"codementor/internal/secret"
)

const (
	EnvAskPassMode  = "CODEMENTOR_ASKPASS_MODE"
	EnvAskPassURL   = "CODEMENTOR_ASKPASS_URL"
	EnvAskPassNonce = "CODEMENTOR_ASKPASS_NONCE"

	askPassNonceHeader = "X-CodeMentor-Nonce"
	maxSecretReads     = 4
)

// AskPassMode identifies whether the ephemeral loopback responder serves an HTTPS PAT or an SSH passphrase.
type AskPassMode string

const (
	AskPassModeGitPAT        AskPassMode = "git_pat"
	AskPassModeSSHPassphrase AskPassMode = "ssh_passphrase"
)

var rePromptURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s'"<>]+`)

// AskPassServer hosts an ephemeral loopback HTTP responder for GIT_ASKPASS / SSH_ASKPASS.
// Secrets are decrypted JIT inside Vault.WithDecryptedSlot and wiped immediately via ZeroBytes,
// keeping tokens completely out of Git URLs, command-line arguments, and disk temp files.
type AskPassServer struct {
	url      string
	nonce    string
	listener net.Listener
	server   *http.Server
	secretMu sync.Mutex
	reads    int
	closed   atomic.Bool
}

// StartAskPassServer starts a loopback-only HTTP server protected by a single-command random nonce
// and strict target-host validation.
func StartAskPassServer(
	vault *secret.Vault,
	slot string,
	mode AskPassMode,
	expectedHost string,
	expectedPort int,
	username string,
) (*AskPassServer, error) {
	if vault == nil {
		return nil, errors.New("vault is required for askpass")
	}
	if err := secret.ValidateSlot(slot); err != nil {
		return nil, err
	}
	if mode != AskPassModeGitPAT && mode != AskPassModeSSHPassphrase {
		return nil, fmt.Errorf("invalid askpass mode %q", mode)
	}

	normHost := strings.ToLower(strings.TrimSpace(expectedHost))
	if normHost == "" || !reSafeHost.MatchString(normHost) {
		return nil, fmt.Errorf("invalid askpass expected host %q", expectedHost)
	}
	expPort := expectedPort
	if mode == AskPassModeGitPAT {
		if expPort <= 0 {
			expPort = 443
		}
	} else if expPort <= 0 {
		expPort = 22
	}

	nonceBytes := make([]byte, 32)
	if _, err := rand.Read(nonceBytes); err != nil {
		return nil, fmt.Errorf("generate askpass nonce: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen askpass loopback: %w", err)
	}

	ap := &AskPassServer{
		url:      fmt.Sprintf("http://%s/ask", ln.Addr().String()),
		nonce:    nonce,
		listener: ln,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ask", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		gotNonce := r.Header.Get(askPassNonceHeader)
		if subtle.ConstantTimeCompare([]byte(gotNonce), []byte(ap.nonce)) != 1 || ap.closed.Load() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		prompt := strings.TrimSpace(string(body))
		promptLower := strings.ToLower(prompt)

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")

		switch mode {
		case AskPassModeGitPAT:
			if err := validateGitPromptTarget(prompt, normHost, expPort); err != nil {
				http.Error(w, "forbidden: "+err.Error(), http.StatusForbidden)
				return
			}
			if strings.HasPrefix(promptLower, "username") || strings.Contains(promptLower, "username for ") {
				userVal := username
				if userVal == "" {
					userVal = "oauth2"
				}
				_, _ = io.WriteString(w, userVal)
				return
			}

		case AskPassModeSSHPassphrase:
			// Never match "username" inside Windows user home paths (e.g. C:\Users\username\.ssh\id_ed25519).
			if !strings.Contains(promptLower, "passphrase") ||
				strings.Contains(promptLower, "yes/no") ||
				strings.Contains(promptLower, "fingerprint") ||
				strings.Contains(promptLower, "are you sure") {
				http.Error(w, "forbidden: unexpected ssh prompt", http.StatusForbidden)
				return
			}
		}

		ap.secretMu.Lock()
		defer ap.secretMu.Unlock()
		if ap.reads >= maxSecretReads || ap.closed.Load() {
			http.Error(w, "askpass secret budget exhausted", http.StatusForbidden)
			return
		}
		ap.reads++

		err = vault.WithDecryptedSlot(slot, func(plain []byte) error {
			_, werr := w.Write(plain)
			return werr
		})
		if err != nil {
			http.Error(w, "credential unavailable", http.StatusNotFound)
			return
		}
	})

	ap.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = ap.server.Serve(ln)
	}()
	return ap, nil
}

func validateGitPromptTarget(prompt, expectedHost string, expectedPort int) error {
	matches := rePromptURL.FindAllString(prompt, -1)
	if len(matches) == 0 {
		return errors.New("prompt missing target HTTPS URL")
	}
	for _, rawTok := range matches {
		cleanTok := strings.TrimRight(rawTok, ":.,;'\")")
		u, err := url.Parse(cleanTok)
		if err != nil {
			return fmt.Errorf("invalid target URL in prompt: %w", err)
		}
		if !strings.EqualFold(u.Scheme, "https") {
			return fmt.Errorf("disallowed target scheme %q", u.Scheme)
		}
		host := strings.ToLower(strings.TrimSpace(u.Hostname()))
		if host == "" || !strings.EqualFold(host, expectedHost) {
			return fmt.Errorf("target host %q does not match expected %q", host, expectedHost)
		}
		port := 443
		if pStr := u.Port(); pStr != "" {
			pVal, pErr := strconv.Atoi(pStr)
			if pErr != nil || pVal <= 0 || pVal > 65535 {
				return errors.New("invalid target port in prompt")
			}
			port = pVal
		}
		if port != expectedPort {
			return fmt.Errorf("target port %d does not match expected %d", port, expectedPort)
		}
	}
	return nil
}

// URL returns the local HTTP endpoint URL passed via CODEMENTOR_ASKPASS_URL.
func (s *AskPassServer) URL() string {
	if s == nil {
		return ""
	}
	return s.url
}

// Nonce returns the per-invocation authentication token passed via CODEMENTOR_ASKPASS_NONCE.
func (s *AskPassServer) Nonce() string {
	if s == nil {
		return ""
	}
	return s.nonce
}

// Close shuts down the loopback server and blocks further secret deliveries.
func (s *AskPassServer) Close() {
	if s == nil {
		return
	}
	if s.closed.Swap(true) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.server.Shutdown(ctx)
	_ = s.listener.Close()
}

// RunAskPassClient executes inside the child helper process when CODEMENTOR_ASKPASS_MODE=1.
// It queries the parent loopback server once, writes the answer to stdout, zeroes buffers, and exits.
func RunAskPassClient(args []string) int {
	return runAskPassClientWithWriter(args, os.Stdout)
}

func runAskPassClientWithWriter(args []string, out io.Writer) int {
	targetURL := strings.TrimSpace(os.Getenv(EnvAskPassURL))
	nonce := strings.TrimSpace(os.Getenv(EnvAskPassNonce))
	if targetURL == "" || nonce == "" {
		return 1
	}
	u, err := url.Parse(targetURL)
	if err != nil ||
		u.Scheme != "http" ||
		u.User != nil ||
		u.Hostname() != "127.0.0.1" ||
		u.Path != "/ask" ||
		u.RawQuery != "" ||
		u.Fragment != "" {
		return 1
	}
	pVal, pErr := strconv.Atoi(u.Port())
	if pErr != nil || pVal <= 0 || pVal > 65535 {
		return 1
	}

	prompt := strings.Join(args, " ")
	req, err := http.NewRequest(http.MethodPost, u.String(), strings.NewReader(prompt))
	if err != nil {
		return 1
	}
	req.Header.Set(askPassNonceHeader, nonce)
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("askpass redirects disallowed")
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return 1
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 1
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return 1
	}
	defer secret.ZeroBytes(raw)

	trimmed := bytes.TrimRight(raw, "\r\n")
	if _, err := out.Write(trimmed); err != nil {
		return 1
	}
	if _, err := out.Write([]byte{'\n'}); err != nil {
		return 1
	}
	return 0
}
