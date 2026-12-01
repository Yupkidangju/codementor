package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
)

// GeminiProvider implements llm.Provider against Google Gemini streamGenerateContent SSE API.
type GeminiProvider struct {
	BaseURL    string
	Vault      *secret.Vault
	HTTPClient *http.Client
}

func (p *GeminiProvider) StreamChat(ctx context.Context, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
	normBase, _, err := llm.ValidateEndpointURL(session.ProviderGemini, p.BaseURL)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	client := p.HTTPClient
	if client == nil {
		client = llm.NewStreamingHTTPClient()
	}

	payload, err := buildGeminiPayload(req)
	if err != nil {
		return llm.ChatResponse{}, err
	}

	endpoint := fmt.Sprintf("%s/v1beta/models/%s:streamGenerateContent?alt=sse", normBase, url.PathEscape(req.ModelID))

	var out llm.ChatResponse
	err = p.Vault.WithDecryptedKey(session.ProviderGemini, func(key []byte) error {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		// Always pass Gemini API key in header, never in URL query string.
		httpReq.Header.Set("x-goog-api-key", string(key))

		resp, err := client.Do(httpReq)
		if err != nil {
			return err
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
			sanitized := secret.Sanitize(strings.TrimSpace(string(errBody)))
			lower := strings.ToLower(sanitized)
			if resp.StatusCode == http.StatusBadRequest {
				if strings.Contains(lower, "thinking") || strings.Contains(lower, "thinkinglevel") ||
					strings.Contains(lower, "thinkingbudget") || strings.Contains(lower, "includethoughts") {
					return fmt.Errorf("%w: HTTP 400: %s", llm.ErrUnsupportedReasoningParam, sanitized)
				}
				if strings.Contains(lower, "mime") || strings.Contains(lower, "unsupported") || strings.Contains(lower, "file format") {
					return fmt.Errorf("%w: HTTP 400: %s", llm.ErrUnsupportedMIME, sanitized)
				}
			}
			return fmt.Errorf("gemini HTTP %d: %s", resp.StatusCode, sanitized)
		}

		out, err = parseGeminiSSE(resp.Body, cb)
		return err
	})
	if err != nil {
		return out, err
	}
	return out, nil
}

func buildGeminiPayload(req llm.ChatRequest) ([]byte, error) {
	type gemInlineData struct {
		MimeType string `json:"mimeType"`
		Data     string `json:"data"`
	}
	type gemFileData struct {
		MimeType string `json:"mimeType"`
		FileURI  string `json:"fileUri"`
	}
	type gemFuncCall struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	}
	type gemFuncResp struct {
		Name     string         `json:"name"`
		Response map[string]any `json:"response"`
	}
	type gemPart struct {
		Text             string         `json:"text,omitempty"`
		ThoughtSignature string         `json:"thoughtSignature,omitempty"`
		InlineData       *gemInlineData `json:"inlineData,omitempty"`
		FileData         *gemFileData   `json:"fileData,omitempty"`
		FunctionCall     *gemFuncCall   `json:"functionCall,omitempty"`
		FunctionResponse *gemFuncResp   `json:"functionResponse,omitempty"`
	}
	type gemContent struct {
		Role  string    `json:"role,omitempty"`
		Parts []gemPart `json:"parts"`
	}

	contents := make([]gemContent, 0, len(req.Messages))
	for i := 0; i < len(req.Messages); i++ {
		msg := req.Messages[i]
		switch msg.Role {
		case "user":
			parts := make([]gemPart, 0, len(msg.Parts))
			for _, pt := range msg.Parts {
				switch pt.Kind {
				case llm.PartText:
					parts = append(parts, gemPart{Text: pt.Text})
				case llm.PartInlineBinary:
					parts = append(parts, gemPart{
						InlineData: &gemInlineData{
							MimeType: pt.MimeType,
							Data:     base64.StdEncoding.EncodeToString(pt.Data),
						},
					})
				case llm.PartFileURI:
					parts = append(parts, gemPart{
						FileData: &gemFileData{
							MimeType: pt.MimeType,
							FileURI:  pt.FileURI,
						},
					})
				}
			}
			contents = append(contents, gemContent{Role: "user", Parts: parts})

		case "assistant":
			var parts []gemPart
			for _, pt := range msg.Parts {
				if pt.Kind == llm.PartText && pt.Text != "" {
					gp := gemPart{Text: pt.Text}
					if len(msg.ToolCalls) == 0 && msg.ThoughtSignature != "" {
						gp.ThoughtSignature = msg.ThoughtSignature
					}
					parts = append(parts, gp)
				}
			}
			for idx, tc := range msg.ToolCalls {
				args := json.RawMessage(`{}`)
				if strings.TrimSpace(tc.ArgsJSON) != "" && json.Valid([]byte(tc.ArgsJSON)) {
					args = json.RawMessage(tc.ArgsJSON)
				}
				sig := tc.ThoughtSignature
				if sig == "" && idx == 0 {
					sig = msg.ThoughtSignature
				}
				parts = append(parts, gemPart{
					ThoughtSignature: sig,
					FunctionCall: &gemFuncCall{
						Name: tc.Name,
						Args: args,
					},
				})
			}
			if len(parts) > 0 {
				contents = append(contents, gemContent{Role: "model", Parts: parts})
			}

		case "tool":
			var parts []gemPart
			var extraParts []gemPart
			for i < len(req.Messages) && req.Messages[i].Role == "tool" {
				tr := req.Messages[i].ToolResult
				if tr != nil {
					parts = append(parts, gemPart{
						FunctionResponse: &gemFuncResp{
							Name: tr.Name,
							Response: map[string]any{
								"output":   tr.Content,
								"is_error": tr.IsError,
							},
						},
					})
					for _, pt := range tr.Parts {
						switch pt.Kind {
						case llm.PartText:
							if pt.Text != "" {
								extraParts = append(extraParts, gemPart{Text: pt.Text})
							}
						case llm.PartInlineBinary:
							if len(pt.Data) > 0 {
								extraParts = append(extraParts, gemPart{
									InlineData: &gemInlineData{
										MimeType: pt.MimeType,
										Data:     base64.StdEncoding.EncodeToString(pt.Data),
									},
								})
							}
						}
					}
				}
				i++
			}
			i--
			parts = append(parts, extraParts...)
			if len(parts) > 0 {
				contents = append(contents, gemContent{Role: "user", Parts: parts})
			}
		}
	}

	body := map[string]any{
		"contents": contents,
	}
	if strings.TrimSpace(req.SystemPrompt) != "" {
		body["systemInstruction"] = gemContent{
			Parts: []gemPart{{Text: req.SystemPrompt}},
		}
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, td := range req.Tools {
			decl := map[string]any{
				"name":        td.Name,
				"description": td.Description,
			}
			if params, ok := sanitizeGeminiToolParameters(td.Parameters); ok {
				decl["parameters"] = params
			}
			decls = append(decls, decl)
		}
		body["tools"] = []map[string]any{
			{"functionDeclarations": decls},
		}
	}

	genCfg := map[string]any{}
	if req.MaxOutputTokens > 0 {
		genCfg["maxOutputTokens"] = req.MaxOutputTokens
	}
	if tc := buildGeminiThinkingConfig(req); tc != nil {
		genCfg["thinkingConfig"] = tc
	}
	if len(genCfg) > 0 {
		body["generationConfig"] = genCfg
	}

	return json.Marshal(body)
}

// geminiAllowedSchemaKeys restricts FunctionDeclaration.parameters to the OpenAPI 3.0 subset
// accepted by Google Gemini v1beta Schema protobufs (excluding additionalProperties, $schema, etc.).
var geminiAllowedSchemaKeys = map[string]bool{
	"type":             true,
	"format":           true,
	"title":            true,
	"description":      true,
	"nullable":         true,
	"enum":             true,
	"maxItems":         true,
	"minItems":         true,
	"properties":       true,
	"required":         true,
	"minProperties":    true,
	"maxProperties":    true,
	"minimum":          true,
	"maximum":          true,
	"minLength":        true,
	"maxLength":        true,
	"pattern":          true,
	"example":          true,
	"propertyOrdering": true,
	"items":            true,
	"anyOf":            true,
}

func sanitizeGeminiToolParameters(raw map[string]any) (map[string]any, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	return sanitizeGeminiSchemaNode(raw, true)
}

func sanitizeGeminiSchemaNode(node map[string]any, isRoot bool) (map[string]any, bool) {
	if len(node) == 0 {
		if isRoot {
			return nil, false
		}
		return map[string]any{
			"type":        "string",
			"description": "JSON value string",
		}, true
	}

	out := make(map[string]any, len(node))
	for k, v := range node {
		if !geminiAllowedSchemaKeys[k] {
			continue
		}
		switch k {
		case "properties":
			propsMap, ok := v.(map[string]any)
			if !ok {
				continue
			}
			sanitizedProps := make(map[string]any, len(propsMap))
			for pk, pv := range propsMap {
				childMap, ok := pv.(map[string]any)
				if !ok {
					continue
				}
				if cleanChild, keep := sanitizeGeminiSchemaNode(childMap, false); keep {
					sanitizedProps[pk] = cleanChild
				}
			}
			if len(sanitizedProps) > 0 {
				out["properties"] = sanitizedProps
			}

		case "items":
			itemMap, ok := v.(map[string]any)
			if !ok {
				continue
			}
			if cleanItem, keep := sanitizeGeminiSchemaNode(itemMap, false); keep {
				out["items"] = cleanItem
			}

		case "anyOf":
			switch sliceVal := v.(type) {
			case []map[string]any:
				cleaned := make([]map[string]any, 0, len(sliceVal))
				for _, elem := range sliceVal {
					if cleanElem, keep := sanitizeGeminiSchemaNode(elem, false); keep {
						cleaned = append(cleaned, cleanElem)
					}
				}
				if len(cleaned) > 0 {
					out["anyOf"] = cleaned
				}
			case []any:
				cleaned := make([]map[string]any, 0, len(sliceVal))
				for _, rawElem := range sliceVal {
					elem, ok := rawElem.(map[string]any)
					if !ok {
						continue
					}
					if cleanElem, keep := sanitizeGeminiSchemaNode(elem, false); keep {
						cleaned = append(cleaned, cleanElem)
					}
				}
				if len(cleaned) > 0 {
					out["anyOf"] = cleaned
				}
			}

		case "enum":
			switch s := v.(type) {
			case []string:
				if len(s) > 0 {
					out["enum"] = append([]string(nil), s...)
				}
			case []any:
				if len(s) > 0 {
					out["enum"] = append([]any(nil), s...)
				}
			}

		case "propertyOrdering":
			switch s := v.(type) {
			case []string:
				if len(s) > 0 {
					out["propertyOrdering"] = append([]string(nil), s...)
				}
			case []any:
				if len(s) > 0 {
					out["propertyOrdering"] = append([]any(nil), s...)
				}
			}

		case "required":
			// Filtered against surviving properties after the loop.

		default:
			out[k] = v
		}
	}

	if reqRaw, hasReq := node["required"]; hasReq {
		props, _ := out["properties"].(map[string]any)
		var filteredReq []string
		switch r := reqRaw.(type) {
		case []string:
			for _, name := range r {
				if _, exists := props[name]; exists {
					filteredReq = append(filteredReq, name)
				}
			}
		case []any:
			for _, rawName := range r {
				if name, ok := rawName.(string); ok {
					if _, exists := props[name]; exists {
						filteredReq = append(filteredReq, name)
					}
				}
			}
		}
		if len(filteredReq) > 0 {
			out["required"] = filteredReq
		}
	}

	typeStr, _ := out["type"].(string)
	if strings.EqualFold(strings.TrimSpace(typeStr), "object") {
		props, _ := out["properties"].(map[string]any)
		if len(props) == 0 {
			if isRoot {
				return nil, false
			}
			desc, _ := out["description"].(string)
			desc = strings.TrimSpace(desc)
			if !strings.Contains(strings.ToLower(desc), "json") {
				if desc != "" {
					desc += " (JSON object string)"
				} else {
					desc = "JSON object string"
				}
			}
			downgraded := map[string]any{
				"type": "string",
			}
			if title, ok := out["title"].(string); ok && title != "" {
				downgraded["title"] = title
			}
			if desc != "" {
				downgraded["description"] = desc
			}
			return downgraded, true
		}
	}

	return out, true
}

func buildGeminiThinkingConfig(req llm.ChatRequest) map[string]any {
	if req.ReasoningParamMode == "none" {
		return nil
	}
	level := req.ReasoningLevel
	if level == "" || level == session.ReasoningDefault {
		if req.SupportsReasoning && req.IncludeThoughts {
			return map[string]any{"includeThoughts": true}
		}
		return nil
	}

	if req.ReasoningParamMode == "budget" {
		budget := 4096
		switch level {
		case session.ReasoningOff:
			return map[string]any{"thinkingBudget": 0}
		case session.ReasoningMinimal:
			budget = 512
		case session.ReasoningLow:
			budget = 1024
		case session.ReasoningMedium:
			budget = 4096
		case session.ReasoningHigh:
			budget = 8192
		case session.ReasoningXHigh:
			budget = 16384
		}
		cfg := map[string]any{"thinkingBudget": budget}
		if req.IncludeThoughts {
			cfg["includeThoughts"] = true
		}
		return cfg
	}

	// Default mode: modern Gemini 3/4 thinkingLevel
	lvlStr := strings.ToUpper(string(level))
	if level == session.ReasoningOff {
		lvlStr = "MINIMAL"
	}
	cfg := map[string]any{"thinkingLevel": lvlStr}
	if req.IncludeThoughts && level != session.ReasoningOff {
		cfg["includeThoughts"] = true
	}
	return cfg
}

func parseGeminiSSE(r io.Reader, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
	var textBuf strings.Builder
	var thoughtBuf strings.Builder
	var out llm.ChatResponse
	callIdx := 0

	err := readSSEEvents(r, func(_, payload string) error {
		rawJSON := strings.TrimSpace(payload)
		if rawJSON == "" || rawJSON == "[DONE]" {
			return nil
		}

		var chunk struct {
			Error *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
				Status  string `json:"status"`
			} `json:"error"`
			Candidates []struct {
				FinishReason string `json:"finishReason"`
				Content      struct {
					Parts []struct {
						Text             string `json:"text"`
						Thought          bool   `json:"thought"`
						ThoughtSignature string `json:"thoughtSignature"`
						FunctionCall     *struct {
							Name string          `json:"name"`
							Args json.RawMessage `json:"args"`
						} `json:"functionCall"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
			UsageMetadata *struct {
				PromptTokenCount        int `json:"promptTokenCount"`
				CandidatesTokenCount    int `json:"candidatesTokenCount"`
				ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
				CachedContentTokenCount int `json:"cachedContentTokenCount"`
				TotalTokenCount         int `json:"totalTokenCount"`
			} `json:"usageMetadata"`
		}
		if uerr := json.Unmarshal([]byte(rawJSON), &chunk); uerr != nil {
			return fmt.Errorf("gemini SSE malformed JSON: %w", uerr)
		}
		if chunk.Error != nil {
			return fmt.Errorf("gemini stream error (%d %s): %s", chunk.Error.Code, chunk.Error.Status, secret.Sanitize(chunk.Error.Message))
		}

		if chunk.UsageMetadata != nil {
			out.Usage = session.TokenUsage{
				InputTokens:      chunk.UsageMetadata.PromptTokenCount,
				OutputTokens:     chunk.UsageMetadata.CandidatesTokenCount,
				ThoughtTokens:    chunk.UsageMetadata.ThoughtsTokenCount,
				CachedReadTokens: chunk.UsageMetadata.CachedContentTokenCount,
				TotalTokens:      chunk.UsageMetadata.TotalTokenCount,
				ContextTokens:    chunk.UsageMetadata.PromptTokenCount,
			}
		}

		for _, cand := range chunk.Candidates {
			if cand.FinishReason != "" {
				out.FinishReason = cand.FinishReason
			}
			for _, pt := range cand.Content.Parts {
				if pt.ThoughtSignature != "" {
					out.ThoughtSignature = pt.ThoughtSignature
				}
				if pt.Text != "" {
					if pt.Thought {
						thoughtBuf.WriteString(pt.Text)
						if cb.OnThoughtDelta != nil {
							cb.OnThoughtDelta(pt.Text)
						}
					} else {
						textBuf.WriteString(pt.Text)
						if cb.OnDelta != nil {
							cb.OnDelta(pt.Text)
						}
					}
				}
				if pt.FunctionCall != nil {
					callIdx++
					args := string(pt.FunctionCall.Args)
					if strings.TrimSpace(args) == "" {
						args = "{}"
					}
					sig := pt.ThoughtSignature
					if sig == "" {
						sig = out.ThoughtSignature
					}
					out.ToolCalls = append(out.ToolCalls, llm.ToolCall{
						ID:               fmt.Sprintf("gem_call_%d", callIdx),
						Name:             pt.FunctionCall.Name,
						ArgsJSON:         args,
						ThoughtSignature: sig,
					})
				}
			}
		}
		return nil
	})
	out.Text = textBuf.String()
	out.ThoughtText = thoughtBuf.String()
	if err != nil {
		return out, err
	}
	if out.FinishReason == "" && len(out.ToolCalls) == 0 {
		return out, llm.ErrUnexpectedStreamEOF
	}
	return out, nil
}
