package browser

import (
	"errors"
	"strings"
	"time"
)

// BrowserMode identifies the mutually exclusive runtime grounding mode (always boots ModeOff).
type BrowserMode string

const (
	ModeOff          BrowserMode = "off"
	ModeExternalWeb  BrowserMode = "external_web"
	ModeLocalPreview BrowserMode = "local_preview"
)

// IsValidBrowserMode reports whether m is one of the canonical BrowserMode values.
func IsValidBrowserMode(m BrowserMode) bool {
	switch m {
	case ModeOff, ModeExternalWeb, ModeLocalPreview:
		return true
	default:
		return false
	}
}

// ViewportPreset selects one of the 3 fixed responsive viewport presets
// (desktop 1280x800, tablet 768x1024, mobile 390x844; max 1280x1024 px and <= 1,024,000 total pixels).
type ViewportPreset string

const (
	ViewportDesktop ViewportPreset = "desktop"
	ViewportTablet  ViewportPreset = "tablet"
	ViewportMobile  ViewportPreset = "mobile"
)

// ViewportDimensions resolves a preset string to bounded pixel dimensions and canonical preset name.
func ViewportDimensions(preset string) (width int, height int, norm ViewportPreset) {
	switch ViewportPreset(strings.ToLower(strings.TrimSpace(preset))) {
	case ViewportMobile:
		return 390, 844, ViewportMobile
	case ViewportTablet:
		return 768, 1024, ViewportTablet
	default:
		return 1280, 800, ViewportDesktop
	}
}

const (
	MaxViewportWidth       = 1280
	MaxViewportHeight      = 1024
	MaxScreenshotPixels    = 1280 * 800 // 1,024,000 px
	MaxSnapshotBytes       = 24 * 1024
	MaxConsoleNetworkBytes = 16 * 1024
	MaxScreenshotPNGBytes  = 1536 * 1024
	MaxScreenshotBytes     = 2 * 1024 * 1024
	MaxInMemoryCaptures    = 20
	MaxConsoleEntries      = 50
	MaxNetworkFailures     = 30
	PageLoadTimeout        = 15 * time.Second
	DefaultIdleTimeout     = 10 * time.Minute
	MaxCDPReadBytes        = 16 * 1024 * 1024
	MaxSafeTargets         = 80
)

const (
	CodeBrowserUnavailable         = "ERR_BROWSER_UNAVAILABLE"
	CodeBrowserUnsafePath          = "ERR_BROWSER_UNSAFE_PATH"
	CodeBrowserDisabled            = "ERR_BROWSER_DISABLED"
	CodeBrowserModeMismatch        = "ERR_BROWSER_MODE_MISMATCH"
	CodeBrowserSSRFBlocked         = "ERR_BROWSER_SSRF_BLOCKED"
	CodeBrowserLocalOriginMismatch = "ERR_BROWSER_LOCAL_ORIGIN_MISMATCH"
	CodeBrowserOriginNotGrounded   = "ERR_BROWSER_ORIGIN_NOT_GROUNDED"
	CodeBrowserWriteBlocked        = "ERR_BROWSER_WRITE_BLOCKED"
	CodeBrowserTargetInvalid       = "ERR_BROWSER_TARGET_INVALID"
	CodeBrowserScreenshotTooLarge  = "ERR_BROWSER_SCREENSHOT_TOO_LARGE"
	CodeBrowserTimeout             = "ERR_BROWSER_TIMEOUT"
)

var (
	ErrBrowserUnavailable         = errors.New("ERR_BROWSER_UNAVAILABLE: 시스템 Edge/Chrome 브라우저를 찾지 못했습니다")
	ErrUnsafeBrowserPath          = errors.New("ERR_BROWSER_UNSAFE_PATH: 허용되지 않는 브라우저 경로입니다")
	ErrBrowserDisabled            = errors.New("ERR_BROWSER_DISABLED: 브라우저 모드가 꺼져 있습니다")
	ErrBrowserModeMismatch        = errors.New("ERR_BROWSER_MODE_MISMATCH: 현재 브라우저 모드와 요청 URL이 일치하지 않습니다")
	ErrBrowserSSRFBlocked         = errors.New("ERR_BROWSER_SSRF_BLOCKED: 허용되지 않는 네트워크 또는 사설 IP 대상입니다")
	ErrBrowserLocalOriginMismatch = errors.New("ERR_BROWSER_LOCAL_ORIGIN_MISMATCH: 승인된 단일 로컬 프리뷰 오리진과 일치하지 않습니다")
	ErrBrowserOriginNotGrounded   = errors.New("ERR_BROWSER_ORIGIN_NOT_GROUNDED: 사용자 입력 또는 금턴 검색 결과에 근거한 오리진이 아닙니다")
	ErrBrowserWriteBlocked        = errors.New("ERR_BROWSER_WRITE_BLOCKED: 비파괴 가드레일에 의해 쓰기 또는 변경 요청이 차단되었습니다")
	ErrBrowserTargetInvalid       = errors.New("ERR_BROWSER_TARGET_INVALID: 유효하지 않거나 허용되지 않는 UI 인터랙션 대상입니다")
	ErrBrowserScreenshotTooLarge  = errors.New("ERR_BROWSER_SCREENSHOT_TOO_LARGE: 스크린샷이 최대 용량(2 MiB)을 초과했습니다")
	ErrBrowserTimeout             = errors.New("ERR_BROWSER_TIMEOUT: 브라우저 응답 시간이 초과되었습니다")
)

// ClassifyErrorCode maps known sentinel errors to standardized ERR_BROWSER_* codes.
func ClassifyErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrUnsafeBrowserPath):
		return CodeBrowserUnsafePath
	case errors.Is(err, ErrBrowserUnavailable):
		return CodeBrowserUnavailable
	case errors.Is(err, ErrBrowserDisabled):
		return CodeBrowserDisabled
	case errors.Is(err, ErrBrowserModeMismatch):
		return CodeBrowserModeMismatch
	case errors.Is(err, ErrBrowserSSRFBlocked):
		return CodeBrowserSSRFBlocked
	case errors.Is(err, ErrBrowserLocalOriginMismatch):
		return CodeBrowserLocalOriginMismatch
	case errors.Is(err, ErrBrowserOriginNotGrounded):
		return CodeBrowserOriginNotGrounded
	case errors.Is(err, ErrBrowserWriteBlocked):
		return CodeBrowserWriteBlocked
	case errors.Is(err, ErrBrowserTargetInvalid):
		return CodeBrowserTargetInvalid
	case errors.Is(err, ErrBrowserScreenshotTooLarge):
		return CodeBrowserScreenshotTooLarge
	case errors.Is(err, ErrBrowserTimeout):
		return CodeBrowserTimeout
	default:
		msg := err.Error()
		if idx := strings.Index(msg, ":"); idx > 0 && strings.HasPrefix(msg, "ERR_BROWSER_") {
			return msg[:idx]
		}
		return "ERR_BROWSER_INTERNAL"
	}
}

// Diagnostics describes the resolved local Edge/Chrome installation status.
type Diagnostics struct {
	Available       bool   `json:"available"`
	BrowserName     string `json:"browserName"`
	ExecutablePath  string `json:"executablePath"`
	UsingCustomPath bool   `json:"usingCustomPath"`
	Error           string `json:"error,omitempty"`
}

// Status reports live runtime browser session state for UI diagnostics and banners.
type Status struct {
	Mode           BrowserMode    `json:"mode"`
	Connected      bool           `json:"connected"`
	Running        bool           `json:"running"`
	ApprovedOrigin string         `json:"approvedOrigin,omitempty"`
	CurrentURL     string         `json:"currentUrl,omitempty"`
	PageTitle      string         `json:"pageTitle,omitempty"`
	Viewport       ViewportPreset `json:"viewport"`
	CaptureEpoch   uint64         `json:"captureEpoch,omitempty"`
	BrowserName    string         `json:"browserName,omitempty"`
	BrowserPath    string         `json:"browserPath,omitempty"`
	Diagnostics    Diagnostics    `json:"diagnostics"`
	Error          string         `json:"error,omitempty"`
}

// LocalProbeResult summarizes a 1-shot user-initiated loopback preview connectivity check.
type LocalProbeResult struct {
	Origin     string `json:"origin"`
	Reachable  bool   `json:"reachable"`
	StatusCode int    `json:"statusCode,omitempty"`
	Title      string `json:"title,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}

// CapturedFrame keeps screenshot bytes strictly in bounded process memory (never written to session JSON).
type CapturedFrame struct {
	CaptureID  string
	URL        string
	Viewport   ViewportPreset
	MimeType   string
	Data       []byte
	Width      int
	Height     int
	CapturedAt time.Time
}

// CapturePreview returns an in-memory screenshot thumbnail/zoom payload or marks Expired=true after restart/eviction.
type CapturePreview struct {
	CaptureID string `json:"captureId"`
	URL       string `json:"url,omitempty"`
	Viewport  string `json:"viewport,omitempty"`
	MimeType  string `json:"mimeType,omitempty"`
	DataURI   string `json:"dataUri,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Expired   bool   `json:"expired"`
}

// OpenResult summarizes a completed page navigation.
type OpenResult struct {
	URL           string         `json:"url"`
	Title         string         `json:"title"`
	StatusCode    int            `json:"statusCode"`
	Viewport      ViewportPreset `json:"viewport"`
	ViewportWidth int            `json:"viewportWidth"`
	ConsoleErrs   int            `json:"consoleErrs"`
	NetworkErrs   int            `json:"networkErrs"`
	Summary       string         `json:"summary"`
}

// SafeTargetInfo describes one candidate UI control issued during Snapshot for click_safe.
type SafeTargetInfo struct {
	TargetID     string `json:"targetId"`
	BackendNode  int64  `json:"-"`
	Tag          string `json:"tag"`
	Role         string `json:"role,omitempty"`
	InputType    string `json:"inputType,omitempty"`
	Name         string `json:"name"`
	Href         string `json:"href,omitempty"`
	TargetAttr   string `json:"targetAttr,omitempty"`
	HasDownload  bool   `json:"hasDownload,omitempty"`
	InsideForm   bool   `json:"insideForm,omitempty"`
	ContentEdit  bool   `json:"contentEditable,omitempty"`
	AriaExpanded string `json:"ariaExpanded,omitempty"`
	Disabled     bool   `json:"disabled,omitempty"`
	CenterX      float64
	CenterY      float64
	Visible      bool
}

// SnapshotResult returns sanitized Accessibility Tree + layout hints + safe target registry summary.
type SnapshotResult struct {
	URL             string           `json:"url"`
	Title           string           `json:"title"`
	Viewport        ViewportPreset   `json:"viewport"`
	Text            string           `json:"text"`
	Truncated       bool             `json:"truncated"`
	Targets         []SafeTargetInfo `json:"targets,omitempty"`
	OverflowX       bool             `json:"overflowX"`
	ConsoleErrs     int              `json:"consoleErrs"`
	NetworkErrs     int              `json:"networkErrs"`
}

// ScreenshotResult contains captured image bytes (transient) and metadata for advisor vision + ring buffer.
type ScreenshotResult struct {
	CaptureID string         `json:"captureId"`
	URL       string         `json:"url"`
	Viewport  ViewportPreset `json:"viewport"`
	Width     int            `json:"width"`
	Height    int            `json:"height"`
	MimeType  string         `json:"mimeType"`
	Data      []byte         `json:"-"`
	SizeBytes int            `json:"sizeBytes"`
}

// ConsoleNetworkResult summarizes bounded, secret-redacted browser console and failed/blocked network events.
type ConsoleNetworkResult struct {
	URL          string `json:"url"`
	ConsoleErrs  int    `json:"consoleErrs"`
	ConsoleWarns int    `json:"consoleWarns"`
	NetworkErrs  int    `json:"networkErrs"`
	BlockedCount int    `json:"blockedCount"`
	Text         string `json:"text"`
	Truncated    bool   `json:"truncated"`
}

// InteractAction restricts UI interaction strictly to scroll, viewport preset change, or click_safe.
type InteractAction string

const (
	InteractScroll    InteractAction = "scroll"
	InteractViewport  InteractAction = "viewport"
	InteractClickSafe InteractAction = "click_safe"
)

// InteractRequest specifies one non-destructive interaction step.
type InteractRequest struct {
	Action    InteractAction `json:"action"`
	Direction string         `json:"direction,omitempty"` // up | down | top | bottom
	Preset    ViewportPreset `json:"preset,omitempty"`    // desktop | tablet | mobile
	TargetID  string         `json:"targetId,omitempty"`  // snapshot-issued b1..bN
}

// InteractResult describes the outcome and post-action state delta after Interact.
type InteractResult struct {
	Action      InteractAction `json:"action"`
	URL         string         `json:"url"`
	Viewport    ViewportPreset `json:"viewport"`
	ConsoleErrs int            `json:"consoleErrs"`
	NetworkErrs int            `json:"networkErrs"`
	Summary     string         `json:"summary"`
}
