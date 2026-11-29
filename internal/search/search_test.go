package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codementor/internal/secret"
	"codementor/internal/session"
)

type testProtector struct{}

func (testProtector) Protect(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func (testProtector) Unprotect(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }

func newTestVault(t *testing.T) *secret.Vault {
	t.Helper()
	return secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), testProtector{})
}

func publicTestResolver(_ context.Context, host string) ([]net.IP, error) {
	switch strings.ToLower(host) {
	case "docs.golang.dev", "example.com", "public.example.com", "target.public.test":
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	case "dual.example.com":
		return []net.IP{net.ParseIP("93.184.216.34"), net.ParseIP("10.0.0.5")}, nil
	case "metadata.internal.test":
		return []net.IP{net.ParseIP("169.254.169.254")}, nil
	default:
		return nil, errors.New("unexpected host in test resolver: " + host)
	}
}

func TestAllFiveEnginesMockAdapters(t *testing.T) {
	vault := newTestVault(t)
	for _, eng := range AllEngines() {
		if _, err := vault.SetSlot(VaultSlot(eng), []byte("test-key-"+string(eng)+"-012345")); err != nil {
			t.Fatal(err)
		}
	}

	var authObserved = map[EngineID]bool{}
	var extractCalled = map[EngineID]bool{}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/search" && r.Header.Get("x-api-key") == "test-key-exa-012345":
			var p map[string]any
			_ = json.Unmarshal(body, &p)
			if p["type"] != "auto" || (p["query"] != "golang" && p["category"] != "github") || (p["query"] == "golang" && p["numResults"] != float64(1)) {
				http.Error(w, "bad exa params", http.StatusBadRequest)
				return
			}
			authObserved[EngineExa] = true
			_, _ = w.Write([]byte(`{"results":[{"title":"Exa Repo","url":"https://docs.golang.dev/exa","highlights":["semantic match"]}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/contents" && r.Header.Get("x-api-key") == "test-key-exa-012345":
			extractCalled[EngineExa] = true
			_, _ = w.Write([]byte(`{"results":[{"title":"Exa Page","url":"https://docs.golang.dev/p","text":"Full Exa body"}]}`))

		case r.Method == http.MethodPost && r.URL.Path == "/search" && r.Header.Get("Authorization") == "Bearer test-key-tavily-012345":
			var p map[string]any
			_ = json.Unmarshal(body, &p)
			if p["search_depth"] != "basic" || p["include_answer"] != false || p["include_raw_content"] != false {
				http.Error(w, "tavily must default to credit-saving basic params", http.StatusBadRequest)
				return
			}
			authObserved[EngineTavily] = true
			_, _ = w.Write([]byte(`{"results":[{"title":"Tavily Hit","url":"https://docs.golang.dev/tav","content":"hybrid match"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/extract" && r.Header.Get("Authorization") == "Bearer test-key-tavily-012345":
			extractCalled[EngineTavily] = true
			_, _ = w.Write([]byte(`{"results":[{"url":"https://docs.golang.dev/p","raw_content":"Tavily extracted markdown"}]}`))

		case r.Method == http.MethodGet && r.URL.Path == "/res/v1/web/search" && r.Header.Get("X-Subscription-Token") == "test-key-brave-012345":
			q := r.URL.Query()
			if q.Get("safesearch") != "moderate" || q.Get("extra_snippets") != "true" || q.Get("freshness") != "pw" {
				http.Error(w, "bad brave params", http.StatusBadRequest)
				return
			}
			authObserved[EngineBrave] = true
			_, _ = w.Write([]byte(`{"web":{"results":[{"title":"Brave Hit","url":"https://docs.golang.dev/brave","description":"desc","extra_snippets":["extra1"]}]}}`))

		case r.Method == http.MethodPost && r.URL.Path == "/news" && r.Header.Get("X-API-KEY") == "test-key-serper-012345":
			var p map[string]any
			_ = json.Unmarshal(body, &p)
			if p["tbs"] != "qdr:w" {
				http.Error(w, "bad serper params", http.StatusBadRequest)
				return
			}
			authObserved[EngineSerper] = true
			_, _ = w.Write([]byte(`{"news":[{"title":"Serper News","link":"https://docs.golang.dev/serper","snippet":"serp snippet"}]}`))

		case r.Method == http.MethodPost && r.URL.Path == "/v1/search" && r.Header.Get("Authorization") == "Bearer test-key-firecrawl-012345":
			var p map[string]any
			_ = json.Unmarshal(body, &p)
			if _, hasScrape := p["scrapeOptions"]; hasScrape {
				http.Error(w, "firecrawl search must omit scrapeOptions to save credits", http.StatusBadRequest)
				return
			}
			authObserved[EngineFirecrawl] = true
			_, _ = w.Write([]byte(`{"data":[{"title":"Firecrawl Hit","url":"https://docs.golang.dev/fc","description":"fc snippet"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/scrape" && r.Header.Get("Authorization") == "Bearer test-key-firecrawl-012345":
			extractCalled[EngineFirecrawl] = true
			_, _ = w.Write([]byte(`{"data":{"markdown":"# Firecrawl Markdown","metadata":{"title":"FC Page","sourceURL":"https://docs.golang.dev/p"}}}`))

		default:
			http.Error(w, "unmatched mock route: "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	router := NewRouterWithOptions(vault, RouterOptions{
		APIClient: srv.Client(),
		ProbeClient: NewSSRFProtectedClient(2*time.Second, publicTestResolver, &http.Transport{
			TLSClientConfig: srv.Client().Transport.(*http.Transport).TLSClientConfig,
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
			},
		}),
		Resolver: publicTestResolver,
		BaseURLs: map[EngineID]string{
			EngineExa:       srv.URL,
			EngineTavily:    srv.URL,
			EngineBrave:     srv.URL,
			EngineSerper:    srv.URL,
			EngineFirecrawl: srv.URL,
		},
	})

	req := SearchRequest{
		Query:     "golang error handling",
		TimeRange: "week",
		Category:  "github",
		Vertical:  "news",
	}
	for _, eng := range AllEngines() {
		out, rec, isErr := router.ExecuteSearch(context.Background(), session.SearchConfig{ActiveEngine: string(eng), MaxResults: 5}, req, nil)
		if isErr {
			t.Fatalf("engine %s ExecuteSearch failed: %s", eng, out)
		}
		if !authObserved[eng] || rec.ResultCount != 1 {
			t.Fatalf("engine %s search mismatch: auth=%v rec=%+v", eng, authObserved[eng], rec)
		}
		if !strings.Contains(out, "[UNTRUSTED WEB RESULT:") || !strings.Contains(out, "[END UNTRUSTED WEB RESULT]") {
			t.Fatalf("expected untrusted web delimiter in %s output: %s", eng, out)
		}
	}

	// Verify Extract works on Exa, Tavily, Firecrawl and rejects Brave/Serper.
	for _, eng := range []EngineID{EngineExa, EngineTavily, EngineFirecrawl} {
		out, rec, isErr := router.ExecuteExtract(context.Background(), session.SearchConfig{ActiveEngine: string(eng)}, "https://example.com/p", nil)
		if isErr || !extractCalled[eng] || rec.ResultCount != 1 {
			t.Fatalf("engine %s ExecuteExtract failed: isErr=%v out=%s rec=%+v", eng, isErr, out, rec)
		}
	}
	for _, eng := range []EngineID{EngineBrave, EngineSerper} {
		_, rec, isErr := router.ExecuteExtract(context.Background(), session.SearchConfig{ActiveEngine: string(eng)}, "https://example.com/p", nil)
		if !isErr || rec.ErrorCode != ErrCodeSearchUnsupported {
			t.Fatalf("expected ERR_SEARCH_UNSUPPORTED for %s extract, got isErr=%v rec=%+v", eng, isErr, rec)
		}
	}

	// Verify TestEngine connectivity test ("golang" 1 result).
	tRes := router.TestEngine(context.Background(), EngineExa)
	if !tRes.OK || tRes.ResultCount != 1 || tRes.ErrorCode != "" {
		t.Fatalf("expected TestEngine(Exa) OK, got %+v", tRes)
	}
}

func TestSSRFProtectionAndRedirectBlocking(t *testing.T) {
	vault := newTestVault(t)
	_, _ = vault.SetSlot(VaultSlot(EngineExa), []byte("exa-key-0123456789"))

	var upstreamCalled bool
	apiSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalled = true
		http.Error(w, "must never reach upstream on SSRF", http.StatusInternalServerError)
	}))
	defer apiSrv.Close()

	redirectTargetSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer redirectTargetSrv.Close()

	redirTransport := redirectTargetSrv.Client().Transport.(*http.Transport).Clone()
	redirTransport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, redirectTargetSrv.Listener.Addr().String())
	}

	router := NewRouterWithOptions(vault, RouterOptions{
		APIClient:   apiSrv.Client(),
		ProbeClient: NewSSRFProtectedClient(2*time.Second, publicTestResolver, redirTransport),
		Resolver:    publicTestResolver,
		BaseURLs:    map[EngineID]string{EngineExa: apiSrv.URL},
	})

	blockedURLs := []string{
		"http://docs.golang.dev/plain",
		"file:///C:/Windows/win.ini",
		"https://user:pass@docs.golang.dev/creds",
		"https://127.0.0.1/admin",
		"https://10.0.0.1/internal",
		"https://172.16.0.5/internal",
		"https://192.168.1.10/router",
		"https://169.254.169.254/latest/meta-data/",
		"https://100.64.0.1/cgnat",
		"https://[::1]/loopback",
		"https://[fe80::1]/linklocal",
		"https://[fc00::1]/ula",
		"https://[::ffff:169.254.169.254]/mapped",
		"https://localhost/local",
		"https://dual.example.com/mixed-dns",
		"https://metadata.internal.test/secret",
		"https://example.com/redirect-to-imds",
	}
	for _, bad := range blockedURLs {
		out, rec, isErr := router.ExecuteExtract(context.Background(), session.SearchConfig{ActiveEngine: string(EngineExa)}, bad, nil)
		if !isErr || rec.ErrorCode != ErrCodeSearchSSRF {
			t.Fatalf("expected ERR_SEARCH_SSRF for %q, got isErr=%v rec=%+v out=%s", bad, isErr, rec, out)
		}
	}
	if upstreamCalled {
		t.Fatal("upstream extract API must never be invoked when SSRF guard triggers")
	}
}

func TestQuerySanitizationAnd400RuneCapAndErrorMasking(t *testing.T) {
	vault := newTestVault(t)
	_, _ = vault.SetSlot(VaultSlot(EngineBrave), []byte("brv-secret-token-999999"))

	var receivedQuery string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedQuery = r.URL.Query().Get("q")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"failed with X-Subscription-Token: brv-secret-token-999999 and ghp_0123456789abcdef0123456789abcdef"}`))
	}))
	defer srv.Close()

	router := NewRouterWithOptions(vault, RouterOptions{
		APIClient: srv.Client(),
		BaseURLs:  map[EngineID]string{EngineBrave: srv.URL},
	})

	longQuery := "check token ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 and AIzaSyD_1234567890abcdefghijklmnop " + strings.Repeat("x", 500)
	out, rec, isErr := router.ExecuteSearch(context.Background(), session.SearchConfig{ActiveEngine: string(EngineBrave)}, SearchRequest{Query: longQuery}, nil)
	if !isErr || rec.ErrorCode != ErrCodeSearchUpstream {
		t.Fatalf("expected ERR_SEARCH_UPSTREAM, got isErr=%v rec=%+v", isErr, rec)
	}
	if strings.Contains(receivedQuery, "ghp_") || strings.Contains(receivedQuery, "AIzaSyD_") {
		t.Fatalf("secret leaked in outbound query: %q", receivedQuery)
	}
	if len([]rune(receivedQuery)) != MaxQueryRunes {
		t.Fatalf("expected query truncated to %d runes, got %d", MaxQueryRunes, len([]rune(receivedQuery)))
	}
	if strings.Contains(out, "brv-secret-token") || strings.Contains(out, "ghp_012345") {
		t.Fatalf("secret leaked in returned search error: %q", out)
	}
}

func TestQuota429AndOptInAutoFallback(t *testing.T) {
	vault := newTestVault(t)
	_, _ = vault.SetSlot(VaultSlot(EngineExa), []byte("exa-key-1234567890"))
	_, _ = vault.SetSlot(VaultSlot(EngineTavily), []byte("tvly-dev-1234567890abcdef"))

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			if r.Header.Get("x-api-key") != "" {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"message":"rate limit exceeded"}`))
				return
			}
			_, _ = w.Write([]byte(`{"results":[{"title":"Fallback Result","url":"https://docs.golang.dev/fb","content":"from tavily"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	router := NewRouterWithOptions(vault, RouterOptions{
		APIClient: srv.Client(),
		BaseURLs: map[EngineID]string{
			EngineExa:    srv.URL,
			EngineTavily: srv.URL,
		},
	})

	// 1. Default AutoFallback=false surfaces ERR_SEARCH_QUOTA directly without hitting Tavily.
	cfgOff := session.SearchConfig{
		ActiveEngine:  string(EngineExa),
		AutoFallback:  false,
		FallbackOrder: []string{string(EngineExa), string(EngineTavily)},
		MaxResults:    5,
	}
	_, recNoFB, isErr := router.ExecuteSearch(context.Background(), cfgOff, SearchRequest{Query: "wails v3"}, map[EngineID]bool{})
	if !isErr || recNoFB.ErrorCode != ErrCodeSearchQuota || recNoFB.FallbackFrom != "" {
		t.Fatalf("expected ERR_SEARCH_QUOTA without fallback, got isErr=%v rec=%+v", isErr, recNoFB)
	}

	// 2. Opt-in AutoFallback=true retries Tavily once and records FallbackFrom="exa".
	cfgOn := cfgOff
	cfgOn.AutoFallback = true
	outFB, recFB, isErr := router.ExecuteSearch(context.Background(), cfgOn, SearchRequest{Query: "wails v3"}, map[EngineID]bool{})
	if isErr || recFB.EngineID != string(EngineTavily) || recFB.FallbackFrom != string(EngineExa) || recFB.ResultCount != 1 {
		t.Fatalf("expected fallback to tavily, got isErr=%v rec=%+v out=%s", isErr, recFB, outFB)
	}
	if !strings.Contains(outFB, "auto-fallback from exa") {
		t.Fatalf("expected fallback note in output: %s", outFB)
	}
}

func TestProbeExtractURLRedirectsBlocksMoreThanFiveHops(t *testing.T) {
	loopSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/hop", http.StatusFound)
	}))
	defer loopSrv.Close()

	redirTransport := loopSrv.Client().Transport.(*http.Transport).Clone()
	redirTransport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, loopSrv.Listener.Addr().String())
	}
	probeClient := NewSSRFProtectedClient(2*time.Second, publicTestResolver, redirTransport)

	_, err := ProbeExtractURLRedirects(context.Background(), EngineExa, "https://example.com/start", publicTestResolver, probeClient)
	var sErr *SearchError
	if !errors.As(err, &sErr) || sErr.Code != ErrCodeSearchSSRF {
		t.Fatalf("expected %s for >5 redirect chain, got %v", ErrCodeSearchSSRF, err)
	}
}
