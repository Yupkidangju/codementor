package search

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"codementor/internal/secret"
	"codementor/internal/session"
)

// EngineID identifies one of the 5 supported free-tier web search providers.
type EngineID string

const (
	EngineExa       EngineID = "exa"
	EngineTavily    EngineID = "tavily"
	EngineBrave     EngineID = "brave"
	EngineSerper    EngineID = "serper"
	EngineFirecrawl EngineID = "firecrawl"
)

const (
	// HTTPTimeout limits outbound search and extract API calls (spec.md §10.5).
	HTTPTimeout = 15 * time.Second
	// MaxHTTPResponseBytes bounds HTTP response body reading to 1 MiB.
	MaxHTTPResponseBytes = 1 << 20
	// DefaultMaxResults is the default number of web search results requested per call.
	DefaultMaxResults = 5
	// MaxResultsCap caps results per web_search call to conserve credits.
	MaxResultsCap = 8
	// MaxQueryRunes caps outbound sanitized search query length.
	MaxQueryRunes = 400
	// MaxSearchToolBytes caps each web_search tool response returned to the model (12 KiB).
	MaxSearchToolBytes = 12288
	// MaxExtractToolBytes caps each web_extract tool response returned to the model (16 KiB).
	MaxExtractToolBytes = 16384
)

const (
	ErrCodeSearchAuth        = "ERR_SEARCH_AUTH"
	ErrCodeSearchQuota       = "ERR_SEARCH_QUOTA"
	ErrCodeSearchUpstream    = "ERR_SEARCH_UPSTREAM"
	ErrCodeSearchSSRF        = "ERR_SEARCH_SSRF"
	ErrCodeSearchUnsupported = "ERR_SEARCH_UNSUPPORTED"
)

// AllEngines returns the 5 supported engines in canonical display order.
func AllEngines() []EngineID {
	return []EngineID{EngineExa, EngineTavily, EngineBrave, EngineSerper, EngineFirecrawl}
}

// IsValidEngine reports whether id is one of the 5 supported engines.
func IsValidEngine(id EngineID) bool {
	switch id {
	case EngineExa, EngineTavily, EngineBrave, EngineSerper, EngineFirecrawl:
		return true
	default:
		return false
	}
}

// VaultSlot returns the Vault v2 slot name (`search:<engine>`) for id.
func VaultSlot(id EngineID) string {
	return secret.SearchSlot(string(id))
}

// SearchCapabilities describes an engine's runtime features, free tier summary, and Layer 5 guidance.
type SearchCapabilities struct {
	EngineID               EngineID `json:"engineId"`
	DisplayName            string   `json:"displayName"`
	FreeTierSummary        string   `json:"freeTierSummary"`
	QueryStyle             string   `json:"queryStyle"` // "semantic" | "keyword" | "hybrid"
	SupportsContentExtract bool     `json:"supportsContentExtract"`
	SupportsTimeRange      bool     `json:"supportsTimeRange"`
	SupportsDomainFilter   bool     `json:"supportsDomainFilter"`
	SupportsCategories     bool     `json:"supportsCategories"`
	SupportedCategories    []string `json:"supportedCategories,omitempty"`
	SupportsSearchDepth    bool     `json:"supportsSearchDepth"`
	SupportsVerticals      bool     `json:"supportsVerticals"`
	SupportedVerticals     []string `json:"supportedVerticals,omitempty"`
	SupportsLocale         bool     `json:"supportsLocale"`
	GuidancePrompt         string   `json:"guidancePrompt"`
}

// SearchRequest holds normalized inputs for a web_search call.
type SearchRequest struct {
	Query          string   `json:"query"`
	MaxResults     int      `json:"maxResults,omitempty"`
	TimeRange      string   `json:"timeRange,omitempty"` // day | week | month | year
	IncludeDomains []string `json:"includeDomains,omitempty"`
	ExcludeDomains []string `json:"excludeDomains,omitempty"`
	Category       string   `json:"category,omitempty"`    // Exa category
	SearchDepth    string   `json:"searchDepth,omitempty"` // Tavily: basic | advanced
	Vertical       string   `json:"vertical,omitempty"`    // Serper: web | news | scholar
	Country        string   `json:"country,omitempty"`     // 2-letter ISO
	Language       string   `json:"language,omitempty"`    // 2-letter ISO
}

// SearchResult holds normalized search results from an adapter.
type SearchResult struct {
	EngineID    EngineID                   `json:"engineId"`
	DisplayName string                     `json:"displayName"`
	Sources     []session.SearchSourceItem `json:"sources"`
}

// ExtractResult holds normalized page content returned by web_extract.
type ExtractResult struct {
	EngineID    EngineID `json:"engineId"`
	DisplayName string   `json:"displayName"`
	URL         string   `json:"url"`
	Title       string   `json:"title,omitempty"`
	Content     string   `json:"content"`
}

// TestResult captures the outcome of Settings connection verification (`"golang"` 1 result).
type TestResult struct {
	EngineID    EngineID `json:"engineId"`
	OK          bool     `json:"ok"`
	LatencyMs   int64    `json:"latencyMs"`
	ResultCount int      `json:"resultCount"`
	ErrorCode   string   `json:"errorCode,omitempty"`
	Message     string   `json:"message"`
}

// SearchError represents a classified, sanitized error from a web search or extract call.
type SearchError struct {
	EngineID   EngineID
	Code       string
	StatusCode int
	Message    string
	Retryable  bool
}

func (e *SearchError) Error() string {
	if e == nil {
		return ""
	}
	msg := secret.Sanitize(e.Message)
	if e.Code != "" {
		return fmt.Sprintf("%s (%s): %s", e.Code, e.EngineID, msg)
	}
	return msg
}

// EngineAdapter abstracts one HTTP REST search/extract provider without external SDK dependencies.
type EngineAdapter interface {
	Capabilities() SearchCapabilities
	DefaultBaseURL() string
	Search(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, req SearchRequest) (SearchResult, error)
	Extract(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, targetURL string) (ExtractResult, error)
}

// TruncateUTF8Bytes truncates s to at most maxBytes without splitting a multi-byte UTF-8 rune.
func TruncateUTF8Bytes(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		return "", len(s) > 0
	}
	if len(s) <= maxBytes {
		return s, false
	}
	cut := 0
	for idx := range s {
		if idx > maxBytes {
			break
		}
		cut = idx
	}
	for cut > 0 && !utf8.ValidString(s[:cut]) {
		cut--
	}
	if cut == 0 {
		// Handle very first rune wider than maxBytes.
		_, size := utf8.DecodeRuneInString(s)
		if size <= maxBytes {
			return s[:size], len(s) > size
		}
		return "", len(s) > 0
	}
	return s[:cut], true
}

// TruncateRunes limits s to maxRunes Unicode code points.
func TruncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes])
}

func clampMaxResults(n int) int {
	if n <= 0 {
		return DefaultMaxResults
	}
	if n > MaxResultsCap {
		return MaxResultsCap
	}
	return n
}

func readBoundedBody(r io.Reader) ([]byte, error) {
	limited := io.LimitReader(r, MaxHTTPResponseBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if len(data) > MaxHTTPResponseBytes {
		return nil, fmt.Errorf("HTTP response exceeded %d byte safety limit", MaxHTTPResponseBytes)
	}
	return data, nil
}

func classifyHTTPError(engine EngineID, status int, body []byte) *SearchError {
	code := ErrCodeSearchUpstream
	retryable := status >= 500 || status == http.StatusRequestTimeout
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		code = ErrCodeSearchAuth
		retryable = false
	case http.StatusPaymentRequired, http.StatusTooManyRequests:
		code = ErrCodeSearchQuota
		retryable = true
	}

	snippet := extractErrorDetail(body)
	if snippet == "" {
		snippet = fmt.Sprintf("HTTP %d %s", status, http.StatusText(status))
	} else {
		snippet = fmt.Sprintf("HTTP %d: %s", status, snippet)
	}
	return &SearchError{
		EngineID:   engine,
		Code:       code,
		StatusCode: status,
		Message:    secret.Sanitize(snippet),
		Retryable:  retryable,
	}
}

func extractErrorDetail(body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err == nil {
		for _, k := range []string{"message", "error", "detail"} {
			switch v := payload[k].(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return TruncateRunes(strings.TrimSpace(v), 220)
				}
			case map[string]any:
				if msg, ok := v["message"].(string); ok && strings.TrimSpace(msg) != "" {
					return TruncateRunes(strings.TrimSpace(msg), 220)
				}
			}
		}
	}
	return TruncateRunes(strings.Join(strings.Fields(trimmed), " "), 220)
}

func cleanStringList(items []string, limit int) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(items), limit))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		c := strings.TrimSpace(item)
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func timeRangeToDays(tr string) int {
	switch strings.ToLower(strings.TrimSpace(tr)) {
	case "day":
		return 1
	case "week":
		return 7
	case "month":
		return 30
	case "year":
		return 365
	default:
		return 0
	}
}
