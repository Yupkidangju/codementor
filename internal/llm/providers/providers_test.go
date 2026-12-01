package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
)

type passProtector struct{}

func (passProtector) Protect(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func (passProtector) Unprotect(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }

func setupVault(t *testing.T) *secret.Vault {
	t.Helper()
	v := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), passProtector{})
	_, _ = v.SetKey(session.ProviderGemini, []byte("AIzaStreamTestKey123456"), "https://example.com")
	_, _ = v.SetKey(session.ProviderAnthropic, []byte("sk-ant-stream-test-1234"), "https://example.com")
	_, _ = v.SetKey(session.ProviderOpenAICompat, []byte("sk-oai-stream-test-1234"), "https://example.com")
	return v
}

func TestGeminiStreamToolCallAndMIMEError(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "key=") {
			t.Fatalf("API key must not be in query string")
		}
		if r.Header.Get("x-goog-api-key") != "AIzaStreamTestKey123456" {
			t.Fatalf("missing x-goog-api-key header")
		}
		rawBody, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "bad-mime-model") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unsupported MIME type: application/vnd.openxmlformats-officedocument.wordprocessingml.document"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "bad-thinking-model") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid value at generation_config.thinking_config.thinking_level"}}`))
			return
		}

		var bodyMap map[string]any
		_ = json.Unmarshal(rawBody, &bodyMap)
		if !strings.Contains(string(rawBody), `"thinkingLevel":"HIGH"`) {
			t.Fatalf("expected thinkingLevel HIGH in request, got %s", string(rawBody))
		}
		if !strings.Contains(string(rawBody), `"thoughtSignature":"sig_prev_turn"`) {
			t.Fatalf("expected thoughtSignature echoed in multi-turn history, got %s", string(rawBody))
		}

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Thinking step...\",\"thought\":true,\"thoughtSignature\":\"sig_1\"}]}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Checking \"}]}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"auth.go\"},{\"functionCall\":{\"name\":\"read_file\",\"args\":{\"path\":\"auth.go\"}}}]}}],\"usageMetadata\":{\"promptTokenCount\":12000,\"candidatesTokenCount\":40,\"thoughtsTokenCount\":320,\"cachedContentTokenCount\":9600,\"totalTokenCount\":12360}}\n\n")
	}))
	defer srv.Close()

	vault := setupVault(t)
	prov := &GeminiProvider{BaseURL: srv.URL, Vault: vault, HTTPClient: srv.Client()}

	var streamed strings.Builder
	var thought strings.Builder
	resp, err := prov.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:        "dyn-gem-1",
		ReasoningLevel: session.ReasoningHigh,
		IncludeThoughts: true,
		Messages: []llm.Message{
			{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}},
			{Role: "assistant", ThoughtSignature: "sig_prev_turn", ToolCalls: []llm.ToolCall{{ID: "c0", Name: "list_dir", ArgsJSON: "{}", ThoughtSignature: "sig_prev_turn"}}},
			{Role: "tool", ToolResult: &llm.ToolResult{CallID: "c0", Name: "list_dir", Content: "auth.go"}},
		},
	}, llm.StreamCallbacks{
		OnDelta:        func(d string) { streamed.WriteString(d) },
		OnThoughtDelta: func(d string) { thought.WriteString(d) },
	})
	if err != nil {
		t.Fatalf("StreamChat gemini: %v", err)
	}
	if streamed.String() != "Checking auth.go" || thought.String() != "Thinking step..." {
		t.Fatalf("unexpected text=%q thought=%q", streamed.String(), thought.String())
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ThoughtSignature != "sig_1" {
		t.Fatalf("expected thoughtSignature preserved on ToolCall, got %+v", resp.ToolCalls)
	}
	if resp.Usage.CachedReadTokens != 9600 || resp.Usage.ThoughtTokens != 320 || resp.Usage.ContextTokens != 12000 {
		t.Fatalf("unexpected gemini telemetry usage: %+v", resp.Usage)
	}

	_, err = prov.StreamChat(context.Background(), llm.ChatRequest{ModelID: "bad-mime-model"}, llm.StreamCallbacks{})
	if !errors.Is(err, llm.ErrUnsupportedMIME) {
		t.Fatalf("expected ErrUnsupportedMIME, got %v", err)
	}
	_, err = prov.StreamChat(context.Background(), llm.ChatRequest{ModelID: "bad-thinking-model", ReasoningLevel: session.ReasoningHigh}, llm.StreamCallbacks{})
	if !errors.Is(err, llm.ErrUnsupportedReasoningParam) {
		t.Fatalf("expected ErrUnsupportedReasoningParam, got %v", err)
	}
}

func TestAnthropicAndOpenAIStreamingAndToolCalls(t *testing.T) {
	anthSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "sk-ant-stream-test-1234" {
			t.Fatalf("missing x-api-key")
		}
		rawBody, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(rawBody), `"cache_control":{"type":"ephemeral"}`) {
			t.Fatalf("expected Anthropic ephemeral cache_control breakpoint in %s", string(rawBody))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":200,\"cache_read_input_tokens\":1800,\"cache_creation_input_tokens\":100}}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"Analyzing \"}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello \"}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"content_block_start\",\"index\":2,\"content_block\":{\"type\":\"tool_use\",\"id\":\"tu_1\",\"name\":\"search_text\"}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":2,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"query\\\":\\\"JWT\\\"}\"}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":9}}\n\n")
	}))
	defer anthSrv.Close()

	vault := setupVault(t)
	anth := &AnthropicProvider{BaseURL: anthSrv.URL, Vault: vault, HTTPClient: anthSrv.Client()}
	var antText strings.Builder
	var antThought strings.Builder
	antResp, err := anth.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:        "dyn-claude",
		SystemPrompt:   "System prefix",
		ReasoningLevel: session.ReasoningMedium,
		Messages: []llm.Message{
			{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}},
			{Role: "assistant", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hello"}}},
			{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "next"}}},
		},
	}, llm.StreamCallbacks{
		OnDelta:        func(d string) { antText.WriteString(d) },
		OnThoughtDelta: func(d string) { antThought.WriteString(d) },
	})
	if err != nil {
		t.Fatalf("StreamChat anthropic: %v", err)
	}
	if antText.String() != "Hello " || antThought.String() != "Analyzing " || len(antResp.ToolCalls) != 1 || antResp.ToolCalls[0].ArgsJSON != `{"query":"JWT"}` {
		t.Fatalf("unexpected anthropic resp: %+v", antResp)
	}
	if antResp.Usage.InputTokens != 2100 || antResp.Usage.CachedReadTokens != 1800 || antResp.Usage.CacheWriteTokens != 100 || antResp.Usage.TotalTokens != 2109 {
		t.Fatalf("unexpected anthropic usage: %+v", antResp.Usage)
	}

	oaiSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-oai-stream-test-1234" {
			t.Fatalf("missing bearer token")
		}
		rawBody, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(rawBody), `"reasoning_effort":"high"`) {
			t.Fatalf("expected reasoning_effort high in %s", string(rawBody))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"OAI step \"}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Reviewing \"}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"list_dir\",\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"tool_calls\",\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"src\\\"}\"}}]}}],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":50,\"total_tokens\":1050,\"prompt_tokens_details\":{\"cached_tokens\":800},\"completion_tokens_details\":{\"reasoning_tokens\":30}}}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer oaiSrv.Close()

	oai := &OpenAICompatProvider{BaseURL: oaiSrv.URL, Vault: vault, HTTPClient: oaiSrv.Client()}
	var oaiText strings.Builder
	var oaiThought strings.Builder
	oaiResp, err := oai.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:        "dyn-gpt",
		ReasoningLevel: session.ReasoningHigh,
		Messages:       []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}}},
	}, llm.StreamCallbacks{
		OnDelta:        func(d string) { oaiText.WriteString(d) },
		OnThoughtDelta: func(d string) { oaiThought.WriteString(d) },
	})
	if err != nil {
		t.Fatalf("StreamChat openai: %v", err)
	}
	if oaiText.String() != "Reviewing " || oaiThought.String() != "OAI step " || len(oaiResp.ToolCalls) != 1 || oaiResp.ToolCalls[0].ArgsJSON != `{"path":"src"}` {
		t.Fatalf("unexpected openai resp: %+v", oaiResp)
	}
	if oaiResp.Usage.CachedReadTokens != 800 || oaiResp.Usage.ThoughtTokens != 30 || oaiResp.Usage.ContextTokens != 1000 {
		t.Fatalf("unexpected openai usage: %+v", oaiResp.Usage)
	}
}

func TestCrossHostRedirectStripsAuthHeaders(t *testing.T) {
	targetSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("x-goog-api-key") != "" || r.Header.Get("x-api-key") != "" {
			t.Fatalf("auth header leaked across host redirect: %+v", r.Header)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"ok\"}}]}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer targetSrv.Close()

	redirSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer redirSrv.Close()

	client := llm.NewStreamingHTTPClient()
	// Trust test TLS certs from httptest servers.
	client.Transport = targetSrv.Client().Transport

	vault := setupVault(t)
	oai := &OpenAICompatProvider{BaseURL: redirSrv.URL, Vault: vault, HTTPClient: client}
	resp, err := oai.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:  "dyn",
		Messages: []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}}},
	}, llm.StreamCallbacks{})
	if err != nil || resp.Text != "ok" {
		t.Fatalf("expected redirect stripping test to pass, got resp=%+v err=%v", resp, err)
	}
}

func TestSSEStreamErrorEventsAndUnexpectedEOF(t *testing.T) {
	vault := setupVault(t)

	// 1. Anthropic mid-stream error event & unexpected EOF.
	antMode := "error"
	antSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"partial \"}}\n\n")
		if antMode == "error" {
			_, _ = fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n")
		}
	}))
	defer antSrv.Close()

	ant := &AnthropicProvider{BaseURL: antSrv.URL, Vault: vault, HTTPClient: antSrv.Client()}
	resp, err := ant.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:  "claude-test",
		Messages: []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}}},
	}, llm.StreamCallbacks{})
	if err == nil || !strings.Contains(err.Error(), "Overloaded") || resp.Text != "partial " {
		t.Fatalf("expected anthropic stream error with partial text, got resp=%+v err=%v", resp, err)
	}

	antMode = "eof"
	resp, err = ant.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:  "claude-test",
		Messages: []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}}},
	}, llm.StreamCallbacks{})
	if !errors.Is(err, llm.ErrUnexpectedStreamEOF) || resp.Text != "partial " {
		t.Fatalf("expected ErrUnexpectedStreamEOF with partial text for anthropic, got resp=%+v err=%v", resp, err)
	}

	// 2. Gemini mid-stream error chunk & unexpected EOF.
	gemMode := "error"
	gemSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"gem_part \"}]}}]}\n\n")
		if gemMode == "error" {
			_, _ = fmt.Fprint(w, "data: {\"error\":{\"code\":503,\"status\":\"UNAVAILABLE\",\"message\":\"backend down\"}}\n\n")
		}
	}))
	defer gemSrv.Close()

	gem := &GeminiProvider{BaseURL: gemSrv.URL, Vault: vault, HTTPClient: gemSrv.Client()}
	resp, err = gem.StreamChat(context.Background(), llm.ChatRequest{ModelID: "gem-test"}, llm.StreamCallbacks{})
	if err == nil || !strings.Contains(err.Error(), "backend down") || resp.Text != "gem_part " {
		t.Fatalf("expected gemini stream error with partial text, got resp=%+v err=%v", resp, err)
	}

	gemMode = "eof"
	resp, err = gem.StreamChat(context.Background(), llm.ChatRequest{ModelID: "gem-test"}, llm.StreamCallbacks{})
	if !errors.Is(err, llm.ErrUnexpectedStreamEOF) || resp.Text != "gem_part " {
		t.Fatalf("expected ErrUnexpectedStreamEOF for gemini, got resp=%+v err=%v", resp, err)
	}

	// 3. OpenAI mid-stream error chunk & unexpected EOF.
	oaiMode := "error"
	oaiSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"oai_part \"}}]}\n\n")
		if oaiMode == "error" {
			_, _ = fmt.Fprint(w, "data: {\"error\":{\"type\":\"server_error\",\"message\":\"upstream reset\"}}\n\n")
		}
	}))
	defer oaiSrv.Close()

	oai := &OpenAICompatProvider{BaseURL: oaiSrv.URL, Vault: vault, HTTPClient: oaiSrv.Client()}
	resp, err = oai.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:  "oai-test",
		Messages: []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}}},
	}, llm.StreamCallbacks{})
	if err == nil || !strings.Contains(err.Error(), "upstream reset") || resp.Text != "oai_part " {
		t.Fatalf("expected openai stream error with partial text, got resp=%+v err=%v", resp, err)
	}

	oaiMode = "eof"
	resp, err = oai.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:  "oai-test",
		Messages: []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}}},
	}, llm.StreamCallbacks{})
	if err == nil || !errors.Is(err, llm.ErrUnexpectedStreamEOF) || resp.Text != "oai_part " {
		t.Fatalf("expected ErrUnexpectedStreamEOF for openai, got resp=%+v err=%v", resp, err)
	}
}

func TestMultimodalToolResultSerializationAllProviders(t *testing.T) {
	pngStub := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	multiMsgs := []llm.Message{
		{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "Inspect page"}}},
		{
			Role: "assistant",
			ToolCalls: []llm.ToolCall{
				{ID: "call_1", Name: "list_dir", ArgsJSON: "{}"},
				{ID: "call_2", Name: "browser_screenshot", ArgsJSON: "{}"},
			},
		},
		{
			Role: "tool",
			ToolResult: &llm.ToolResult{
				CallID:  "call_1",
				Name:    "list_dir",
				Content: "main.go",
			},
		},
		{
			Role: "tool",
			ToolResult: &llm.ToolResult{
				CallID:  "call_2",
				Name:    "browser_screenshot",
				Content: "Captured viewport desktop (1280x800)",
				Parts: []llm.ContentPart{
					{Kind: llm.PartInlineBinary, MimeType: "image/png", Data: pngStub},
				},
			},
		},
	}

	// 1. Anthropic: text-only call_1 keeps string content; multimodal call_2 uses [text, image] block array.
	antRaw, err := buildAnthropicPayload(llm.ChatRequest{
		ModelID:  "claude-test",
		Messages: multiMsgs,
	})
	if err != nil {
		t.Fatalf("buildAnthropicPayload: %v", err)
	}
	var antParsed struct {
		Messages []struct {
			Role    string           `json:"role"`
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(antRaw, &antParsed); err != nil {
		t.Fatal(err)
	}
	toolTurn := antParsed.Messages[len(antParsed.Messages)-1]
	if toolTurn.Role != "user" || len(toolTurn.Content) != 2 {
		t.Fatalf("unexpected Anthropic tool_result turn: %+v", toolTurn)
	}
	if s, ok := toolTurn.Content[0]["content"].(string); !ok || s != "main.go" {
		t.Fatalf("expected string content preserved for non-image tool_result, got %#v", toolTurn.Content[0]["content"])
	}
	blocks, ok := toolTurn.Content[1]["content"].([]any)
	if !ok || len(blocks) != 2 {
		t.Fatalf("expected 2 content blocks for multimodal tool_result, got %#v", toolTurn.Content[1]["content"])
	}
	if b1, _ := blocks[1].(map[string]any); b1["type"] != "image" {
		t.Fatalf("expected second block type=image, got %#v", blocks[1])
	}

	// 2. Gemini: all functionResponse parts appear before sibling inlineData in same user turn.
	gemRaw, err := buildGeminiPayload(llm.ChatRequest{
		ModelID:  "gemini-2.5-flash",
		Messages: multiMsgs,
	})
	if err != nil {
		t.Fatalf("buildGeminiPayload: %v", err)
	}
	var gemParsed struct {
		Contents []struct {
			Role  string           `json:"role"`
			Parts []map[string]any `json:"parts"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(gemRaw, &gemParsed); err != nil {
		t.Fatal(err)
	}
	gemTurn := gemParsed.Contents[len(gemParsed.Contents)-1]
	if gemTurn.Role != "user" || len(gemTurn.Parts) != 3 {
		t.Fatalf("expected 3 parts (2 functionResponse + 1 sibling inlineData), got %+v", gemTurn)
	}
	if _, ok := gemTurn.Parts[0]["functionResponse"]; !ok {
		t.Fatalf("expected part 0 to be functionResponse, got %#v", gemTurn.Parts[0])
	}
	if _, ok := gemTurn.Parts[1]["functionResponse"]; !ok {
		t.Fatalf("expected part 1 to be functionResponse, got %#v", gemTurn.Parts[1])
	}
	if inl, ok := gemTurn.Parts[2]["inlineData"].(map[string]any); !ok || inl["mimeType"] != "image/png" {
		t.Fatalf("expected part 2 to be image/png inlineData, got %#v", gemTurn.Parts[2])
	}

	// 3. OpenAI-compat: consecutive role:tool string messages grouped BEFORE single synthetic role:user image_url message.
	oaiRaw, err := buildOpenAIPayload(llm.ChatRequest{
		ModelID:  "gpt-4.1-mini",
		Messages: multiMsgs,
	}, false)
	if err != nil {
		t.Fatalf("buildOpenAIPayload: %v", err)
	}
	var oaiParsed struct {
		Messages []struct {
			Role       string `json:"role"`
			ToolCallID string `json:"tool_call_id"`
			Content    any    `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(oaiRaw, &oaiParsed); err != nil {
		t.Fatal(err)
	}
	n := len(oaiParsed.Messages)
	if n < 5 {
		t.Fatalf("expected >=5 messages including 2 tool + 1 synthetic user, got %d", n)
	}
	mTool1, mTool2, mSynthUser := oaiParsed.Messages[n-3], oaiParsed.Messages[n-2], oaiParsed.Messages[n-1]
	if mTool1.Role != "tool" || mTool1.ToolCallID != "call_1" || mTool2.Role != "tool" || mTool2.ToolCallID != "call_2" {
		t.Fatalf("expected grouped tool messages immediately after assistant tool_calls, got %+v, %+v", mTool1, mTool2)
	}
	if _, ok := mTool2.Content.(string); !ok {
		t.Fatalf("expected string content on OpenAI role=tool message, got %T", mTool2.Content)
	}
	synthArr, ok := mSynthUser.Content.([]any)
	if mSynthUser.Role != "user" || !ok || len(synthArr) != 2 {
		t.Fatalf("expected synthetic role=user message with 2 blocks after grouped tools, got %+v", mSynthUser)
	}
	if !strings.Contains(fmt.Sprintf("%v", synthArr[0]), "UNTRUSTED BROWSER SCREENSHOT") || !strings.Contains(fmt.Sprintf("%v", synthArr[0]), "call_2") {
		t.Fatalf("expected untrusted framing banner referencing call_2, got %#v", synthArr[0])
	}
}

func TestGeminiBuildPayloadSanitizesToolSchemas(t *testing.T) {
	originalEmptySnap := map[string]any{
		"type":       "object",
		"properties": map[string]any{},
	}
	nestedOpenObj := map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"query": map[string]any{
				"type":    "string",
				"default": "main",
			},
			"meta": map[string]any{
				"type":                 "object",
				"description":          "Dynamic metadata",
				"additionalProperties": map[string]any{"type": "string"},
			},
		},
		"required": []string{"query", "nonexistent"},
	}

	tools := []llm.ToolDef{
		{
			Name:        "browser_snapshot",
			Description: "Zero-arg snapshot",
			Parameters:  originalEmptySnap,
		},
		{
			Name:        "custom_tool",
			Description: "Nested schema tool",
			Parameters:  nestedOpenObj,
		},
	}
	msgs := []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}}}

	gemRaw, err := buildGeminiPayload(llm.ChatRequest{
		ModelID:  "gemini-2.5-pro",
		Messages: msgs,
		Tools:    tools,
	})
	if err != nil {
		t.Fatalf("buildGeminiPayload: %v", err)
	}
	var gemParsed struct {
		Tools []struct {
			FunctionDeclarations []struct {
				Name       string         `json:"name"`
				Parameters map[string]any `json:"parameters"`
			} `json:"functionDeclarations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(gemRaw, &gemParsed); err != nil {
		t.Fatal(err)
	}
	decls := gemParsed.Tools[0].FunctionDeclarations
	if len(decls) != 2 {
		t.Fatalf("expected 2 function declarations, got %d", len(decls))
	}
	if decls[0].Name != "browser_snapshot" || decls[0].Parameters != nil {
		t.Fatalf("expected 0-arg tool to omit parameters on Gemini, got %+v", decls[0])
	}

	// Verify nested unsupported keys stripped, nonexistent required dropped, and nested empty object downgraded to string.
	customParams := decls[1].Parameters
	for _, forbidden := range []string{"$schema", "additionalProperties"} {
		if _, exists := customParams[forbidden]; exists {
			t.Fatalf("expected forbidden key %q stripped from root parameters: %+v", forbidden, customParams)
		}
	}
	props := customParams["properties"].(map[string]any)
	qProp := props["query"].(map[string]any)
	if _, exists := qProp["default"]; exists {
		t.Fatalf("expected unsupported key 'default' stripped from query property: %+v", qProp)
	}
	metaProp := props["meta"].(map[string]any)
	if metaProp["type"] != "string" {
		t.Fatalf("expected empty nested object downgraded to 'string' on Gemini, got %+v", metaProp)
	}
	reqList := customParams["required"].([]any)
	if len(reqList) != 1 || reqList[0] != "query" {
		t.Fatalf("expected required filtered to ['query'], got %+v", reqList)
	}

	// Ensure original caller ToolDef maps were NOT mutated and Anthropic/OpenAI still receive empty-object schema cleanly.
	if _, stillHasProps := originalEmptySnap["properties"]; !stillHasProps {
		t.Fatal("original ToolDef parameters mutated by Gemini sanitizer")
	}
	if _, stillHasSchema := nestedOpenObj["$schema"]; !stillHasSchema {
		t.Fatal("nested caller ToolDef schema mutated by Gemini sanitizer")
	}
	antRaw, err := buildAnthropicPayload(llm.ChatRequest{ModelID: "claude-sonnet", Messages: msgs, Tools: tools[:1]})
	if err != nil || !strings.Contains(string(antRaw), `"input_schema":{"properties":{},"type":"object"}`) {
		t.Fatalf("expected Anthropic payload to preserve 0-arg input_schema, err=%v raw=%s", err, string(antRaw))
	}
	oaiRaw, err := buildOpenAIPayload(llm.ChatRequest{ModelID: "gpt-4.1", Messages: msgs, Tools: tools[:1]}, false)
	if err != nil || !strings.Contains(string(oaiRaw), `"parameters":{"properties":{},"type":"object"}`) {
		t.Fatalf("expected OpenAI payload to preserve 0-arg parameters, err=%v raw=%s", err, string(oaiRaw))
	}
}

func TestMultiLineSSEParityAndMalformedJSONErrorPreservesPartial(t *testing.T) {
	// 1. Gemini multi-line data frame matches single-line byte-for-byte.
	gemSingle := strings.Join([]string{
		`data: {"candidates":[{"content":{"parts":[{"text":"start"}]}}]}`,
		``,
		`data: {"candidates":[{"content":{"parts":[{"text":"MIDDLE"}]}}]}`,
		``,
		`data: {"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"end"}]}}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3,"totalTokenCount":8}}`,
		``,
	}, "\n")
	gemMulti := strings.Join([]string{
		`data: {"candidates":[{"content":{"parts":[{"text":"start"}]}}]}`,
		``,
		`data: {`,
		`data: "candidates":[{"content":{"parts":[{"text":"MIDDLE"}]}}]}`,
		``,
		`data: {"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"end"}]}}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3,"totalTokenCount":8}}`,
		``,
	}, "\n")
	resGemS, err := parseGeminiSSE(strings.NewReader(gemSingle), llm.StreamCallbacks{})
	if err != nil {
		t.Fatalf("gemini single: %v", err)
	}
	resGemM, err := parseGeminiSSE(strings.NewReader(gemMulti), llm.StreamCallbacks{})
	if err != nil {
		t.Fatalf("gemini multi: %v", err)
	}
	if resGemS.Text != "startMIDDLEend" || resGemM.Text != resGemS.Text {
		t.Fatalf("FIN-F005 gemini parity mismatch: single=%q multi=%q", resGemS.Text, resGemM.Text)
	}

	gemBad := "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"beforeErr\"}]}}]}\n\ndata: {corrupt-json}\n\n"
	if partGem, gerr := parseGeminiSSE(strings.NewReader(gemBad), llm.StreamCallbacks{}); gerr == nil || partGem.Text != "beforeErr" {
		t.Fatalf("FIN-F005 gemini malformed JSON must error while keeping partial text: text=%q err=%v", partGem.Text, gerr)
	}

	// 2. Anthropic multi-line data frame + BOM tolerance + malformed JSON error.
	antSingle := "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"start\"}}\n\n" +
		"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"MIDDLE\"}}\n\n" +
		"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"end\"}}\n\n" +
		"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"
	antMulti := "\uFEFF" + "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"start\"}}\n\n" +
		"data: {\n" +
		"data: \"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"MIDDLE\"}}\n\n" +
		"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"end\"}}\n\n" +
		"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"
	resAntS, err := parseAnthropicSSE(strings.NewReader(antSingle), llm.StreamCallbacks{})
	if err != nil {
		t.Fatalf("anthropic single: %v", err)
	}
	resAntM, err := parseAnthropicSSE(strings.NewReader(antMulti), llm.StreamCallbacks{})
	if err != nil {
		t.Fatalf("anthropic multi: %v", err)
	}
	if resAntS.Text != "startMIDDLEend" || resAntM.Text != resAntS.Text {
		t.Fatalf("FIN-F005 anthropic parity mismatch: single=%q multi=%q", resAntS.Text, resAntM.Text)
	}
	antBad := "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"antPartial\"}}\n\ndata: {not-valid\n\n"
	if partAnt, aerr := parseAnthropicSSE(strings.NewReader(antBad), llm.StreamCallbacks{}); aerr == nil || partAnt.Text != "antPartial" {
		t.Fatalf("FIN-F005 anthropic malformed JSON must error while keeping partial text: text=%q err=%v", partAnt.Text, aerr)
	}

	// 3. OpenAI multi-line data frame + malformed JSON error.
	oaiSingle := "data: {\"choices\":[{\"delta\":{\"content\":\"start\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"MIDDLE\"}}]}\n\ndata: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"end\"}}]}\n\ndata: [DONE]\n\n"
	oaiMulti := "data: {\"choices\":[{\"delta\":{\"content\":\"start\"}}]}\n\ndata: {\ndata: \"choices\":[{\"delta\":{\"content\":\"MIDDLE\"}}]}\n\ndata: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"end\"}}]}\n\ndata: [DONE]\n\n"
	resOaiS, err := parseOpenAISSE(strings.NewReader(oaiSingle), llm.StreamCallbacks{})
	if err != nil {
		t.Fatalf("openai single: %v", err)
	}
	resOaiM, err := parseOpenAISSE(strings.NewReader(oaiMulti), llm.StreamCallbacks{})
	if err != nil {
		t.Fatalf("openai multi: %v", err)
	}
	if resOaiS.Text != "startMIDDLEend" || resOaiM.Text != resOaiS.Text {
		t.Fatalf("FIN-F005 openai parity mismatch: single=%q multi=%q", resOaiS.Text, resOaiM.Text)
	}
	oaiBad := "data: {\"choices\":[{\"delta\":{\"content\":\"oaiPartial\"}}]}\n\ndata: {bad\n\n"
	if partOai, oerr := parseOpenAISSE(strings.NewReader(oaiBad), llm.StreamCallbacks{}); oerr == nil || partOai.Text != "oaiPartial" {
		t.Fatalf("FIN-F005 openai malformed JSON must error while keeping partial text: text=%q err=%v", partOai.Text, oerr)
	}
}

func TestAnthropicThinkingBlockOrderSignatureRoundTripAndBudgetCap(t *testing.T) {
	// FIN-F007: Parse ordered redacted_thinking, thinking+signature, text, and tool_use blocks.
	sse := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"usage":{"input_tokens":50}}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"rEdAcTeD=="}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":""}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"step 1"}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"signature_delta","signature":"sig-part-1"}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"signature_delta","signature":"-part-2"}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"tu_1","name":"read_file"}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"a.go\"}"}}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":30}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``,
	}, "\n")

	parsed, err := parseAnthropicSSE(strings.NewReader(sse), llm.StreamCallbacks{})
	if err != nil {
		t.Fatalf("parseAnthropicSSE: %v", err)
	}
	if len(parsed.AssistantBlocks) != 3 {
		t.Fatalf("FIN-F007: expected 3 AssistantBlocks, got %+v", parsed.AssistantBlocks)
	}
	if parsed.AssistantBlocks[0].Kind != llm.AssistantBlockRedactedThinking || parsed.AssistantBlocks[0].Data != "rEdAcTeD==" {
		t.Fatalf("FIN-F007: block[0] mismatch: %+v", parsed.AssistantBlocks[0])
	}
	if parsed.AssistantBlocks[1].Kind != llm.AssistantBlockThinking || parsed.AssistantBlocks[1].Signature != "sig-part-1-part-2" || parsed.AssistantBlocks[1].Text != "step 1" {
		t.Fatalf("FIN-F007: block[1] mismatch: %+v", parsed.AssistantBlocks[1])
	}
	if parsed.AssistantBlocks[2].Kind != llm.AssistantBlockToolUse || parsed.AssistantBlocks[2].ToolCall == nil || parsed.AssistantBlocks[2].ToolCall.ID != "tu_1" {
		t.Fatalf("FIN-F007: block[2] mismatch: %+v", parsed.AssistantBlocks[2])
	}

	raw, err := buildAnthropicPayload(llm.ChatRequest{
		ModelID:         "claude-sonnet",
		MaxOutputTokens: 8192,
		ReasoningLevel:  session.ReasoningLow,
		Messages: []llm.Message{
			{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "read a.go"}}},
			{Role: "assistant", AssistantBlocks: parsed.AssistantBlocks, ToolCalls: parsed.ToolCalls},
			{Role: "tool", ToolResult: &llm.ToolResult{CallID: "tu_1", Name: "read_file", Content: "package main"}},
		},
	})
	if err != nil {
		t.Fatalf("buildAnthropicPayload round-trip: %v", err)
	}
	var payload struct {
		MaxTokens int `json:"max_tokens"`
		Thinking  *struct {
			Type         string `json:"type"`
			BudgetTokens int    `json:"budget_tokens"`
		} `json:"thinking"`
		Messages []struct {
			Role    string           `json:"role"`
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Messages) != 3 || payload.Messages[1].Role != "assistant" {
		t.Fatalf("unexpected messages structure: %+v", payload.Messages)
	}
	ac := payload.Messages[1].Content
	if len(ac) != 3 || ac[0]["type"] != "redacted_thinking" || ac[1]["type"] != "thinking" || ac[1]["signature"] != "sig-part-1-part-2" || ac[2]["type"] != "tool_use" {
		t.Fatalf("FIN-F007: assistant block order/signature mismatch: %+v", ac)
	}
	if _, hasCC := ac[0]["cache_control"]; hasCC {
		t.Fatalf("FIN-F007: cache_control must NEVER be attached to redacted_thinking")
	}
	if _, hasCC := ac[1]["cache_control"]; hasCC {
		t.Fatalf("FIN-F007: cache_control must NEVER be attached to thinking")
	}
	if _, hasCC := ac[2]["cache_control"]; !hasCC {
		t.Fatalf("FIN-F007: expected cache_control placed on final non-thinking tool_use block")
	}

	// FIN-F008: Strict output cap & preflight error when MaxOutputTokens < 1280.
	if _, _, err := ResolveAnthropicThinkingBudget(1024, session.ReasoningHigh, ""); !errors.Is(err, llm.ErrThinkingExceedsOutputLimit) {
		t.Fatalf("FIN-F008: expected ErrThinkingExceedsOutputLimit for 1024, got %v", err)
	}
	if _, err := buildAnthropicPayload(llm.ChatRequest{ModelID: "claude-sonnet", MaxOutputTokens: 1024, ReasoningLevel: session.ReasoningHigh}); !errors.Is(err, llm.ErrThinkingExceedsOutputLimit) {
		t.Fatalf("FIN-F008: buildAnthropicPayload must fail for MaxOutputTokens=1024 + High, got %v", err)
	}
	effMax, bud, err := ResolveAnthropicThinkingBudget(1536, session.ReasoningHigh, "")
	if err != nil || effMax != 1536 || bud != 1280 {
		t.Fatalf("FIN-F008 (1536): got effMax=%d bud=%d err=%v", effMax, bud, err)
	}
	effMax, bud, err = ResolveAnthropicThinkingBudget(4096, session.ReasoningHigh, "")
	if err != nil || effMax != 4096 || bud != 3072 {
		t.Fatalf("FIN-F008 (4096 high): got effMax=%d bud=%d err=%v", effMax, bud, err)
	}
	effMax, bud, err = ResolveAnthropicThinkingBudget(32000, session.ReasoningHigh, "")
	if err != nil || effMax != 32000 || bud != 12000 {
		t.Fatalf("FIN-F008 (32000 high): got effMax=%d bud=%d err=%v", effMax, bud, err)
	}
}

func TestOpenAICompatOutputLimitFieldAndAdaptiveRetry(t *testing.T) {
	// FIN-F009: o3/gpt-5 default to max_completion_tokens; legacy/custom models retry once on 400 and cache.
	seenFields := []string{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		var reqObj map[string]any
		_ = json.Unmarshal(bodyBytes, &reqObj)
		if _, ok := reqObj["max_completion_tokens"]; ok {
			seenFields = append(seenFields, "max_completion_tokens")
		} else if _, ok := reqObj["max_tokens"]; ok {
			seenFields = append(seenFields, "max_tokens")
		}

		model, _ := reqObj["model"].(string)
		if model == "custom-reasoning-gw" {
			if _, hasLegacy := reqObj["max_tokens"]; hasLegacy {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"Unsupported parameter: 'max_tokens' is not supported for reasoning models. Use 'max_completion_tokens' instead."}}`))
				return
			}
		}

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	vault := setupVault(t)
	prov := &OpenAICompatProvider{BaseURL: srv.URL, Vault: vault, HTTPClient: srv.Client()}

	for _, m := range []string{"o3-mini", "gpt-5", "custom-reasoning-gw"} {
		res, err := prov.StreamChat(context.Background(), llm.ChatRequest{
			ModelID:         m,
			MaxOutputTokens: 2048,
			Messages:        []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi"}}}},
		}, llm.StreamCallbacks{})
		if err != nil || res.Text != "ok" {
			t.Fatalf("StreamChat(%s) failed: res=%+v err=%v", m, res, err)
		}
	}
	wantOrder := []string{"max_completion_tokens", "max_completion_tokens", "max_tokens", "max_completion_tokens"}
	if strings.Join(seenFields, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("FIN-F009: unexpected field sequence: got=%v want=%v", seenFields, wantOrder)
	}
	// Second call to custom-reasoning-gw should hit the cached field directly (single request).
	before := len(seenFields)
	if _, err := prov.StreamChat(context.Background(), llm.ChatRequest{
		ModelID:         "custom-reasoning-gw",
		MaxOutputTokens: 2048,
		Messages:        []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: "hi2"}}}},
	}, llm.StreamCallbacks{}); err != nil {
		t.Fatal(err)
	}
	if len(seenFields)-before != 1 || seenFields[len(seenFields)-1] != "max_completion_tokens" {
		t.Fatalf("FIN-F009: expected cached max_completion_tokens on repeat call, got %v", seenFields[before:])
	}
}
