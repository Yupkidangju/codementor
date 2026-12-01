package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"codementor/internal/advisor"
	"codementor/internal/browser"
	"codementor/internal/llm"
	"codementor/internal/llm/providers"
	"codementor/internal/search"
	"codementor/internal/secret"
	"codementor/internal/session"
)

func TestBrowserServiceUIOnlyLifecycleConfigAndSharedLocator(t *testing.T) {
	// 1. UI-only invariant: BrowserService & ExportService methods must NEVER appear in LLM tools.
	allSearchCaps := search.SearchCapabilities{
		EngineID:               search.EngineExa,
		DisplayName:            "Exa",
		SupportsContentExtract: true,
	}
	tools := advisor.AdvisorToolDefsWithOptions(advisor.AdvisorToolOptions{
		EnableHandoff:       true,
		SearchCaps:          &allSearchCaps,
		EnableSkillRead:     true,
		EnableSkillProposal: true,
		BrowserMode:         browser.ModeLocalPreview,
		BrowserVision:       true,
	})
	seenNames := make(map[string]bool, len(tools))
	for _, td := range tools {
		seenNames[td.Name] = true
		lower := strings.ToLower(td.Name)
		if strings.Contains(lower, "set_mode") ||
			strings.Contains(lower, "disconnect") ||
			strings.Contains(lower, "save_browser") ||
			strings.Contains(lower, "capture_preview") ||
			strings.Contains(lower, "test_local") ||
			strings.Contains(lower, "export") {
			t.Fatalf("security violation: UI-only method name leaked into advisor tool schema: %q", td.Name)
		}
	}
	for _, required := range []string{"browser_open", "browser_snapshot", "browser_screenshot", "browser_console_network", "browser_interact"} {
		if !seenNames[required] {
			t.Fatalf("expected browser tool %q when BrowserMode=ModeLocalPreview", required)
		}
	}

	appDir := t.TempDir()
	ws1 := t.TempDir()
	ws2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws1, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(ws2, "index.ts"), []byte("export const ok = true;\n"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown()

	statusEvents := make(chan BrowserStatusEvent, 16)
	rt.onEmit = func(name string, payload any) {
		if name == EventBrowserStatus {
			if ev, ok := payload.(BrowserStatusEvent); ok {
				statusEvents <- ev
			}
		}
	}

	// 2. Boots Fail-Closed in ModeOff.
	st, err := rt.BrowserService.GetStatus()
	if err != nil || st.Mode != browser.ModeOff || st.Connected {
		t.Fatalf("expected initial ModeOff, got %+v err=%v", st, err)
	}

	// 3. TestLocalPreview accepts loopback HTTP GET and rejects external hosts.
	previewSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><head><title>Local Preview App</title></head><body><h1>OK</h1></body></html>")
	}))
	defer previewSrv.Close()

	if _, err := rt.BrowserService.TestLocalPreview(previewSrv.URL + "/ignored/path"); err == nil {
		t.Fatalf("expected origin with non-empty path to be rejected")
	}
	probeOK, err := rt.BrowserService.TestLocalPreview(previewSrv.URL)
	if err != nil || !probeOK.Reachable || probeOK.StatusCode != 200 || probeOK.Title != "Local Preview App" {
		t.Fatalf("unexpected TestLocalPreview OK result: %+v err=%v", probeOK, err)
	}
	if _, err := rt.BrowserService.TestLocalPreview("https://example.com"); err == nil {
		t.Fatalf("expected non-loopback host to be rejected")
	}
	if _, err := rt.BrowserService.TestLocalPreview("http://169.254.169.254"); err == nil {
		t.Fatalf("expected metadata IP to be rejected")
	}

	// 4. Mutually exclusive SetMode + RecentLocalPreviews + Restart Fail-Closed check.
	st, err = rt.BrowserService.SetMode(browser.ModeLocalPreview, previewSrv.URL)
	if err != nil || st.Mode != browser.ModeLocalPreview || !st.Connected || st.ApprovedOrigin != previewSrv.URL {
		t.Fatalf("expected ModeLocalPreview active, got %+v err=%v", st, err)
	}
	cfg, err := rt.ConfigSecretService.GetConfig()
	if err != nil || len(cfg.RecentLocalPreviews) != 1 || cfg.RecentLocalPreviews[0] != previewSrv.URL {
		t.Fatalf("expected RecentLocalPreviews persisted, got %+v err=%v", cfg.RecentLocalPreviews, err)
	}

	st, err = rt.BrowserService.SetMode(browser.ModeExternalWeb, "")
	if err != nil || st.Mode != browser.ModeExternalWeb || !st.Connected || st.ApprovedOrigin != "" {
		t.Fatalf("expected clean exclusive switch to ModeExternalWeb, got %+v err=%v", st, err)
	}

	// Verify fresh Runtime instance (simulated restart) boots ModeOff.
	rtRestarted, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatalf("restarted NewRuntime: %v", err)
	}
	defer rtRestarted.Shutdown()
	stRestart, err := rtRestarted.BrowserService.GetStatus()
	if err != nil || stRestart.Mode != browser.ModeOff || stRestart.Connected || stRestart.ApprovedOrigin != "" {
		t.Fatalf("expected Fail-Closed ModeOff after restart, got %+v err=%v", stRestart, err)
	}

	// 5. GetCapturePreview returns Expired=true for missing/evicted captures.
	capPrev, err := rt.BrowserService.GetCapturePreview("cap_nonexistent")
	if err != nil || !capPrev.Expired || capPrev.DataURI != "" {
		t.Fatalf("expected Expired=true preview, got %+v err=%v", capPrev, err)
	}

	// 6. SaveBrowserConfig security validation & ExportService custom path sharing.
	if _, err := rt.BrowserService.SaveBrowserConfig(session.BrowserConfig{
		CustomBrowserPath: `\\fileserver\share\msedge.exe`,
	}); err == nil {
		t.Fatalf("expected UNC CustomBrowserPath to be rejected")
	}
	if _, err := rt.BrowserService.SaveBrowserConfig(session.BrowserConfig{
		CustomBrowserPath: filepath.Join(t.TempDir(), "powershell.exe"),
	}); err == nil {
		t.Fatalf("expected non-browser CustomBrowserPath to be rejected")
	}

	savedBrowserCfg, err := rt.BrowserService.SaveBrowserConfig(session.BrowserConfig{
		CustomBrowserPath:         "",
		DefaultViewport:           "unknown_preset",
		IdleTimeoutMinutes:        99,
		AllowArbitraryPublicHttps: true,
	})
	if err != nil {
		t.Fatalf("SaveBrowserConfig normalization: %v", err)
	}
	if savedBrowserCfg.DefaultViewport != "desktop" || savedBrowserCfg.IdleTimeoutMinutes != 30 || !savedBrowserCfg.AllowArbitraryPublicHttps {
		t.Fatalf("unexpected normalized BrowserConfig: %+v", savedBrowserCfg)
	}

	if _, sysExe, found := browser.LocateSystemBrowser(); found {
		sharedCfg, err := rt.BrowserService.SaveBrowserConfig(session.BrowserConfig{
			CustomBrowserPath:  sysExe,
			DefaultViewport:    "tablet",
			IdleTimeoutMinutes: 1,
		})
		if err != nil {
			t.Fatalf("SaveBrowserConfig valid system browser path: %v", err)
		}
		if sharedCfg.IdleTimeoutMinutes != 3 || sharedCfg.DefaultViewport != "tablet" {
			t.Fatalf("expected IdleTimeoutMinutes clamped to 3 and viewport=tablet, got %+v", sharedCfg)
		}
		expCaps, err := rt.ExportService.GetExportCapabilities()
		if err != nil || !expCaps.PDFDirectAvailable || !strings.EqualFold(expCaps.BrowserPath, sharedCfg.CustomBrowserPath) {
			t.Fatalf("expected ExportService to share CustomBrowserPath=%q, got %+v err=%v", sharedCfg.CustomBrowserPath, expCaps, err)
		}
	}

	// 7. Workspace switch & CloseWorkspace automatically disconnect active browser modes.
	if _, err := rt.WorkspaceService.OpenWorkspace(ws1); err != nil {
		t.Fatalf("OpenWorkspace(ws1): %v", err)
	}
	if _, err := rt.BrowserService.SetMode(browser.ModeLocalPreview, previewSrv.URL); err != nil {
		t.Fatalf("SetMode ModeLocalPreview: %v", err)
	}
	if _, err := rt.WorkspaceService.OpenWorkspace(ws2); err != nil {
		t.Fatalf("OpenWorkspace(ws2): %v", err)
	}
	if stAfterSwitch, _ := rt.BrowserService.GetStatus(); stAfterSwitch.Mode != browser.ModeOff {
		t.Fatalf("expected workspace switch to reset browser to ModeOff, got %+v", stAfterSwitch)
	}

	if _, err := rt.BrowserService.SetMode(browser.ModeExternalWeb, ""); err != nil {
		t.Fatalf("SetMode ModeExternalWeb: %v", err)
	}
	if err := rt.WorkspaceService.CloseWorkspace(); err != nil {
		t.Fatalf("CloseWorkspace: %v", err)
	}
	if stAfterClose, _ := rt.BrowserService.GetStatus(); stAfterClose.Mode != browser.ModeOff {
		t.Fatalf("expected CloseWorkspace to reset browser to ModeOff, got %+v", stAfterClose)
	}

	// Ensure EventBrowserStatus fired cleanly.
	select {
	case <-statusEvents:
	case <-time.After(time.Second):
		t.Fatalf("expected EventBrowserStatus notifications")
	}
}

func TestBrowserChatIntegrationSessionZeroBinaryAndRaceSafety(t *testing.T) {
	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "app.go"), []byte("package main\nfunc ui() string { return \"ok\" }\n"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown()

	wsSum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}

	previewSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>Preview</title></head><body><h1>CodeMentor Live</h1><button type="button" aria-expanded="false">More</button></body></html>`)
	}))
	defer previewSrv.Close()

	_, _, sysBrowserAvailable := browser.LocateSystemBrowser()

	var step atomic.Int32
	geminiSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
			http.NotFound(w, r)
			return
		}
		cur := step.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case cur == 1:
			_, _ = io.WriteString(w, fmt.Sprintf("data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"browser_open\",\"args\":{\"url\":%q}}}]}}]}\n\n", previewSrv.URL+"/"))
		case cur == 2 && sysBrowserAvailable:
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"browser_screenshot\",\"args\":{}}}]}}]}\n\n")
		default:
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Browser check completed.\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		}
	}))
	defer geminiSrv.Close()
	rt.StreamClient = geminiSrv.Client()

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaBrowserTestKey0001", geminiSrv.URL); err != nil {
		t.Fatalf("SetProviderAPIKey: %v", err)
	}
	cfg, err := rt.ConfigStore.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ActiveProvider = session.ProviderGemini
	cfg.ActiveModelKey = "gemini:vision-test"
	cfg.ModelProfiles["gemini:vision-test"] = session.ModelSpec{
		Provider:         session.ProviderGemini,
		ID:               "vision-test",
		DisplayName:      "Vision Test",
		InputTokenLimit:  128000,
		OutputTokenLimit: 4096,
		SupportsVision:   true,
		SupportsTools:    true,
	}
	if err := rt.ConfigStore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	browserEvents := make(chan BrowserReadEvent, 8)
	doneCh := make(chan ChatDoneEvent, 4)
	errCh := make(chan ChatErrorEvent, 4)
	var emitMu sync.Mutex
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		emitMu.Lock()
		defer emitMu.Unlock()
		switch name {
		case EventChatBrowserRead:
			if ev, ok := payload.(BrowserReadEvent); ok {
				select {
				case browserEvents <- ev:
				default:
				}
			}
		case EventChatDone:
			if ev, ok := payload.(ChatDoneEvent); ok {
				select {
				case doneCh <- ev:
				default:
				}
			}
		case EventChatError:
			if ev, ok := payload.(ChatErrorEvent); ok {
				select {
				case errCh <- ev:
				default:
				}
			}
		}
	}
	rt.appMu.Unlock()

	if _, err := rt.BrowserService.SetMode(browser.ModeLocalPreview, previewSrv.URL); err != nil {
		t.Fatalf("SetMode ModeLocalPreview: %v", err)
	}

	budgetBefore, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
		ProviderID:  session.ProviderGemini,
		ModelID:     "vision-test",
		DraftPrompt: "Inspect the preview",
	})
	if err != nil || budgetBefore.EstimatedPromptTokens == 0 {
		t.Fatalf("unexpected EstimateTurnBudget with browser enabled: %+v err=%v", budgetBefore, err)
	}

	sess, err := rt.ChatService.CreateSession(wsSum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:  sess.SessionID,
		ProviderID: session.ProviderGemini,
		ModelID:    "vision-test",
		Prompt:     "Inspect local preview",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	waitTimeout := 15 * time.Second
	if sysBrowserAvailable {
		waitTimeout = 40 * time.Second
	}
	select {
	case <-doneCh:
	case ev := <-errCh:
		t.Fatalf("unexpected ChatErrorEvent: %+v", ev)
	case <-time.After(waitTimeout):
		t.Fatalf("timeout waiting for browser turn completion")
	}

	select {
	case <-browserEvents:
	default:
		t.Fatalf("expected EventChatBrowserRead to fire")
	}

	reloaded, err := rt.ChatService.LoadSession(wsSum.WorkspaceHash, sess.SessionID)
	if err != nil || len(reloaded.Messages) < 2 {
		t.Fatalf("unexpected reloaded session: %+v err=%v", reloaded, err)
	}
	lastMsg := reloaded.Messages[len(reloaded.Messages)-1]
	if len(lastMsg.BrowserReads) == 0 {
		t.Fatalf("expected BrowserReads persisted in session message")
	}

	// Session JSON on disk MUST contain zero image binaries or data:image URIs.
	rawSessionBytes, err := os.ReadFile(filepath.Join(rt.Paths.SessionsDir, wsSum.WorkspaceHash, sess.SessionID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	rawSessionStr := string(rawSessionBytes)
	if strings.Contains(rawSessionStr, "data:image/") || strings.Contains(rawSessionStr, "iVBOR") {
		t.Fatalf("security/storage violation: image data leaked into persisted session JSON")
	}

	if sysBrowserAvailable {
		foundCapID := ""
		for _, br := range lastMsg.BrowserReads {
			if br.CaptureID != "" {
				foundCapID = br.CaptureID
				break
			}
		}
		if foundCapID == "" {
			t.Fatalf("expected CaptureID on browser_screenshot read record when Edge/Chrome is available, got %+v", lastMsg.BrowserReads)
		}
		prev, err := rt.BrowserService.GetCapturePreview(foundCapID)
		if err != nil || prev.Expired || !strings.HasPrefix(prev.DataURI, "data:image/") {
			t.Fatalf("expected live in-memory CapturePreview, got %+v err=%v", prev, err)
		}
		_, _ = rt.BrowserService.Disconnect()
		prevAfterDisc, _ := rt.BrowserService.GetCapturePreview(foundCapID)
		if !prevAfterDisc.Expired || prevAfterDisc.DataURI != "" {
			t.Fatalf("expected CapturePreview expired after Disconnect, got %+v", prevAfterDisc)
		}
	}

	// Concurrent SendMessage + SetMode / Disconnect / GetStatus / GetCapturePreview stress test (-race gate).
	step.Store(100) // immediate STOP responses for fast concurrent turn cycles
	if _, err := rt.BrowserService.SetMode(browser.ModeLocalPreview, previewSrv.URL); err != nil {
		t.Fatal(err)
	}
	sess2, err := rt.ChatService.CreateSession(wsSum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_, _ = rt.BrowserService.GetStatus()
			_, _ = rt.BrowserService.GetCapturePreview("cap_race_probe")
			if i%2 == 0 {
				_, _ = rt.BrowserService.SetMode(browser.ModeExternalWeb, "")
			} else {
				_, _ = rt.BrowserService.SetMode(browser.ModeLocalPreview, previewSrv.URL)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 6; i++ {
			_, _ = rt.BrowserService.Disconnect()
			time.Sleep(5 * time.Millisecond)
		}
	}()
	go func() {
		defer wg.Done()
		if _, serr := rt.ChatService.SendMessage(SendMessageRequest{
			SessionID:  sess2.SessionID,
			ProviderID: session.ProviderGemini,
			ModelID:    "vision-test",
			Prompt:     "Concurrent status turn",
		}); serr != nil {
			t.Errorf("concurrent SendMessage failed: %v", serr)
			return
		}
		select {
		case <-doneCh:
		case ev := <-errCh:
			t.Errorf("concurrent ChatErrorEvent: %+v", ev)
		case <-time.After(10 * time.Second):
			t.Errorf("timeout waiting for concurrent turn")
		}
	}()
	wg.Wait()
}

func TestBrowserScreenshotURLSanitizedInEventsAndSessionJSON(t *testing.T) {
	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "app.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown()

	wsSum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}

	previewSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>Preview</title></head><body><h1>Preview</h1></body></html>`)
	}))
	defer previewSrv.Close()

	_, _, sysBrowserAvailable := browser.LocateSystemBrowser()
	secretURL := previewSrv.URL + "/preview?key=SYNTHETIC_KEY_AUDIT12&tok=sk-synthetic1234567890abcdef&tab=overview"

	var step atomic.Int32
	geminiSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
			http.NotFound(w, r)
			return
		}
		cur := step.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case cur == 1:
			_, _ = io.WriteString(w, fmt.Sprintf("data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"browser_open\",\"args\":{\"url\":%q}}}]}}]}\n\n", secretURL))
		case cur == 2 && sysBrowserAvailable:
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"browser_screenshot\",\"args\":{}}}]}}]}\n\n")
		default:
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Done.\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		}
	}))
	defer geminiSrv.Close()
	rt.StreamClient = geminiSrv.Client()

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaBrowserTestKey0002", geminiSrv.URL); err != nil {
		t.Fatalf("SetProviderAPIKey: %v", err)
	}
	cfg, err := rt.ConfigStore.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ActiveProvider = session.ProviderGemini
	cfg.ActiveModelKey = "gemini:vision-test"
	cfg.ModelProfiles["gemini:vision-test"] = session.ModelSpec{
		Provider:         session.ProviderGemini,
		ID:               "vision-test",
		DisplayName:      "Vision Test",
		InputTokenLimit:  128000,
		OutputTokenLimit: 4096,
		SupportsVision:   true,
		SupportsTools:    true,
	}
	if err := rt.ConfigStore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var emittedReads []session.BrowserReadRecord
	doneCh := make(chan ChatDoneEvent, 2)
	errCh := make(chan ChatErrorEvent, 2)
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		mu.Lock()
		defer mu.Unlock()
		switch name {
		case EventChatBrowserRead:
			if ev, ok := payload.(BrowserReadEvent); ok {
				emittedReads = append(emittedReads, ev.Record)
			}
		case EventChatDone:
			if ev, ok := payload.(ChatDoneEvent); ok {
				select {
				case doneCh <- ev:
				default:
				}
			}
		case EventChatError:
			if ev, ok := payload.(ChatErrorEvent); ok {
				select {
				case errCh <- ev:
				default:
				}
			}
		}
	}
	rt.appMu.Unlock()

	stMode, err := rt.BrowserService.SetMode(browser.ModeLocalPreview, previewSrv.URL)
	if err != nil {
		t.Fatalf("SetMode ModeLocalPreview: %v", err)
	}
	if stMode.CaptureEpoch == 0 {
		t.Fatalf("expected non-zero CaptureEpoch after SetMode, got %+v", stMode)
	}
	// SaveBrowserConfig must not advance CaptureEpoch while connected.
	if _, err := rt.BrowserService.SaveBrowserConfig(cfg.Browser); err != nil {
		t.Fatalf("SaveBrowserConfig: %v", err)
	}
	if stAfterSave, _ := rt.BrowserService.GetStatus(); stAfterSave.CaptureEpoch != stMode.CaptureEpoch {
		t.Fatalf("SaveBrowserConfig unexpectedly bumped CaptureEpoch from %d to %d", stMode.CaptureEpoch, stAfterSave.CaptureEpoch)
	}

	sess, err := rt.ChatService.CreateSession(wsSum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:  sess.SessionID,
		ProviderID: session.ProviderGemini,
		ModelID:    "vision-test",
		Prompt:     "Inspect and capture",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	timeout := 15 * time.Second
	if sysBrowserAvailable {
		timeout = 40 * time.Second
	}
	select {
	case <-doneCh:
	case ev := <-errCh:
		t.Fatalf("unexpected ChatErrorEvent: %+v", ev)
	case <-time.After(timeout):
		t.Fatalf("timeout waiting for turn completion")
	}

	mu.Lock()
	readsCopy := append([]session.BrowserReadRecord(nil), emittedReads...)
	mu.Unlock()
	if len(readsCopy) == 0 {
		t.Fatalf("expected emitted EventChatBrowserRead records")
	}
	for _, r := range readsCopy {
		if strings.Contains(r.URL, "SYNTHETIC_KEY_AUDIT12") || strings.Contains(r.URL, "sk-synthetic1234567890abcdef") {
			t.Fatalf("SEC-F016 breach in emitted BrowserReadEvent URL: %q", r.URL)
		}
		if !strings.HasPrefix(r.URL, previewSrv.URL+"/preview") || !strings.Contains(r.URL, "tab=overview") || !strings.Contains(r.URL, "[REDACTED]") {
			t.Fatalf("expected sanitized emitted URL preserving safe origin/path/param, got %q", r.URL)
		}
	}

	rawSessionBytes, err := os.ReadFile(filepath.Join(rt.Paths.SessionsDir, wsSum.WorkspaceHash, sess.SessionID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	rawSessionStr := string(rawSessionBytes)
	for _, leaked := range []string{"SYNTHETIC_KEY_AUDIT12", "sk-synthetic1234567890abcdef", "data:image/", "iVBOR"} {
		if strings.Contains(rawSessionStr, leaked) {
			t.Fatalf("security/storage breach: %q leaked into session JSON", leaked)
		}
	}
	if !strings.Contains(rawSessionStr, previewSrv.URL+"/preview") || !strings.Contains(rawSessionStr, "tab=overview") || !strings.Contains(rawSessionStr, "[REDACTED]") {
		t.Fatalf("expected redacted URL with preserved origin/path in session JSON:\n%s", rawSessionStr)
	}

	stDisc, err := rt.BrowserService.Disconnect()
	if err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
	if stDisc.CaptureEpoch <= stMode.CaptureEpoch {
		t.Fatalf("expected CaptureEpoch to increment on Disconnect (before=%d after=%d)", stMode.CaptureEpoch, stDisc.CaptureEpoch)
	}
}

type geminiTestProtector struct{}

func (geminiTestProtector) Protect(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func (geminiTestProtector) Unprotect(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }

func TestAllAdvisorToolSchemasValidForGeminiPayload(t *testing.T) {
	allTools := advisor.AdvisorToolDefsWithOptions(advisor.AdvisorToolOptions{
		EnableHandoff: true,
		SearchCaps: &search.SearchCapabilities{
			EngineID:               search.EngineExa,
			DisplayName:            "Exa",
			SupportsTimeRange:      true,
			SupportsDomainFilter:   true,
			SupportsCategories:     true,
			SupportedCategories:    []string{"code"},
			SupportsSearchDepth:    true,
			SupportsVerticals:      true,
			SupportedVerticals:     []string{"docs"},
			SupportsLocale:         true,
			SupportsContentExtract: true,
		},
		EnableSkillRead:     true,
		EnableSkillProposal: true,
		BrowserMode:         browser.ModeLocalPreview,
		BrowserVision:       true,
	})
	if len(allTools) == 0 {
		t.Fatal("expected non-empty tool list")
	}

	var capturedBody []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error
		capturedBody, err = io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"ok\"}]}}]}\n\n")
	}))
	defer srv.Close()

	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), geminiTestProtector{})
	if _, err := vault.SetKey(session.ProviderGemini, []byte("AIzaTestSchemaKey123456"), srv.URL); err != nil {
		t.Fatal(err)
	}

	prov := &providers.GeminiProvider{
		BaseURL:    srv.URL,
		Vault:      vault,
		HTTPClient: srv.Client(),
	}
	if _, err := prov.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:  "gemini-2.5-pro",
		Messages: []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "Summarize workspace"}}}},
		Tools:    allTools,
	}, llm.StreamCallbacks{}); err != nil {
		t.Fatalf("Gemini StreamChat: %v", err)
	}

	var payload struct {
		Tools []struct {
			FunctionDeclarations []map[string]any `json:"functionDeclarations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(capturedBody, &payload); err != nil {
		t.Fatalf("decode Gemini wire payload: %v", err)
	}
	if len(payload.Tools) != 1 || len(payload.Tools[0].FunctionDeclarations) != len(allTools) {
		t.Fatalf("unexpected functionDeclarations count: got %+v, want %d", payload.Tools, len(allTools))
	}

	disallowed := map[string]bool{
		"additionalProperties": true,
		"$schema":              true,
		"$defs":                true,
		"$ref":                 true,
		"default":              true,
		"const":                true,
		"examples":             true,
		"oneOf":                true,
		"allOf":                true,
		"not":                  true,
		"patternProperties":    true,
	}

	var walkSchema func(path string, node map[string]any)
	walkSchema = func(path string, node map[string]any) {
		for k, v := range node {
			if disallowed[k] {
				t.Fatalf("disallowed Gemini schema key %q at %s", k, path)
			}
			switch k {
			case "properties":
				props, ok := v.(map[string]any)
				if !ok {
					t.Fatalf("non-map properties at %s: %T", path, v)
				}
				for pk, pv := range props {
					child, ok := pv.(map[string]any)
					if !ok {
						t.Fatalf("non-map property %s.%s: %T", path, pk, pv)
					}
					walkSchema(path+".properties."+pk, child)
				}
			case "items":
				child, ok := v.(map[string]any)
				if !ok {
					t.Fatalf("non-map items at %s: %T", path, v)
				}
				walkSchema(path+".items", child)
			case "anyOf":
				arr, ok := v.([]any)
				if !ok {
					t.Fatalf("non-array anyOf at %s: %T", path, v)
				}
				for idx, elem := range arr {
					child, ok := elem.(map[string]any)
					if !ok {
						t.Fatalf("non-map anyOf[%d] at %s", idx, path)
					}
					walkSchema(fmt.Sprintf("%s.anyOf[%d]", path, idx), child)
				}
			}
		}
		if typ, _ := node["type"].(string); strings.EqualFold(typ, "object") {
			props, _ := node["properties"].(map[string]any)
			if len(props) == 0 {
				t.Fatalf("Gemini forbids OBJECT schema with empty/missing properties at %s: %+v", path, node)
			}
		}
	}

	seen := map[string]map[string]any{}
	for _, decl := range payload.Tools[0].FunctionDeclarations {
		name, _ := decl["name"].(string)
		seen[name] = decl
		if paramsRaw, hasParams := decl["parameters"]; hasParams {
			params, ok := paramsRaw.(map[string]any)
			if !ok {
				t.Fatalf("non-map parameters for %s: %T", name, paramsRaw)
			}
			walkSchema(name+".parameters", params)
		}
	}

	for _, zeroArg := range []string{"browser_snapshot", "browser_console_network"} {
		decl, ok := seen[zeroArg]
		if !ok {
			t.Fatalf("missing zero-arg tool declaration %q", zeroArg)
		}
		if _, hasParams := decl["parameters"]; hasParams {
			t.Fatalf("zero-arg tool %q must omit parameters on Gemini, got %+v", zeroArg, decl)
		}
	}

	draftDecl, ok := seen["propose_skill_draft"]
	if !ok {
		t.Fatal("missing propose_skill_draft declaration")
	}
	resProp := draftDecl["parameters"].(map[string]any)["properties"].(map[string]any)["resources"].(map[string]any)
	if resProp["type"] != "array" {
		t.Fatalf("expected propose_skill_draft.resources type 'array', got %+v", resProp)
	}
	resItems := resProp["items"].(map[string]any)
	resItemProps := resItems["properties"].(map[string]any)
	if _, hasPath := resItemProps["path"]; !hasPath {
		t.Fatalf("expected resources.items.properties.path, got %+v", resItemProps)
	}
	if _, hasContent := resItemProps["content"]; !hasContent {
		t.Fatalf("expected resources.items.properties.content, got %+v", resItemProps)
	}
}
