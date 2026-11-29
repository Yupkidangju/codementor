package llm

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"codementor/internal/session"
)

var (
	ErrInsecureEndpoint = errors.New("insecure HTTP endpoint is only allowed for loopback openai_compat servers")
	ErrInsecureTransfer = errors.New("non-HTTPS follow-up URL rejected by TLS policy")
)

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// SameOrigin reports whether a and b share exact scheme and host (authority).
func SameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// ValidateEndpointURL normalizes rawURL and enforces HTTPS for all remote endpoints.
// Plain HTTP is permitted ONLY for loopback localhost/127.0.0.1/[::1] under openai_compat.
func ValidateEndpointURL(provider session.ProviderID, rawURL string) (normalized string, isLocal bool, err error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		defaults := session.DefaultConfig().Endpoints
		trimmed = defaults[provider]
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false, fmt.Errorf("invalid endpoint URL %q", rawURL)
	}

	scheme := strings.ToLower(u.Scheme)
	isLoopback := isLoopbackHost(u.Hostname())

	switch scheme {
	case "https":
		normalized = strings.TrimRight(u.String(), "/")
		return normalized, isLoopback && provider == session.ProviderOpenAICompat, nil
	case "http":
		if provider == session.ProviderOpenAICompat && isLoopback {
			normalized = strings.TrimRight(u.String(), "/")
			return normalized, true, nil
		}
		return "", false, ErrInsecureEndpoint
	default:
		return "", false, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
}

// ValidateFollowUpTransferURL validates server-supplied follow-up URLs (such as resumable upload locations)
// before any request or credential is transmitted. HTTPS is mandatory unless allowSameLoopbackHTTP is true
// and the destination remains on the same loopback HTTP origin.
func ValidateFollowUpTransferURL(initialOrigin *url.URL, allowLoopbackHTTP bool, rawURL string) (parsed *url.URL, sameOrigin bool, err error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil {
		return nil, false, fmt.Errorf("%w: invalid follow-up URL", ErrInsecureTransfer)
	}
	scheme := strings.ToLower(u.Scheme)
	sameOrig := SameOrigin(initialOrigin, u)
	switch scheme {
	case "https":
		return u, sameOrig, nil
	case "http":
		if allowLoopbackHTTP &&
			initialOrigin != nil &&
			strings.EqualFold(initialOrigin.Scheme, "http") &&
			isLoopbackHost(initialOrigin.Hostname()) &&
			isLoopbackHost(u.Hostname()) &&
			sameOrig {
			return u, true, nil
		}
		return nil, false, fmt.Errorf("%w: follow-up scheme %q is not HTTPS", ErrInsecureTransfer, u.Scheme)
	default:
		return nil, false, fmt.Errorf("%w: unsupported follow-up scheme %q", ErrInsecureTransfer, u.Scheme)
	}
}

// NewSecureHTTPClient returns an HTTP client enforcing TLS 1.2+ and safe redirect handling.
func NewSecureHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
			ResponseHeaderTimeout: 30 * time.Second,
		},
		CheckRedirect: CheckSafeRedirect,
	}
}

// NewStreamingHTTPClient returns a context-driven streaming HTTP client with TLS 1.2+ and safe redirect handling.
func NewStreamingHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 0,
		Transport: &http.Transport{
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
			ResponseHeaderTimeout: 60 * time.Second,
		},
		CheckRedirect: CheckSafeRedirect,
	}
}

// CheckSafeRedirect enforces TLS-downgrade protection and origin-bound credential stripping on redirects.
// Exposed so custom http.Client instances (including tests) can attach the exact production redirect policy.
func CheckSafeRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("stopped after 5 redirects")
	}
	if len(via) == 0 {
		return nil
	}
	initial := via[0].URL
	targetScheme := strings.ToLower(req.URL.Scheme)
	initScheme := strings.ToLower(initial.Scheme)

	if targetScheme != "https" {
		allowLoopbackStay := initScheme == "http" &&
			targetScheme == "http" &&
			isLoopbackHost(initial.Hostname()) &&
			isLoopbackHost(req.URL.Hostname()) &&
			strings.EqualFold(req.URL.Host, initial.Host)
		if !allowLoopbackStay {
			return fmt.Errorf("%w: redirect to %s blocked", ErrInsecureTransfer, req.URL.Scheme)
		}
	}

	if !SameOrigin(req.URL, initial) {
		req.Header.Del("Authorization")
		req.Header.Del("x-api-key")
		req.Header.Del("x-goog-api-key")
		req.Header.Del("X-Subscription-Token")
		req.Header.Del("Private-Token")
	}
	return nil
}
