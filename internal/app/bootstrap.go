package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"codementor/internal/browser"
	"codementor/internal/export"
	"codementor/internal/gitremote"
	"codementor/internal/handoff"
	"codementor/internal/llm"
	"codementor/internal/llm/multimodal"
	"codementor/internal/llm/providers"
	"codementor/internal/search"
	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/skills"
	"codementor/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Runtime holds all backend dependencies and registered Wails v3 service instances.
type Runtime struct {
	Paths          session.Paths
	ConfigStore    *session.ConfigStore
	SessionStore   *session.SessionStore
	PromptStore    *session.PromptProfileStore
	Vault          *secret.Vault
	HandoffStore   *handoff.Store
	SearchRouter   *search.Router
	SkillStore     *skills.Store
	GitManager     *gitremote.Manager
	BrowserManager *browser.Manager
	HTTPClient     *http.Client
	StreamClient   *http.Client
	FilesClient    *multimodal.GeminiFilesClient

	WorkspaceService    *WorkspaceService
	ConfigSecretService *ConfigSecretService
	SearchService       *SearchService
	SkillService        *SkillService
	GitService          *GitService
	ChatService         *ChatService
	HandoffService      *HandoffService
	WindowService       *WindowService
	ExportService       *ExportService
	BrowserService      *BrowserService

	wsMu            sync.RWMutex
	ws              *workspace.Workspace
	remoteMeta      *gitremote.CachedRepoMeta
	runsMu          sync.Mutex
	wsTransitioning bool
	activeRuns      map[string]context.CancelFunc

	appMu      sync.RWMutex
	wailsApp   *application.App
	mainWindow *application.WebviewWindow
	onEmit     func(name string, payload any)

	winResizeMu       sync.Mutex
	winResizeTimer    *time.Timer
	winResizeSeq      uint64
	pendingWinW       int
	pendingWinH       int
	hasPendingWinSize bool
	startupClampOnce  sync.Once
}

// Bootstrap initializes production paths, Windows DPAPI protection, stores, and Wails services.
func Bootstrap() (*Runtime, error) {
	paths, err := session.DefaultPaths()
	if err != nil {
		return nil, err
	}
	protector, err := secret.NewWindowsDPAPIProtector()
	if err != nil {
		return nil, err
	}
	return NewRuntime(paths, protector)
}

// NewRuntime builds a Runtime with explicit Paths and Protector (used by both production and tests).
func NewRuntime(paths session.Paths, protector secret.Protector) (*Runtime, error) {
	if err := paths.EnsureDirs(); err != nil {
		return nil, err
	}
	export.CleanupStaleExportTemp(filepath.Join(paths.BaseDir, "tmp_export"))
	httpClient := llm.NewSecureHTTPClient(60 * time.Second)
	streamClient := llm.NewStreamingHTTPClient()

	vault := secret.NewVault(paths.VaultFile, protector)
	cfgStore := session.NewConfigStore(paths)
	rt := &Runtime{
		Paths:          paths,
		ConfigStore:    cfgStore,
		SessionStore:   session.NewSessionStore(paths),
		PromptStore:    session.NewPromptProfileStore(paths),
		Vault:          vault,
		HandoffStore:   handoff.NewStoreWithRemoteDir(paths.HandoffRegistryFile, paths.RemoteHandoffsDir),
		SearchRouter:   search.NewRouter(vault),
		SkillStore:     skills.NewStore(paths.SkillsDir),
		GitManager:     gitremote.NewManager(paths, vault),
		BrowserManager: browser.NewManager(paths, cfgStore, nil),
		HTTPClient:     httpClient,
		StreamClient:   streamClient,
		FilesClient:    multimodal.NewGeminiFilesClient(httpClient),
		activeRuns:     map[string]context.CancelFunc{},
	}
	rt.SessionStore.SetTextSanitizer(secret.Sanitize)

	rt.WorkspaceService = &WorkspaceService{rt: rt}
	rt.ConfigSecretService = &ConfigSecretService{rt: rt}
	rt.SearchService = &SearchService{rt: rt}
	rt.SkillService = &SkillService{rt: rt}
	rt.GitService = &GitService{rt: rt}
	rt.ChatService = &ChatService{rt: rt}
	rt.HandoffService = &HandoffService{rt: rt}
	rt.WindowService = &WindowService{rt: rt}
	rt.ExportService = newExportService(rt)
	rt.BrowserService = &BrowserService{rt: rt}
	rt.BrowserManager.SetStatusCallback(func(st browser.Status) {
		rt.emit(EventBrowserStatus, browserStatusToEvent(st))
	})
	return rt, nil
}

const windowResizePersistDebounce = 500 * time.Millisecond

// ClampWindowSizeToWorkArea constrains requested logical (DIP) window dimensions to the active
// monitor's WorkArea while enforcing the minimum floor of 420x540 (unless WorkArea itself is smaller).
// Note: Wails v3.1.0 Screen.WorkArea is already DIP-scaled (physical / ScaleFactor), and
// WebviewWindow.Size/SetSize/Center operate directly in DIP, so scaleFactor is not re-divided here.
func ClampWindowSizeToWorkArea(reqW, reqH int, workArea application.Rect, scaleFactor float32) (int, int) {
	_ = scaleFactor
	w := reqW
	h := reqH
	if w <= 0 {
		w = session.DefaultWindowWidth
	}
	if h <= 0 {
		h = session.DefaultWindowHeight
	}
	if w < session.MinWindowWidth {
		w = session.MinWindowWidth
	}
	if h < session.MinWindowHeight {
		h = session.MinWindowHeight
	}
	if workArea.Width > 0 && w > workArea.Width {
		w = workArea.Width
	}
	if workArea.Height > 0 && h > workArea.Height {
		h = workArea.Height
	}
	return w, h
}

// ShouldPersistWindowResize reports whether a WindowDidResize event represents a valid
// normal-state window size (skipping minimised, maximised, or sub-minimum transient states).
func ShouldPersistWindowResize(isMinimised, isMaximised bool, w, h int) bool {
	if isMinimised || isMaximised {
		return false
	}
	return w >= session.MinWindowWidth && h >= session.MinWindowHeight
}

// AttachApp connects the Wails application and primary WebviewWindow once created in main.go,
// attaching startup WorkArea clamping, debounced WindowDidResize persistence, and flush on close.
func (r *Runtime) AttachApp(a *application.App, w *application.WebviewWindow) {
	r.appMu.Lock()
	r.wailsApp = a
	r.mainWindow = w
	r.appMu.Unlock()

	if w == nil {
		return
	}

	w.OnWindowEvent(events.Common.WindowShow, func(_ *application.WindowEvent) {
		r.startupClampOnce.Do(func() {
			scr, err := w.GetScreen()
			if err != nil || scr == nil {
				return
			}
			curW, curH := w.Size()
			clampedW, clampedH := ClampWindowSizeToWorkArea(curW, curH, scr.WorkArea, scr.ScaleFactor)
			if clampedW != curW || clampedH != curH {
				w.SetSize(clampedW, clampedH)
				w.Center()
			}
		})
	})

	w.OnWindowEvent(events.Common.WindowDidResize, func(_ *application.WindowEvent) {
		isMin := w.IsMinimised()
		isMax := w.IsMaximised()
		curW, curH := w.Size()
		if !ShouldPersistWindowResize(isMin, isMax, curW, curH) {
			r.cancelPendingWindowResize()
			return
		}
		r.scheduleWindowResizePersist(curW, curH)
	})

	w.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		r.flushPendingWindowResize()
	})
}

func (r *Runtime) scheduleWindowResizePersist(w, h int) {
	r.winResizeMu.Lock()
	defer r.winResizeMu.Unlock()
	r.winResizeSeq++
	seq := r.winResizeSeq
	r.pendingWinW = w
	r.pendingWinH = h
	r.hasPendingWinSize = true
	if r.winResizeTimer != nil {
		r.winResizeTimer.Stop()
	}
	r.winResizeTimer = time.AfterFunc(windowResizePersistDebounce, func() {
		r.commitPendingWindowResize(seq)
	})
}

func (r *Runtime) cancelPendingWindowResize() {
	r.winResizeMu.Lock()
	defer r.winResizeMu.Unlock()
	r.winResizeSeq++
	r.hasPendingWinSize = false
	if r.winResizeTimer != nil {
		r.winResizeTimer.Stop()
		r.winResizeTimer = nil
	}
}

func (r *Runtime) commitPendingWindowResize(expectedSeq uint64) {
	r.winResizeMu.Lock()
	if !r.hasPendingWinSize || r.winResizeSeq != expectedSeq {
		r.winResizeMu.Unlock()
		return
	}
	w, h := r.pendingWinW, r.pendingWinH
	r.hasPendingWinSize = false
	r.winResizeTimer = nil
	r.winResizeMu.Unlock()

	if r.WindowService != nil {
		_ = r.WindowService.persistWindowGeometry(w, h)
	}
}

func (r *Runtime) flushPendingWindowResize() {
	r.winResizeMu.Lock()
	if !r.hasPendingWinSize {
		if r.winResizeTimer != nil {
			r.winResizeTimer.Stop()
			r.winResizeTimer = nil
		}
		r.winResizeMu.Unlock()
		return
	}
	r.winResizeSeq++
	w, h := r.pendingWinW, r.pendingWinH
	r.hasPendingWinSize = false
	if r.winResizeTimer != nil {
		r.winResizeTimer.Stop()
		r.winResizeTimer = nil
	}
	r.winResizeMu.Unlock()

	if r.WindowService != nil {
		_ = r.WindowService.persistWindowGeometry(w, h)
	}
}

// InitialWindowPrefs loads initial window preferences for WebviewWindowOptions,
// persisting the one-time LayoutVersion=2 migration if upgraded from an older config.json.
func (r *Runtime) InitialWindowPrefs() session.WindowPreferences {
	cfg, migrated, err := r.ConfigStore.LoadConfigWithMigrationState()
	if err != nil {
		return session.DefaultConfig().Window
	}
	if migrated {
		_ = r.ConfigStore.SaveConfig(cfg)
	}
	return cfg.Window
}

// InitialAlwaysOnTop reads the saved AlwaysOnTop preference for initial window options.
func (r *Runtime) InitialAlwaysOnTop() bool {
	return r.InitialWindowPrefs().AlwaysOnTop
}

// Shutdown flushes any pending window resize, cancels all active background runs, tears down
// headless browser processes, and closes the open workspace handle.
func (r *Runtime) Shutdown() {
	r.flushPendingWindowResize()

	r.runsMu.Lock()
	for sid, cancel := range r.activeRuns {
		cancel()
		delete(r.activeRuns, sid)
	}
	r.runsMu.Unlock()

	if r.BrowserManager != nil {
		r.BrowserManager.Close()
	}

	r.wsMu.Lock()
	if r.ws != nil {
		_ = r.ws.Close()
		r.ws = nil
	}
	r.remoteMeta = nil
	r.wsMu.Unlock()
}

func (r *Runtime) currentWorkspace() *workspace.Workspace {
	r.wsMu.RLock()
	defer r.wsMu.RUnlock()
	return r.ws
}

func (r *Runtime) setWorkspace(ws *workspace.Workspace) {
	r.wsMu.Lock()
	old := r.ws
	r.ws = ws
	r.remoteMeta = nil
	r.wsMu.Unlock()
	if old != nil && old != ws {
		_ = old.Close()
		if r.BrowserManager != nil && r.BrowserManager.Status().Mode != browser.ModeOff {
			r.BrowserManager.Disconnect()
		}
	}
}

func (r *Runtime) setRemoteWorkspace(ws *workspace.Workspace, meta gitremote.CachedRepoMeta) {
	c := meta
	r.wsMu.Lock()
	old := r.ws
	r.ws = ws
	r.remoteMeta = &c
	r.wsMu.Unlock()
	if old != nil && old != ws {
		_ = old.Close()
		if r.BrowserManager != nil && r.BrowserManager.Status().Mode != browser.ModeOff {
			r.BrowserManager.Disconnect()
		}
	}
}

func (r *Runtime) currentRemoteState() (*workspace.Workspace, *gitremote.CachedRepoMeta) {
	r.wsMu.RLock()
	defer r.wsMu.RUnlock()
	var copied *gitremote.CachedRepoMeta
	if r.remoteMeta != nil {
		c := *r.remoteMeta
		copied = &c
	}
	return r.ws, copied
}

func (r *Runtime) hasActiveRuns() bool {
	r.runsMu.Lock()
	defer r.runsMu.Unlock()
	return len(r.activeRuns) > 0
}

func (r *Runtime) isWorkspaceTransitioning() bool {
	r.runsMu.Lock()
	defer r.runsMu.Unlock()
	return r.wsTransitioning
}

func (r *Runtime) tryBeginWorkspaceTransition(activeErrMsg, transErrMsg string) (func(), error) {
	r.runsMu.Lock()
	defer r.runsMu.Unlock()
	if len(r.activeRuns) > 0 {
		return nil, errors.New(activeErrMsg)
	}
	if r.wsTransitioning {
		return nil, errors.New(transErrMsg)
	}
	r.wsTransitioning = true
	var once sync.Once
	return func() {
		once.Do(func() {
			r.runsMu.Lock()
			r.wsTransitioning = false
			r.runsMu.Unlock()
		})
	}, nil
}

func (r *Runtime) emit(name string, payload any) {
	r.appMu.RLock()
	a := r.wailsApp
	hook := r.onEmit
	r.appMu.RUnlock()
	if hook != nil {
		hook(name, payload)
	}
	if a != nil {
		a.Event.Emit(name, payload)
	}
}

func (r *Runtime) app() *application.App {
	r.appMu.RLock()
	defer r.appMu.RUnlock()
	return r.wailsApp
}

func (r *Runtime) window() *application.WebviewWindow {
	r.appMu.RLock()
	defer r.appMu.RUnlock()
	return r.mainWindow
}

func (r *Runtime) resolveActiveModel(cfg session.AppConfig) (session.ModelSpec, bool) {
	if cfg.ActiveModelKey == "" {
		return session.ModelSpec{}, false
	}
	spec, ok := cfg.ModelProfiles[cfg.ActiveModelKey]
	return spec, ok
}

func (r *Runtime) resolveActiveSearchCaps(cfg session.AppConfig) *search.SearchCapabilities {
	if r.SearchRouter == nil {
		return nil
	}
	eng := search.EngineID(strings.ToLower(strings.TrimSpace(cfg.Search.ActiveEngine)))
	if eng == "" || !search.IsValidEngine(eng) || !r.SearchRouter.IsConfigured(eng) {
		return nil
	}
	caps, ok := r.SearchRouter.CapabilityFor(eng)
	if !ok {
		return nil
	}
	return &caps
}

func (r *Runtime) resolveSkillsTurnContext(cfg session.AppConfig, requestedExplicit []string) (skills.SkillCatalogResult, []string, []string) {
	if r.SkillStore == nil || len(cfg.Skills.EnabledIDs) == 0 {
		return skills.SkillCatalogResult{}, nil, nil
	}
	all, err := r.SkillStore.List(cfg.Skills.EnabledIDs)
	if err != nil {
		return skills.SkillCatalogResult{}, nil, nil
	}
	validEnabled := make([]string, 0, len(cfg.Skills.EnabledIDs))
	validSet := make(map[string]bool, len(cfg.Skills.EnabledIDs))
	for _, sk := range all {
		if sk.Enabled && sk.Valid {
			validEnabled = append(validEnabled, sk.Name)
			validSet[sk.Name] = true
		}
	}
	if len(validEnabled) == 0 {
		return skills.SkillCatalogResult{}, nil, nil
	}
	cat, err := r.SkillStore.BuildDiscoveryCatalog(validEnabled)
	if err != nil {
		return skills.SkillCatalogResult{}, validEnabled, nil
	}
	var explicit []string
	seenExp := make(map[string]bool, len(requestedExplicit))
	for _, raw := range requestedExplicit {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" || !validSet[norm] || seenExp[norm] {
			continue
		}
		seenExp[norm] = true
		explicit = append(explicit, norm)
	}
	return cat, validEnabled, explicit
}

// resolveModelTarget unifies model/override lookup between attachment preview (WorkspaceService)
// and actual turn dispatch (ChatService), ensuring IMP-F002 parity.
func (r *Runtime) resolveModelTarget(
	cfg session.AppConfig,
	sessProvider session.ProviderID,
	sessModelID string,
	reqProvider session.ProviderID,
	reqModelID string,
) (session.ProviderID, session.ModelSpec, error) {
	provID := reqProvider
	if !session.IsValidProvider(provID) {
		if session.IsValidProvider(sessProvider) {
			provID = sessProvider
		} else {
			provID = cfg.ActiveProvider
		}
	}
	if !session.IsValidProvider(provID) {
		return "", session.ModelSpec{}, errors.New("활성 제공자가 설정되지 않았습니다. Settings에서 API 키와 모델을 선택하세요.")
	}

	modelID := strings.TrimSpace(reqModelID)
	if modelID == "" {
		if sessModelID != "" && sessProvider == provID {
			modelID = sessModelID
		} else if activeSpec, ok := r.resolveActiveModel(cfg); ok && activeSpec.Provider == provID {
			modelID = activeSpec.ID
		}
	}
	if modelID == "" {
		return provID, session.ModelSpec{}, errors.New("활성 모델이 선택되지 않았습니다. Settings에서 모델을 불러와 저장하세요")
	}

	profileKey := fmt.Sprintf("%s:%s", provID, modelID)
	if spec, ok := cfg.ModelProfiles[profileKey]; ok {
		return provID, spec, nil
	}
	if cache, cerr := r.ConfigStore.LoadModelCache(); cerr == nil {
		if pmc, hasProv := cache[provID]; hasProv {
			for _, m := range pmc.Models {
				if m.ID == modelID {
					return provID, m, nil
				}
			}
		}
	}
	return provID, session.ModelSpec{
		Provider:      provID,
		ID:            modelID,
		DisplayName:   modelID,
		SupportsTools: true,
		SpecsSource:   "partial_api",
	}, nil
}

func (r *Runtime) buildProvider(cfg session.AppConfig) (llm.Provider, session.ProviderID, string, error) {
	return r.buildProviderByID(cfg, cfg.ActiveProvider)
}

func (r *Runtime) buildProviderByID(cfg session.AppConfig, p session.ProviderID) (llm.Provider, session.ProviderID, string, error) {
	if !session.IsValidProvider(p) {
		return nil, "", "", errors.New("활성 제공자가 설정되지 않았습니다. Settings에서 API 키와 모델을 선택하세요.")
	}
	baseURL := cfg.Endpoints[p]
	switch p {
	case session.ProviderGemini:
		return &providers.GeminiProvider{
			BaseURL:    baseURL,
			Vault:      r.Vault,
			HTTPClient: r.StreamClient,
		}, p, baseURL, nil
	case session.ProviderAnthropic:
		return &providers.AnthropicProvider{
			BaseURL:    baseURL,
			Vault:      r.Vault,
			HTTPClient: r.StreamClient,
		}, p, baseURL, nil
	case session.ProviderOpenAICompat:
		return &providers.OpenAICompatProvider{
			BaseURL:    baseURL,
			Vault:      r.Vault,
			HTTPClient: r.StreamClient,
		}, p, baseURL, nil
	default:
		return nil, "", "", fmt.Errorf("unsupported provider %q", p)
	}
}
