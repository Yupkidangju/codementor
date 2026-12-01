package providers

import (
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
			if len(msg.AssistantBlocks) > 0 {
				for _, blk := range msg.AssistantBlocks {
					switch blk.Kind {
					case llm.AssistantBlockThinking:
						if blk.Text != "" || blk.Signature != "" {
							b := map[string]any{
								"type":     "thinking",
								"thinking": blk.Text,
							}
							if blk.Signature != "" {
								b["signature"] = blk.Signature
							}
							blocks = append(blocks, b)
						}
					case llm.AssistantBlockRedactedThinking:
						if blk.Data != "" {
							blocks = append(blocks, map[string]any{
								"type": "redacted_thinking",
								"data": blk.Data,
							})
						}
					case llm.AssistantBlockText:
						if blk.Text != "" {
							blocks = append(blocks, map[string]any{
								"type": "text",
								"text": blk.Text,
							})
						}
					case llm.AssistantBlockToolUse:
						if blk.ToolCall != nil {
							var inputObj any = map[string]any{}
							if strings.TrimSpace(blk.ToolCall.ArgsJSON) != "" {
								_ = json.Unmarshal([]byte(blk.ToolCall.ArgsJSON), &inputObj)
							}
							blocks = append(blocks, map[string]any{
								"type":  "tool_use",
								"id":    blk.ToolCall.ID,
								"name":  blk.ToolCall.Name,
								"input": inputObj,
							})
						}
					}
				}
			} else {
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

	// Cache breakpoint on the last cacheable block of the prior turn (never on thinking/redacted_thinking blocks).
	if len(msgs) >= 2 {
		prev := msgs[len(msgs)-2]
		for j := len(prev.Content) - 1; j >= 0; j-- {
			tp, _ := prev.Content[j]["type"].(string)
			if tp == "thinking" || tp == "redacted_thinking" {
				continue
			}
			prev.Content[j]["cache_control"] = map[string]string{"type": "ephemeral"}
			break
		}
	}

	maxTok, budget, err := ResolveAnthropicThinkingBudget(req.MaxOutputTokens, req.ReasoningLevel, req.ReasoningParamMode)
	if err != nil {
		return nil, err
	}

	body := map[string]any{
		"model":      req.ModelID,
		"stream":     true,
		"messages":   msgs,
		"max_tokens": maxTok,
	}

	if budget > 0 {
		body["thinking"] = map[string]any{
			"type":          "enabled",
			"budget_tokens": budget,
		}
	}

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

// ResolveAnthropicThinkingBudget computes a compliant Anthropic (max_tokens, budget_tokens) pair
// so max_tokens never exceeds the model/user output limit while preserving visible reply headroom (FIN-F008).
func ResolveAnthropicThinkingBudget(maxOutputTokens int, reasoning session.ReasoningLevel, reasoningParamMode string) (effectiveMaxTokens int, thinkingBudget int, err error) {
	desired := 0
	if reasoningParamMode != "none" {
		switch reasoning {
		case session.ReasoningMinimal:
			desired = 1024
		case session.ReasoningLow:
			desired = 2048
		case session.ReasoningMedium:
			desired = 6000
		case session.ReasoningHigh:
			desired = 12000
		case session.ReasoningXHigh:
			desired = 24000
		}
	}
	if desired == 0 {
		if maxOutputTokens <= 0 {
			return 4096, 0, nil
		}
		return maxOutputTokens, 0, nil
	}
	if maxOutputTokens <= 0 {
		effMax := desired + 4096
		if effMax < 4096 {
			effMax = 4096
		}
		return effMax, desired, nil
	}
	if maxOutputTokens < 1280 {
		return 0, 0, fmt.Errorf("%w: 모델 출력 한도(%d)가 Anthropic Extended Thinking 최소 요구치(1280 = thinking 1024 + 응답 여유 256) 미만입니다", llm.ErrThinkingExceedsOutputLimit, maxOutputTokens)
	}
	reserve := 1024
	if maxOutputTokens < 2048 {
		reserve = 256
	}
	maxAllowed := maxOutputTokens - reserve
	budget := desired
	if budget > maxAllowed {
		budget = maxAllowed
	}
	return maxOutputTokens, budget, nil
}

func parseAnthropicSSE(r io.Reader, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
	type pendingBlock struct {
		kind llm.AssistantBlockKind
		id   string
		name string
		data string
		text strings.Builder
		sig  strings.Builder
		args strings.Builder
	}
	blocksByIdx := map[int]*pendingBlock{}
	var blockOrder []int
	var textBuf strings.Builder
	var thoughtBuf strings.Builder
	var out llm.ChatResponse
	seenStop := false

	getOrCreateBlock := func(idx int, kind llm.AssistantBlockKind) *pendingBlock {
		if pb, ok := blocksByIdx[idx]; ok {
			if pb.kind == "" && kind != "" {
				pb.kind = kind
			}
			return pb
		}
		pb := &pendingBlock{kind: kind}
		blocksByIdx[idx] = pb
		blockOrder = append(blockOrder, idx)
		return pb
	}

	finalizeOut := func() {
		out.Text = textBuf.String()
		out.ThoughtText = thoughtBuf.String()
		out.Usage.TotalTokens = out.Usage.InputTokens + out.Usage.OutputTokens
		out.AssistantBlocks = out.AssistantBlocks[:0]
		out.ToolCalls = out.ToolCalls[:0]
		for _, idx := range blockOrder {
			pb := blocksByIdx[idx]
			switch pb.kind {
			case llm.AssistantBlockThinking:
				out.AssistantBlocks = append(out.AssistantBlocks, llm.AssistantBlock{
					Kind:      llm.AssistantBlockThinking,
					Text:      pb.text.String(),
					Signature: pb.sig.String(),
				})
			case llm.AssistantBlockRedactedThinking:
				out.AssistantBlocks = append(out.AssistantBlocks, llm.AssistantBlock{
					Kind: llm.AssistantBlockRedactedThinking,
					Data: pb.data,
				})
			case llm.AssistantBlockText:
				if pb.text.Len() > 0 {
					out.AssistantBlocks = append(out.AssistantBlocks, llm.AssistantBlock{
						Kind: llm.AssistantBlockText,
						Text: pb.text.String(),
					})
				}
			case llm.AssistantBlockToolUse:
				args := strings.TrimSpace(pb.args.String())
				if args == "" {
					args = "{}"
				}
				tc := llm.ToolCall{
					ID:       pb.id,
					Name:     pb.name,
					ArgsJSON: args,
				}
				out.ToolCalls = append(out.ToolCalls, tc)
				tcCopy := tc
				out.AssistantBlocks = append(out.AssistantBlocks, llm.AssistantBlock{
					Kind:     llm.AssistantBlockToolUse,
					ToolCall: &tcCopy,
				})
			}
		}
	}

	err := readSSEEvents(r, func(eventType, raw string) error {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil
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
				Type      string `json:"type"`
				ID        string `json:"id"`
				Name      string `json:"name"`
				Text      string `json:"text"`
				Thinking  string `json:"thinking"`
				Signature string `json:"signature"`
				Data      string `json:"data"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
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
		if uerr := json.Unmarshal([]byte(raw), &ev); uerr != nil {
			return fmt.Errorf("anthropic SSE malformed JSON: %w", uerr)
		}

		if ev.Type == "error" || eventType == "error" || ev.Error != nil {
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
			return fmt.Errorf("anthropic stream error (%s): %s", errType, secret.Sanitize(errMsg))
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
			if ev.ContentBlock != nil {
				switch ev.ContentBlock.Type {
				case "thinking":
					pb := getOrCreateBlock(ev.Index, llm.AssistantBlockThinking)
					if ev.ContentBlock.Thinking != "" {
						pb.text.WriteString(ev.ContentBlock.Thinking)
						thoughtBuf.WriteString(ev.ContentBlock.Thinking)
						if cb.OnThoughtDelta != nil {
							cb.OnThoughtDelta(ev.ContentBlock.Thinking)
						}
					}
					if ev.ContentBlock.Signature != "" {
						pb.sig.WriteString(ev.ContentBlock.Signature)
					}
				case "redacted_thinking":
					pb := getOrCreateBlock(ev.Index, llm.AssistantBlockRedactedThinking)
					pb.data = ev.ContentBlock.Data
				case "text":
					pb := getOrCreateBlock(ev.Index, llm.AssistantBlockText)
					if ev.ContentBlock.Text != "" {
						pb.text.WriteString(ev.ContentBlock.Text)
						textBuf.WriteString(ev.ContentBlock.Text)
						if cb.OnDelta != nil {
							cb.OnDelta(ev.ContentBlock.Text)
						}
					}
				case "tool_use":
					pb := getOrCreateBlock(ev.Index, llm.AssistantBlockToolUse)
					pb.id = ev.ContentBlock.ID
					pb.name = ev.ContentBlock.Name
				}
			}
		case "content_block_delta":
			if ev.Delta != nil {
				switch ev.Delta.Type {
				case "text_delta":
					if ev.Delta.Text != "" {
						pb := getOrCreateBlock(ev.Index, llm.AssistantBlockText)
						pb.text.WriteString(ev.Delta.Text)
						textBuf.WriteString(ev.Delta.Text)
						if cb.OnDelta != nil {
							cb.OnDelta(ev.Delta.Text)
						}
					}
				case "thinking_delta":
					if ev.Delta.Thinking != "" {
						pb := getOrCreateBlock(ev.Index, llm.AssistantBlockThinking)
						pb.text.WriteString(ev.Delta.Thinking)
						thoughtBuf.WriteString(ev.Delta.Thinking)
						if cb.OnThoughtDelta != nil {
							cb.OnThoughtDelta(ev.Delta.Thinking)
						}
					}
				case "signature_delta":
					if ev.Delta.Signature != "" {
						pb := getOrCreateBlock(ev.Index, llm.AssistantBlockThinking)
						pb.sig.WriteString(ev.Delta.Signature)
					}
				case "input_json_delta":
					if ev.Delta.PartialJSON != "" {
						pb := getOrCreateBlock(ev.Index, llm.AssistantBlockToolUse)
						pb.args.WriteString(ev.Delta.PartialJSON)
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
		return nil
	})
	finalizeOut()
	if err != nil {
		return out, err
	}
	if !seenStop && out.FinishReason == "" {
		return out, llm.ErrUnexpectedStreamEOF
	}
	return out, nil
}
