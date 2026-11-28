package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ProviderID identifies a supported LLM API adapter.
type ProviderID string

const (
	ProviderGemini       ProviderID = "gemini"
	ProviderOpenAICompat ProviderID = "openai_compat"
	ProviderAnthropic    ProviderID = "anthropic"
)

// SupportedProviders returns all supported providers in deterministic UI order.
func SupportedProviders() []ProviderID {
	return []ProviderID{ProviderGemini, ProviderOpenAICompat, ProviderAnthropic}
}

// IsValidProvider reports whether p is a canonical ProviderID.
func IsValidProvider(p ProviderID) bool {
	switch p {
	case ProviderGemini, ProviderOpenAICompat, ProviderAnthropic:
		return true
	default:
		return false
	}
}

// AdvisorModeID selects the third-party advisor prompt preset.
type AdvisorModeID string

const (
	ModeReview   AdvisorModeID = "review"
	ModeDesign   AdvisorModeID = "design"
	ModeEvaluate AdvisorModeID = "evaluate"
	ModeHandoff  AdvisorModeID = "handoff"
)

// IsValidMode reports whether m is a canonical AdvisorModeID.
func IsValidMode(m AdvisorModeID) bool {
	switch m {
	case ModeReview, ModeDesign, ModeEvaluate, ModeHandoff:
		return true
	default:
		return false
	}
}

// ChatRunState represents the active turn execution phase.
type ChatRunState string

const (
	RunStateIdle                 ChatRunState = "idle"
	RunStatePreparingAttachments ChatRunState = "preparing_attachments"
	RunStateUploadingMedia       ChatRunState = "uploading_media"
	RunStateWaitingMediaActive   ChatRunState = "waiting_media_active"
	RunStateStreaming            ChatRunState = "streaming"
	RunStateToolReading          ChatRunState = "tool_reading"
	RunStateCancelling           ChatRunState = "cancelling"
	RunStateError                ChatRunState = "error"
)

// AttachmentKind classifies files across the 4-tier ingestion pipeline.
type AttachmentKind string

const (
	KindText       AttachmentKind = "text"
	KindImage      AttachmentKind = "image"
	KindPDF        AttachmentKind = "pdf"
	KindOfficeDocx AttachmentKind = "office_docx"
	KindOfficeXlsx AttachmentKind = "office_xlsx"
	KindAudio      AttachmentKind = "audio"
	KindVideo      AttachmentKind = "video"
)

// IngestTransport describes how an attachment is sent to an LLM provider.
type IngestTransport string

const (
	TransportTextInline          IngestTransport = "text_inline"
	TransportBinaryInline        IngestTransport = "binary_inline"
	TransportGeminiFilesAPI      IngestTransport = "gemini_files_api"
	TransportOfficeExtractedText IngestTransport = "office_extracted_text"
)

// RemoteFileState tracks Gemini Files API lifecycle states.
type RemoteFileState string

const (
	RemoteStateUploading  RemoteFileState = "uploading"
	RemoteStateProcessing RemoteFileState = "processing"
	RemoteStateActive     RemoteFileState = "active"
	RemoteStateFailed     RemoteFileState = "failed"
	RemoteStateDeleted    RemoteFileState = "deleted"
	RemoteStateExpired    RemoteFileState = "expired"
)

// DrawerID identifies the single active slide-over drawer in the UI.
type DrawerID string

const (
	DrawerNone     DrawerID = "none"
	DrawerFiles    DrawerID = "files"
	DrawerHandoff  DrawerID = "handoff"
	DrawerSessions DrawerID = "sessions"
	DrawerSettings DrawerID = "settings"
)

// ReasoningLevel controls model reasoning/thinking intensity.
type ReasoningLevel string

const (
	ReasoningDefault ReasoningLevel = "default"
	ReasoningOff     ReasoningLevel = "off"
	ReasoningMinimal ReasoningLevel = "minimal"
	ReasoningLow     ReasoningLevel = "low"
	ReasoningMedium  ReasoningLevel = "medium"
	ReasoningHigh    ReasoningLevel = "high"
	ReasoningXHigh   ReasoningLevel = "xhigh"
)

// IsValidReasoningLevel reports whether r is a canonical ReasoningLevel.
func IsValidReasoningLevel(r ReasoningLevel) bool {
	switch r {
	case ReasoningDefault, ReasoningOff, ReasoningMinimal, ReasoningLow, ReasoningMedium, ReasoningHigh, ReasoningXHigh:
		return true
	default:
		return false
	}
}

// ModelUserOverride stores user-entered specs when provider discovery omits fields.
type ModelUserOverride struct {
	InputTokenLimit   *int  `json:"inputTokenLimit,omitempty"`
	OutputTokenLimit  *int  `json:"outputTokenLimit,omitempty"`
	SupportsVision    *bool `json:"supportsVision,omitempty"`
	SupportsPDF       *bool `json:"supportsPDF,omitempty"`
	SupportsAudio     *bool `json:"supportsAudio,omitempty"`
	SupportsVideo     *bool `json:"supportsVideo,omitempty"`
	SupportsTools     *bool `json:"supportsTools,omitempty"`
	SupportsReasoning *bool `json:"supportsReasoning,omitempty"`
}

// ModelSpec represents a dynamically fetched model normalized across providers.
type ModelSpec struct {
	Provider           ProviderID         `json:"provider"`
	ID                 string             `json:"id"`
	DisplayName        string             `json:"displayName"`
	Description        string             `json:"description"`
	InputTokenLimit    int                `json:"inputTokenLimit"`
	OutputTokenLimit   int                `json:"outputTokenLimit"`
	SupportedMethods   []string           `json:"supportedMethods"`
	SupportsVision     bool               `json:"supportsVision"`
	SupportsPDF        bool               `json:"supportsPDF"`
	SupportsAudio      bool               `json:"supportsAudio"`
	SupportsVideo      bool               `json:"supportsVideo"`
	SupportsTools      bool               `json:"supportsTools"`
	SupportsReasoning  bool               `json:"supportsReasoning"`
	ReasoningParamMode string             `json:"reasoningParamMode,omitempty"` // "" | "level" | "budget" | "none"
	SpecsSource        string             `json:"specsSource"`
	FetchedAt          string             `json:"fetchedAt"`
	Override           *ModelUserOverride `json:"override,omitempty"`
}

// WindowPreferences stores main window geometry and Always-on-Top state.
type WindowPreferences struct {
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	AlwaysOnTop bool `json:"alwaysOnTop"`
}

// MediaPreferences configures multimodal upload thresholds and cleanup rules.
type MediaPreferences struct {
	MaxUploadMiB                   int  `json:"maxUploadMiB"`
	InlineThresholdMiB             int  `json:"inlineThresholdMiB"`
	EnableGeminiNativeOffice       bool `json:"enableGeminiNativeOffice"`
	AutoDeleteRemoteOnSessionClose bool `json:"autoDeleteRemoteOnSessionClose"`
}

// AppConfig holds all non-secret application settings persisted to config.json.
type AppConfig struct {
	SchemaVersion          int                   `json:"schemaVersion"`
	ActiveProvider         ProviderID            `json:"activeProvider"`
	ActiveModelKey         string                `json:"activeModelKey"`
	ActiveReasoningLevel   ReasoningLevel        `json:"activeReasoningLevel"`
	ActivePromptProfileID  string                `json:"activePromptProfileId"`
	AutoLoadWorkspaceRules bool                  `json:"autoLoadWorkspaceRules"`
	Endpoints              map[ProviderID]string `json:"endpoints"`
	ModelProfiles          map[string]ModelSpec  `json:"modelProfiles"`
	Window                 WindowPreferences     `json:"window"`
	Media                  MediaPreferences      `json:"media"`
	RecentWorkspaces       []string              `json:"recentWorkspaces"`
}

// ProviderModelCache stores the latest dynamically fetched models for one provider.
type ProviderModelCache struct {
	FetchedAt string      `json:"fetchedAt"`
	Models    []ModelSpec `json:"models"`
}

// ModelCache maps provider IDs to their latest cached model catalog.
type ModelCache map[ProviderID]ProviderModelCache

const maxRecentWorkspaces = 5

// DefaultConfig returns the clean initial configuration with zero hardcoded models.
// Spec: §12.2, ADR-004 (Zero-Hardcoding).
func DefaultConfig() AppConfig {
	return AppConfig{
		SchemaVersion:          1,
		ActiveProvider:         "",
		ActiveModelKey:         "",
		ActiveReasoningLevel:   ReasoningDefault,
		ActivePromptProfileID:  DefaultPromptProfileID,
		AutoLoadWorkspaceRules: true,
		Endpoints: map[ProviderID]string{
			ProviderGemini:       "https://generativelanguage.googleapis.com",
			ProviderAnthropic:    "https://api.anthropic.com",
			ProviderOpenAICompat: "https://api.openai.com",
		},
		ModelProfiles: map[string]ModelSpec{},
		Window: WindowPreferences{
			Width:       420,
			Height:      680,
			AlwaysOnTop: false,
		},
		Media: MediaPreferences{
			MaxUploadMiB:                   200,
			InlineThresholdMiB:             15,
			EnableGeminiNativeOffice:       false,
			AutoDeleteRemoteOnSessionClose: false,
		},
		RecentWorkspaces: []string{},
	}
}

// ConfigStore manages atomic persistence of config.json and model_cache.json.
type ConfigStore struct {
	paths Paths
	mu    sync.Mutex
}

// NewConfigStore constructs a ConfigStore bound to paths.
func NewConfigStore(paths Paths) *ConfigStore {
	return &ConfigStore{paths: paths}
}

// LoadConfig reads config.json or returns DefaultConfig if it does not exist yet.
func (s *ConfigStore) LoadConfig() (AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(s.paths.ConfigFile)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return AppConfig{}, fmt.Errorf("read config.json: %w", err)
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return AppConfig{}, fmt.Errorf("parse config.json: %w", err)
	}
	normalizeConfig(&cfg)
	return cfg, nil
}

// SaveConfig normalizes and atomically persists cfg to config.json.
func (s *ConfigStore) SaveConfig(cfg AppConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	normalizeConfig(&cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config.json: %w", err)
	}
	return AtomicWriteFile(s.paths.ConfigFile, data, 0o600)
}

// AddRecentWorkspace prepends path to RecentWorkspaces (deduped, max 5) and saves config.json.
func (s *ConfigStore) AddRecentWorkspace(workspacePath string) (AppConfig, error) {
	cfg, err := s.LoadConfig()
	if err != nil {
		return AppConfig{}, err
	}

	clean := filepath.Clean(workspacePath)
	next := make([]string, 0, maxRecentWorkspaces)
	next = append(next, clean)
	for _, existing := range cfg.RecentWorkspaces {
		if strings.EqualFold(filepath.Clean(existing), clean) {
			continue
		}
		next = append(next, existing)
		if len(next) >= maxRecentWorkspaces {
			break
		}
	}
	cfg.RecentWorkspaces = next
	if err := s.SaveConfig(cfg); err != nil {
		return AppConfig{}, err
	}
	return cfg, nil
}

// LoadModelCache reads model_cache.json or returns an empty ModelCache if absent.
func (s *ConfigStore) LoadModelCache() (ModelCache, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(s.paths.ModelCacheFile)
	if errors.Is(err, os.ErrNotExist) {
		return ModelCache{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read model_cache.json: %w", err)
	}

	cache := make(ModelCache)
	if err := json.Unmarshal(raw, &cache); err != nil {
		return nil, fmt.Errorf("parse model_cache.json: %w", err)
	}
	return cache, nil
}

// SaveModelCache atomically persists cache to model_cache.json.
func (s *ConfigStore) SaveModelCache(cache ModelCache) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if cache == nil {
		cache = ModelCache{}
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal model_cache.json: %w", err)
	}
	return AtomicWriteFile(s.paths.ModelCacheFile, data, 0o600)
}

func normalizeConfig(cfg *AppConfig) {
	defaults := DefaultConfig()
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = defaults.SchemaVersion
	}
	if !IsValidReasoningLevel(cfg.ActiveReasoningLevel) {
		cfg.ActiveReasoningLevel = ReasoningDefault
	}
	if strings.TrimSpace(cfg.ActivePromptProfileID) == "" {
		cfg.ActivePromptProfileID = DefaultPromptProfileID
	}
	if cfg.Endpoints == nil {
		cfg.Endpoints = map[ProviderID]string{}
	}
	for k, v := range defaults.Endpoints {
		if strings.TrimSpace(cfg.Endpoints[k]) == "" {
			cfg.Endpoints[k] = v
		}
	}
	if cfg.ModelProfiles == nil {
		cfg.ModelProfiles = map[string]ModelSpec{}
	}
	if cfg.Window.Width < 360 {
		cfg.Window.Width = defaults.Window.Width
	}
	if cfg.Window.Height < 540 {
		cfg.Window.Height = defaults.Window.Height
	}
	if cfg.Media.MaxUploadMiB <= 0 {
		cfg.Media.MaxUploadMiB = defaults.Media.MaxUploadMiB
	}
	if cfg.Media.InlineThresholdMiB <= 0 {
		cfg.Media.InlineThresholdMiB = defaults.Media.InlineThresholdMiB
	}
	if cfg.RecentWorkspaces == nil {
		cfg.RecentWorkspaces = []string{}
	}
	if len(cfg.RecentWorkspaces) > maxRecentWorkspaces {
		cfg.RecentWorkspaces = cfg.RecentWorkspaces[:maxRecentWorkspaces]
	}
}
