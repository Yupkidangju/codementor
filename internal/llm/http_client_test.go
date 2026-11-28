package llm

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCheckSafeRedirectDowngradeAndHeaderStripping(t *testing.T) {
	// 1. HTTPS -> HTTP redirect must be rejected with ErrInsecureTransfer before touching HTTP server.
	httpHit := 0
	plainHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpHit++
		w.WriteHeader(http.StatusOK)
	}))
	defer plainHTTP.Close()

	tlsRedir := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plainHTTP.URL+"/leak", http.StatusFound)
	}))
	defer tlsRedir.Close()

	client := tlsRedir.Client()
	client.CheckRedirect = CheckSafeRedirect

	req, err := http.NewRequest(http.MethodGet, tlsRedir.URL+"/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer super-secret")
	req.Header.Set("x-goog-api-key", "AIzaSecret")

	if _, err := client.Do(req); !errors.Is(err, ErrInsecureTransfer) {
		t.Fatalf("expected ErrInsecureTransfer on https->http redirect, got %v", err)
	}
	if httpHit != 0 {
		t.Fatalf("expected plain HTTP redirect target never to be hit, got %d", httpHit)
	}

	// 2. HTTPS -> HTTPS cross-origin strips sensitive auth headers.
	var crossHeaders http.Header
	crossTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crossHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer crossTLS.Close()

	srcTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, crossTLS.URL+"/dest", http.StatusTemporaryRedirect)
	}))
	defer srcTLS.Close()

	insecTestClient := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: CheckSafeRedirect,
	}
	crossReq, _ := http.NewRequest(http.MethodGet, srcTLS.URL+"/go", nil)
	crossReq.Header.Set("Authorization", "Bearer topsecret")
	crossReq.Header.Set("x-api-key", "sk-ant-secret")
	crossReq.Header.Set("x-goog-api-key", "AIzaSecret")

	resp, err := insecTestClient.Do(crossReq)
	if err != nil {
		t.Fatalf("cross-origin https redirect failed: %v", err)
	}
	_ = resp.Body.Close()
	if crossHeaders.Get("Authorization") != "" || crossHeaders.Get("x-api-key") != "" || crossHeaders.Get("x-goog-api-key") != "" {
		t.Fatalf("expected auth headers stripped on cross-origin redirect, got %+v", crossHeaders)
	}

	// 3. HTTPS -> HTTPS same-origin preserves credentials.
	var sameHeaders http.Header
	var sameURL string
	sameTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop1" {
			http.Redirect(w, r, sameURL+"/hop2", http.StatusTemporaryRedirect)
			return
		}
		sameHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer sameTLS.Close()
	sameURL = sameTLS.URL

	sameClient := sameTLS.Client()
	sameClient.CheckRedirect = CheckSafeRedirect
	sameReq, _ := http.NewRequest(http.MethodGet, sameTLS.URL+"/hop1", nil)
	sameReq.Header.Set("Authorization", "Bearer keep-me")
	resp2, err := sameClient.Do(sameReq)
	if err != nil {
		t.Fatalf("same-origin https redirect failed: %v", err)
	}
	_ = resp2.Body.Close()
	if sameHeaders.Get("Authorization") != "Bearer keep-me" {
		t.Fatalf("expected Authorization preserved on same-origin redirect, got %q", sameHeaders.Get("Authorization"))
	}

	// 4. Loopback HTTP same-origin allowed, cross-port loopback HTTP blocked.
	var loopURL string
	otherLoop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer otherLoop.Close()

	loopSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/same" {
			http.Redirect(w, r, loopURL+"/final", http.StatusFound)
			return
		}
		if r.URL.Path == "/other-port" {
			http.Redirect(w, r, otherLoop.URL+"/final", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer loopSrv.Close()
	loopURL = loopSrv.URL

	loopClient := loopSrv.Client()
	loopClient.CheckRedirect = CheckSafeRedirect
	rSame, err := loopClient.Get(loopSrv.URL + "/same")
	if err != nil {
		t.Fatalf("same loopback HTTP redirect failed: %v", err)
	}
	_ = rSame.Body.Close()

	if _, err := loopClient.Get(loopSrv.URL + "/other-port"); !errors.Is(err, ErrInsecureTransfer) {
		t.Fatalf("expected ErrInsecureTransfer on HTTP redirect across loopback ports, got %v", err)
	}
}

func TestValidateFollowUpTransferURL(t *testing.T) {
	geminiBase, _ := url.Parse("https://generativelanguage.googleapis.com")

	if _, _, err := ValidateFollowUpTransferURL(geminiBase, false, "http://generativelanguage.googleapis.com/upload"); !errors.Is(err, ErrInsecureTransfer) {
		t.Fatalf("expected ErrInsecureTransfer for plain HTTP follow-up URL, got %v", err)
	}
	if _, _, err := ValidateFollowUpTransferURL(geminiBase, true, "https://user:pass@generativelanguage.googleapis.com/upload"); !errors.Is(err, ErrInsecureTransfer) {
		t.Fatalf("expected ErrInsecureTransfer for URL with userinfo, got %v", err)
	}

	parsed, sameOrig, err := ValidateFollowUpTransferURL(geminiBase, false, "https://generativelanguage.googleapis.com/upload/s1")
	if err != nil || !sameOrig || !strings.HasPrefix(parsed.String(), "https://") {
		t.Fatalf("expected same-origin HTTPS valid, got parsed=%v same=%v err=%v", parsed, sameOrig, err)
	}

	_, crossSame, err := ValidateFollowUpTransferURL(geminiBase, false, "https://storage.googleapis.com/upload/s1")
	if err != nil || crossSame {
		t.Fatalf("expected cross-origin HTTPS valid with sameOrigin=false, got same=%v err=%v", crossSame, err)
	}

	localBase, _ := url.Parse("http://127.0.0.1:8080")
	if _, localSame, err := ValidateFollowUpTransferURL(localBase, true, "http://127.0.0.1:8080/v1/up"); err != nil || !localSame {
		t.Fatalf("expected same loopback HTTP valid, got same=%v err=%v", localSame, err)
	}
	if _, _, err := ValidateFollowUpTransferURL(localBase, true, "http://127.0.0.1:9090/v1/up"); !errors.Is(err, ErrInsecureTransfer) {
		t.Fatalf("expected ErrInsecureTransfer for different loopback port, got %v", err)
	}
}
