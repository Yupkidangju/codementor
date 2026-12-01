package catalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
)

type stubProtector struct{}

func (stubProtector) Protect(plain []byte) ([]byte, error)   { return append([]byte(nil), plain...), nil }
func (stubProtector) Unprotect(cipher []byte) ([]byte, error) { return append([]byte(nil), cipher...), nil }

func newTestVault(t *testing.T) *secret.Vault {
	t.Helper()
	v := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), stubProtector{})
	if _, err := v.SetKey(session.ProviderGemini, []byte("AIzaTestGeminiKey123456"), "https://example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.SetKey(session.ProviderAnthropic, []byte("sk-ant-test-1234567890"), "https://example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.SetKey(session.ProviderOpenAICompat, []byte("sk-openai-test-123456"), "https://example.com"); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestGeminiPaginationAndHeaderAuth(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "key=") {
			t.Fatalf("Gemini key must NEVER appear in query string: %s", r.URL.RawQuery)
		}
		if r.Header.Get("x-goog-api-key") != "AIzaTestGeminiKey123456" {
			t.Fatalf("missing x-goog-api-key header")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("pageToken") == "" {
			_, _ = w.Write([]byte(`{
				"models": [
					{"name":"models/embedding-001","supportedGenerationMethods":["embedContent"],"inputTokenLimit":2048},
					{"name":"models/custom-gen-a","displayName":"Custom Gen A","supportedGenerationMethods":["generateContent","countTokens"],"inputTokenLimit":1048576,"outputTokenLimit":8192,"thinking":true}
				],
				"nextPageToken": "p2"
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"models": [
				{"name":"models/custom-gen-b","displayName":"Custom Gen B","supportedGenerationMethods":["generateContent"],"inputTokenLimit":524288,"outputTokenLimit":16384}
			]
		}`))
	}))
	defer srv.Close()

	vault := newTestVault(t)
	models, err := Discover(context.Background(), session.ProviderGemini, srv.URL, vault, srv.Client())
	if err != nil {
		t.Fatalf("Discover gemini: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 generateContent models, got %d (%+v)", len(models), models)
	}
	if models[0].ID != "custom-gen-a" || models[0].InputTokenLimit != 1048576 || models[0].SpecsSource != "api" || !models[0].SupportsReasoning {
		t.Fatalf("unexpected model[0]: %+v", models[0])
	}
	if models[1].ID != "custom-gen-b" {
		t.Fatalf("unexpected model[1]: %+v", models[1])
	}
}

func TestAnthropicAndOpenAIDiscovery(t *testing.T) {
	anthSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "sk-ant-test-1234567890" || r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Fatalf("missing anthropic headers")
		}
		if r.URL.Query().Get("after_id") == "" {
			_, _ = w.Write([]byte(`{"data":[{"id":"m-1","display_name":"Model One"}],"has_more":true,"last_id":"m-1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"m-2","display_name":"Model Two","capabilities":{"context_window":200000,"max_tokens":8192,"vision":true,"pdf":true,"tool_use":true}}],"has_more":false,"last_id":"m-2"}`))
	}))
	defer anthSrv.Close()

	vault := newTestVault(t)
	anthModels, err := Discover(context.Background(), session.ProviderAnthropic, anthSrv.URL, vault, anthSrv.Client())
	if err != nil {
		t.Fatalf("Discover anthropic: %v", err)
	}
	if len(anthModels) != 2 || anthModels[0].SpecsSource != "partial_api" || anthModels[0].InputTokenLimit != 0 {
		t.Fatalf("unexpected anthropic[0]: %+v", anthModels)
	}
	if anthModels[1].SpecsSource != "api" || anthModels[1].InputTokenLimit != 200000 {
		t.Fatalf("unexpected anthropic[1]: %+v", anthModels[1])
	}

	// OpenAI local loopback works even WITHOUT a stored API key (e.g. Ollama / LM Studio).
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"local-llama","owned_by":"ollama"},{"id":"gw-model","context_length":65536,"top_provider":{"max_completion_tokens":4096},"architecture":{"input_modalities":["text","image"]}}]}`))
	}))
	defer localSrv.Close()

	emptyVault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), stubProtector{})
	localModels, err := Discover(context.Background(), session.ProviderOpenAICompat, localSrv.URL, emptyVault, localSrv.Client())
	if err != nil {
		t.Fatalf("Discover local openai_compat: %v", err)
	}
	if len(localModels) != 2 || localModels[0].InputTokenLimit != 0 || localModels[0].SpecsSource != "partial_api" {
		t.Fatalf("unexpected local openai_compat[0]: %+v", localModels)
	}
	if localModels[1].InputTokenLimit != 65536 || !localModels[1].SupportsVision || localModels[1].SupportsVideo {
		t.Fatalf("unexpected gateway openai_compat[1]: %+v", localModels[1])
	}

	// Remote plain HTTP must be rejected.
	if _, _, err := llm.ValidateEndpointURL(session.ProviderOpenAICompat, "http://api.example.com"); !errors.Is(err, llm.ErrInsecureEndpoint) {
		t.Fatalf("expected ErrInsecureEndpoint for non-loopback HTTP, got %v", err)
	}
	if _, _, err := llm.ValidateEndpointURL(session.ProviderGemini, "http://127.0.0.1:8080"); !errors.Is(err, llm.ErrInsecureEndpoint) {
		t.Fatalf("expected ErrInsecureEndpoint for gemini HTTP, got %v", err)
	}
}

func TestAnthropicCapabilitiesExplicitFalseRespected(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-text-only","display_name":"Text Only","capabilities":{"context_window":100000,"max_tokens":4096,"vision":false,"pdf":false,"tool_use":false,"thinking":false}}],"has_more":false}`))
	}))
	defer srv.Close()

	vault := newTestVault(t)
	models, err := Discover(context.Background(), session.ProviderAnthropic, srv.URL, vault, srv.Client())
	if err != nil {
		t.Fatalf("Discover anthropic: %v", err)
	}
	if len(models) != 1 {
		t.Fatalf("expected 1 model, got %d", len(models))
	}
	m := models[0]
	if m.SupportsVision || m.SupportsPDF || m.SupportsTools || m.SupportsReasoning {
		t.Fatalf("expected explicit false capabilities to override defaults, got %+v", m)
	}
}

func TestAnthropicOfficialObjectCapabilitiesAndMalformedItemIsolation(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"data": [
				{
					"id": "claude-official",
					"display_name": "Claude Official Object",
					"max_input_tokens": 200000,
					"max_tokens": 64000,
					"capabilities": {
						"thinking": {"supported": true},
						"image_input": {"supported": false},
						"pdf_input": {"supported": true},
						"tool_use": {"supported": true}
					}
				},
				{
					"id": "claude-empty-caps",
					"display_name": "Empty Caps Defaults",
					"capabilities": {}
				},
				{
					"id": "claude-odd-cap-shape",
					"display_name": "Odd Cap Shape",
					"capabilities": {"thinking": "custom-string-val"}
				},
				12345
			],
			"has_more": false
		}`))
	}))
	defer srv.Close()

	vault := newTestVault(t)
	models, err := Discover(context.Background(), session.ProviderAnthropic, srv.URL, vault, srv.Client())
	if err != nil {
		t.Fatalf("FIN-F006: Discover failed on official/mixed object capabilities: %v", err)
	}
	if len(models) != 3 {
		t.Fatalf("FIN-F006: expected 3 valid models ignoring corrupt item 12345, got %d (%+v)", len(models), models)
	}
	if !models[0].SupportsReasoning || models[0].SupportsVision || !models[0].SupportsPDF || !models[0].SupportsTools || models[0].OutputTokenLimit != 64000 {
		t.Fatalf("FIN-F006: unexpected parsed official object model: %+v", models[0])
	}
	if !models[1].SupportsVision || !models[1].SupportsPDF || !models[1].SupportsTools || models[1].SupportsReasoning {
		t.Fatalf("FIN-F006: empty {} capabilities must preserve defaults, got %+v", models[1])
	}
	if models[2].ID != "claude-odd-cap-shape" || !models[2].SupportsVision {
		t.Fatalf("FIN-F006: unexpected model[2]: %+v", models[2])
	}
}
