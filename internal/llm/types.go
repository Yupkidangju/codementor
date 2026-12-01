package llm

import (
	"context"
	"errors"

	"codementor/internal/session"
)

// ErrUnsupportedMIME indicates the provider returned HTTP 400 rejecting an attachment MIME type
// (used to trigger automatic fallback from Gemini Native OOXML to Pure-Go text extraction).
var ErrUnsupportedMIME = errors.New("provider rejected attachment MIME type")

// ErrUnsupportedReasoningParam indicates the provider rejected thinkingLevel/thinkingBudget/reasoning_effort
// so the advisor can automatically fall back to a compatible parameter or disable it.
var ErrUnsupportedReasoningParam = errors.New("provider rejected reasoning/thinking parameter")

// ErrUnexpectedStreamEOF indicates the provider SSE stream ended abnormally before a terminal completion marker.
var ErrUnexpectedStreamEOF = errors.New("provider stream ended unexpectedly before completion")

// ErrThinkingExceedsOutputLimit indicates Anthropic Extended Thinking requires at least 1280 output tokens
// (min thinking budget 1024 + visible reply reserve 256) and cannot fit inside the effective output token limit.
var ErrThinkingExceedsOutputLimit = errors.New("thinking budget exceeds effective max_tokens")

type ContentPartKind string

type AssistantBlockKind string

const (
	AssistantBlockText             AssistantBlockKind = "text"
	AssistantBlockThinking         AssistantBlockKind = "thinking"
	AssistantBlockRedactedThinking AssistantBlockKind = "redacted_thinking"
	AssistantBlockToolUse          AssistantBlockKind = "tool_use"
)

// AssistantBlock preserves exact ordered Anthropic assistant blocks (thinking + signature,
// redacted_thinking + data, text, tool_use) across multi-turn tool-use round trips.
type AssistantBlock struct {
	Kind      AssistantBlockKind
	Text      string
	Signature string
	Data      string
	ToolCall  *ToolCall
}

const (
	PartText         ContentPartKind = "text"
	PartInlineBinary ContentPartKind = "inline_binary"
	PartFileURI      ContentPartKind = "file_uri"
)

// ContentPart represents a single multimodal part inside a user or model message.
type ContentPart struct {
	Kind          ContentPartKind
	Text          string
	MimeType      string
	Data          []byte
	FileURI       string
	SourceRelPath string
}

// ToolDef defines a JSON-schema tool exposed to the LLM (Read-Only tools only).
type ToolDef struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ToolCall represents a single function invocation requested by the model.
type ToolCall struct {
	ID               string
	Name             string
	ArgsJSON         string
	ThoughtSignature string
}

// ToolResult holds the output of a Read-Only or Hand-off tool invocation sent back to the model.
type ToolResult struct {
	CallID  string
	Name    string
	Content string
	Parts   []ContentPart // optional transient multimodal parts (never stored in session JSON)
	IsError bool
}

// Message represents a normalized turn item in a multi-turn provider conversation.
type Message struct {
	Role             string // "user" | "assistant" | "tool"
	Parts            []ContentPart
	ThoughtText      string
	ThoughtSignature string
	AssistantBlocks  []AssistantBlock
	ToolCalls        []ToolCall
	ToolResult       *ToolResult
}

// ChatRequest encapsulates everything needed to stream one completion turn.
type ChatRequest struct {
	ModelID            string
	SystemPrompt       string
	Messages           []Message
	Tools              []ToolDef
	MaxOutputTokens    int
	ReasoningLevel     session.ReasoningLevel
	ReasoningParamMode string // "" | "level" | "budget" | "none"
	SupportsReasoning  bool
	IncludeThoughts    bool
}

// StreamCallbacks delivers incremental text and thought deltas to the caller during streaming.
type StreamCallbacks struct {
	OnDelta        func(delta string)
	OnThoughtDelta func(delta string)
}

// ChatResponse summarizes one completed model call (either final text or tool calls).
type ChatResponse struct {
	Text             string
	ThoughtText      string
	ThoughtSignature string
	AssistantBlocks  []AssistantBlock
	ToolCalls        []ToolCall
	FinishReason     string
	Usage            session.TokenUsage
}

// Provider abstracts streaming chat execution across Gemini, Anthropic, and OpenAI-compatible APIs.
type Provider interface {
	StreamChat(ctx context.Context, req ChatRequest, cb StreamCallbacks) (ChatResponse, error)
}
