package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"codementor/internal/handoff"
	"codementor/internal/llm"
	"codementor/internal/llm/multimodal"
	"codementor/internal/llm/providers"
	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Runtime holds all backend dependencies and registered Wails v3 service instances.
type Runtime struct {
	Paths        session.Paths
	ConfigStore  *session.ConfigStore
	SessionStore *session.SessionStore
	PromptStore  *session.PromptProfileStore
	Vault        *secret.Vault
	HandoffStore *handoff.Store
	HTTPClient   *http.Client
	StreamClient *http.Client
	FilesClient  *multimodal.GeminiFilesClient

	WorkspaceService    *WorkspaceService
	ConfigSecretService *ConfigSecretService
	ChatService         *ChatService
	HandoffService      *HandoffService
	WindowService       *WindowService

	wsMu       sync.RWMutex
	ws         *workspace.Workspace
	runsMu     sync.Mutex
	activeRuns map[string]context.CancelFunc

	appMu      sync.RWMutex
	wailsApp   *application.App
	mainWindow *application.WebviewWindow
	onEmit     func(name string, payload any)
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
	httpClient := llm.NewSecureHTTPClient(60 * time.Second)
	streamClient := llm.NewStreamingHTTPClient()

	rt := &Runtime{
		Paths:        paths,
		ConfigStore:  session.NewConfigStore(paths),
		SessionStore: session.NewSessionStore(paths),
		PromptStore:  session.NewPromptProfileStore(paths),
		Vault:        secret.NewVault(paths.VaultFile, protector),
		HandoffStore: handoff.NewStore(paths.HandoffRegistryFile),
		HTTPClient:   httpClient,
		StreamClient: streamClient,
		FilesClient:  multimodal.NewGeminiFilesClient(httpClient),
		activeRuns:   map[string]context.CancelFunc{},
	}

	rt.WorkspaceService = &WorkspaceService{rt: rt}
	rt.ConfigSecretService = &ConfigSecretService{rt: rt}
	rt.ChatService = &ChatService{rt: rt}
	rt.HandoffService = &HandoffService{rt: rt}
	rt.WindowService = &WindowService{rt: rt}
	return rt, nil
}

// AttachApp connects the Wails application and primary WebviewWindow once created in main.go.
func (r *Runtime) AttachApp(a *application.App, w *application.WebviewWindow) {
	r.appMu.Lock()
	r.wailsApp = a
	r.mainWindow = w
	r.appMu.Unlock()
}

// InitialAlwaysOnTop reads the saved AlwaysOnTop preference for initial window options.
func (r *Runtime) InitialAlwaysOnTop() bool {
	cfg, err := r.ConfigStore.LoadConfig()
	if err != nil {
		return false
	}
	return cfg.Window.AlwaysOnTop
}

// Shutdown cancels all active background runs and closes the open workspace handle.
func (r *Runtime) Shutdown() {
	r.runsMu.Lock()
	for sid, cancel := range r.activeRuns {
		cancel()
		delete(r.activeRuns, sid)
	}
	r.runsMu.Unlock()

	r.wsMu.Lock()
	if r.ws != nil {
		_ = r.ws.Close()
		r.ws = nil
	}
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
	r.wsMu.Unlock()
	if old != nil {
		_ = old.Close()
	}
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
