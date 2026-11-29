package app

import (
	"codementor/internal/handoff"
	"codementor/internal/session"
	"codementor/internal/skills"
	"codementor/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	EventChatState        = "codementor:chat:state"
	EventChatDelta        = "codementor:chat:delta"
	EventChatThoughtDelta = "codementor:chat:thought_delta"
	EventChatToolRead     = "codementor:chat:tool_read"
	EventChatSearchRead   = "codementor:chat:search_read"
	EventChatSkillRead    = "codementor:chat:skill_read"
	EventChatSkillDraft   = "codementor:chat:skill_draft"
	EventHandoffAction    = "codementor:chat:handoff_action"
	EventChatDone         = "codementor:chat:done"
	EventChatError        = "codementor:chat:error"
	EventMediaStatus      = "codementor:media:status"
	EventWorkspaceUpdated = "codementor:workspace:updated"
	EventHandoffUpdated   = "codementor:handoff:updated"
	EventSkillsUpdated    = "codementor:skills:updated"
	EventGitProgress      = "codementor:git:progress"
)

type ChatStateEvent struct {
	SessionID string               `json:"sessionId"`
	RunID     string               `json:"runId"`
	State     session.ChatRunState `json:"state"`
	Detail    string               `json:"detail"`
}

type ChatDeltaEvent struct {
	SessionID string `json:"sessionId"`
	RunID     string `json:"runId"`
	MessageID string `json:"messageId"`
	TextDelta string `json:"textDelta"`
}

type ChatThoughtDeltaEvent struct {
	SessionID    string `json:"sessionId"`
	RunID        string `json:"runId"`
	MessageID    string `json:"messageId"`
	ThoughtDelta string `json:"thoughtDelta"`
}

type ToolReadEvent struct {
	SessionID string                 `json:"sessionId"`
	RunID     string                 `json:"runId"`
	MessageID string                 `json:"messageId"`
	Record    session.ToolReadRecord `json:"record"`
}

type SearchReadEvent struct {
	SessionID string                   `json:"sessionId"`
	RunID     string                   `json:"runId"`
	MessageID string                   `json:"messageId"`
	Record    session.SearchReadRecord `json:"record"`
}

type SkillReadEvent struct {
	SessionID string                  `json:"sessionId"`
	RunID     string                  `json:"runId"`
	MessageID string                  `json:"messageId"`
	Record    session.SkillReadRecord `json:"record"`
}

type SkillDraftEvent struct {
	SessionID string            `json:"sessionId"`
	RunID     string            `json:"runId"`
	MessageID string            `json:"messageId"`
	Draft     skills.SkillDraft `json:"draft"`
}

type HandoffActionEvent struct {
	SessionID string                      `json:"sessionId"`
	RunID     string                      `json:"runId"`
	MessageID string                      `json:"messageId"`
	Action    session.HandoffActionRecord `json:"action"`
}

type ChatDoneEvent struct {
	SessionID       string             `json:"sessionId"`
	RunID           string             `json:"runId"`
	MessageID       string             `json:"messageId"`
	FinishReason    string             `json:"finishReason"`
	Usage           session.TokenUsage `json:"usage"`
	HandoffEligible bool               `json:"handoffEligible"`
}

type ChatErrorEvent struct {
	SessionID string `json:"sessionId"`
	RunID     string `json:"runId"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type MediaStatusEvent struct {
	SessionID   string                  `json:"sessionId"`
	RunID       string                  `json:"runId"`
	RelPath     string                  `json:"relPath"`
	RemoteName  string                  `json:"remoteName"`
	State       session.RemoteFileState `json:"state"`
	ProgressPct int                     `json:"progressPct"`
	Message     string                  `json:"message"`
}

type WorkspaceUpdatedEvent struct {
	Summary workspace.WorkspaceSummary `json:"summary"`
}

type HandoffUpdatedEvent struct {
	WorkspaceHash string                   `json:"workspaceHash"`
	Docs          []handoff.HandoffDocMeta `json:"docs"`
}

type SkillsUpdatedEvent struct {
	Skills             []skills.SkillMeta `json:"skills"`
	CatalogBytes       int                `json:"catalogBytes"`
	ExceedsRecommended bool               `json:"exceedsRecommended"`
}

type GitProgressEvent struct {
	Stage   string `json:"stage"`
	Message string `json:"message"`
	Percent int    `json:"percent"`
}

func init() {
	application.RegisterEvent[ChatStateEvent](EventChatState)
	application.RegisterEvent[ChatDeltaEvent](EventChatDelta)
	application.RegisterEvent[ChatThoughtDeltaEvent](EventChatThoughtDelta)
	application.RegisterEvent[ToolReadEvent](EventChatToolRead)
	application.RegisterEvent[SearchReadEvent](EventChatSearchRead)
	application.RegisterEvent[SkillReadEvent](EventChatSkillRead)
	application.RegisterEvent[SkillDraftEvent](EventChatSkillDraft)
	application.RegisterEvent[HandoffActionEvent](EventHandoffAction)
	application.RegisterEvent[ChatDoneEvent](EventChatDone)
	application.RegisterEvent[ChatErrorEvent](EventChatError)
	application.RegisterEvent[MediaStatusEvent](EventMediaStatus)
	application.RegisterEvent[WorkspaceUpdatedEvent](EventWorkspaceUpdated)
	application.RegisterEvent[HandoffUpdatedEvent](EventHandoffUpdated)
	application.RegisterEvent[SkillsUpdatedEvent](EventSkillsUpdated)
	application.RegisterEvent[GitProgressEvent](EventGitProgress)
}
