package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var reSCPLikeEndpoint = regexp.MustCompile(`^([a-zA-Z0-9._-]+)@([a-zA-Z0-9.-]+):(.+)$`)

// CanonicalRemoteEndpoint normalizes a remote Git repository URL so scheme and hostname are
// lowercase, default ports (443 for https, 22 for ssh) are omitted while non-default ports are
// preserved, SCP-like git@host:path unifies with ssh://git@host/path.git, and path case stays intact.
func CanonicalRemoteEndpoint(rawOrCleanURL string) string {
	trimmed := strings.TrimSpace(rawOrCleanURL)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "://") {
		if m := reSCPLikeEndpoint.FindStringSubmatch(trimmed); len(m) == 4 {
			user := m[1]
			host := strings.ToLower(strings.TrimSpace(m[2]))
			pathClean := strings.TrimSuffix(strings.Trim(m[3], "/"), ".git")
			if pathClean == "" {
				return ""
			}
			return fmt.Sprintf("ssh://%s@%s/%s.git", user, host, pathClean)
		}
		return trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if scheme == "" || host == "" {
		return trimmed
	}
	port := u.Port()
	if (scheme == "https" && port == "443") || (scheme == "ssh" && port == "22") {
		port = ""
	}
	hostPort := host
	if port != "" {
		hostPort = fmt.Sprintf("%s:%s", host, port)
	}
	pathClean := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	userPart := ""
	if u.User != nil && u.User.Username() != "" {
		userPart = u.User.Username() + "@"
	}
	return fmt.Sprintf("%s://%s%s/%s.git", scheme, userPart, hostPort, pathClean)
}

func recentRemoteEntryKey(e RecentRemoteEntry) string {
	branch := strings.TrimSpace(e.Branch)
	if canon := CanonicalRemoteEndpoint(e.URL); canon != "" {
		return canon + "@" + branch
	}
	return strings.ToLower(strings.TrimSpace(e.Host)) + "/" + strings.TrimSpace(e.RepoSlug) + "@" + branch
}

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
	KindText          AttachmentKind = "text"
	KindImage         AttachmentKind = "image"
	KindPDF           AttachmentKind = "pdf"
	KindOfficeDocx    AttachmentKind = "office_docx"
	KindOfficeXlsx    AttachmentKind = "office_xlsx"
	KindOfficePptx    AttachmentKind = "office_pptx"
	KindOfficeHwpx    AttachmentKind = "office_hwpx"
	KindNotebookIpynb AttachmentKind = "notebook_ipynb"
	KindAudio         AttachmentKind = "audio"
	KindVideo         AttachmentKind = "video"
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

const (
	// CurrentWindowLayoutVersion identifies the v0.8.3 wide workbench window layout contract.
	CurrentWindowLayoutVersion = 2
	DefaultWindowWidth         = 1920
	DefaultWindowHeight        = 1080
	MinWindowWidth             = 420
	MinWindowHeight            = 540
	DefaultRightPanelWidth     = 480
	MinRightPanelWidth         = 400
	MaxRightPanelWidth         = 680
	DefaultContentScalePct     = 100
)

// WindowPreferences stores main window geometry, Always-on-Top state, content scale,
// and v0.8.3 wide workbench panel layout state.
type WindowPreferences struct {
	Width               int  `json:"width"`
	Height              int  `json:"height"`
	AlwaysOnTop         bool `json:"alwaysOnTop"`
	ContentScalePct     int  `json:"contentScalePct,omitempty"`
	LayoutVersion       int  `json:"layoutVersion,omitempty"`
	RightPanelWidth     int  `json:"rightPanelWidth,omitempty"`
	RightPanelCollapsed bool `json:"rightPanelCollapsed,omitempty"`
}

// NormalizeRightPanelWidth clamps w to [MinRightPanelWidth, MaxRightPanelWidth],
// treating <= 0 as DefaultRightPanelWidth.
func NormalizeRightPanelWidth(w int) int {
	if w <= 0 {
		return DefaultRightPanelWidth
	}
	if w < MinRightPanelWidth {
		return MinRightPanelWidth
	}
	if w > MaxRightPanelWidth {
		return MaxRightPanelWidth
	}
	return w
}

// NormalizeWindowPreferences normalizes window dimensions, content scale, and panel layout.
// Configs written prior to CurrentWindowLayoutVersion (LayoutVersion < 2) undergo a one-time
// promotion to 1920x1080 and default panel geometry while preserving AlwaysOnTop and ContentScalePct.
func NormalizeWindowPreferences(wp WindowPreferences) WindowPreferences {
	wp.ContentScalePct = NormalizeContentScalePct(wp.ContentScalePct)
	if wp.LayoutVersion < CurrentWindowLayoutVersion {
		wp.Width = DefaultWindowWidth
		wp.Height = DefaultWindowHeight
		wp.RightPanelWidth = DefaultRightPanelWidth
		wp.RightPanelCollapsed = false
		wp.LayoutVersion = CurrentWindowLayoutVersion
		return wp
	}
	if wp.Width <= 0 {
		wp.Width = DefaultWindowWidth
	} else if wp.Width < MinWindowWidth {
		wp.Width = MinWindowWidth
	}
	if wp.Height <= 0 {
		wp.Height = DefaultWindowHeight
	} else if wp.Height < MinWindowHeight {
		wp.Height = MinWindowHeight
	}
	wp.RightPanelWidth = NormalizeRightPanelWidth(wp.RightPanelWidth)
	return wp
}

// NormalizeContentScalePct clamps a percentage to [50, 200] rounded to the nearest 10%.
// A zero value indicates unset preferences and defaults to 100%.
func NormalizeContentScalePct(pct int) int {
	if pct == 0 {
		return DefaultContentScalePct
	}
	if pct < 50 {
		return 50
	}
	if pct > 200 {
		return 200
	}
	return ((pct + 5) / 10) * 10
}

// MediaPreferences configures multimodal upload thresholds and cleanup rules.
type MediaPreferences struct {
	MaxUploadMiB                   int  `json:"maxUploadMiB"`
	InlineThresholdMiB             int  `json:"inlineThresholdMiB"`
	EnableGeminiNativeOffice       bool `json:"enableGeminiNativeOffice"`
	AutoDeleteRemoteOnSessionClose bool `json:"autoDeleteRemoteOnSessionClose"`
}

// SearchConfig configures the active free-tier web search engine and opt-in fallback behavior.
type SearchConfig struct {
	ActiveEngine  string   `json:"activeEngine"`            // "" (OFF) | "exa" | "tavily" | "brave" | "serper" | "firecrawl"
	AutoFallback  bool     `json:"autoFallback"`            // default false (opt-in)
	FallbackOrder []string `json:"fallbackOrder,omitempty"` // default ["exa","tavily","serper","firecrawl","brave"]
	MaxResults    int      `json:"maxResults"`              // default 5 (1..8)
}

var defaultSearchFallbackOrder = []string{"exa", "tavily", "serper", "firecrawl", "brave"}

// IsValidSearchEngine reports whether id is empty (OFF) or one of the 5 supported web search engines.
func IsValidSearchEngine(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "exa", "tavily", "brave", "serper", "firecrawl":
		return true
	default:
		return false
	}
}

// DefaultSearchFallbackOrder returns a copy of the default engine fallback priority order.
func DefaultSearchFallbackOrder() []string {
	out := make([]string, len(defaultSearchFallbackOrder))
	copy(out, defaultSearchFallbackOrder)
	return out
}

// DefaultSearchConfig returns safe initial search settings (web search OFF, AutoFallback false, MaxResults 5).
func DefaultSearchConfig() SearchConfig {
	return SearchConfig{
		ActiveEngine:  "",
		AutoFallback:  false,
		FallbackOrder: DefaultSearchFallbackOrder(),
		MaxResults:    5,
	}
}

// NormalizeSearchConfig canonicalizes engine IDs, clamps MaxResults to 1..8, and completes FallbackOrder.
func NormalizeSearchConfig(sc SearchConfig) SearchConfig {
	active := strings.ToLower(strings.TrimSpace(sc.ActiveEngine))
	if !IsValidSearchEngine(active) {
		active = ""
	}
	maxRes := sc.MaxResults
	if maxRes <= 0 {
		maxRes = 5
	}
	if maxRes > 8 {
		maxRes = 8
	}

	seen := make(map[string]bool, len(defaultSearchFallbackOrder))
	order := make([]string, 0, len(defaultSearchFallbackOrder))
	for _, item := range sc.FallbackOrder {
		norm := strings.ToLower(strings.TrimSpace(item))
		if norm == "" || !IsValidSearchEngine(norm) || seen[norm] {
			continue
		}
		seen[norm] = true
		order = append(order, norm)
	}
	for _, def := range defaultSearchFallbackOrder {
		if !seen[def] {
			seen[def] = true
			order = append(order, def)
		}
	}

	return SearchConfig{
		ActiveEngine:  active,
		AutoFallback:  sc.AutoFallback,
		FallbackOrder: order,
		MaxResults:    maxRes,
	}
}

var skillSlugRegex = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// SkillsConfig configures globally enabled SKILL.md skill identifiers.
type SkillsConfig struct {
	EnabledIDs []string `json:"enabledIds"`
}

// DefaultSkillsConfig returns an empty initialized SkillsConfig.
func DefaultSkillsConfig() SkillsConfig {
	return SkillsConfig{
		EnabledIDs: []string{},
	}
}

// NormalizeSkillsConfig trims, validates (agentskills.io slug 1..64), deduplicates, and sorts EnabledIDs.
func NormalizeSkillsConfig(sc SkillsConfig) SkillsConfig {
	seen := make(map[string]bool, len(sc.EnabledIDs))
	ids := make([]string, 0, len(sc.EnabledIDs))
	for _, raw := range sc.EnabledIDs {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" || len(norm) > 64 || !skillSlugRegex.MatchString(norm) || seen[norm] {
			continue
		}
		seen[norm] = true
		ids = append(ids, norm)
	}
	sort.Strings(ids)
	return SkillsConfig{
		EnabledIDs: ids,
	}
}

// GitHostConfig configures per-host platform type, auth preference, and optional SSH key path.
type GitHostConfig struct {
	Host       string `json:"host"`
	Platform   string `json:"platform"`             // "github" | "gitlab" | "custom"
	AuthMode   string `json:"authMode"`             // "auto" | "cli" | "vault_pat" | "ssh_key" | "anonymous"
	SSHKeyPath string `json:"sshKeyPath,omitempty"` // optional private key path
}

// GitConfig configures external git/gh/glab integration, size limits, and hosts.
type GitConfig struct {
	CustomGitPath  string          `json:"customGitPath,omitempty"`
	MaxRepoSizeMiB int             `json:"maxRepoSizeMiB"` // default 500 (100..2048)
	Hosts          []GitHostConfig `json:"hosts"`
}

// RecentRemoteEntry tracks recently opened remote repositories for quick reconnect.
type RecentRemoteEntry struct {
	URL          string `json:"url"`
	Host         string `json:"host"`
	RepoSlug     string `json:"repoSlug"`
	Branch       string `json:"branch"`
	Platform     string `json:"platform"`
	LastOpenedAt string `json:"lastOpenedAt"`
}

var gitHostRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9.\-:]{0,254}$`)

// IsValidGitPlatform reports whether p is a canonical Git platform tag.
func IsValidGitPlatform(p string) bool {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "github", "gitlab", "custom":
		return true
	default:
		return false
	}
}

// IsValidGitAuthMode reports whether m is a canonical Git authentication mode.
func IsValidGitAuthMode(m string) bool {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "auto", "cli", "vault_pat", "ssh_key", "anonymous":
		return true
	default:
		return false
	}
}

// DefaultGitConfig returns safe defaults with preset github.com & gitlab.com hosts and 500 MiB size cap.
func DefaultGitConfig() GitConfig {
	return GitConfig{
		CustomGitPath:  "",
		MaxRepoSizeMiB: 500,
		Hosts: []GitHostConfig{
			{Host: "github.com", Platform: "github", AuthMode: "auto"},
			{Host: "gitlab.com", Platform: "gitlab", AuthMode: "auto"},
		},
	}
}

// NormalizeGitConfig validates, canonicalizes, clamps size limits (100..2048 MiB), and preserves preset hosts.
func NormalizeGitConfig(gc GitConfig) GitConfig {
	maxMiB := gc.MaxRepoSizeMiB
	if maxMiB <= 0 {
		maxMiB = 500
	}
	if maxMiB < 100 {
		maxMiB = 100
	}
	if maxMiB > 2048 {
		maxMiB = 2048
	}

	seen := make(map[string]bool, len(gc.Hosts)+2)
	hosts := make([]GitHostConfig, 0, len(gc.Hosts)+2)
	appendHost := func(h GitHostConfig) {
		hostNorm := strings.ToLower(strings.TrimSpace(h.Host))
		if hostNorm == "" || strings.Contains(hostNorm, "..") || !gitHostRegex.MatchString(hostNorm) || seen[hostNorm] {
			return
		}
		plat := strings.ToLower(strings.TrimSpace(h.Platform))
		if !IsValidGitPlatform(plat) {
			switch hostNorm {
			case "github.com":
				plat = "github"
			case "gitlab.com":
				plat = "gitlab"
			default:
				plat = "custom"
			}
		}
		auth := strings.ToLower(strings.TrimSpace(h.AuthMode))
		if !IsValidGitAuthMode(auth) {
			auth = "auto"
		}
		sshPath := strings.TrimSpace(h.SSHKeyPath)
		if sshPath != "" {
			sshPath = filepath.Clean(sshPath)
		}
		seen[hostNorm] = true
		hosts = append(hosts, GitHostConfig{
			Host:       hostNorm,
			Platform:   plat,
			AuthMode:   auth,
			SSHKeyPath: sshPath,
		})
	}

	for _, h := range gc.Hosts {
		appendHost(h)
	}
	for _, def := range DefaultGitConfig().Hosts {
		if !seen[def.Host] {
			appendHost(def)
		}
	}

	customGit := strings.TrimSpace(gc.CustomGitPath)
	if customGit != "" {
		customGit = filepath.Clean(customGit)
	}
	return GitConfig{
		CustomGitPath:  customGit,
		MaxRepoSizeMiB: maxMiB,
		Hosts:          hosts,
	}
}

// BrowserConfig configures non-secret Agent Browser settings (always boots OFF fail-closed).
type BrowserConfig struct {
	CustomBrowserPath         string `json:"customBrowserPath,omitempty"`
	DefaultViewport           string `json:"defaultViewport"`           // "desktop" | "tablet" | "mobile"
	IdleTimeoutMinutes        int    `json:"idleTimeoutMinutes"`        // default 10 (clamped 3..30)
	AllowArbitraryPublicHttps bool   `json:"allowArbitraryPublicHttps"` // default false
}

// IsValidBrowserViewport reports whether v is a supported Agent Browser viewport preset.
func IsValidBrowserViewport(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "desktop", "tablet", "mobile":
		return true
	default:
		return false
	}
}

// DefaultBrowserConfig returns safe initial Agent Browser preferences.
func DefaultBrowserConfig() BrowserConfig {
	return BrowserConfig{
		CustomBrowserPath:         "",
		DefaultViewport:           "desktop",
		IdleTimeoutMinutes:        10,
		AllowArbitraryPublicHttps: false,
	}
}

// NormalizeBrowserConfig normalizes viewport preset and clamps IdleTimeoutMinutes to 3..30.
func NormalizeBrowserConfig(bc BrowserConfig) BrowserConfig {
	vp := strings.ToLower(strings.TrimSpace(bc.DefaultViewport))
	if !IsValidBrowserViewport(vp) {
		vp = "desktop"
	}
	idle := bc.IdleTimeoutMinutes
	if idle <= 0 {
		idle = 10
	} else if idle < 3 {
		idle = 3
	} else if idle > 30 {
		idle = 30
	}
	custom := strings.TrimSpace(bc.CustomBrowserPath)
	if custom != "" && !strings.HasPrefix(custom, `\\`) && !strings.HasPrefix(custom, "//") {
		custom = filepath.Clean(custom)
	}
	return BrowserConfig{
		CustomBrowserPath:         custom,
		DefaultViewport:           vp,
		IdleTimeoutMinutes:        idle,
		AllowArbitraryPublicHttps: bc.AllowArbitraryPublicHttps,
	}
}

// NormalizeLocalPreviewOrigin validates and normalizes strict loopback origins
// of the form http://localhost:<port> or http://127.0.0.1:<port> (port 1..65535).
func NormalizeLocalPreviewOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	if !strings.EqualFold(u.Scheme, "http") || u.User != nil || strings.Contains(u.Host, "@") {
		return "", false
	}
	if u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host != "localhost" && host != "127.0.0.1" {
		return "", false
	}
	portStr := strings.TrimSpace(u.Port())
	if portStr == "" {
		return "", false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", false
	}
	return fmt.Sprintf("http://%s:%d", host, port), true
}

// NormalizeRecentLocalPreviews validates, deduplicates, and bounds recent Mode B origins to 5 entries.
func NormalizeRecentLocalPreviews(list []string) []string {
	cleaned := make([]string, 0, maxRecentWorkspaces)
	seen := make(map[string]bool, maxRecentWorkspaces)
	for _, raw := range list {
		norm, ok := NormalizeLocalPreviewOrigin(raw)
		if !ok || seen[norm] {
			continue
		}
		seen[norm] = true
		cleaned = append(cleaned, norm)
		if len(cleaned) >= maxRecentWorkspaces {
			break
		}
	}
	return cleaned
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
	Search                 SearchConfig          `json:"search"`
	Skills                 SkillsConfig          `json:"skills"`
	Git                    GitConfig             `json:"git"`
	Browser                BrowserConfig         `json:"browser"`
	LastWorkspace          string                `json:"lastWorkspace"`
	LastExportDir          string                `json:"lastExportDir,omitempty"`
	RecentWorkspaces       []string              `json:"recentWorkspaces"`
	RecentRemoteRepos      []RecentRemoteEntry   `json:"recentRemoteRepos"`
	RecentLocalPreviews    []string              `json:"recentLocalPreviews,omitempty"`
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
			Width:               DefaultWindowWidth,
			Height:              DefaultWindowHeight,
			AlwaysOnTop:         false,
			ContentScalePct:     DefaultContentScalePct,
			LayoutVersion:       CurrentWindowLayoutVersion,
			RightPanelWidth:     DefaultRightPanelWidth,
			RightPanelCollapsed: false,
		},
		Media: MediaPreferences{
			MaxUploadMiB:                   200,
			InlineThresholdMiB:             15,
			EnableGeminiNativeOffice:       false,
			AutoDeleteRemoteOnSessionClose: false,
		},
		Search:              DefaultSearchConfig(),
		Skills:              DefaultSkillsConfig(),
		Git:                 DefaultGitConfig(),
		Browser:             DefaultBrowserConfig(),
		LastWorkspace:       "",
		RecentWorkspaces:    []string{},
		RecentRemoteRepos:   []RecentRemoteEntry{},
		RecentLocalPreviews: []string{},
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
	cfg, _, err := s.loadConfigWithMigrationUnlocked()
	return cfg, err
}

// LoadConfigWithMigrationState loads config.json and reports whether a one-time
// window layout migration (LayoutVersion < CurrentWindowLayoutVersion) occurred from disk.
func (s *ConfigStore) LoadConfigWithMigrationState() (AppConfig, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadConfigWithMigrationUnlocked()
}

func (s *ConfigStore) loadConfigUnlocked() (AppConfig, error) {
	cfg, _, err := s.loadConfigWithMigrationUnlocked()
	return cfg, err
}

func (s *ConfigStore) loadConfigWithMigrationUnlocked() (AppConfig, bool, error) {
	raw, err := os.ReadFile(s.paths.ConfigFile)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), false, nil
	}
	if err != nil {
		return AppConfig{}, false, fmt.Errorf("read config.json: %w", err)
	}

	cfg := DefaultConfig()
	// Zero Window before unmarshal so legacy v0.8.2 configs omitting layoutVersion
	// read LayoutVersion=0 and undergo one-time promotion cleanly while preserving AlwaysOnTop/ContentScalePct.
	cfg.Window = WindowPreferences{}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return AppConfig{}, false, fmt.Errorf("parse config.json: %w", err)
	}
	migrated := cfg.Window.LayoutVersion < CurrentWindowLayoutVersion
	var rawKeys map[string]json.RawMessage
	_ = json.Unmarshal(raw, &rawKeys)
	normalizeConfig(&cfg)
	// One-time legacy migration: configs written before LastWorkspace existed infer the most recent workspace.
	if _, hasLast := rawKeys["lastWorkspace"]; !hasLast && len(cfg.RecentWorkspaces) > 0 {
		cfg.LastWorkspace = cfg.RecentWorkspaces[0]
	}
	return cfg, migrated, nil
}

// SaveConfig normalizes and atomically persists cfg to config.json.
func (s *ConfigStore) SaveConfig(cfg AppConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveConfigUnlocked(cfg)
}

// UpdateWindowPreferences atomically loads config.json, applies mutate to cfg.Window under
// ConfigStore's mutex, normalizes WindowPreferences, and writes to disk only if changed or migrated.
func (s *ConfigStore) UpdateWindowPreferences(mutate func(wp *WindowPreferences) bool) (WindowPreferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, migrated, err := s.loadConfigWithMigrationUnlocked()
	if err != nil {
		return WindowPreferences{}, err
	}
	before := cfg.Window
	changed := mutate != nil && mutate(&cfg.Window)
	cfg.Window = NormalizeWindowPreferences(cfg.Window)
	if migrated || changed || cfg.Window != before {
		if err := s.saveConfigUnlocked(cfg); err != nil {
			return WindowPreferences{}, err
		}
	}
	return cfg.Window, nil
}

func (s *ConfigStore) saveConfigUnlocked(cfg AppConfig) error {
	normalizeConfig(&cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config.json: %w", err)
	}
	return AtomicWriteFile(s.paths.ConfigFile, data, 0o600)
}

// AddRecentWorkspace sets LastWorkspace and prepends path to RecentWorkspaces (deduped, max 5) in config.json.
func (s *ConfigStore) AddRecentWorkspace(workspacePath string) (AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigUnlocked()
	if err != nil {
		return AppConfig{}, err
	}
	trimmed := strings.TrimSpace(workspacePath)
	if trimmed == "" {
		return AppConfig{}, errors.New("workspace path is empty")
	}

	clean := filepath.Clean(trimmed)
	cfg.LastWorkspace = clean
	next := make([]string, 0, maxRecentWorkspaces)
	next = append(next, clean)
	for _, existing := range cfg.RecentWorkspaces {
		cleanedExisting := filepath.Clean(strings.TrimSpace(existing))
		if cleanedExisting == "" || cleanedExisting == "." || strings.EqualFold(cleanedExisting, clean) {
			continue
		}
		next = append(next, cleanedExisting)
		if len(next) >= maxRecentWorkspaces {
			break
		}
	}
	cfg.RecentWorkspaces = next
	normalizeConfig(&cfg)
	if err := s.saveConfigUnlocked(cfg); err != nil {
		return AppConfig{}, err
	}
	return cfg, nil
}

// SetLastWorkspace explicitly updates LastWorkspace (empty clears auto-restore) without altering recent history.
func (s *ConfigStore) SetLastWorkspace(workspacePath string) (AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigUnlocked()
	if err != nil {
		return AppConfig{}, err
	}
	trimmed := strings.TrimSpace(workspacePath)
	if trimmed == "" {
		cfg.LastWorkspace = ""
	} else {
		cfg.LastWorkspace = filepath.Clean(trimmed)
	}
	normalizeConfig(&cfg)
	if err := s.saveConfigUnlocked(cfg); err != nil {
		return AppConfig{}, err
	}
	return cfg, nil
}

// RemoveWorkspacePath removes workspacePath from RecentWorkspaces and clears LastWorkspace if it matches.
func (s *ConfigStore) RemoveWorkspacePath(workspacePath string) (AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigUnlocked()
	if err != nil {
		return AppConfig{}, err
	}
	trimmed := strings.TrimSpace(workspacePath)
	if trimmed == "" {
		return cfg, nil
	}
	clean := filepath.Clean(trimmed)
	changed := false
	if cfg.LastWorkspace != "" && strings.EqualFold(filepath.Clean(cfg.LastWorkspace), clean) {
		cfg.LastWorkspace = ""
		changed = true
	}
	next := make([]string, 0, len(cfg.RecentWorkspaces))
	for _, existing := range cfg.RecentWorkspaces {
		if strings.EqualFold(filepath.Clean(strings.TrimSpace(existing)), clean) {
			changed = true
			continue
		}
		next = append(next, existing)
	}
	if changed {
		cfg.RecentWorkspaces = next
		normalizeConfig(&cfg)
		if err := s.saveConfigUnlocked(cfg); err != nil {
			return AppConfig{}, err
		}
	}
	return cfg, nil
}

// PruneInvalidWorkspaces removes LastWorkspace and RecentWorkspaces entries for which isValid returns false.
func (s *ConfigStore) PruneInvalidWorkspaces(isValid func(string) bool) (AppConfig, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigUnlocked()
	if err != nil {
		return AppConfig{}, false, err
	}
	if isValid == nil {
		return cfg, false, nil
	}

	changed := false
	if cfg.LastWorkspace != "" && !isValid(cfg.LastWorkspace) {
		cfg.LastWorkspace = ""
		changed = true
	}
	next := make([]string, 0, len(cfg.RecentWorkspaces))
	for _, existing := range cfg.RecentWorkspaces {
		if !isValid(existing) {
			changed = true
			continue
		}
		next = append(next, existing)
	}
	if changed {
		cfg.RecentWorkspaces = next
		normalizeConfig(&cfg)
		if err := s.saveConfigUnlocked(cfg); err != nil {
			return AppConfig{}, false, err
		}
	}
	return cfg, changed, nil
}

// AddRecentRemoteRepo prepends entry to RecentRemoteRepos (deduped, max 5) in config.json.
func (s *ConfigStore) AddRecentRemoteRepo(entry RecentRemoteEntry) (AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigUnlocked()
	if err != nil {
		return AppConfig{}, err
	}
	cleanURL := strings.TrimSpace(entry.URL)
	if cleanURL == "" {
		return AppConfig{}, errors.New("remote repository URL is empty")
	}
	entry.URL = cleanURL
	entry.Host = strings.ToLower(strings.TrimSpace(entry.Host))
	entry.RepoSlug = strings.TrimSpace(entry.RepoSlug)
	entry.Branch = strings.TrimSpace(entry.Branch)
	if !IsValidGitPlatform(entry.Platform) {
		entry.Platform = "custom"
	}

	next := make([]RecentRemoteEntry, 0, maxRecentWorkspaces)
	next = append(next, entry)
	newKey := recentRemoteEntryKey(entry)
	for _, existing := range cfg.RecentRemoteRepos {
		if strings.TrimSpace(existing.URL) == "" || recentRemoteEntryKey(existing) == newKey {
			continue
		}
		next = append(next, existing)
		if len(next) >= maxRecentWorkspaces {
			break
		}
	}
	cfg.RecentRemoteRepos = next
	normalizeConfig(&cfg)
	if err := s.saveConfigUnlocked(cfg); err != nil {
		return AppConfig{}, err
	}
	return cfg, nil
}

// RemoveRecentRemoteRepo removes entries matching rawURL or host+repoSlug from RecentRemoteRepos.
func (s *ConfigStore) RemoveRecentRemoteRepo(rawURL string) (AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigUnlocked()
	if err != nil {
		return AppConfig{}, err
	}
	target := strings.TrimSpace(rawURL)
	if target == "" {
		return cfg, nil
	}
	next := make([]RecentRemoteEntry, 0, len(cfg.RecentRemoteRepos))
	changed := false
	for _, existing := range cfg.RecentRemoteRepos {
		if strings.EqualFold(strings.TrimSpace(existing.URL), target) {
			changed = true
			continue
		}
		next = append(next, existing)
	}
	if changed {
		cfg.RecentRemoteRepos = next
		normalizeConfig(&cfg)
		if err := s.saveConfigUnlocked(cfg); err != nil {
			return AppConfig{}, err
		}
	}
	return cfg, nil
}

// AddRecentLocalPreview validates and prepends a strict loopback origin to RecentLocalPreviews (deduped, max 5).
func (s *ConfigStore) AddRecentLocalPreview(rawOrigin string) (AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	norm, ok := NormalizeLocalPreviewOrigin(rawOrigin)
	if !ok {
		return AppConfig{}, errors.New("ERR_BROWSER_LOCAL_ORIGIN_MISMATCH: http://localhost:<port> 또는 http://127.0.0.1:<port> 형식만 허용됩니다")
	}

	cfg, err := s.loadConfigUnlocked()
	if err != nil {
		return AppConfig{}, err
	}
	next := append([]string{norm}, cfg.RecentLocalPreviews...)
	cfg.RecentLocalPreviews = NormalizeRecentLocalPreviews(next)
	normalizeConfig(&cfg)
	if err := s.saveConfigUnlocked(cfg); err != nil {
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

// SetLastExportDir atomically persists the most recently used export directory.
func (s *ConfigStore) SetLastExportDir(dir string) error {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if clean == "" || clean == "." || !filepath.IsAbs(clean) {
		return errors.New("export directory must be an absolute path")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.loadConfigUnlocked()
	if err != nil {
		return err
	}
	cfg.LastExportDir = clean
	return s.saveConfigUnlocked(cfg)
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
	cfg.Window = NormalizeWindowPreferences(cfg.Window)
	if cfg.Media.MaxUploadMiB <= 0 {
		cfg.Media.MaxUploadMiB = defaults.Media.MaxUploadMiB
	}
	if cfg.Media.InlineThresholdMiB <= 0 {
		cfg.Media.InlineThresholdMiB = defaults.Media.InlineThresholdMiB
	}
	cfg.Search = NormalizeSearchConfig(cfg.Search)
	cfg.Skills = NormalizeSkillsConfig(cfg.Skills)
	cfg.Git = NormalizeGitConfig(cfg.Git)
	cfg.Browser = NormalizeBrowserConfig(cfg.Browser)
	cfg.RecentLocalPreviews = NormalizeRecentLocalPreviews(cfg.RecentLocalPreviews)
	cfg.LastWorkspace = strings.TrimSpace(cfg.LastWorkspace)
	if cfg.LastWorkspace != "" {
		cfg.LastWorkspace = filepath.Clean(cfg.LastWorkspace)
	}
	cfg.LastExportDir = strings.TrimSpace(cfg.LastExportDir)
	if cfg.LastExportDir != "" {
		cfg.LastExportDir = filepath.Clean(cfg.LastExportDir)
	}
	cleanedRemote := make([]RecentRemoteEntry, 0, maxRecentWorkspaces)
	seenRemote := make(map[string]bool, maxRecentWorkspaces)
	for _, rr := range cfg.RecentRemoteRepos {
		urlTrim := strings.TrimSpace(rr.URL)
		if urlTrim == "" {
			continue
		}
		rr.URL = urlTrim
		rr.Host = strings.ToLower(strings.TrimSpace(rr.Host))
		rr.RepoSlug = strings.TrimSpace(rr.RepoSlug)
		rr.Branch = strings.TrimSpace(rr.Branch)
		if !IsValidGitPlatform(rr.Platform) {
			rr.Platform = "custom"
		}
		k := recentRemoteEntryKey(rr)
		if seenRemote[k] {
			continue
		}
		seenRemote[k] = true
		cleanedRemote = append(cleanedRemote, rr)
		if len(cleanedRemote) >= maxRecentWorkspaces {
			break
		}
	}
	cfg.RecentRemoteRepos = cleanedRemote
	cleanedRecents := make([]string, 0, len(cfg.RecentWorkspaces))
	for _, p := range cfg.RecentWorkspaces {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		clean := filepath.Clean(trimmed)
		dup := false
		for _, prev := range cleanedRecents {
			if strings.EqualFold(prev, clean) {
				dup = true
				break
			}
		}
		if !dup {
			cleanedRecents = append(cleanedRecents, clean)
			if len(cleanedRecents) >= maxRecentWorkspaces {
				break
			}
		}
	}
	cfg.RecentWorkspaces = cleanedRecents
}
