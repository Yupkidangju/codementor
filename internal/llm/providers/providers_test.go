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
	})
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
