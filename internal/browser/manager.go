package browser

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"codementor/internal/search"
	"codementor/internal/secret"
	"codementor/internal/session"
)

var reHTMLTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// Manager owns the isolated Headless Edge/Chrome process, Go loopback enforcing proxy,
// CDP guards, bounded telemetry/captures, and idle watchdog.
type Manager struct {
	paths     session.Paths
	cfgStore  *session.ConfigStore
	resolve   search.IPResolver
	onStatus  func(Status)

	modeMu   sync.Mutex
	opMu     sync.Mutex
	muPolicy sync.RWMutex

	mode           BrowserMode
	approvedOrigin string
	viewport       ViewportPreset
	browserName    string
	browserPath    string
	lastPageTitle  string
	lastError      string

	proxy      *enforcingProxy
	proc       *managedProc
	profileDir string

	cdpMu         sync.RWMutex
	cdp           *cdpClient
	browserSessID string
	pageSessID    string
	pageGen       uint64
	safeTargets   map[string]SafeTargetInfo

	teleMu               sync.Mutex
	consoleLogs          []consoleLogEntry
	networkEvents        []networkEventEntry
	pendingReqURL        map[string]pendingReqInfo
	mainDocResponses     []docResponseEntry
	unclassifiedDocs     []docResponseEntry
	mainFrameID          string
	navFrameID           string
	navLoaderID          string
	confirmedMainFrameID string
	confirmedMainLoader  string
	confirmedMainStatus  int
	lastDocStatus        int
	lastDocBaseHash      [32]byte
	hasLastDocBaseHash   bool
	consoleErrCount      int
	consoleWarnCount     int
	networkErrCount      int
	blockedCount         int

	capMu        sync.Mutex
	captureEpoch uint64
	captureOrder []string
	captureMap   map[string]CapturedFrame

	idleStop chan struct{}
	idleDone chan struct{}
	lastUsed time.Time
}

// NewManager constructs a fail-closed Manager (ModeOff) and sweeps stale orphaned browser_tmp folders.
func NewManager(paths session.Paths, cfgStore *session.ConfigStore, resolve search.IPResolver) *Manager {
	if resolve == nil {
		resolve = func(ctx context.Context, host string) ([]net.IP, error) {
			return defaultResolveIPs(ctx, host)
		}
	}
	m := &Manager{
		paths:       paths,
		cfgStore:    cfgStore,
		resolve:     resolve,
		mode:        ModeOff,
		viewport:    ViewportDesktop,
		safeTargets: map[string]SafeTargetInfo{},
		captureMap:  map[string]CapturedFrame{},
	}
	CleanupStaleTempDirs(paths.BrowserTmpDir, time.Hour)
	return m
}

func defaultResolveIPs(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// SetStatusCallback installs an optional listener notified on mode transitions or disconnects.
func (m *Manager) SetStatusCallback(cb func(Status)) {
	m.opMu.Lock()
	m.onStatus = cb
	m.opMu.Unlock()
}

// CleanupStaleTempDirs removes orphaned directories older than maxAge inside browserTmpDir without following symlinks.
func CleanupStaleTempDirs(browserTmpDir string, maxAge time.Duration) {
	clean := strings.TrimSpace(browserTmpDir)
	if clean == "" {
		return
	}
	info, err := os.Lstat(clean)
	if err != nil || !info.IsDir() || isReparseOrSymlink(info) {
		return
	}
	entries, err := os.ReadDir(clean)
	if err != nil {
		return
	}
	now := time.Now()
	for _, ent := range entries {
		full := filepath.Join(clean, ent.Name())
		linfo, lerr := os.Lstat(full)
		if lerr != nil || isReparseOrSymlink(linfo) {
			continue
		}
		if now.Sub(linfo.ModTime()) >= maxAge {
			_ = os.RemoveAll(full)
		}
	}
}

// Status returns the current runtime browser mode, connection state, and Edge/Chrome diagnostics.
func (m *Manager) Status() Status {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.snapshotStatusLocked()
}

func (m *Manager) snapshotStatusLocked() Status {
	cfg := m.loadBrowserConfig()
	diag := DiagnoseBrowser(cfg.CustomBrowserPath)
	curURL := ""
	if c := m.activeCDP(); c != nil && m.pageSessID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		curURL = m.currentPageURL(ctx)
		cancel()
	}
	return Status{
		Mode:           m.mode,
		Connected:      m.mode != ModeOff,
		Running:        m.proc != nil && m.activeCDP() != nil,
		ApprovedOrigin: m.approvedOrigin,
		CurrentURL:     secret.Sanitize(curURL),
		PageTitle:      secret.Sanitize(m.lastPageTitle),
		Viewport:       m.viewport,
		CaptureEpoch:   m.currentCaptureEpoch(),
		BrowserName:    m.browserName,
		BrowserPath:    m.browserPath,
		Diagnostics:    diag,
		Error:          m.lastError,
	}
}

func (m *Manager) loadBrowserConfig() session.BrowserConfig {
	if m.cfgStore == nil {
		return session.DefaultBrowserConfig()
	}
	cfg, err := m.cfgStore.LoadConfig()
	if err != nil {
		return session.DefaultBrowserConfig()
	}
	return session.NormalizeBrowserConfig(cfg.Browser)
}

func (m *Manager) emitStatusLocked(st Status) {
	if m.onStatus != nil {
		cb := m.onStatus
		go cb(st)
	}
}

// SetMode activates a mutually exclusive browser mode (ModeOff, ModeExternalWeb, ModeLocalPreview).
// Switching modes ALWAYS terminates any existing Edge/Chrome instance, purges browser_tmp, and clears memory captures.
func (m *Manager) SetMode(mode BrowserMode, approvedLocalOrigin string) (Status, error) {
	m.modeMu.Lock()
	defer m.modeMu.Unlock()
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if !IsValidBrowserMode(mode) {
		return m.snapshotStatusLocked(), fmt.Errorf("%w: %q", ErrBrowserModeMismatch, mode)
	}

	var normOrigin string
	if mode == ModeLocalPreview {
		var err error
		normOrigin, _, _, err = NormalizeLocalPreviewOrigin(approvedLocalOrigin)
		if err != nil {
			return m.snapshotStatusLocked(), err
		}
	}

	// Always tear down previous browser session and ephemeral profile on any mode transition.
	m.teardownLocked()

	cfg := m.loadBrowserConfig()
	_, _, normVP := ViewportDimensions(cfg.DefaultViewport)

	m.muPolicy.Lock()
	m.mode = mode
	m.approvedOrigin = normOrigin
	m.muPolicy.Unlock()

	m.viewport = normVP
	m.lastPageTitle = ""
	m.lastError = ""
	m.lastUsed = time.Now()

	if mode == ModeLocalPreview && m.cfgStore != nil {
		_, _ = m.cfgStore.AddRecentLocalPreview(normOrigin)
	}

	if mode != ModeOff {
		m.startIdleWatchdogLocked(time.Duration(cfg.IdleTimeoutMinutes) * time.Minute)
	}

	st := m.snapshotStatusLocked()
	m.emitStatusLocked(st)
	return st, nil
}

// Disconnect terminates the running headless browser, cleans browser_tmp and captures, and resets to ModeOff.
func (m *Manager) Disconnect() Status {
	st, _ := m.SetMode(ModeOff, "")
	return st
}

// Close tears down all resources cleanly during application shutdown.
func (m *Manager) Close() {
	m.modeMu.Lock()
	defer m.modeMu.Unlock()
	m.opMu.Lock()
	m.teardownLocked()
	m.muPolicy.Lock()
	m.mode = ModeOff
	m.approvedOrigin = ""
	m.muPolicy.Unlock()
	m.opMu.Unlock()
}

// Open validates rawURL against active mode policy, launches headless Edge/Chrome on-demand if not yet running,
// navigates safely, and returns initial status + error counts.
func (m *Manager) Open(ctx context.Context, rawURL string, viewport ViewportPreset) (OpenResult, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if m.mode == ModeOff {
		return OpenResult{}, ErrBrowserDisabled
	}
	m.lastUsed = time.Now()

	parsed, err := ValidateNavigationURL(ctx, m.mode, m.approvedOrigin, rawURL, m.resolve)
	if err != nil {
		return OpenResult{}, err
	}

	if err := m.ensureBrowserSessionLocked(ctx); err != nil {
		m.lastError = secret.Sanitize(err.Error())
		return OpenResult{}, err
	}

	if viewport != "" {
		if err := m.applyViewportLocked(ctx, viewport); err != nil {
			return OpenResult{}, err
		}
	}

	if m.getMainFrameID() == "" {
		var treeRes struct {
			FrameTree struct {
				Frame struct {
					ID string `json:"id"`
				} `json:"frame"`
			} `json:"frameTree"`
		}
		if m.cdp.Call(ctx, m.pageSessID, "Page.getFrameTree", nil, &treeRes) == nil && treeRes.FrameTree.Frame.ID != "" {
			m.setMainFrameID(treeRes.FrameTree.Frame.ID)
		}
	}

	prevFrameID, prevLoaderID, prevStatus, prevBaseHash, hasPrevBase := m.snapshotCommittedMainDoc()
	m.resetTelemetry()
	m.safeTargets = map[string]SafeTargetInfo{}
	m.pageGen++

	navCtx, cancel := context.WithTimeout(ctx, PageLoadTimeout)
	defer cancel()

	var navResp struct {
		FrameID   string `json:"frameId"`
		LoaderID  string `json:"loaderId"`
		ErrorText string `json:"errorText"`
	}
	if err := m.cdp.Call(navCtx, m.pageSessID, "Page.navigate", map[string]any{
		"url": parsed.String(),
	}, &navResp); err != nil {
		return OpenResult{}, err
	}
	if navResp.ErrorText != "" {
		return OpenResult{}, fmt.Errorf("%w: %s", ErrBrowserSSRFBlocked, navResp.ErrorText)
	}
	if navResp.LoaderID != "" {
		m.setNavigationTarget(navResp.FrameID, navResp.LoaderID)
	} else if hasPrevBase && prevStatus > 0 &&
		(prevFrameID == "" || navResp.FrameID == "" || navResp.FrameID == prevFrameID) &&
		hashURLWithoutFragment(parsed.String()) == prevBaseHash {
		// CDP omits loaderId on same-document fragment navigation because the committed loader did not change.
		targetFrameID := prevFrameID
		if targetFrameID == "" {
			targetFrameID = navResp.FrameID
		}
		m.restoreCommittedMainDoc(targetFrameID, prevLoaderID, prevStatus, prevBaseHash)
	} else {
		m.setNavigationTarget(navResp.FrameID, "")
	}

	if err := m.waitPageReadyLocked(navCtx); err != nil {
		return OpenResult{}, err
	}
	time.Sleep(250 * time.Millisecond)

	finalURL := m.currentPageURL(navCtx)
	if finalURL != "" && !strings.EqualFold(finalURL, "about:blank") {
		if _, verr := ValidateNavigationURL(navCtx, m.mode, m.approvedOrigin, finalURL, m.resolve); verr != nil {
			_ = m.resetToBlankLocked(navCtx)
			m.safeTargets = map[string]SafeTargetInfo{}
			m.pageGen++
			return OpenResult{}, verr
		}
		m.recordMainDocBaseHash(hashURLWithoutFragment(finalURL))
	}

	layout := snapshotLayoutMeta{URL: finalURL}
	if rawLayout, lerr := m.evalReadOnlyJSON(navCtx, snapshotLayoutJS); lerr == nil {
		_ = json.Unmarshal(rawLayout, &layout)
	}
	m.lastPageTitle = layout.Title

	cErrs, _, nErrs, blocked, statusCode := m.telemetryCounts()
	vw, _, normVP := ViewportDimensions(string(m.viewport))
	return OpenResult{
		URL:           secret.Sanitize(finalURL),
		Title:         secret.Sanitize(layout.Title),
		StatusCode:    statusCode,
		Viewport:      normVP,
		ViewportWidth: vw,
		ConsoleErrs:   cErrs,
		NetworkErrs:   nErrs + blocked,
		Summary: fmt.Sprintf("Opened %s (title=%q, status=%d, viewport=%s, consoleErrs=%d, networkErrs=%d, guardBlocked=%d)",
			secret.Sanitize(finalURL), secret.Sanitize(layout.Title), statusCode, normVP, cErrs, nErrs, blocked),
	}, nil
}

// Snapshot collects AX Tree, layout/computed-style metrics, and safe interactive targets (<= 24 KiB).
func (m *Manager) Snapshot(ctx context.Context) (SnapshotResult, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if m.mode == ModeOff {
		return SnapshotResult{}, ErrBrowserDisabled
	}
	if err := m.ensureActivePageLocked(); err != nil {
		return SnapshotResult{}, err
	}
	m.lastUsed = time.Now()
	return m.takeSnapshotLocked(ctx)
}

// Screenshot captures current viewport (desktop 1280x800, tablet 768x1024, mobile 390x844;
// max 1280x1024 px and <= 1,024,000 total pixels, <= 2 MiB) into bounded process memory only.
func (m *Manager) Screenshot(ctx context.Context, viewport ViewportPreset) (ScreenshotResult, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if m.mode == ModeOff {
		return ScreenshotResult{}, ErrBrowserDisabled
	}
	if err := m.ensureActivePageLocked(); err != nil {
		return ScreenshotResult{}, err
	}
	m.lastUsed = time.Now()
	return m.takeScreenshotLocked(ctx, viewport)
}

// ConsoleAndNetwork returns sanitized bounded console errors/warnings and failed/blocked network requests (<= 16 KiB).
func (m *Manager) ConsoleAndNetwork(ctx context.Context) (ConsoleNetworkResult, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if m.mode == ModeOff {
		return ConsoleNetworkResult{}, ErrBrowserDisabled
	}
	if err := m.ensureActivePageLocked(); err != nil {
		return ConsoleNetworkResult{}, err
	}
	m.lastUsed = time.Now()
	curURL := m.currentPageURL(ctx)
	return m.buildConsoleNetworkResult(curURL), nil
}

// Interact performs a non-destructive scroll, viewport switch, or allow-listed click_safe on target_id.
func (m *Manager) Interact(ctx context.Context, req InteractRequest) (InteractResult, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if m.mode == ModeOff {
		return InteractResult{}, ErrBrowserDisabled
	}
	if err := m.ensureActivePageLocked(); err != nil {
		return InteractResult{}, err
	}
	m.lastUsed = time.Now()
	return m.interactLocked(ctx, req)
}

// TestLocalPreview runs a single user-initiated loopback HTTP GET probe against a strict Mode B origin.
func (m *Manager) TestLocalPreview(ctx context.Context, rawOrigin string) (LocalProbeResult, error) {
	start := time.Now()
	normOrigin, _, port, err := NormalizeLocalPreviewOrigin(rawOrigin)
	if err != nil {
		return LocalProbeResult{
			Origin:     rawOrigin,
			Reachable:  false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      err.Error(),
		}, err
	}

	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return ErrBrowserLocalOriginMismatch
			}
			// Keep redirect probe strictly within the exact approved loopback origin.
			reqOrigin := OriginKey(req.URL.String())
			if !strings.EqualFold(reqOrigin, normOrigin) {
				return ErrBrowserLocalOriginMismatch
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, normOrigin+"/", nil)
	if err != nil {
		return LocalProbeResult{}, err
	}
	resp, err := client.Do(req)
	dur := time.Since(start).Milliseconds()
	if err != nil {
		return LocalProbeResult{
			Origin:     normOrigin,
			Reachable:  false,
			DurationMs: dur,
			Error:      fmt.Sprintf("로컬 프리뷰 서버(%d 포트)에 연결할 수 없습니다: %s", port, secret.Sanitize(err.Error())),
		}, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	title := ""
	if m := reHTMLTitle.FindSubmatch(body); len(m) == 2 {
		title = strings.TrimSpace(string(m[1]))
	}
	return LocalProbeResult{
		Origin:     normOrigin,
		Reachable:  true,
		StatusCode: resp.StatusCode,
		Title:      secret.Sanitize(search.TruncateRunes(title, 80)),
		DurationMs: dur,
	}, nil
}

func (m *Manager) ensureActivePageLocked() error {
	if m.proc == nil || m.activeCDP() == nil || m.pageSessID == "" {
		return fmt.Errorf("%w: 먼저 browser_open으로 페이지를 여세요", ErrBrowserTargetInvalid)
	}
	return nil
}

func (m *Manager) ensureBrowserSessionLocked(ctx context.Context) error {
	if m.proc != nil && m.activeCDP() != nil && m.pageSessID != "" {
		return nil
	}

	cfg := m.loadBrowserConfig()
	bName, exePath, err := ResolveBrowserExecutable(cfg.CustomBrowserPath)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(m.paths.BrowserTmpDir, 0o700); err != nil {
		return fmt.Errorf("create browser_tmp dir: %w", err)
	}
	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	profileDir, err := os.MkdirTemp(m.paths.BrowserTmpDir, "cm-browser-"+hex.EncodeToString(rnd[:])+"-")
	if err != nil {
		return fmt.Errorf("create isolated browser profile: %w", err)
	}

	proxy, err := newEnforcingProxy(m.resolve, m.recordBlockedEvent)
	if err != nil {
		_ = os.RemoveAll(profileDir)
		return err
	}
	if err := proxy.SetPolicy(m.mode, m.approvedOrigin); err != nil {
		_ = proxy.Close()
		_ = os.RemoveAll(profileDir)
		return err
	}

	w, h, _ := ViewportDimensions(string(m.viewport))
	args := []string{
		"--headless=new",
		"--remote-debugging-port=0",
		"--remote-allow-origins=http://127.0.0.1",
		"--user-data-dir=" + profileDir,
		"--proxy-server=http://" + proxy.Addr(),
		"--proxy-bypass-list=<-loopback>",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-sync",
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-features=Translate,MediaRouter,OptimizationHints,AutofillServerCommunication",
		"--disable-gpu",
		"--mute-audio",
		"--hide-scrollbars",
		fmt.Sprintf("--window-size=%d,%d", w, h),
		"about:blank",
	}

	proc, err := startManagedBrowserProcess(exePath, args)
	if err != nil {
		_ = proxy.Close()
		_ = os.RemoveAll(profileDir)
		return fmt.Errorf("start headless browser: %w", err)
	}

	cleanupOnFail := true
	defer func() {
		if cleanupOnFail {
			m.cdpMu.Lock()
			failedCDP := m.cdp
			m.cdp = nil
			m.cdpMu.Unlock()
			if failedCDP != nil {
				_ = failedCDP.Close()
			}
			m.pageSessID = ""
			proc.Terminate()
			_ = proxy.Close()
			removeProfileWithRetry(profileDir)
		}
	}()

	wsURL, err := waitForDevToolsActivePort(ctx, profileDir, 10*time.Second)
	if err != nil {
		return err
	}

	cdp, err := dialCDP(ctx, wsURL)
	if err != nil {
		return err
	}
	cdp.SetEventHandlers(m.handleOrderedCDPEvent, m.handleConcurrentCDPEvent)

	m.cdpMu.Lock()
	m.cdp = cdp
	m.cdpMu.Unlock()

	var targetRes struct {
		TargetID string `json:"targetId"`
	}
	if err := cdp.Call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &targetRes); err != nil || targetRes.TargetID == "" {
		_ = cdp.Close()
		return fmt.Errorf("create browser target: %w", err)
	}
	var attachRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := cdp.Call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetRes.TargetID,
		"flatten":  true,
	}, &attachRes); err != nil || attachRes.SessionID == "" {
		_ = cdp.Close()
		return fmt.Errorf("attach browser target: %w", err)
	}

	if err := enableCDPGuards(ctx, cdp, "", attachRes.SessionID); err != nil {
		_ = cdp.Close()
		return fmt.Errorf("enable CDP security guards: %w", err)
	}
	var treeRes struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if cdp.Call(ctx, attachRes.SessionID, "Page.getFrameTree", nil, &treeRes) == nil && treeRes.FrameTree.Frame.ID != "" {
		m.setMainFrameID(treeRes.FrameTree.Frame.ID)
	}

	m.proxy = proxy
	m.proc = proc
	m.profileDir = profileDir
	m.browserSessID = ""
	m.pageSessID = attachRes.SessionID
	m.browserName = bName
	m.browserPath = exePath

	if err := m.applyViewportLocked(ctx, m.viewport); err != nil {
		_ = cdp.Close()
		m.proxy = nil
		m.proc = nil
		m.profileDir = ""
		m.pageSessID = ""
		m.cdpMu.Lock()
		m.cdp = nil
		m.cdpMu.Unlock()
		return err
	}

	cleanupOnFail = false
	return nil
}

func waitForDevToolsActivePort(ctx context.Context, profileDir string, timeout time.Duration) (string, error) {
	portFile := filepath.Join(profileDir, "DevToolsActivePort")
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if raw, err := os.ReadFile(portFile); err == nil {
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if len(lines) >= 2 {
				portStr := strings.TrimSpace(lines[0])
				wsPath := strings.TrimSpace(lines[1])
				if port, perr := strconv.Atoi(portStr); perr == nil && port > 0 && port <= 65535 && strings.HasPrefix(wsPath, "/devtools/") {
					u := url.URL{
						Scheme: "ws",
						Host:   fmt.Sprintf("127.0.0.1:%d", port),
						Path:   wsPath,
					}
					return u.String(), nil
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "", fmt.Errorf("%w: DevToolsActivePort timed out", ErrBrowserTimeout)
}

func (m *Manager) applyViewportLocked(ctx context.Context, preset ViewportPreset) error {
	w, h, norm := ViewportDimensions(string(preset))
	m.viewport = norm
	if c := m.activeCDP(); c != nil && m.pageSessID != "" {
		if err := c.Call(ctx, m.pageSessID, "Emulation.setDeviceMetricsOverride", map[string]any{
			"width":             w,
			"height":            h,
			"deviceScaleFactor": 1,
			"mobile":            norm == ViewportMobile,
		}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) waitPageReadyLocked(ctx context.Context) error {
	deadline := time.Now().Add(PageLoadTimeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return fmt.Errorf("%w: %v", ErrBrowserTimeout, ctx.Err())
		}
		raw, err := m.evalReadOnlyJSON(ctx, `document.readyState`)
		if err == nil {
			state := strings.Trim(strings.TrimSpace(string(raw)), `"`)
			if state == "complete" {
				return nil
			}
		}
		time.Sleep(75 * time.Millisecond)
	}
	return fmt.Errorf("%w: page load did not complete within %s", ErrBrowserTimeout, PageLoadTimeout)
}

func (m *Manager) resetToBlankLocked(ctx context.Context) error {
	if c := m.activeCDP(); c != nil && m.pageSessID != "" {
		return c.Call(ctx, m.pageSessID, "Page.navigate", map[string]any{"url": "about:blank"}, nil)
	}
	return nil
}

func (m *Manager) currentPageURL(ctx context.Context) string {
	c := m.activeCDP()
	if c == nil || m.pageSessID == "" {
		return ""
	}
	var hist struct {
		CurrentIndex int `json:"currentIndex"`
		Entries      []struct {
			URL   string `json:"url"`
			Title string `json:"title"`
		} `json:"entries"`
	}
	if err := c.Call(ctx, m.pageSessID, "Page.getNavigationHistory", nil, &hist); err == nil {
		if hist.CurrentIndex >= 0 && hist.CurrentIndex < len(hist.Entries) {
			return hist.Entries[hist.CurrentIndex].URL
		}
	}
	raw, err := m.evalReadOnlyJSON(ctx, `location.href`)
	if err != nil {
		return ""
	}
	return strings.Trim(strings.TrimSpace(string(raw)), `"`)
}

func (m *Manager) startIdleWatchdogLocked(timeout time.Duration) {
	if timeout <= 0 {
		timeout = DefaultIdleTimeout
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	m.idleStop = stopCh
	m.idleDone = doneCh
	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				if m.disconnectIfIdle(stopCh, timeout) {
					return
				}
			}
		}
	}()
}

func (m *Manager) disconnectIfIdle(stopCh chan struct{}, timeout time.Duration) bool {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if m.idleStop != stopCh || m.mode == ModeOff {
		return true
	}
	if time.Since(m.lastUsed) < timeout {
		return false
	}
	m.idleStop = nil
	m.idleDone = nil
	close(stopCh)
	m.teardownBrowserResourcesLocked()
	m.muPolicy.Lock()
	m.mode = ModeOff
	m.approvedOrigin = ""
	m.muPolicy.Unlock()
	m.lastPageTitle = ""
	st := m.snapshotStatusLocked()
	m.emitStatusLocked(st)
	return true
}

func (m *Manager) teardownLocked() {
	if m.idleStop != nil {
		stopCh := m.idleStop
		doneCh := m.idleDone
		m.idleStop = nil
		m.idleDone = nil
		close(stopCh)
		if doneCh != nil {
			m.opMu.Unlock()
			<-doneCh
			m.opMu.Lock()
		}
	}
	m.teardownBrowserResourcesLocked()
}

func (m *Manager) teardownBrowserResourcesLocked() {
	m.cdpMu.Lock()
	cdp := m.cdp
	m.cdp = nil
	m.cdpMu.Unlock()
	if cdp != nil {
		_ = cdp.Close()
	}

	if m.proc != nil {
		m.proc.Terminate()
		m.proc = nil
	}
	if m.proxy != nil {
		_ = m.proxy.Close()
		m.proxy = nil
	}
	if m.profileDir != "" {
		removeProfileWithRetry(m.profileDir)
		m.profileDir = ""
	}
	m.browserSessID = ""
	m.pageSessID = ""
	m.safeTargets = map[string]SafeTargetInfo{}
	m.clearCaptures()
	m.setMainFrameID("")
	m.resetTelemetry()
}

func removeProfileWithRetry(dir string) {
	for i := 0; i < 10; i++ {
		if err := os.RemoveAll(dir); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func hashURLWithoutFragment(raw string) [32]byte {
	trimmed := strings.TrimSpace(raw)
	if u, err := url.Parse(trimmed); err == nil {
		u.Fragment = ""
		u.RawFragment = ""
		if u.Path == "" {
			u.Path = "/"
		}
		trimmed = u.String()
	} else if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	return sha256.Sum256([]byte(trimmed))
}
