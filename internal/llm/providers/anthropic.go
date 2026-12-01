package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
)

// AnthropicProvider implements llm.Provider against Anthropic /v1/messages SSE API
// with ephemeral prompt caching breakpoints and extended thinking support.
type AnthropicProvider struct {
	BaseURL    string
	Vault      *secret.Vault
	HTTPClient *http.Client
}

func (p *AnthropicProvider) StreamChat(ctx context.Context, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
	normBase, _, err := llm.ValidateEndpointURL(session.ProviderAnthropic, p.BaseURL)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	client := p.HTTPClient
	if client == nil {
		client = llm.NewStreamingHTTPClient()
	}

	payload, err := buildAnthropicPayload(req)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	endpoint := normBase + "/v1/messages"

	var out llm.ChatResponse
	err = p.Vault.WithDecryptedKey(session.ProviderAnthropic, func(key []byte) error {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("x-api-key", string(key))
		httpReq.Header.Set("anthropic-version", "2023-06-01")

		resp, err := client.Do(httpReq)
		if err != nil {
			return err
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
			sanitized := secret.Sanitize(strings.TrimSpace(string(errBody)))
			lower := strings.ToLower(sanitized)
			if resp.StatusCode == http.StatusBadRequest && (strings.Contains(lower, "thinking") || strings.Contains(lower, "budget_tokens")) {
				return fmt.Errorf("%w: HTTP 400: %s", llm.ErrUnsupportedReasoningParam, sanitized)
			}
			return fmt.Errorf("anthropic HTTP %d: %s", resp.StatusCode, sanitized)
		}

		out, err = parseAnthropicSSE(resp.Body, cb)
		return err
	})
	if err != nil {
		return out, err
	}
	return out, nil
}

func buildAnthropicPayload(req llm.ChatRequest) ([]byte, error) {
	type antMsg struct {
		Role    string           `json:"role"`
		Content []map[string]any `json:"content"`
	}

	msgs := make([]antMsg, 0, len(req.Messages))
	for i := 0; i < len(req.Messages); i++ {
		msg := req.Messages[i]
		switch msg.Role {
		case "user":
			blocks := make([]map[string]any, 0, len(msg.Parts))
			for _, pt := range msg.Parts {
				switch pt.Kind {
				case llm.PartText:
					blocks = append(blocks, map[string]any{
						"type": "text",
						"text": pt.Text,
					})
				case llm.PartInlineBinary:
					b64 := base64.StdEncoding.EncodeToString(pt.Data)
					if pt.MimeType == "application/pdf" {
						blocks = append(blocks, map[string]any{
							"type": "document",
							"source": map[string]string{
								"type":       "base64",
								"media_type": "application/pdf",
								"data":       b64,
							},
						})
					} else {
						blocks = append(blocks, map[string]any{
							"type": "image",
							"source": map[string]string{
								"type":       "base64",
								"media_type": pt.MimeType,
								"data":       b64,
							},
						})
					}
				}
			}
			if len(blocks) > 0 {
				msgs = append(msgs, antMsg{Role: "user", Content: blocks})
			}

		case "assistant":
			var blocks []map[string]any
			for _, pt := range msg.Parts {
				if pt.Kind == llm.PartText && pt.Text != "" {
					blocks = append(blocks, map[string]any{"type": "text", "text": pt.Text})
				}
			}
			for _, tc := range msg.ToolCalls {
				var inputObj any = map[string]any{}
				if strings.TrimSpace(tc.ArgsJSON) != "" {
					_ = json.Unmarshal([]byte(tc.ArgsJSON), &inputObj)
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Name,
					"input": inputObj,
				})
			}
			if len(blocks) > 0 {
				msgs = append(msgs, antMsg{Role: "assistant", Content: blocks})
			}

		case "tool":
			var blocks []map[string]any
			for i < len(req.Messages) && req.Messages[i].Role == "tool" {
				tr := req.Messages[i].ToolResult
				if tr != nil {
					var contentVal any = tr.Content
					if len(tr.Parts) > 0 {
						cBlocks := make([]map[string]any, 0, len(tr.Parts)+1)
						if tr.Content != "" {
							cBlocks = append(cBlocks, map[string]any{
								"type": "text",
								"text": tr.Content,
							})
						}
						for _, pt := range tr.Parts {
							switch pt.Kind {
							case llm.PartText:
								if pt.Text != "" {
									cBlocks = append(cBlocks, map[string]any{
										"type": "text",
										"text": pt.Text,
									})
								}
							case llm.PartInlineBinary:
								if len(pt.Data) > 0 {
									cBlocks = append(cBlocks, map[string]any{
										"type": "image",
										"source": map[string]string{
											"type":       "base64",
											"media_type": pt.MimeType,
											"data":       base64.StdEncoding.EncodeToString(pt.Data),
										},
									})
								}
							}
						}
						if len(cBlocks) > 0 {
							contentVal = cBlocks
						}
					}
					blocks = append(blocks, map[string]any{
						"type":        "tool_result",
						"tool_use_id": tr.CallID,
						"content":     contentVal,
						"is_error":    tr.IsError,
					})
				}
				i++
			}
			i--
			if len(blocks) > 0 {
				msgs = append(msgs, antMsg{Role: "user", Content: blocks})
			}
		}
	}

	// Cache breakpoint on the last block of the prior turn so multi-turn prefix reuses KV cache.
	if len(msgs) >= 2 {
		prev := msgs[len(msgs)-2]
		if len(prev.Content) > 0 {
			prev.Content[len(prev.Content)-1]["cache_control"] = map[string]string{"type": "ephemeral"}
		}
	}

	maxTok := req.MaxOutputTokens
	if maxTok <= 0 {
		maxTok = 4096
	}

	body := map[string]any{
		"model":    req.ModelID,
		"stream":   true,
		"messages": msgs,
	}

	if req.ReasoningParamMode != "none" {
		budget := 0
		switch req.ReasoningLevel {
		case session.ReasoningMinimal:
			budget = 1024
		case session.ReasoningLow:
			budget = 2048
		case session.ReasoningMedium:
			budget = 6000
		case session.ReasoningHigh:
			budget = 12000
		case session.ReasoningXHigh:
			budget = 24000
		}
		if budget > 0 {
			if maxTok <= budget {
				maxTok = budget + 4096
			}
			body["thinking"] = map[string]any{
				"type":          "enabled",
				"budget_tokens": budget,
			}
		}
	}
	body["max_tokens"] = maxTok

	if strings.TrimSpace(req.SystemPrompt) != "" {
		body["system"] = []map[string]any{
			{
				"type":          "text",
				"text":          req.SystemPrompt,
				"cache_control": map[string]string{"type": "ephemeral"},
			},
		}
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for idx, td := range req.Tools {
			tObj := map[string]any{
				"name":         td.Name,
				"description":  td.Description,
				"input_schema": td.Parameters,
			}
			if idx == len(req.Tools)-1 {
				tObj["cache_control"] = map[string]string{"type": "ephemeral"}
			}
			tools = append(tools, tObj)
		}
		body["tools"] = tools
	}
	return json.Marshal(body)
}

func parseAnthropicSSE(r io.Reader, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 16*1024), 4*1024*1024)

	type pendingTool struct {
		id   string
		name string
		args strings.Builder
	}
	toolsByIdx := map[int]*pendingTool{}
	var toolOrder []int
	var textBuf strings.Builder
	var thoughtBuf strings.Builder
	var out llm.ChatResponse
	seenStop := false
	pendingEvent := ""

	finalizeOut := func() {
		out.Text = textBuf.String()
		out.ThoughtText = thoughtBuf.String()
		out.Usage.TotalTokens = out.Usage.InputTokens + out.Usage.OutputTokens
		for _, idx := range toolOrder {
			pt := toolsByIdx[idx]
			args := strings.TrimSpace(pt.args.String())
			if args == "" {
				args = "{}"
			}
			out.ToolCalls = append(out.ToolCalls, llm.ToolCall{
				ID:       pt.id,
				Name:     pt.name,
				ArgsJSON: args,
			})
		}
	}

	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.HasPrefix(line, "event:") {
			pendingEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if line == "" {
			pendingEvent = ""
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if raw == "" {
			continue
		}

		var ev struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message *struct {
				Usage struct {
					InputTokens              int `json:"input_tokens"`
					CacheReadInputTokens     int `json:"cache_read_input_tokens"`
					CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			ContentBlock *struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Error *struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			continue
		}

		if ev.Type == "error" || pendingEvent == "error" || ev.Error != nil {
			finalizeOut()
			errType := "stream_error"
			errMsg := raw
			if ev.Error != nil {
				if ev.Error.Type != "" {
					errType = ev.Error.Type
				}
				if ev.Error.Message != "" {
					errMsg = ev.Error.Message
				}
			}
			return out, fmt.Errorf("anthropic stream error (%s): %s", errType, secret.Sanitize(errMsg))
		}

		switch ev.Type {
		case "message_start":
			if ev.Message != nil {
				u := ev.Message.Usage
				totalIn := u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
				out.Usage.InputTokens = totalIn
				out.Usage.ContextTokens = totalIn
				out.Usage.CachedReadTokens = u.CacheReadInputTokens
				out.Usage.CacheWriteTokens = u.CacheCreationInputTokens
			}
		case "content_block_start":
			if ev.ContentBlock != nil && ev.ContentBlock.Type == "tool_use" {
				toolsByIdx[ev.Index] = &pendingTool{
					id:   ev.ContentBlock.ID,
					name: ev.ContentBlock.Name,
				}
				toolOrder = append(toolOrder, ev.Index)
			}
		case "content_block_delta":
			if ev.Delta != nil {
				switch ev.Delta.Type {
				case "text_delta":
					if ev.Delta.Text != "" {
						textBuf.WriteString(ev.Delta.Text)
						if cb.OnDelta != nil {
							cb.OnDelta(ev.Delta.Text)
						}
					}
				case "thinking_delta":
					if ev.Delta.Thinking != "" {
						thoughtBuf.WriteString(ev.Delta.Thinking)
						if cb.OnThoughtDelta != nil {
							cb.OnThoughtDelta(ev.Delta.Thinking)
						}
					}
				case "input_json_delta":
					if pt, ok := toolsByIdx[ev.Index]; ok {
						pt.args.WriteString(ev.Delta.PartialJSON)
					}
				}
			}
		case "message_delta":
			if ev.Delta != nil && ev.Delta.StopReason != "" {
				out.FinishReason = ev.Delta.StopReason
			}
			if ev.Usage != nil {
				out.Usage.OutputTokens = ev.Usage.OutputTokens
			}
		case "message_stop":
			seenStop = true
		}
	}
	finalizeOut()
	if err := scanner.Err(); err != nil {
		return out, err
	}
	if !seenStop && out.FinishReason == "" {
		return out, llm.ErrUnexpectedStreamEOF
	}
	return out, nil
}
