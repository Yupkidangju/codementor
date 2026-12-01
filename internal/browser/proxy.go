package browser

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"codementor/internal/search"
)

type blockedRequestFn func(reason, method, targetURL string)

type enforcingProxy struct {
	listener net.Listener
	server   *http.Server
	resolve  search.IPResolver

	mu             sync.RWMutex
	mode           BrowserMode
	approvedOrigin string
	approvedHost   string
	approvedPort   int
	allowTestPort  int // optional non-443 HTTPS port for isolated unit tests (zero in production)
	onBlocked      blockedRequestFn

	connMu      sync.Mutex
	activeConns map[net.Conn]struct{}
	closed      bool
}

func newEnforcingProxy(resolve search.IPResolver, onBlocked blockedRequestFn) (*enforcingProxy, error) {
	if resolve == nil {
		resolve = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen browser enforcing proxy: %w", err)
	}
	p := &enforcingProxy{
		listener:    ln,
		resolve:     resolve,
		mode:        ModeOff,
		onBlocked:   onBlocked,
		activeConns: map[net.Conn]struct{}{},
	}
	p.server = &http.Server{
		Handler:           p,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = p.server.Serve(ln)
	}()
	return p, nil
}

func (p *enforcingProxy) Addr() string {
	if p == nil || p.listener == nil {
		return ""
	}
	return p.listener.Addr().String()
}

func (p *enforcingProxy) SetPolicy(mode BrowserMode, approvedOrigin string) error {
	var host string
	var port int
	var norm string
	if mode == ModeLocalPreview {
		var err error
		norm, host, port, err = NormalizeLocalPreviewOrigin(approvedOrigin)
		if err != nil {
			return err
		}
	}
	p.mu.Lock()
	p.mode = mode
	p.approvedOrigin = norm
	p.approvedHost = host
	p.approvedPort = port
	p.mu.Unlock()
	return nil
}

func (p *enforcingProxy) policySnapshot() (mode BrowserMode, approvedOrigin, approvedHost string, approvedPort, allowTestPort int) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.mode, p.approvedOrigin, p.approvedHost, p.approvedPort, p.allowTestPort
}

func (p *enforcingProxy) Close() error {
	if p == nil {
		return nil
	}
	p.connMu.Lock()
	p.closed = true
	for c := range p.activeConns {
		_ = c.Close()
	}
	p.activeConns = map[net.Conn]struct{}{}
	p.connMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return p.server.Shutdown(ctx)
}

func (p *enforcingProxy) trackConn(c net.Conn) bool {
	p.connMu.Lock()
	defer p.connMu.Unlock()
	if p.closed {
		return false
	}
	p.activeConns[c] = struct{}{}
	return true
}

func (p *enforcingProxy) untrackConn(c net.Conn) {
	p.connMu.Lock()
	delete(p.activeConns, c)
	p.connMu.Unlock()
}

func (p *enforcingProxy) recordBlocked(reason, method, targetURL string) {
	p.mu.RLock()
	cb := p.onBlocked
	p.mu.RUnlock()
	if cb != nil {
		cb(reason, method, targetURL)
	}
}

func (p *enforcingProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(r.Method, http.MethodConnect) {
		p.handleConnect(w, r)
		return
	}
	p.handleHTTP(w, r)
}

func flattenSingleHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, vals := range h {
		if len(vals) > 0 {
			out[k] = vals[0]
		}
	}
	return out
}

func (p *enforcingProxy) handleHTTP(w http.ResponseWriter, r *http.Request) {
	targetURL := r.URL.String()
	if r.URL.Scheme == "" && r.Host != "" {
		uCopy := *r.URL
		uCopy.Scheme = "http"
		uCopy.Host = r.Host
		targetURL = uCopy.String()
	}

	if !IsAllowedReadOnlyMethod(r.Method, flattenSingleHeaders(r.Header)) {
		p.recordBlocked(CodeBrowserWriteBlocked, r.Method, targetURL)
		http.Error(w, CodeBrowserWriteBlocked, http.StatusMethodNotAllowed)
		return
	}

	mode, _, approvedHost, approvedPort, _ := p.policySnapshot()
	if mode == ModeOff {
		p.recordBlocked(CodeBrowserDisabled, r.Method, targetURL)
		http.Error(w, CodeBrowserDisabled, http.StatusForbidden)
		return
	}
	if mode == ModeExternalWeb {
		p.recordBlocked(CodeBrowserSSRFBlocked, r.Method, targetURL)
		http.Error(w, "ERR_BROWSER_SSRF_BLOCKED: plain HTTP is blocked in external_web mode", http.StatusForbidden)
		return
	}

	u, err := url.Parse(targetURL)
	if err != nil || !strings.EqualFold(u.Scheme, "http") || u.User != nil {
		p.recordBlocked(CodeBrowserSSRFBlocked, r.Method, targetURL)
		http.Error(w, CodeBrowserSSRFBlocked, http.StatusForbidden)
		return
	}
	reqHost := strings.ToLower(strings.TrimSpace(u.Hostname()))
	reqPort, perr := strconv.Atoi(strings.TrimSpace(u.Port()))
	if perr != nil || !strings.EqualFold(reqHost, approvedHost) || reqPort != approvedPort {
		p.recordBlocked(CodeBrowserLocalOriginMismatch, r.Method, targetURL)
		http.Error(w, CodeBrowserLocalOriginMismatch, http.StatusForbidden)
		return
	}

	// Support read-only WebSocket upgrades (e.g., Vite/HMR) strictly to the approved local origin.
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		p.handleLoopbackWebSocketUpgrade(w, r, approvedPort)
		return
	}

	// Pin dial directly to 127.0.0.1:<approvedPort> and do not auto-follow redirects.
	targetAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(approvedPort))
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", targetAddr)
		},
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   PageLoadTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	fwdURL := *u
	fwdURL.Host = net.JoinHostPort(reqHost, strconv.Itoa(approvedPort))
	outReq, err := http.NewRequestWithContext(r.Context(), r.Method, fwdURL.String(), nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	copyProxySafeRequestHeaders(outReq.Header, r.Header)
	outReq.Host = u.Host

	resp, err := client.Do(outReq)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	copyProxySafeResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 32*1024*1024))
}

func (p *enforcingProxy) handleLoopbackWebSocketUpgrade(w http.ResponseWriter, r *http.Request, approvedPort int) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	upConn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(approvedPort)), 5*time.Second)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	clientConn, clientRW, err := hj.Hijack()
	if err != nil {
		_ = upConn.Close()
		return
	}
	if !p.trackConn(clientConn) || !p.trackConn(upConn) {
		_ = clientConn.Close()
		_ = upConn.Close()
		return
	}

	reqCopy := r.Clone(context.Background())
	reqCopy.RequestURI = ""
	if err := reqCopy.Write(upConn); err != nil {
		p.untrackConn(clientConn)
		p.untrackConn(upConn)
		_ = clientConn.Close()
		_ = upConn.Close()
		return
	}
	if clientRW.Reader.Buffered() > 0 {
		buf := make([]byte, clientRW.Reader.Buffered())
		if n, rerr := clientRW.Read(buf); n > 0 && rerr == nil {
			_, _ = upConn.Write(buf[:n])
		}
	}
	go p.relayPair(clientConn, upConn)
}

func (p *enforcingProxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	mode, _, approvedHost, approvedPort, allowTestPort := p.policySnapshot()
	if mode == ModeOff {
		p.recordBlocked(CodeBrowserDisabled, r.Method, r.Host)
		http.Error(w, CodeBrowserDisabled, http.StatusForbidden)
		return
	}

	host, portStr, err := net.SplitHostPort(strings.TrimSpace(r.Host))
	if err != nil {
		p.recordBlocked(CodeBrowserSSRFBlocked, r.Method, r.Host)
		http.Error(w, CodeBrowserSSRFBlocked, http.StatusForbidden)
		return
	}
	port, perr := strconv.Atoi(portStr)
	if perr != nil || port < 1 || port > 65535 {
		p.recordBlocked(CodeBrowserSSRFBlocked, r.Method, r.Host)
		http.Error(w, CodeBrowserSSRFBlocked, http.StatusForbidden)
		return
	}

	// Mode B allows read-only WebSocket (HMR) CONNECT only to the approved local origin,
	// enforcing that the very first HTTP upgrade request on the tunnel is GET Upgrade: websocket.
	if mode == ModeLocalPreview && strings.EqualFold(strings.TrimSpace(host), approvedHost) && port == approvedPort {
		upConn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(approvedPort)), 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			_ = upConn.Close()
			http.Error(w, "hijacking not supported", http.StatusInternalServerError)
			return
		}
		clientConn, clientRW, err := hj.Hijack()
		if err != nil {
			_ = upConn.Close()
			return
		}
		if !p.trackConn(clientConn) || !p.trackConn(upConn) {
			_ = clientConn.Close()
			_ = upConn.Close()
			return
		}
		_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

		go func() {
			defer func() {
				p.untrackConn(clientConn)
				p.untrackConn(upConn)
				_ = clientConn.Close()
				_ = upConn.Close()
			}()
			// Verify the first HTTP frame inside loopback CONNECT tunnel is a WebSocket GET handshake (never POST/DELETE or HTTPS bypass).
			_ = clientConn.SetReadDeadline(time.Now().Add(5 * time.Second))
			req, rerr := http.ReadRequest(clientRW.Reader)
			_ = clientConn.SetReadDeadline(time.Time{})
			if rerr != nil || !strings.EqualFold(req.Method, http.MethodGet) || !strings.EqualFold(strings.TrimSpace(req.Header.Get("Upgrade")), "websocket") {
				p.recordBlocked(CodeBrowserWriteBlocked, "TUNNEL", "ws://"+r.Host)
				return
			}
			if werr := req.Write(upConn); werr != nil {
				return
			}
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				_, _ = io.Copy(upConn, clientRW.Reader)
			}()
			go func() {
				defer wg.Done()
				_, _ = io.Copy(clientConn, upConn)
			}()
			wg.Wait()
		}()
		return
	}

	if port != 443 && (allowTestPort <= 0 || port != allowTestPort) {
		p.recordBlocked(CodeBrowserSSRFBlocked, r.Method, "https://"+r.Host)
		http.Error(w, CodeBrowserSSRFBlocked, http.StatusForbidden)
		return
	}

	candidates, derr := p.validateAndResolvePublicHost(r.Context(), host)
	if derr != nil {
		p.recordBlocked(CodeBrowserSSRFBlocked, r.Method, "https://"+r.Host)
		http.Error(w, CodeBrowserSSRFBlocked, http.StatusForbidden)
		return
	}

	// IP Pinning: dial ONLY the validated public IP(s), never re-resolving DNS.
	var upConn net.Conn
	var dialErr error
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	for _, ip := range candidates {
		upConn, dialErr = dialer.DialContext(r.Context(), "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
		if dialErr == nil {
			break
		}
	}
	if upConn == nil {
		http.Error(w, fmt.Sprintf("dial upstream failed: %v", dialErr), http.StatusBadGateway)
		return
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = upConn.Close()
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}
	clientConn, clientRW, err := hj.Hijack()
	if err != nil {
		_ = upConn.Close()
		return
	}
	if !p.trackConn(clientConn) || !p.trackConn(upConn) {
		_ = clientConn.Close()
		_ = upConn.Close()
		return
	}
	_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	if clientRW.Reader.Buffered() > 0 {
		buf := make([]byte, clientRW.Reader.Buffered())
		if n, rerr := clientRW.Read(buf); n > 0 && rerr == nil {
			_, _ = upConn.Write(buf[:n])
		}
	}
	go p.relayPair(clientConn, upConn)
}

func (p *enforcingProxy) validateAndResolvePublicHost(ctx context.Context, host string) ([]net.IP, error) {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return nil, errors.New("empty host")
	}
	if ip := net.ParseIP(trimmed); ip != nil {
		if !search.IsPublicIP(ip) {
			return nil, fmt.Errorf("%w: non-public IP %s", ErrBrowserSSRFBlocked, ip.String())
		}
		return []net.IP{ip}, nil
	}
	if isLocalOrNonPublicLiteral(trimmed) {
		return nil, fmt.Errorf("%w: blocked local/internal host %q", ErrBrowserSSRFBlocked, trimmed)
	}
	ips, err := p.resolve(ctx, trimmed)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("%w: DNS lookup failed for %q", ErrBrowserSSRFBlocked, trimmed)
	}
	for _, ip := range ips {
		if !search.IsPublicIP(ip) {
			return nil, fmt.Errorf("%w: host %q resolved to non-public IP %s", ErrBrowserSSRFBlocked, trimmed, ip.String())
		}
	}
	return ips, nil
}

func (p *enforcingProxy) relayPair(a, b net.Conn) {
	defer func() {
		p.untrackConn(a)
		p.untrackConn(b)
		_ = a.Close()
		_ = b.Close()
	}()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(b, a)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(a, b)
	}()
	wg.Wait()
}

var hopByHopHeaders = map[string]bool{
	"Connection":          true,
	"Proxy-Connection":    true,
	"Keep-Alive":          true,
	"Proxy-Authenticate":  true,
	"Proxy-Authorization": true,
	"Te":                  true,
	"Trailer":             true,
	"Transfer-Encoding":   true,
	"Upgrade":             true,
}

func copyProxySafeRequestHeaders(dst, src http.Header) {
	for k, vals := range src {
		if hopByHopHeaders[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func copyProxySafeResponseHeaders(dst, src http.Header) {
	for k, vals := range src {
		if hopByHopHeaders[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

var _ = bufio.NewReader
