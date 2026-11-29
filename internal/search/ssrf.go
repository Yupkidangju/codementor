package search

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// IPResolver resolves a hostname to IP addresses (injectable for deterministic unit testing).
type IPResolver func(ctx context.Context, host string) ([]net.IP, error)

var blockedPrefixes = func() []netip.Prefix {
	cidrs := []string{
		"0.0.0.0/8",
		"10.0.0.0/8",
		"100.64.0.0/10",   // CGNAT
		"127.0.0.0/8",     // Loopback
		"169.254.0.0/16",  // Link-local / Cloud metadata
		"172.16.0.0/12",   // RFC1918
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // TEST-NET-1
		"192.168.0.0/16",  // RFC1918
		"198.18.0.0/15",   // Benchmarking
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"224.0.0.0/4",     // Multicast
		"240.0.0.0/4",     // Reserved / Broadcast
		"::/128",          // Unspecified
		"::1/128",         // Loopback
		"100::/64",        // Discard-only
		"2001:db8::/32",   // Documentation
		"64:ff9b::/96",    // NAT64
		"fc00::/7",        // IPv6 ULA
		"fe80::/10",       // IPv6 Link-local
		"ff00::/8",        // IPv6 Multicast
	}
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		out = append(out, netip.MustParsePrefix(c))
	}
	return out
}()

// IsPublicIP reports whether ip is a globally routable public unicast IP (after unmapping IPv4-mapped IPv6).
func IsPublicIP(ip net.IP) bool {
	if len(ip) == 0 {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok || !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.Zone() != "" {
		return false
	}
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		!addr.IsGlobalUnicast() {
		return false
	}
	for _, pfx := range blockedPrefixes {
		if pfx.Contains(addr) {
			return false
		}
	}
	return true
}

func defaultResolveIPs(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

func isBlockedHostname(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" || h == "localhost" {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".arpa"} {
		if strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

// ValidateExtractURL verifies rawURL uses https:// without userinfo and resolves exclusively to public IPs.
func ValidateExtractURL(ctx context.Context, engine EngineID, rawURL string, resolve IPResolver) (*url.URL, []net.IP, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: "URL must not be empty"}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("invalid URL: %v", err)}
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("scheme %q rejected (only https:// is permitted)", u.Scheme)}
	}
	if u.User != nil || strings.Contains(u.Host, "@") {
		return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: "URLs with embedded credentials are rejected"}
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: "URL hostname is required"}
	}

	if ip := net.ParseIP(host); ip != nil {
		if !IsPublicIP(ip) {
			return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("non-public IP address %q blocked by SSRF guard", host)}
		}
		return u, []net.IP{ip}, nil
	}

	if isBlockedHostname(host) {
		return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("local/internal hostname %q blocked by SSRF guard", host)}
	}

	if resolve == nil {
		resolve = defaultResolveIPs
	}
	ips, err := resolve(ctx, host)
	if err != nil {
		return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("DNS resolution failed for %q: %v", host, err)}
	}
	if len(ips) == 0 {
		return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("no IP addresses resolved for %q", host)}
	}
	for _, ip := range ips {
		if !IsPublicIP(ip) {
			return nil, nil, &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("hostname %q resolved to blocked non-public IP %s", host, ip.String())}
		}
	}
	return u, ips, nil
}

// NewSSRFProtectedClient returns an HTTP client enforcing TLS 1.2+, public-IP verification on every hop
// (including DNS rebinding protection in DialContext when baseTransport has no custom dialer),
// and cross-origin credential stripping.
func NewSSRFProtectedClient(timeout time.Duration, resolve IPResolver, baseTransport *http.Transport) *http.Client {
	if resolve == nil {
		resolve = defaultResolveIPs
	}

	var tr *http.Transport
	if baseTransport != nil {
		tr = baseTransport.Clone()
	} else {
		tr = &http.Transport{}
	}
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	} else if tr.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		cfg := tr.TLSClientConfig.Clone()
		cfg.MinVersion = tls.VersionTLS12
		tr.TLSClientConfig = cfg
	}
	if tr.DialContext == nil {
		dialer := &net.Dialer{Timeout: timeout}
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			var candidates []net.IP
			if ip := net.ParseIP(host); ip != nil {
				if !IsPublicIP(ip) {
					return nil, &SearchError{Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("dial to non-public IP %s blocked", ip.String())}
				}
				candidates = []net.IP{ip}
			} else {
				if isBlockedHostname(host) {
					return nil, &SearchError{Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("dial to blocked host %q rejected", host)}
				}
				ips, rerr := resolve(ctx, host)
				if rerr != nil {
					return nil, rerr
				}
				if len(ips) == 0 {
					return nil, fmt.Errorf("no IPs resolved for %q", host)
				}
				for _, ip := range ips {
					if !IsPublicIP(ip) {
						return nil, &SearchError{Code: ErrCodeSearchSSRF, Message: fmt.Sprintf("host %q resolved to blocked IP %s", host, ip.String())}
					}
				}
				candidates = ips
			}
			var lastErr error
			for _, ip := range candidates {
				target := net.JoinHostPort(ip.String(), port)
				conn, derr := dialer.DialContext(ctx, network, target)
				if derr == nil {
					return conn, nil
				}
				lastErr = derr
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("unable to connect to %q", host)
		}
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return &SearchError{Code: ErrCodeSearchSSRF, Message: "redirect chain exceeds maximum 5 hops"}
			}
			if _, _, err := ValidateExtractURL(req.Context(), "", req.URL.String(), resolve); err != nil {
				return err
			}
			if len(via) > 0 {
				init := via[0].URL
				if !strings.EqualFold(req.URL.Scheme, init.Scheme) || !strings.EqualFold(req.URL.Host, init.Host) {
					req.Header.Del("Authorization")
					req.Header.Del("x-api-key")
					req.Header.Del("x-goog-api-key")
					req.Header.Del("X-Subscription-Token")
					req.Header.Del("Private-Token")
				}
			}
			return nil
		},
	}
}

// ProbeExtractURLRedirects validates rawURL and inspects redirects (if probeClient != nil)
// so redirects pointing to private/loopback/metadata/non-HTTPS targets fail with ErrCodeSearchSSRF
// before forwarding the URL to an external search extract API.
func ProbeExtractURLRedirects(ctx context.Context, engine EngineID, rawURL string, resolve IPResolver, probeClient *http.Client) (string, error) {
	parsed, _, err := ValidateExtractURL(ctx, engine, rawURL, resolve)
	if err != nil {
		return "", err
	}
	if probeClient == nil {
		return parsed.String(), nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, parsed.String(), nil)
	if err != nil {
		return "", &SearchError{EngineID: engine, Code: ErrCodeSearchSSRF, Message: err.Error()}
	}
	req.Header.Set("User-Agent", "CodeMentor-LinkCheck/1.0")
	resp, err := probeClient.Do(req)
	if err != nil {
		var sErr *SearchError
		if errors.As(err, &sErr) && sErr.Code == ErrCodeSearchSSRF {
			if sErr.EngineID == "" {
				sErr.EngineID = engine
			}
			return "", sErr
		}
		// Fallback gracefully to the validated original URL if remote server blocks HEAD/network probe.
		return parsed.String(), nil
	}
	_ = resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		finalParsed, _, verr := ValidateExtractURL(ctx, engine, resp.Request.URL.String(), resolve)
		if verr != nil {
			return "", verr
		}
		return finalParsed.String(), nil
	}
	return parsed.String(), nil
}
