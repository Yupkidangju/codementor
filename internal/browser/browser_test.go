package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"codementor/internal/session"
	"github.com/coder/websocket"
)

func publicTestResolver(_ context.Context, host string) ([]net.IP, error) {
	switch strings.ToLower(strings.TrimSuffix(host, ".")) {
	case "example.com", "cdn.example.com", "docs.golang.org":
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	case "evil-rebind.example":
		return []net.IP{net.ParseIP("169.254.169.254")}, nil
	case "dual-stack.example":
		return []net.IP{net.ParseIP("93.184.216.34"), net.ParseIP("10.0.0.12")}, nil
	default:
		return nil, fmt.Errorf("no mock IP for %s", host)
	}
}

func TestBrowserLocatorSecurityAndFailClosed(t *testing.T) {
	if _, err := ValidateBrowserExecutablePath(""); !errors.Is(err, ErrUnsafeBrowserPath) {
		t.Fatalf("expected ErrUnsafeBrowserPath for empty path, got %v", err)
	}
	if _, err := ValidateBrowserExecutablePath(`\\fileserver\share\chrome.exe`); !errors.Is(err, ErrUnsafeBrowserPath) {
		t.Fatalf("expected ErrUnsafeBrowserPath for UNC path, got %v", err)
	}
	if _, err := ValidateBrowserExecutablePath(`//fileserver/share/msedge.exe`); !errors.Is(err, ErrUnsafeBrowserPath) {
		t.Fatalf("expected ErrUnsafeBrowserPath for // UNC path, got %v", err)
	}
	if _, err := ValidateBrowserExecutablePath(`msedge.exe`); !errors.Is(err, ErrUnsafeBrowserPath) {
		t.Fatalf("expected ErrUnsafeBrowserPath for relative path, got %v", err)
	}
	if _, err := ValidateBrowserExecutablePath(`C:\Windows\System32\cmd.exe`); !errors.Is(err, ErrUnsafeBrowserPath) {
		t.Fatalf("expected ErrUnsafeBrowserPath for non-browser executable, got %v", err)
	}

	// Custom path must be strictly Fail-Closed (NEVER silently fall back to system Edge/Chrome).
	missingCustom := filepath.Join(t.TempDir(), "msedge.exe")
	if _, _, err := ResolveBrowserExecutable(missingCustom); !errors.Is(err, ErrBrowserUnavailable) {
		t.Fatalf("expected Fail-Closed ErrBrowserUnavailable for missing custom browser path, got %v", err)
	}
	unsafeCustom := filepath.Join(t.TempDir(), "powershell.exe")
	if err := os.WriteFile(unsafeCustom, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ResolveBrowserExecutable(unsafeCustom); !errors.Is(err, ErrUnsafeBrowserPath) {
		t.Fatalf("expected Fail-Closed ErrUnsafeBrowserPath for non-browser custom executable, got %v", err)
	}

	// Regular local msedge.exe dummy file passes path validation.
	goodDir := t.TempDir()
	goodExe := filepath.Join(goodDir, "msedge.exe")
	if err := os.WriteFile(goodExe, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if name, resolved, err := ResolveBrowserExecutable(goodExe); err != nil || name != "Microsoft Edge" || resolved != goodExe {
		t.Fatalf("expected valid custom msedge.exe resolution, got name=%q path=%q err=%v", name, resolved, err)
	}

	// Reparse point / NTFS junction check on Windows.
	if runtime.GOOS == "windows" {
		junctionDir := filepath.Join(t.TempDir(), "edge_junction")
		cmd := exec.Command("cmd", "/c", "mklink", "/J", junctionDir, goodDir)
		if out, err := cmd.CombinedOutput(); err == nil {
			defer func() { _ = exec.Command("cmd", "/c", "rmdir", junctionDir).Run() }()
			if _, verr := ValidateBrowserExecutablePath(filepath.Join(junctionDir, "msedge.exe")); !errors.Is(verr, ErrUnsafeBrowserPath) {
				t.Fatalf("expected ErrUnsafeBrowserPath for NTFS junction segment, got %v", verr)
			}
		} else {
			t.Logf("mklink /J skipped (%v: %s)", err, strings.TrimSpace(string(out)))
		}
	}
}

func TestPolicyAndProxySecurityGates(t *testing.T) {
	ctx := context.Background()

	// 1. Strict local preview origin normalization.
	if norm, host, port, err := NormalizeLocalPreviewOrigin("HTTP://LOCALHOST:5173/"); err != nil || norm != "http://localhost:5173" || host != "localhost" || port != 5173 {
		t.Fatalf("unexpected NormalizeLocalPreviewOrigin: norm=%q host=%q port=%d err=%v", norm, host, port, err)
	}
	for _, bad := range []string{
		"",
		"https://localhost:5173",
		"http://localhost",
		"http://127.0.0.1:0",
		"http://127.0.0.1:70000",
		"http://[::1]:5173",
		"http://192.168.1.10:5173",
		"http://user@localhost:5173",
		"http://localhost:5173/admin",
		"http://localhost:5173?x=1",
	} {
		if _, _, _, err := NormalizeLocalPreviewOrigin(bad); !errors.Is(err, ErrBrowserLocalOriginMismatch) {
			t.Fatalf("expected ErrBrowserLocalOriginMismatch for %q, got %v", bad, err)
		}
	}

	// 2. Method allow-list.
	for _, allowed := range []struct {
		m string
		h map[string]string
	}{
		{"GET", nil},
		{"HEAD", nil},
		{"OPTIONS", nil},
		{"OPTIONS", map[string]string{"Access-Control-Request-Method": "GET"}},
		{"OPTIONS", map[string]string{"access-control-request-method": "head"}},
	} {
		if !IsAllowedReadOnlyMethod(allowed.m, allowed.h) {
			t.Fatalf("expected read-only method allowed: %+v", allowed)
		}
	}
	for _, denied := range []struct {
		m string
		h map[string]string
	}{
		{"POST", nil},
		{"PUT", nil},
		{"PATCH", nil},
		{"DELETE", nil},
		{"TRACE", nil},
		{"OPTIONS", map[string]string{"Access-Control-Request-Method": "POST"}},
	} {
		if IsAllowedReadOnlyMethod(denied.m, denied.h) {
			t.Fatalf("expected write method blocked: %+v", denied)
		}
	}

	// 3. ModeOff blocks everything fail-closed.
	if _, err := ValidateNavigationURL(ctx, ModeOff, "", "https://example.com", publicTestResolver); !errors.Is(err, ErrBrowserDisabled) {
		t.Fatalf("expected ErrBrowserDisabled in ModeOff, got %v", err)
	}

	// 4. ModeExternalWeb allows public HTTPS:443 and blocks all SSRF/private/file/http/write vectors.
	if _, err := ValidateNavigationURL(ctx, ModeExternalWeb, "", "https://example.com/docs", publicTestResolver); err != nil {
		t.Fatalf("expected ModeExternalWeb public HTTPS allowed, got %v", err)
	}
	for _, bad := range []string{
		"http://example.com/docs",
		"https://example.com:8443/docs",
		"http://localhost:5173",
		"https://127.0.0.1/admin",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.1/",
		"https://192.168.1.50/",
		"https://[fc00::1]/",
		"https://evil-rebind.example/",
		"https://dual-stack.example/",
		"file:///C:/Windows/win.ini",
		"chrome://settings",
		"devtools://devtools",
		"https://user:pass@example.com/",
		"data:text/html,<script>alert(1)</script>",
	} {
		if _, err := ValidateNavigationURL(ctx, ModeExternalWeb, "", bad, publicTestResolver); err == nil {
			t.Fatalf("ModeExternalWeb should have rejected %q", bad)
		}
	}

	// 5. ModeLocalPreview allows approved loopback origin + public HTTPS subresources,
	// while blocking sibling loopback ports, host mismatches (localhost vs 127.0.0.1), private IPs, and external Document frames.
	approved := "http://127.0.0.1:5173"
	if err := ValidateSubresourceURL(ctx, ModeLocalPreview, approved, "http://127.0.0.1:5173/app.js", "Script", "GET", nil, publicTestResolver); err != nil {
		t.Fatalf("expected approved origin script allowed, got %v", err)
	}
	if err := ValidateSubresourceURL(ctx, ModeLocalPreview, approved, "ws://127.0.0.1:5173/@vite/client", "WebSocket", "GET", nil, publicTestResolver); err != nil {
		t.Fatalf("expected same-origin HMR ws:// allowed, got %v", err)
	}
	if err := ValidateSubresourceURL(ctx, ModeLocalPreview, approved, "https://cdn.example.com/font.woff2", "Font", "GET", nil, publicTestResolver); err != nil {
		t.Fatalf("expected public HTTPS CDN font allowed in ModeLocalPreview, got %v", err)
	}
	for _, tc := range []struct {
		url string
		typ string
		m   string
	}{
		{"http://127.0.0.1:5174/secret", "Image", "GET"},
		{"http://localhost:5173/app.js", "Script", "GET"},
		{"ws://127.0.0.1:5174/ws", "WebSocket", "GET"},
		{"http://169.254.169.254/latest", "XHR", "GET"},
		{"https://evil-rebind.example/a.js", "Script", "GET"},
		{"https://cdn.example.com/", "Document", "GET"},
		{"https://cdn.example.com/frame", "sub_frame", "GET"},
		{"file:///C:/secret.txt", "XHR", "GET"},
		{"http://127.0.0.1:5173/api/save", "Fetch", "POST"},
	} {
		if err := ValidateSubresourceURL(ctx, ModeLocalPreview, approved, tc.url, tc.typ, tc.m, nil, publicTestResolver); err == nil {
			t.Fatalf("ModeLocalPreview should have rejected %+v", tc)
		}
	}

	// 6. Enforcing loopback proxy HTTP + CONNECT + DNS Rebinding protection.
	portAServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "OK %s", r.Method)
	}))
	defer portAServer.Close()
	portBServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unapproved Port B server received unexpected request: %s %s", r.Method, r.URL.String())
		w.WriteHeader(http.StatusOK)
	}))
	defer portBServer.Close()

	var dnsCalls atomic.Int32
	rebindingResolver := func(_ context.Context, host string) ([]net.IP, error) {
		n := dnsCalls.Add(1)
		if host == "rebind.example" {
			if n == 1 {
				return []net.IP{net.ParseIP("127.0.0.1")}, nil
			}
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		}
		return []net.IP{net.ParseIP("169.254.169.254")}, nil
	}
	var blockedReasons []string
	px, err := newEnforcingProxy(rebindingResolver, func(reason, _, _ string) {
		blockedReasons = append(blockedReasons, reason)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = px.Close() }()

	if err := px.SetPolicy(ModeLocalPreview, portAServer.URL); err != nil {
		t.Fatal(err)
	}
	proxyURL, _ := url.Parse("http://" + px.Addr())
	proxiedClient := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
		Timeout:   5 * time.Second,
	}

	// Approved Port A GET passes via proxy.
	resp, err := proxiedClient.Get(portAServer.URL + "/hello")
	if err != nil {
		t.Fatalf("proxied GET to approved Port A failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "OK GET" {
		t.Fatalf("unexpected Port A proxy response: status=%d body=%q", resp.StatusCode, string(body))
	}

	// Port A POST must be rejected (405 Method Not Allowed).
	postResp, err := proxiedClient.Post(portAServer.URL+"/mutate", "application/json", strings.NewReader(`{"x":1}`))
	if err != nil {
		t.Fatalf("proxied POST request error: %v", err)
	}
	_ = postResp.Body.Close()
	if postResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for proxied POST, got %d", postResp.StatusCode)
	}

	// Unapproved Port B GET must be rejected (403 Forbidden) before touching Port B.
	bResp, err := proxiedClient.Get(portBServer.URL + "/secret")
	if err != nil {
		t.Fatalf("proxied Port B GET transport error: %v", err)
	}
	_ = bResp.Body.Close()
	if bResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for unapproved Port B via proxy, got %d", bResp.StatusCode)
	}

	// Switch to ModeExternalWeb: plain HTTP blocked, CONNECT to loopback/rebind/metadata blocked.
	if err := px.SetPolicy(ModeExternalWeb, ""); err != nil {
		t.Fatal(err)
	}
	modeAResp, err := proxiedClient.Get(portAServer.URL + "/")
	if err != nil {
		t.Fatalf("ModeExternalWeb plain HTTP error: %v", err)
	}
	_ = modeAResp.Body.Close()
	if modeAResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for plain HTTP in ModeExternalWeb, got %d", modeAResp.StatusCode)
	}

	// Raw CONNECT to rebind.example:443 where first DNS answer is 127.0.0.1 must return 403 immediately.
	conn, err := net.DialTimeout("tcp", px.Addr(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fmt.Fprintf(conn, "CONNECT rebind.example:443 HTTP/1.1\r\nHost: rebind.example:443\r\n\r\n")
	rawBuf := make([]byte, 512)
	n, _ := conn.Read(rawBuf)
	_ = conn.Close()
	if !strings.Contains(string(rawBuf[:n]), "403") {
		t.Fatalf("expected CONNECT rebind.example:443 blocked with 403, got %q", string(rawBuf[:n]))
	}
	if len(blockedReasons) < 3 {
		t.Fatalf("expected blocked audit reasons recorded, got %+v", blockedReasons)
	}
}

func TestSafeClickTargetAllowList(t *testing.T) {
	allowedCases := []SafeTargetInfo{
		{TargetID: "b1", Tag: "button", Role: "tab", Name: "Performance", Visible: true},
		{TargetID: "b2", Tag: "div", Role: "switch", Name: "Dark Mode", Visible: true},
		{TargetID: "b3", Tag: "button", AriaExpanded: "false", Name: "Settings dropdown", Visible: true},
		{TargetID: "b4", Tag: "summary", Name: "More details", Visible: true},
		{TargetID: "b5", Tag: "button", InputType: "button", InsideForm: true, Name: "Preview Formatting", Visible: true},
		{TargetID: "b6", Tag: "a", Href: "http://localhost:5173/sub", Name: "Docs Subpage", Visible: true},
	}
	for _, tc := range allowedCases {
		if ok, reason := IsSafeClickTarget(tc, ModeLocalPreview, "http://localhost:5173", "http://localhost:5173"); !ok {
			t.Fatalf("expected SafeTarget %+v allowed, rejected: %s", tc, reason)
		}
	}

	blockedCases := []SafeTargetInfo{
		{TargetID: "x1", Tag: "input", InputType: "text", Name: "Email", Visible: true},
		{TargetID: "x2", Tag: "textarea", Name: "Comment", Visible: true},
		{TargetID: "x3", Tag: "select", Name: "Country", Visible: true},
		{TargetID: "x4", Tag: "div", Role: "button", ContentEdit: true, Name: "Editor", Visible: true},
		{TargetID: "x5", Tag: "button", InputType: "submit", InsideForm: true, Name: "Save", Visible: true},
		{TargetID: "x6", Tag: "button", InsideForm: true, Name: "Implicit Submit", Visible: true},
		{TargetID: "x7", Tag: "a", HasDownload: true, Href: "/export.zip", Name: "Download", Visible: true},
		{TargetID: "x8", Tag: "a", TargetAttr: "_blank", Href: "http://localhost:5173/new", Name: "Open Tab", Visible: true},
		{TargetID: "x9", Tag: "a", Href: "javascript:alert(1)", Name: "XSS", Visible: true},
		{TargetID: "x10", Tag: "a", Href: "https://external.example/leak", Name: "External", Visible: true},
		{TargetID: "x11", Tag: "button", Name: "Delete Account", Visible: true},
		{TargetID: "x12", Tag: "button", Name: "지금 결제하기", Visible: true},
		{TargetID: "x13", Tag: "button", Name: "로그아웃", Visible: true},
		{TargetID: "x14", Tag: "button", Name: "Hidden", Visible: false},
		{TargetID: "x15", Tag: "button", Name: "Disabled", Visible: true, Disabled: true},
	}
	for _, tc := range blockedCases {
		if ok, _ := IsSafeClickTarget(tc, ModeLocalPreview, "http://localhost:5173", "http://localhost:5173"); ok {
			t.Fatalf("expected unsafe target %+v blocked", tc)
		}
	}

	// ModeExternalWeb also blocks cross-origin <a> click to prevent grounded origin bypass.
	if ok, _ := IsSafeClickTarget(SafeTargetInfo{
		TargetID: "x16", Tag: "a", Href: "https://other.example/x", Name: "Other", Visible: true,
	}, ModeExternalWeb, "", "https://example.com"); ok {
		t.Fatal("expected cross-origin anchor blocked in ModeExternalWeb")
	}
}

func TestCleanupStaleTempDirs(t *testing.T) {
	paths := session.NewPaths(t.TempDir())
	stale := filepath.Join(paths.BrowserTmpDir, "cm-browser-stale")
	fresh := filepath.Join(paths.BrowserTmpDir, "cm-browser-fresh")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fresh, 0o700); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	CleanupStaleTempDirs(paths.BrowserTmpDir, time.Hour)
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("expected stale dir removed, got err=%v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("expected fresh dir retained, got err=%v", err)
	}
}

func TestRealHeadlessBrowserModeBEndToEnd(t *testing.T) {
	if _, _, ok := LocateSystemBrowser(); !ok {
		t.Skip("system Edge/Chrome not installed; real headless CDP smoke test skipped")
	}

	var portBHits atomic.Int32
	serverB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		portBHits.Add(1)
		http.Error(w, "forbidden sibling port accessed", http.StatusOK)
	}))
	defer serverB.Close()

	var postHits atomic.Int32
	serverA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			postHits.Add(1)
			http.Error(w, "POST reached serverA", http.StatusOK)
			return
		}
		if r.URL.Path == "/api/missing.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="ko">
<head><meta charset="utf-8"><title>CodeMentor Live Preview</title></head>
<body style="font-family: sans-serif; padding: 16px;">
  <main>
    <h1>CodeMentor Preview Grounding</h1>
    <button id="tab-perf" role="tab" aria-selected="false"
      onclick="document.getElementById('tab-panel').textContent='TAB_ACTIVATED_OK'; this.setAttribute('aria-selected','true');">Performance Tab</button>
    <div id="tab-panel" style="height: 900px;">INITIAL_PANEL</div>
    <form method="POST" action="/mutate">
      <button type="submit">Save Changes</button>
    </form>
    <button type="button" onclick="fetch('/mutate',{method:'POST'})">Delete Account</button>
    <img src="%s/secret.png" alt="sibling-port-leak">
    <img src="/api/missing.png" alt="broken-asset">
  </main>
  <script>
    console.error("PREVIEW_CONSOLE_ERR Authorization: Bearer sk-secret1234567890abcdef");
    fetch("/mutate", { method: "POST" }).catch(() => {});
  </script>
</body>
</html>`, serverB.URL)
	}))
	defer serverA.Close()

	paths := session.NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	cfgStore := session.NewConfigStore(paths)
	mgr := NewManager(paths, cfgStore, publicTestResolver)
	defer mgr.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	// 1. TestLocalPreview probe.
	probe, err := mgr.TestLocalPreview(ctx, serverA.URL)
	if err != nil || !probe.Reachable || probe.StatusCode != 200 || !strings.Contains(probe.Title, "CodeMentor Live Preview") {
		t.Fatalf("unexpected TestLocalPreview result: %+v err=%v", probe, err)
	}

	// 2. Activate ModeLocalPreview for serverA only.
	st, err := mgr.SetMode(ModeLocalPreview, serverA.URL)
	if err != nil || st.Mode != ModeLocalPreview || !st.Connected || st.ApprovedOrigin != serverA.URL {
		t.Fatalf("unexpected SetMode(ModeLocalPreview): %+v err=%v", st, err)
	}

	// 3. Reject navigation to sibling serverB or external HTTPS.
	if _, err := mgr.Open(ctx, serverB.URL+"/", ViewportDesktop); !errors.Is(err, ErrBrowserLocalOriginMismatch) {
		t.Fatalf("expected ErrBrowserLocalOriginMismatch opening serverB, got %v", err)
	}
	if _, err := mgr.Open(ctx, "https://example.com/", ViewportDesktop); !errors.Is(err, ErrBrowserModeMismatch) {
		t.Fatalf("expected ErrBrowserModeMismatch opening https in ModeLocalPreview, got %v", err)
	}

	// 4. Open approved local preview page.
	openRes, err := mgr.Open(ctx, serverA.URL+"/", ViewportDesktop)
	if err != nil {
		t.Fatalf("Manager.Open(%s): %v", serverA.URL, err)
	}
	if openRes.StatusCode != 200 || openRes.Title != "CodeMentor Live Preview" {
		t.Fatalf("unexpected OpenResult: %+v", openRes)
	}

	// Critical RISK-12 invariants: zero hits to sibling port B, zero POST requests to server A.
	if hits := portBHits.Load(); hits != 0 {
		t.Fatalf("RISK-12 breach: sibling serverB received %d requests", hits)
	}
	if pHits := postHits.Load(); pHits != 0 {
		t.Fatalf("guardrail breach: serverA received %d POST requests", pHits)
	}

	// 5. Snapshot verifies AX tree content and safe target registry (excludes Save Changes & Delete Account).
	snap, err := mgr.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if !strings.Contains(snap.Text, "CodeMentor Preview Grounding") || !strings.Contains(snap.Text, "Performance Tab") {
		t.Fatalf("Snapshot missing expected headings/controls:\n%s", snap.Text)
	}
	var perfTabID string
	for _, tgt := range snap.Targets {
		if strings.Contains(tgt.Name, "Save Changes") || strings.Contains(tgt.Name, "Delete Account") {
			t.Fatalf("security violation: unsafe button %+v was issued a target_id", tgt)
		}
		if strings.Contains(tgt.Name, "Performance Tab") {
			perfTabID = tgt.TargetID
		}
	}
	if perfTabID == "" {
		t.Fatalf("expected Performance Tab in Snapshot.Targets, got %+v", snap.Targets)
	}

	// 6. Screenshot captures bounded image into memory ring buffer (3 presets <= 1280x1024 px, <= 1,024,000 px, <= 2 MiB).
	shot, err := mgr.Screenshot(ctx, "")
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	if shot.Width <= 0 || shot.Width > MaxViewportWidth || shot.Height <= 0 || shot.Height > MaxViewportHeight || shot.Width*shot.Height > MaxScreenshotPixels || shot.SizeBytes == 0 || shot.SizeBytes > MaxScreenshotBytes {
		t.Fatalf("unexpected Screenshot dimensions/size: %+v", shot)
	}
	if !bytes.HasPrefix(shot.Data, []byte("\x89PNG\r\n\x1a\n")) && !bytes.HasPrefix(shot.Data, []byte{0xFF, 0xD8, 0xFF}) {
		t.Fatalf("expected PNG or JPEG header in Screenshot bytes")
	}
	prev := mgr.GetCapturePreview(shot.CaptureID)
	if prev.Expired || !strings.HasPrefix(prev.DataURI, "data:image/") {
		t.Fatalf("expected live CapturePreview data URI, got %+v", prev)
	}

	// 7. ConsoleAndNetwork must redact sk-* secret and reflect 404 + blocked requests.
	conRes, err := mgr.ConsoleAndNetwork(ctx)
	if err != nil {
		t.Fatalf("ConsoleAndNetwork: %v", err)
	}
	if strings.Contains(conRes.Text, "sk-secret1234567890abcdef") {
		t.Fatalf("secret leaked in ConsoleAndNetwork:\n%s", conRes.Text)
	}
	if !strings.Contains(conRes.Text, "PREVIEW_CONSOLE_ERR") || !strings.Contains(conRes.Text, "[REDACTED]") {
		t.Fatalf("expected sanitized console error in ConsoleAndNetwork:\n%s", conRes.Text)
	}
	if conRes.ConsoleErrs < 1 || conRes.NetworkErrs < 1 || conRes.BlockedCount < 2 {
		t.Fatalf("expected >=1 consoleErr, >=1 404 networkErr, >=2 blocked (POST + serverB), got %+v\nText:\n%s", conRes, conRes.Text)
	}

	// 8. Interact: click_safe tab activates panel; invalid target rejects; viewport mobile & scroll work.
	clickRes, err := mgr.Interact(ctx, InteractRequest{Action: InteractClickSafe, TargetID: perfTabID})
	if err != nil {
		t.Fatalf("Interact(click_safe %s): %v", perfTabID, err)
	}
	if !strings.Contains(clickRes.Summary, "Performance Tab") {
		t.Fatalf("unexpected clickRes summary: %+v", clickRes)
	}
	snapAfter, err := mgr.Snapshot(ctx)
	if err != nil || !strings.Contains(snapAfter.Text, "TAB_ACTIVATED_OK") {
		t.Fatalf("expected tab panel activated after safe click; err=%v snap:\n%s", err, snapAfter.Text)
	}

	if _, err := mgr.Interact(ctx, InteractRequest{Action: InteractClickSafe, TargetID: "b999"}); !errors.Is(err, ErrBrowserTargetInvalid) {
		t.Fatalf("expected ErrBrowserTargetInvalid for forged target_id, got %v", err)
	}

	vpRes, err := mgr.Interact(ctx, InteractRequest{Action: InteractViewport, Preset: ViewportMobile})
	if err != nil || vpRes.Viewport != ViewportMobile {
		t.Fatalf("expected mobile viewport switch, got %+v err=%v", vpRes, err)
	}
	scrollRes, err := mgr.Interact(ctx, InteractRequest{Action: InteractScroll, Direction: "down"})
	if err != nil || !strings.Contains(scrollRes.Summary, "scrolled down") {
		t.Fatalf("expected scroll down success, got %+v err=%v", scrollRes, err)
	}

	// Verify browser_tmp is populated while running.
	entriesWhileRunning, _ := os.ReadDir(paths.BrowserTmpDir)
	if len(entriesWhileRunning) == 0 {
		t.Fatalf("expected active isolated profile dir inside %s while running", paths.BrowserTmpDir)
	}

	// 9. Disconnect terminates process, purges browser_tmp, and expires memory captures.
	offSt := mgr.Disconnect()
	if offSt.Mode != ModeOff || offSt.Connected || offSt.Running {
		t.Fatalf("expected cleanly disconnected Status, got %+v", offSt)
	}
	if expiredPrev := mgr.GetCapturePreview(shot.CaptureID); !expiredPrev.Expired {
		t.Fatalf("expected memory capture expired after Disconnect, got %+v", expiredPrev)
	}
	entriesAfterDisconnect, err := os.ReadDir(paths.BrowserTmpDir)
	if err != nil || len(entriesAfterDisconnect) != 0 {
		t.Fatalf("expected browser_tmp purged completely on Disconnect, got %+v err=%v", entriesAfterDisconnect, err)
	}
}

func TestTopLevelDocumentStatusIgnoresSubframesAndPreservesSubframeErrors(t *testing.T) {
	t.Run("UnitEventOrderingAndSubframeIsolation", func(t *testing.T) {
		m := NewManager(session.NewPaths(t.TempDir()), nil, nil)
		m.setMainFrameID("F_MAIN")
		m.resetTelemetry()

		emitJSON := func(method string, payload any) {
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			m.handleOrderedCDPEvent(method, "sess1", raw)
		}

		// Case 1: main=200 arrives before setNavigationTarget, followed by iframe=404.
		emitJSON("Network.responseReceived", map[string]any{
			"requestId": "req1",
			"frameId":   "F_MAIN",
			"loaderId":  "L_MAIN_1",
			"type":      "Document",
			"response": map[string]any{
				"url":        "http://127.0.0.1:5173/",
				"status":     200,
				"statusText": "OK",
			},
		})
		emitJSON("Network.responseReceived", map[string]any{
			"requestId": "req2",
			"frameId":   "F_CHILD",
			"loaderId":  "L_CHILD_1",
			"type":      "Document",
			"response": map[string]any{
				"url":        "http://127.0.0.1:5173/child?missing=yes",
				"status":     404,
				"statusText": "Not Found",
			},
		})
		m.setNavigationTarget("F_MAIN", "L_MAIN_1")

		_, _, netErrs, _, lastStatus := m.telemetryCounts()
		if lastStatus != 200 || netErrs != 1 {
			t.Fatalf("expected main status 200 & netErrs 1 despite iframe 404, got status=%d netErrs=%d", lastStatus, netErrs)
		}

		// Subframe Page.frameNavigated must not hijack navFrameID/navLoaderID.
		emitJSON("Page.frameNavigated", map[string]any{
			"frame": map[string]any{
				"id":       "F_CHILD",
				"parentId": "F_MAIN",
				"loaderId": "L_CHILD_1",
				"url":      "http://127.0.0.1:5173/child?missing=yes",
			},
		})
		if _, _, _, _, st := m.telemetryCounts(); st != 200 {
			t.Fatalf("subframe navigation polluted main status: got %d", st)
		}

		// Top-level redirect inside same frame SHOULD update status.
		emitJSON("Network.responseReceived", map[string]any{
			"requestId": "req3",
			"frameId":   "F_MAIN",
			"loaderId":  "L_MAIN_2",
			"type":      "Document",
			"response": map[string]any{
				"url":        "http://127.0.0.1:5173/missing",
				"status":     404,
				"statusText": "Not Found",
			},
		})
		emitJSON("Page.frameNavigated", map[string]any{
			"frame": map[string]any{
				"id":       "F_MAIN",
				"parentId": "",
				"loaderId": "L_MAIN_2",
				"url":      "http://127.0.0.1:5173/missing",
			},
		})
		if _, _, _, _, st := m.telemetryCounts(); st != 404 {
			t.Fatalf("top-level client navigation failed to update main status: got %d", st)
		}
	})

	t.Run("Main200And404Survive100Subframes", func(t *testing.T) {
		m := NewManager(session.NewPaths(t.TempDir()), nil, nil)
		m.setMainFrameID("F_MAIN")
		m.resetTelemetry()

		emitJSON := func(method string, payload any) {
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			m.handleOrderedCDPEvent(method, "sess1", raw)
		}

		m.setNavigationTarget("F_MAIN", "L_MAIN_200")
		emitJSON("Network.responseReceived", map[string]any{
			"requestId": "req-main-200",
			"frameId":   "F_MAIN",
			"loaderId":  "L_MAIN_200",
			"type":      "Document",
			"response": map[string]any{
				"url":        "http://127.0.0.1:5173/gallery?items=100",
				"status":     200,
				"statusText": "OK",
			},
		})
		wantSubframeErrs := 0
		for i := 0; i < 100; i++ {
			st := 200
			stText := "OK"
			if i%3 == 0 {
				st = 404
				stText = "Not Found"
				wantSubframeErrs++
			}
			emitJSON("Network.responseReceived", map[string]any{
				"requestId": fmt.Sprintf("req-child-%d", i),
				"frameId":   fmt.Sprintf("F_CHILD_%d", i),
				"loaderId":  fmt.Sprintf("L_CHILD_%d", i),
				"type":      "Document",
				"response": map[string]any{
					"url":        fmt.Sprintf("http://127.0.0.1:5173/sample?item=%d", i),
					"status":     st,
					"statusText": stText,
				},
			})
		}

		_, _, netErrs, _, lastStatus := m.telemetryCounts()
		if lastStatus != 200 {
			t.Fatalf("expected main status 200 after 100 subframes, got %d", lastStatus)
		}
		if netErrs != wantSubframeErrs {
			t.Fatalf("expected %d subframe HTTP errors, got %d", wantSubframeErrs, netErrs)
		}
		m.teleMu.Lock()
		mainCount := len(m.mainDocResponses)
		m.teleMu.Unlock()
		if mainCount != 1 {
			t.Fatalf("expected mainDocResponses len=1 (subframes isolated), got %d", mainCount)
		}

		// Subsequent top-level client redirect to 404 followed by 100 OK subframes.
		emitJSON("Network.responseReceived", map[string]any{
			"requestId": "req-main-404",
			"frameId":   "F_MAIN",
			"loaderId":  "L_MAIN_404",
			"type":      "Document",
			"response": map[string]any{
				"url":        "http://127.0.0.1:5173/missing",
				"status":     404,
				"statusText": "Not Found",
			},
		})
		emitJSON("Page.frameNavigated", map[string]any{
			"frame": map[string]any{
				"id":       "F_MAIN",
				"parentId": "",
				"loaderId": "L_MAIN_404",
				"url":      "http://127.0.0.1:5173/missing",
			},
		})
		for i := 0; i < 100; i++ {
			emitJSON("Network.responseReceived", map[string]any{
				"requestId": fmt.Sprintf("req-child2-%d", i),
				"frameId":   fmt.Sprintf("F_CHILD2_%d", i),
				"loaderId":  fmt.Sprintf("L_CHILD2_%d", i),
				"type":      "Document",
				"response": map[string]any{
					"url":        fmt.Sprintf("http://127.0.0.1:5173/sample?b=%d", i),
					"status":     200,
					"statusText": "OK",
				},
			})
		}
		_, _, netErrs2, _, lastStatus2 := m.telemetryCounts()
		if lastStatus2 != 404 || netErrs2 != wantSubframeErrs+1 {
			t.Fatalf("expected main status 404 & netErrs %d after 100 subframes, got status=%d netErrs=%d", wantSubframeErrs+1, lastStatus2, netErrs2)
		}
		m.teleMu.Lock()
		mainCount2 := len(m.mainDocResponses)
		m.teleMu.Unlock()
		if mainCount2 != 2 {
			t.Fatalf("expected mainDocResponses len=2, got %d", mainCount2)
		}

		// Starting a new top-level navigation must clear prior confirmed status until new loader responds.
		m.setNavigationTarget("F_MAIN", "L_MAIN_PENDING")
		if _, _, _, _, st := m.telemetryCounts(); st != 0 {
			t.Fatalf("expected stale status cleared to 0 on pending navigation, got %d", st)
		}
		emitJSON("Network.responseReceived", map[string]any{
			"requestId": "req-main-pending",
			"frameId":   "F_MAIN",
			"loaderId":  "L_MAIN_PENDING",
			"type":      "Document",
			"response": map[string]any{
				"url":        "http://127.0.0.1:5173/next",
				"status":     200,
				"statusText": "OK",
			},
		})
		if _, _, _, _, st := m.telemetryCounts(); st != 200 {
			t.Fatalf("expected new loader status 200 after response, got %d", st)
		}
	})

	t.Run("EmptyMainFrameIDFallbackPreservesFirstDocAcross100Subframes", func(t *testing.T) {
		m := NewManager(session.NewPaths(t.TempDir()), nil, nil)
		m.resetTelemetry()

		emitJSON := func(method string, payload any) {
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			m.handleOrderedCDPEvent(method, "sess1", raw)
		}

		emitJSON("Network.responseReceived", map[string]any{
			"requestId": "req-first",
			"frameId":   "F_MAIN",
			"loaderId":  "L_MAIN_1",
			"type":      "Document",
			"response": map[string]any{
				"url":        "http://127.0.0.1:5173/",
				"status":     200,
				"statusText": "OK",
			},
		})
		for i := 0; i < 100; i++ {
			emitJSON("Network.responseReceived", map[string]any{
				"requestId": fmt.Sprintf("req-sub-%d", i),
				"frameId":   fmt.Sprintf("F_CHILD_%d", i),
				"loaderId":  fmt.Sprintf("L_CHILD_%d", i),
				"type":      "Document",
				"response": map[string]any{
					"url":        fmt.Sprintf("http://127.0.0.1:5173/sub/%d", i),
					"status":     404,
					"statusText": "Not Found",
				},
			})
		}

		m.setNavigationTarget("F_MAIN", "L_MAIN_1")
		_, _, netErrs, _, lastStatus := m.telemetryCounts()
		if lastStatus != 200 || netErrs != 100 {
			t.Fatalf("expected fallback main status 200 and 100 subframe errors, got status=%d netErrs=%d", lastStatus, netErrs)
		}
	})

	t.Run("SameDocumentFragmentPreservesCommittedStatus", func(t *testing.T) {
		for _, wantCode := range []int{200, 404} {
			m := NewManager(session.NewPaths(t.TempDir()), nil, nil)
			m.setMainFrameID("F_MAIN")
			m.resetTelemetry()
			m.setNavigationTarget("F_MAIN", "L_DOC")
			raw, err := json.Marshal(map[string]any{
				"requestId": "req-doc",
				"frameId":   "F_MAIN",
				"loaderId":  "L_DOC",
				"type":      "Document",
				"response": map[string]any{
					"url":        "http://127.0.0.1:5173/gallery?items=0",
					"status":     wantCode,
					"statusText": http.StatusText(wantCode),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			m.handleOrderedCDPEvent("Network.responseReceived", "sess1", raw)
			m.recordMainDocBaseHash(hashURLWithoutFragment("http://127.0.0.1:5173/gallery?items=0"))

			snapFrame, snapLoader, snapStatus, snapHash, hasSnap := m.snapshotCommittedMainDoc()
			if !hasSnap || snapStatus != wantCode || snapHash != hashURLWithoutFragment("http://127.0.0.1:5173/gallery?items=0#index") {
				t.Fatalf("snapshot mismatch for %d: frame=%q loader=%q status=%d has=%v", wantCode, snapFrame, snapLoader, snapStatus, hasSnap)
			}

			m.resetTelemetry()
			m.restoreCommittedMainDoc(snapFrame, snapLoader, snapStatus, snapHash)
			if _, _, _, _, got := m.telemetryCounts(); got != wantCode {
				t.Fatalf("expected restored fragment status %d, got %d", wantCode, got)
			}

			// New navigation must overwrite restored status to 0 until response arrives.
			m.setNavigationTarget("F_MAIN", "L_NEXT")
			if _, _, _, _, got := m.telemetryCounts(); got != 0 {
				t.Fatalf("expected 0 on new navigation after fragment restore, got %d", got)
			}
		}
	})

	if _, _, ok := LocateSystemBrowser(); !ok {
		t.Logf("system Edge/Chrome absent; skipping live headless DBG-F023 check")
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/child", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Query().Get("missing") == "yes" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, `<title>Help</title><p>Subframe</p>`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Query().Get("main") == "missing" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, `<!doctype html><title>Design review</title><h1>Main</h1>`)
		if child := r.URL.Query().Get("child"); child != "" {
			_, _ = io.WriteString(w, fmt.Sprintf(`<iframe src="/child?missing=%s"></iframe>`, child))
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	paths := session.NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(paths, session.NewConfigStore(paths), nil)
	defer mgr.Close()

	if _, err := mgr.SetMode(ModeLocalPreview, srv.URL); err != nil {
		t.Fatalf("SetMode: %v", err)
	}

	cases := []struct {
		name        string
		path        string
		wantStatus  int
		wantErrs    int
		wantURLSub  string
		forbidSub   string
	}{
		{"plain200", "/", 200, 0, "", ""},
		{"frame404", "/?child=yes", 200, 1, "/child?missing=yes", ""},
		{"plain404", "/?main=missing", 404, 1, "/?main=missing", ""},
		{"frame200", "/?main=missing&child=no", 404, 1, "/?main=missing&child=no", "/child?missing=no"},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opened, err := mgr.Open(ctx, srv.URL+tc.path, ViewportDesktop)
			if err != nil {
				t.Fatalf("Open(%s): %v", tc.path, err)
			}
			if opened.StatusCode != tc.wantStatus {
				t.Fatalf("DBG-F023 mismatch for %s: want StatusCode=%d, got %d (%+v)", tc.path, tc.wantStatus, opened.StatusCode, opened)
			}
			netlog, err := mgr.ConsoleAndNetwork(ctx)
			if err != nil {
				t.Fatalf("ConsoleAndNetwork(%s): %v", tc.path, err)
			}
			if netlog.NetworkErrs != tc.wantErrs {
				t.Fatalf("expected NetworkErrs=%d for %s, got %d\n%s", tc.wantErrs, tc.path, netlog.NetworkErrs, netlog.Text)
			}
			if tc.wantURLSub != "" && !strings.Contains(netlog.Text, tc.wantURLSub) {
				t.Fatalf("expected failed URL %q in ConsoleAndNetwork:\n%s", tc.wantURLSub, netlog.Text)
			}
			if tc.forbidSub != "" && strings.Contains(netlog.Text, tc.forbidSub) {
				t.Fatalf("unexpected non-failing URL %q in ConsoleAndNetwork:\n%s", tc.forbidSub, netlog.Text)
			}
		})
	}
}

func TestScreenshotURLSanitizationPresetHeadersAndCaptureEpoch(t *testing.T) {
	if _, _, ok := LocateSystemBrowser(); !ok {
		t.Skip("system Edge/Chrome not detected on host")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1"><title>Preset Check</title><body style="background:#477766"><h1>Preview</h1></body>`)
	}))
	defer srv.Close()

	paths := session.NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(paths, session.NewConfigStore(paths), nil)
	defer mgr.Close()

	stMode, err := mgr.SetMode(ModeLocalPreview, srv.URL)
	if err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	if stMode.CaptureEpoch == 0 {
		t.Fatalf("expected non-zero CaptureEpoch after SetMode, got %+v", stMode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rawURL := srv.URL + "/preview?key=SYNTHETIC_DEMO_KEY_AUDIT12&tab=design&sk=sk-synthetic0000000000000000&gh=ghp_synthetic000000000000000000000000"
	if _, err := mgr.Open(ctx, rawURL, ViewportDesktop); err != nil {
		t.Fatalf("Open: %v", err)
	}

	presets := []struct {
		preset ViewportPreset
		wantW  int
		wantH  int
	}{
		{ViewportDesktop, 1280, 800},
		{ViewportTablet, 768, 1024},
		{ViewportMobile, 390, 844},
	}

	var capIDs []string
	for _, p := range presets {
		shot, err := mgr.Screenshot(ctx, p.preset)
		if err != nil {
			t.Fatalf("Screenshot(%s): %v", p.preset, err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(shot.Data))
		if err != nil {
			t.Fatalf("DecodeConfig(%s): %v", p.preset, err)
		}
		if cfg.Width != p.wantW || cfg.Height != p.wantH || shot.Width != p.wantW || shot.Height != p.wantH {
			t.Fatalf("preset %s mismatch: decoded=%dx%d shot=%dx%d want=%dx%d", p.preset, cfg.Width, cfg.Height, shot.Width, shot.Height, p.wantW, p.wantH)
		}
		if cfg.Width > MaxViewportWidth || cfg.Height > MaxViewportHeight || cfg.Width*cfg.Height > MaxScreenshotPixels || len(shot.Data) > MaxScreenshotBytes {
			t.Fatalf("preset %s violated pixel/byte bounds: %dx%d %d bytes", p.preset, cfg.Width, cfg.Height, len(shot.Data))
		}
		for _, leaked := range []string{"SYNTHETIC_DEMO_KEY_AUDIT12", "sk-synthetic0000000000000000", "ghp_synthetic000000000000000000000000"} {
			if strings.Contains(shot.URL, leaked) {
				t.Fatalf("SEC-F016 leak in ScreenshotResult.URL (%s): %q", leaked, shot.URL)
			}
		}
		if !strings.HasPrefix(shot.URL, srv.URL+"/preview") || !strings.Contains(shot.URL, "tab=design") || !strings.Contains(shot.URL, "[REDACTED]") {
			t.Fatalf("expected sanitized ScreenshotResult.URL with safe origin/path, got %q", shot.URL)
		}
		prev := mgr.GetCapturePreview(shot.CaptureID)
		for _, leaked := range []string{"SYNTHETIC_DEMO_KEY_AUDIT12", "sk-synthetic0000000000000000", "ghp_synthetic000000000000000000000000"} {
			if strings.Contains(prev.URL, leaked) {
				t.Fatalf("SEC-F016 leak in CapturePreview.URL (%s): %q", leaked, prev.URL)
			}
		}
		capIDs = append(capIDs, shot.CaptureID)
	}

	offSt := mgr.Disconnect()
	if offSt.CaptureEpoch <= stMode.CaptureEpoch {
		t.Fatalf("expected CaptureEpoch increment on Disconnect: before=%d after=%d", stMode.CaptureEpoch, offSt.CaptureEpoch)
	}
	for _, id := range capIDs {
		prev := mgr.GetCapturePreview(id)
		if !prev.Expired || prev.DataURI != "" {
			t.Fatalf("expected capture %s expired after Disconnect, got %+v", id, prev)
		}
	}
	reSet, err := mgr.SetMode(ModeLocalPreview, srv.URL)
	if err != nil || reSet.CaptureEpoch <= offSt.CaptureEpoch {
		t.Fatalf("expected CaptureEpoch increment on SetMode: prev=%d after=%d err=%v", offSt.CaptureEpoch, reSet.CaptureEpoch, err)
	}
}

func TestTopLevelDocumentStatusSurvives63And64SubframesAndRedirects(t *testing.T) {
	if _, _, ok := LocateSystemBrowser(); !ok {
		t.Skip("system Edge/Chrome not detected on host")
	}

	var tiles, documents atomic.Int32
	var tokenSeq atomic.Int64
	var readyMu sync.Mutex
	readyChans := map[string]chan struct{}{}
	getReadyChan := func(tok string) chan struct{} {
		readyMu.Lock()
		defer readyMu.Unlock()
		ch, ok := readyChans[tok]
		if !ok {
			ch = make(chan struct{}, 1)
			readyChans[tok] = ch
		}
		return ch
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/sample", func(w http.ResponseWriter, r *http.Request) {
		tiles.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Query().Get("missing") == "yes" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, "<p>Component preview</p>")
	})
	mux.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
		tok := r.URL.Query().Get("token")
		ch := getReadyChan(tok)
		select {
		case ch <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/illustration.svg", func(w http.ResponseWriter, r *http.Request) {
		tok := r.URL.Query().Get("token")
		ch := getReadyChan(tok)
		select {
		case <-ch:
		case <-r.Context().Done():
			return
		case <-time.After(10 * time.Second):
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"/>`)
	})
	mux.HandleFunc("/gallery", func(w http.ResponseWriter, r *http.Request) {
		documents.Add(1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		n, _ := strconv.Atoi(r.URL.Query().Get("items"))
		childMissing := r.URL.Query().Get("childMissing") == "yes"
		if r.URL.Query().Get("page") == "missing" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, "<title>Gallery</title><h1 id='index'>Preview index</h1>")
		if n > 0 {
			tok := strconv.FormatInt(tokenSeq.Add(1), 10)
			_, _ = io.WriteString(w, fmt.Sprintf(`<img src="/illustration.svg?token=%s&n=%d"><div id="examples"></div>
<script>
const examples = document.querySelector('#examples');
const failFirst = %t;
const token = %q;
async function renderAll() {
  for (let i = 0; i < %d; i++) {
    const frame = document.createElement('iframe');
    await new Promise((resolve) => {
      frame.onload = resolve;
      frame.onerror = resolve;
      frame.src = '/sample?item=' + i + (failFirst && i === 0 ? '&missing=yes' : '');
      examples.appendChild(frame);
    });
  }
  await fetch('/ready?token=' + token);
}
renderAll();
</script>`, tok, n, childMissing, tok, n))
		}
	})
	mux.HandleFunc("/go", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/gallery?items=1&page=missing", http.StatusFound)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	paths := session.NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(paths, session.NewConfigStore(paths), nil)
	defer mgr.Close()
	if _, err := mgr.SetMode(ModeLocalPreview, srv.URL); err != nil {
		t.Fatalf("SetMode: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	for _, tc := range []struct {
		name       string
		route      string
		wantHTTP   int
		wantChilds int
		wantErrs   int
		wantSubURL string
	}{
		{"redirect_302_to_404", "/go", 404, 1, 1, "/gallery?items=1&page=missing"},
		{"63_previews_main_200", "/gallery?items=63", 200, 63, 0, ""},
		{"64_previews_main_200", "/gallery?items=64", 200, 64, 0, ""},
		{"64_previews_main_404", "/gallery?items=64&page=missing", 404, 64, 1, "/gallery?items=64&page=missing"},
		{"64_previews_main_200_with_subframe_404", "/gallery?items=64&childMissing=yes", 200, 64, 1, "/sample?item=0&missing=yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tiles.Load()
			opened, err := mgr.Open(ctx, srv.URL+tc.route, ViewportDesktop)
			if err != nil {
				t.Fatalf("Open(%s): %v", tc.route, err)
			}
			gotChilds := int(tiles.Load() - before)
			if gotChilds != tc.wantChilds || opened.Title != "Gallery" {
				t.Fatalf("gallery fixture mismatch for %s: children=%d (want %d), title=%q", tc.route, gotChilds, tc.wantChilds, opened.Title)
			}
			if opened.StatusCode != tc.wantHTTP {
				t.Fatalf("top-level status mismatch for %s: got %d, want %d (%s)", tc.route, opened.StatusCode, tc.wantHTTP, opened.Summary)
			}
			netlog, err := mgr.ConsoleAndNetwork(ctx)
			if err != nil {
				t.Fatalf("ConsoleAndNetwork(%s): %v", tc.route, err)
			}
			if netlog.NetworkErrs != tc.wantErrs {
				t.Fatalf("networkErrs mismatch for %s: got %d, want %d\n%s", tc.route, netlog.NetworkErrs, tc.wantErrs, netlog.Text)
			}
			if tc.wantSubURL != "" && !strings.Contains(netlog.Text, tc.wantSubURL) {
				t.Fatalf("expected URL %q in ConsoleAndNetwork for %s:\n%s", tc.wantSubURL, tc.route, netlog.Text)
			}
		})
	}

	t.Run("same_document_fragment", func(t *testing.T) {
		plain, err := mgr.Open(ctx, srv.URL+"/gallery?items=0", ViewportDesktop)
		if err != nil {
			t.Fatalf("Open plain: %v", err)
		}
		if plain.StatusCode != 200 {
			t.Fatalf("expected plain status 200, got %d", plain.StatusCode)
		}
		docsBefore := documents.Load()
		anchor, err := mgr.Open(ctx, srv.URL+"/gallery?items=0#index", ViewportDesktop)
		if err != nil {
			t.Fatalf("Open fragment: %v", err)
		}
		if extraReqs := documents.Load() - docsBefore; extraReqs != 0 {
			t.Fatalf("expected 0 extra document HTTP requests for fragment nav, got %d", extraReqs)
		}
		if !strings.HasSuffix(anchor.URL, "#index") {
			t.Fatalf("expected fragment URL suffix #index, got %q", anchor.URL)
		}
		if anchor.StatusCode != 200 {
			t.Fatalf("expected fragment status 200 preserved from committed document, got %d (%s)", anchor.StatusCode, anchor.Summary)
		}
	})
}

func TestCDPClientDecoupledWorkerPoolBurstAndOverflow(t *testing.T) {
	for _, burst := range []int{1, 16, 17, 48} {
		t.Run(fmt.Sprintf("burst_%d", burst), func(t *testing.T) {
			var acks atomic.Int32
			ready := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()
				ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				defer cancel()

				select {
				case <-ready:
				case <-ctx.Done():
					return
				}

				var writeMu sync.Mutex
				// Burst all Fetch.requestPaused events before replying to any RPC.
				for i := 0; i < burst; i++ {
					msg, _ := json.Marshal(map[string]any{
						"method": "Fetch.requestPaused",
						"params": map[string]any{"requestId": fmt.Sprintf("req-%d", i)},
					})
					writeMu.Lock()
					werr := conn.Write(ctx, websocket.MessageText, msg)
					writeMu.Unlock()
					if werr != nil {
						return
					}
				}

				for i := 0; i < burst; i++ {
					_, raw, rerr := conn.Read(ctx)
					if rerr != nil {
						return
					}
					var req struct {
						ID int64 `json:"id"`
					}
					if err := json.Unmarshal(raw, &req); err != nil || req.ID == 0 {
						continue
					}
					acks.Add(1)
					rep, _ := json.Marshal(map[string]any{
						"id":     req.ID,
						"result": map[string]any{},
					})
					writeMu.Lock()
					werr := conn.Write(ctx, websocket.MessageText, rep)
					writeMu.Unlock()
					if werr != nil {
						return
					}
				}
				<-ctx.Done()
			}))
			defer srv.Close()

			wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cdp, err := dialCDP(ctx, wsURL)
			if err != nil {
				t.Fatalf("dialCDP: %v", err)
			}
			defer cdp.Close()

			var handled atomic.Int32
			doneCh := make(chan struct{})
			cdp.SetEventHandlers(nil, func(method, sessionID string, params json.RawMessage) {
				if method != "Fetch.requestPaused" {
					return
				}
				if callErr := cdp.Call(ctx, sessionID, "Fetch.continueRequest", map[string]any{"ok": true}, nil); callErr == nil {
					if int(handled.Add(1)) == burst {
						close(doneCh)
					}
				}
			})
			close(ready)

			select {
			case <-doneCh:
			case <-time.After(3 * time.Second):
				t.Fatalf("A15-DBG-005 deadlock/timeout on burst_%d: handled=%d acks=%d", burst, handled.Load(), acks.Load())
			}
			if int(acks.Load()) != burst || int(handled.Load()) != burst {
				t.Fatalf("expected all %d concurrent callbacks completed, handled=%d acks=%d", burst, handled.Load(), acks.Load())
			}
		})
	}

	t.Run("queue_overflow_fail_closed", func(t *testing.T) {
		ready := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()

			select {
			case <-ready:
			case <-ctx.Done():
				return
			}

			// Blast more events than workers(16) + queue(256) while workers are blocked.
			for i := 0; i < 320; i++ {
				msg, _ := json.Marshal(map[string]any{
					"method": "Fetch.requestPaused",
					"params": map[string]any{"requestId": fmt.Sprintf("flood-%d", i)},
				})
				if err := conn.Write(ctx, websocket.MessageText, msg); err != nil {
					return
				}
			}
			<-ctx.Done()
		}))
		defer srv.Close()

		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cdp, err := dialCDP(ctx, wsURL)
		if err != nil {
			t.Fatalf("dialCDP overflow: %v", err)
		}

		releaseWorkers := make(chan struct{})
		workersClosed := false
		defer func() {
			if !workersClosed {
				close(releaseWorkers)
			}
		}()
		cdp.SetEventHandlers(nil, func(method, sessionID string, params json.RawMessage) {
			<-releaseWorkers
		})
		close(ready)

		// Call must unblock with ErrCDPEventQueueOverflow (never hang or silently drop).
		callCtx, callCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer callCancel()
		err = cdp.Call(callCtx, "", "Runtime.evaluate", map[string]any{"expression": "1"}, nil)
		if !errors.Is(err, ErrCDPEventQueueOverflow) {
			t.Fatalf("A15-DBG-005 expected ErrCDPEventQueueOverflow on queue saturation, got: %v", err)
		}
		close(releaseWorkers)
		workersClosed = true
		_ = cdp.Close()
	})
}
