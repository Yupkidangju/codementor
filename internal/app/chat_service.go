package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"codementor/internal/advisor"
	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
)

// SendMessageRequest starts one asynchronous advisor turn (supporting per-turn model, reasoning, and handoff write auth).
type SendMessageRequest struct {
	SessionID         string                 `json:"sessionId"`
	Mode              session.AdvisorModeID  `json:"mode"`
	ProviderID        session.ProviderID     `json:"providerId,omitempty"`
	ModelID           string                 `json:"modelId,omitempty"`
	ReasoningLevel    session.ReasoningLevel `json:"reasoningLevel,omitempty"`
	AllowHandoffWrite bool                   `json:"allowHandoffWrite,omitempty"`
	Prompt            string                 `json:"prompt"`
	AttachPaths       []string               `json:"attachPaths"`
}

// SendMessageAck confirms the async run started and returns its runId.
type SendMessageAck struct {
	SessionID string `json:"sessionId"`
	RunID     string `json:"runId"`
}

// ChatService orchestrates sessions, streaming advisor turns, cancellation, and remote media cleanup.
type ChatService struct {
	rt *Runtime
}

// ListSessions returns saved sessions for workspaceHash (or current workspace if empty).
func (s *ChatService) ListSessions(workspaceHash string) ([]session.SessionSummary, error) {
	wh := s.resolveWorkspaceHash(workspaceHash)
	if wh == "" {
		return []session.SessionSummary{}, nil
	}
	return s.rt.SessionStore.List(wh)
}

// LoadSession loads a persisted ChatSession.
func (s *ChatService) LoadSession(workspaceHash, sessionID string) (session.ChatSession, error) {
	wh := s.resolveWorkspaceHash(workspaceHash)
	if wh == "" {
		return session.ChatSession{}, errors.New("열린 작업 폴더가 없습니다")
	}
	return s.rt.SessionStore.Load(wh, sessionID)
}

// CreateSession creates and saves a new empty ChatSession initialized with active config model/reasoning defaults.
func (s *ChatService) CreateSession(workspaceHash string, mode session.AdvisorModeID) (session.ChatSession, error) {
	wh := s.resolveWorkspaceHash(workspaceHash)
	if wh == "" {
		return session.ChatSession{}, errors.New("열린 작업 폴더가 없습니다")
	}
	if !session.IsValidMode(mode) {
		mode = session.ModeReview
	}

	cfg, _ := s.rt.ConfigStore.LoadConfig()
	spec, hasSpec := s.rt.resolveActiveModel(cfg)
	modelID := ""
	if hasSpec {
		modelID = spec.ID
	}
	reasoning := cfg.ActiveReasoningLevel
	if !session.IsValidReasoningLevel(reasoning) {
		reasoning = session.ReasoningDefault
	}

	now := time.Now().Format(time.RFC3339)
	sess := session.ChatSession{
		SessionID:      newShortID("sess"),
		WorkspaceHash:  wh,
		Title:          "새 대화",
		Mode:           mode,
		ProviderID:     cfg.ActiveProvider,
		ModelID:        modelID,
		ReasoningLevel: reasoning,
		Messages:       []session.ChatMessage{},
		RemoteFiles:    []session.RemoteFileRef{},
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.rt.SessionStore.Save(sess); err != nil {
		return session.ChatSession{}, err
	}
	return sess, nil
}

// RenameSession updates the title of a persisted ChatSession.
func (s *ChatService) RenameSession(workspaceHash, sessionID, title string) (session.ChatSession, error) {
	wh := s.resolveWorkspaceHash(workspaceHash)
	if wh == "" {
		return session.ChatSession{}, errors.New("열린 작업 폴더가 없습니다")
	}
	clean := strings.TrimSpace(title)
	if clean == "" {
		return session.ChatSession{}, errors.New("세션 제목은 비워둘 수 없습니다")
	}
	sess, err := s.rt.SessionStore.Load(wh, sessionID)
	if err != nil {
		return session.ChatSession{}, err
	}
	sess.Title = clean
	sess.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.rt.SessionStore.Save(sess); err != nil {
		return session.ChatSession{}, err
	}
	return sess, nil
}

// DeleteSession deletes the local session. When AutoDeleteRemoteOnSessionClose is enabled, it first
// attempts remote Gemini Files cleanup and preserves the session if any remote DELETE fails (XPF-F002).
func (s *ChatService) DeleteSession(workspaceHash, sessionID string) error {
	wh := s.resolveWorkspaceHash(workspaceHash)
	if wh == "" {
		return errors.New("열린 작업 폴더가 없습니다")
	}
	_ = s.CancelRun(sessionID)

	sess, loadErr := s.rt.SessionStore.Load(wh, sessionID)
	cfg, cfgErr := s.rt.ConfigStore.LoadConfig()
	if loadErr == nil && cfgErr == nil && cfg.Media.AutoDeleteRemoteOnSessionClose && len(sess.RemoteFiles) > 0 {
		baseURL := cfg.Endpoints[session.ProviderGemini]
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		failedCount := 0
		var firstErr error
		changed := false
		for i := range sess.RemoteFiles {
			rf := &sess.RemoteFiles[i]
			if rf.RemoteName == "" {
				continue
			}
			if rf.State != session.RemoteStateActive &&
				rf.State != session.RemoteStateProcessing &&
				rf.State != session.RemoteStateFailed {
				continue
			}
			changed = true
			if derr := s.rt.FilesClient.DeleteFile(ctx, baseURL, s.rt.Vault, rf.RemoteName); derr != nil {
				rf.State = session.RemoteStateFailed
				rf.DeleteError = secret.Sanitize(derr.Error())
				if firstErr == nil {
					firstErr = derr
				}
				failedCount++
			} else {
				rf.State = session.RemoteStateDeleted
				rf.DeleteError = ""
			}
		}
		cancel()
		if failedCount > 0 {
			sess.UpdatedAt = time.Now().Format(time.RFC3339)
			_ = s.rt.SessionStore.Save(sess)
			return fmt.Errorf("원격 Gemini 파일 %d건 삭제 실패로 세션을 보존했습니다 (원격정리로 재시도 가능): %w", failedCount, firstErr)
		}
		if changed {
			sess.UpdatedAt = time.Now().Format(time.RFC3339)
			_ = s.rt.SessionStore.Save(sess)
		}
	}

	return s.rt.SessionStore.Delete(wh, sessionID)
}

// CleanupRemoteFiles immediately deletes (or retries deletion of) Gemini Files associated with sessionID.
func (s *ChatService) CleanupRemoteFiles(sessionID string) (int, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return 0, errors.New("열린 작업 폴더가 없습니다")
	}
	sess, err := s.rt.SessionStore.Load(ws.WorkspaceHash(), sessionID)
	if err != nil {
		return 0, err
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return 0, err
	}
	baseURL := cfg.Endpoints[session.ProviderGemini]
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	deleted := 0
	failed := 0
	var firstErr error
	for i := range sess.RemoteFiles {
		rf := &sess.RemoteFiles[i]
		if rf.RemoteName == "" {
			continue
		}
		if rf.State != session.RemoteStateActive &&
			rf.State != session.RemoteStateProcessing &&
			rf.State != session.RemoteStateFailed {
			continue
		}
		if derr := s.rt.FilesClient.DeleteFile(ctx, baseURL, s.rt.Vault, rf.RemoteName); derr == nil {
			rf.State = session.RemoteStateDeleted
			rf.DeleteError = ""
			deleted++
		} else {
			rf.State = session.RemoteStateFailed
			rf.DeleteError = secret.Sanitize(derr.Error())
			if firstErr == nil {
				firstErr = derr
			}
			failed++
		}
	}
	sess.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.rt.SessionStore.Save(sess); err != nil {
		return deleted, err
	}
	if failed > 0 {
		return deleted, fmt.Errorf("원격 파일 %d건 삭제 실패 (재시도 가능): %w", failed, firstErr)
	}
	return deleted, nil
}

// CancelRun cancels any in-flight turn for sessionID.
func (s *ChatService) CancelRun(sessionID string) error {
	s.rt.runsMu.Lock()
	cancel, ok := s.rt.activeRuns[sessionID]
	s.rt.runsMu.Unlock()
	if ok && cancel != nil {
		s.rt.emit(EventChatState, ChatStateEvent{
			SessionID: sessionID,
			State:     session.RunStateCancelling,
			Detail:    "요청 중단 중...",
		})
		cancel()
	}
	return nil
}

// SendMessage validates the selected model/reasoning & workspace, persists the user turn,
// and streams the advisor reply + thinking summary + sandboxed handoff actions asynchronously.
func (s *ChatService) SendMessage(req SendMessageRequest) (SendMessageAck, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return SendMessageAck{}, errors.New("먼저 로컬 프로젝트 폴더를 선택하세요")
	}
	if strings.TrimSpace(req.Prompt) == "" && len(req.AttachPaths) == 0 {
		return SendMessageAck{}, errors.New("질문 또는 첨부 파일을 입력하세요")
	}

	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return SendMessageAck{}, err
	}

	mode := req.Mode
	if !session.IsValidMode(mode) {
		mode = session.ModeReview
	}

	sessID := req.SessionID
	var sess session.ChatSession
	if sessID == "" {
		sess, err = s.CreateSession(ws.WorkspaceHash(), mode)
		if err != nil {
			return SendMessageAck{}, err
		}
		sessID = sess.SessionID
	} else {
		sess, err = s.rt.SessionStore.Load(ws.WorkspaceHash(), sessID)
		if err != nil {
			return SendMessageAck{}, err
		}
	}

	provID, spec, prov, baseURL, reasoning, err := s.resolveTurnTarget(cfg, sess, req)
	if err != nil {
		return SendMessageAck{}, err
	}

	s.rt.runsMu.Lock()
	if _, busy := s.rt.activeRuns[sessID]; busy {
		s.rt.runsMu.Unlock()
		return SendMessageAck{}, errors.New("이미 응답을 생성 중입니다")
	}
	runCtx, cancel := context.WithCancel(context.Background())
	s.rt.activeRuns[sessID] = cancel
	s.rt.runsMu.Unlock()

	runID := newShortID("run")
	assistantMsgID := newShortID("msg")
	userMsgID := newShortID("msg")
	now := time.Now().Format(time.RFC3339)

	priorHistory := make([]session.ChatMessage, len(sess.Messages))
	copy(priorHistory, sess.Messages)

	if (len(sess.Messages) == 0 || sess.Title == "새 대화") && strings.TrimSpace(req.Prompt) != "" {
		title := strings.TrimSpace(req.Prompt)
		if len([]rune(title)) > 36 {
			title = string([]rune(title)[:36]) + "…"
		}
		sess.Title = title
	}
	sess.Mode = mode
	sess.ProviderID = provID
	sess.ModelID = spec.ID
	sess.ReasoningLevel = reasoning
	sess.Messages = append(sess.Messages, session.ChatMessage{
		MessageID:      userMsgID,
		Role:           "user",
		Mode:           mode,
		ModelID:        spec.ID,
		ReasoningLevel: reasoning,
		Content:        req.Prompt,
		CreatedAt:      now,
	})
	sess.UpdatedAt = now
	if err := s.rt.SessionStore.Save(sess); err != nil {
		cancel()
		s.clearRun(sessID)
		return SendMessageAck{}, err
	}

	go func() {
		defer s.clearRun(sessID)
		defer cancel()

		var collectedReads []session.ToolReadRecord
		var collectedHandoffs []session.HandoffActionRecord

		turnRes, turnErr := advisor.ExecuteTurn(runCtx, advisor.TurnRequest{
			Workspace:            ws,
			HandoffStore:         s.rt.HandoffStore,
			AllowHandoffWrite:    req.AllowHandoffWrite,
			Provider:             prov,
			ProviderID:           provID,
			BaseURL:              baseURL,
			Model:                spec,
			MediaPrefs:           cfg.Media,
			Vault:                s.rt.Vault,
			FilesClient:          s.rt.FilesClient,
			Mode:                 mode,
			ReasoningLevel:       reasoning,
			IncludeThoughts:      true,
			PinnedProjectMap:     sess.PinnedProjectMap,
			PinnedProjectMapToks: sess.PinnedProjectMapToks,
			History:              priorHistory,
			ExistingRefs:         sess.RemoteFiles,
			UserPrompt:           req.Prompt,
			AttachPaths:          req.AttachPaths,
		}, advisor.TurnCallbacks{
			OnState: func(st session.ChatRunState, detail string) {
				s.rt.emit(EventChatState, ChatStateEvent{
					SessionID: sessID,
					RunID:     runID,
					State:     st,
					Detail:    detail,
				})
			},
			OnDelta: func(delta string) {
				s.rt.emit(EventChatDelta, ChatDeltaEvent{
					SessionID: sessID,
					RunID:     runID,
					MessageID: assistantMsgID,
					TextDelta: delta,
				})
			},
			OnThoughtDelta: func(delta string) {
				s.rt.emit(EventChatThoughtDelta, ChatThoughtDeltaEvent{
					SessionID:    sessID,
					RunID:        runID,
					MessageID:    assistantMsgID,
					ThoughtDelta: delta,
				})
			},
			OnToolRead: func(rec session.ToolReadRecord) {
				collectedReads = append(collectedReads, rec)
				s.rt.emit(EventChatToolRead, ToolReadEvent{
					SessionID: sessID,
					RunID:     runID,
					MessageID: assistantMsgID,
					Record:    rec,
				})
			},
			OnHandoffAction: func(act session.HandoffActionRecord) {
				collectedHandoffs = append(collectedHandoffs, act)
				_ = ws.Rescan()
				s.rt.emit(EventHandoffAction, HandoffActionEvent{
					SessionID: sessID,
					RunID:     runID,
					MessageID: assistantMsgID,
					Action:    act,
				})
				if docs, herr := s.rt.HandoffStore.List(ws.RootPath(), ws.WorkspaceHash()); herr == nil {
					s.rt.emit(EventHandoffUpdated, HandoffUpdatedEvent{
						WorkspaceHash: ws.WorkspaceHash(),
						Docs:          docs,
					})
				}
				s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: ws.Summary()})
			},
			OnRemoteRefsCreated: func(refs []session.RemoteFileRef) {
				// DBG-F003: Persist completed uploads immediately so turn failure cannot orphan them.
				_ = s.persistRemoteRefs(ws.WorkspaceHash(), sessID, refs)
			},
			OnMediaStatus: func(relPath, remoteName string, st session.RemoteFileState, pct int, msg string) {
				s.rt.emit(EventMediaStatus, MediaStatusEvent{
					SessionID:   sessID,
					RunID:       runID,
					RelPath:     relPath,
					RemoteName:  remoteName,
					State:       st,
					ProgressPct: pct,
					Message:     msg,
				})
			},
		})

		hasPartial := strings.TrimSpace(turnRes.AssistantText) != "" ||
			strings.TrimSpace(turnRes.ThoughtText) != "" ||
			len(collectedReads) > 0 ||
			len(collectedHandoffs) > 0

		if turnErr != nil {
			if errors.Is(turnErr, context.Canceled) {
				if hasPartial {
					partialBody := strings.TrimRight(turnRes.AssistantText, "\n")
					if partialBody != "" {
						partialBody += "\n\n_[중단됨]_"
					} else {
						partialBody = "_[중단됨]_"
					}
					if saveErr := s.appendAssistantAndSave(
						ws.WorkspaceHash(), sessID, assistantMsgID, mode, spec.ID, reasoning,
						"cancelled", "", partialBody, turnRes.ThoughtText,
						collectedReads, collectedHandoffs, turnRes,
					); saveErr != nil {
						s.rt.emit(EventChatError, ChatErrorEvent{
							SessionID: sessID,
							RunID:     runID,
							Code:      "ERR_SESSION_SAVE_FAILED",
							Message:   secret.Sanitize(fmt.Sprintf("중단된 답변 저장 실패(화면의 내용을 복사하세요): %v", saveErr)),
							Retryable: false,
						})
						s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateError})
						return
					}
				} else if err := s.persistTurnMetadata(ws.WorkspaceHash(), sessID, turnRes); err != nil {
					s.rt.emit(EventChatError, ChatErrorEvent{
						SessionID: sessID,
						RunID:     runID,
						Code:      "ERR_SESSION_SAVE_FAILED",
						Message:   secret.Sanitize(fmt.Sprintf("세션 첨부 참조 저장 실패: %v", err)),
						Retryable: false,
					})
					s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateError})
					return
				}

				s.rt.emit(EventChatDone, ChatDoneEvent{
					SessionID:       sessID,
					RunID:           runID,
					MessageID:       assistantMsgID,
					FinishReason:    "cancelled",
					Usage:           turnRes.Usage,
					HandoffEligible: hasPartial && strings.TrimSpace(turnRes.AssistantText) != "",
				})
				s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateIdle})
				return
			}

			sanErr := secret.Sanitize(turnErr.Error())
			if hasPartial {
				partialBody := strings.TrimRight(turnRes.AssistantText, "\n")
				if partialBody != "" {
					partialBody += "\n\n"
				}
				partialBody += fmt.Sprintf("_[오류로 중단됨: %s]_", sanErr)
				if saveErr := s.appendAssistantAndSave(
					ws.WorkspaceHash(), sessID, assistantMsgID, mode, spec.ID, reasoning,
					"error", sanErr, partialBody, turnRes.ThoughtText,
					collectedReads, collectedHandoffs, turnRes,
				); saveErr != nil {
					sanErr = secret.Sanitize(fmt.Sprintf("%s (세션 저장도 실패: %v)", sanErr, saveErr))
				}
			} else if metaErr := s.persistTurnMetadata(ws.WorkspaceHash(), sessID, turnRes); metaErr != nil {
				sanErr = secret.Sanitize(fmt.Sprintf("%s (원격 파일 참조 저장 실패: %v)", sanErr, metaErr))
			}

			s.rt.emit(EventChatError, ChatErrorEvent{
				SessionID: sessID,
				RunID:     runID,
				Code:      "ERR_CHAT_RUN",
				Message:   sanErr,
				Retryable: true,
			})
			s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateError})
			return
		}

		// Persist newly learned reasoning parameter compatibility onto the model profile.
		if turnRes.LearnedReasoningParamMode != "" {
			s.persistLearnedReasoningMode(provID, spec.ID, turnRes.LearnedReasoningParamMode)
		}

		if saveErr := s.appendAssistantAndSave(
			ws.WorkspaceHash(), sessID, assistantMsgID, mode, spec.ID, reasoning,
			"complete", "", turnRes.AssistantText, turnRes.ThoughtText,
			turnRes.ToolReads, turnRes.HandoffActions, turnRes,
		); saveErr != nil {
			s.rt.emit(EventChatError, ChatErrorEvent{
				SessionID: sessID,
				RunID:     runID,
				Code:      "ERR_SESSION_SAVE_FAILED",
				Message:   secret.Sanitize(fmt.Sprintf("답변 저장 실패(화면의 응답을 복사해 보존하세요): %v", saveErr)),
				Retryable: false,
			})
			s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateError})
			return
		}

		finish := turnRes.FinishReason
		if finish == "" {
			finish = "stop"
		}
		s.rt.emit(EventChatDone, ChatDoneEvent{
			SessionID:       sessID,
			RunID:           runID,
			MessageID:       assistantMsgID,
			FinishReason:    finish,
			Usage:           turnRes.Usage,
			HandoffEligible: strings.TrimSpace(turnRes.AssistantText) != "",
		})
		s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateIdle})
	}()

	return SendMessageAck{SessionID: sessID, RunID: runID}, nil
}

func (s *ChatService) resolveTurnTarget(
	cfg session.AppConfig,
	sess session.ChatSession,
	req SendMessageRequest,
) (session.ProviderID, session.ModelSpec, llm.Provider, string, session.ReasoningLevel, error) {
	provID, spec, err := s.rt.resolveModelTarget(cfg, sess.ProviderID, sess.ModelID, req.ProviderID, req.ModelID)
	if err != nil {
		return "", session.ModelSpec{}, nil, "", "", err
	}

	reasoning := req.ReasoningLevel
	if !session.IsValidReasoningLevel(reasoning) {
		if session.IsValidReasoningLevel(sess.ReasoningLevel) {
			reasoning = sess.ReasoningLevel
		} else if session.IsValidReasoningLevel(cfg.ActiveReasoningLevel) {
			reasoning = cfg.ActiveReasoningLevel
		} else {
			reasoning = session.ReasoningDefault
		}
	}

	prov, _, baseURL, err := s.rt.buildProviderByID(cfg, provID)
	if err != nil {
		return "", session.ModelSpec{}, nil, "", "", err
	}
	return provID, spec, prov, baseURL, reasoning, nil
}

func (s *ChatService) persistLearnedReasoningMode(provID session.ProviderID, modelID, mode string) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return
	}
	key := fmt.Sprintf("%s:%s", provID, modelID)
	if spec, ok := cfg.ModelProfiles[key]; ok {
		spec.ReasoningParamMode = mode
		cfg.ModelProfiles[key] = spec
		_ = s.rt.ConfigStore.SaveConfig(cfg)
	}
}

func mergeUniqueRemoteRefs(existing, added []session.RemoteFileRef) []session.RemoteFileRef {
	if len(added) == 0 {
		return existing
	}
	seen := make(map[string]int, len(existing))
	out := make([]session.RemoteFileRef, len(existing))
	copy(out, existing)
	for i, rf := range out {
		if rf.RemoteName != "" {
			seen[rf.RemoteName] = i
		}
	}
	for _, rf := range added {
		if rf.RemoteName != "" {
			if idx, ok := seen[rf.RemoteName]; ok {
				out[idx] = rf
				continue
			}
			seen[rf.RemoteName] = len(out)
		}
		out = append(out, rf)
	}
	return out
}

func (s *ChatService) persistRemoteRefs(wsHash, sessID string, refs []session.RemoteFileRef) error {
	if len(refs) == 0 {
		return nil
	}
	sess, err := s.rt.SessionStore.Load(wsHash, sessID)
	if err != nil {
		return err
	}
	sess.RemoteFiles = mergeUniqueRemoteRefs(sess.RemoteFiles, refs)
	sess.UpdatedAt = time.Now().Format(time.RFC3339)
	return s.rt.SessionStore.Save(sess)
}

func (s *ChatService) persistTurnMetadata(wsHash, sessID string, res advisor.TurnResult) error {
	if res.PinnedProjectMap == "" && len(res.Attachments) == 0 && len(res.NewRemoteRefs) == 0 {
		return nil
	}
	sess, err := s.rt.SessionStore.Load(wsHash, sessID)
	if err != nil {
		return err
	}
	if sess.PinnedProjectMap == "" && res.PinnedProjectMap != "" {
		sess.PinnedProjectMap = res.PinnedProjectMap
		sess.PinnedProjectMapToks = res.PinnedProjectMapToks
	}
	if len(res.Attachments) > 0 && len(sess.Messages) > 0 {
		for i := len(sess.Messages) - 1; i >= 0; i-- {
			if sess.Messages[i].Role == "user" {
				sess.Messages[i].Attachments = res.Attachments
				break
			}
		}
	}
	sess.RemoteFiles = mergeUniqueRemoteRefs(sess.RemoteFiles, res.NewRemoteRefs)
	sess.UpdatedAt = time.Now().Format(time.RFC3339)
	return s.rt.SessionStore.Save(sess)
}

func (s *ChatService) appendAssistantAndSave(
	wsHash string,
	sessID string,
	msgID string,
	mode session.AdvisorModeID,
	modelID string,
	reasoning session.ReasoningLevel,
	status string,
	errMsg string,
	text string,
	thoughtText string,
	reads []session.ToolReadRecord,
	handoffs []session.HandoffActionRecord,
	res advisor.TurnResult,
) error {
	sess, err := s.rt.SessionStore.Load(wsHash, sessID)
	if err != nil {
		return err
	}
	if sess.PinnedProjectMap == "" && res.PinnedProjectMap != "" {
		sess.PinnedProjectMap = res.PinnedProjectMap
		sess.PinnedProjectMapToks = res.PinnedProjectMapToks
	}
	if len(res.Attachments) > 0 && len(sess.Messages) > 0 {
		for i := len(sess.Messages) - 1; i >= 0; i-- {
			if sess.Messages[i].Role == "user" {
				sess.Messages[i].Attachments = res.Attachments
				break
			}
		}
	}
	sess.RemoteFiles = mergeUniqueRemoteRefs(sess.RemoteFiles, res.NewRemoteRefs)

	now := time.Now().Format(time.RFC3339)
	usage := res.Usage
	sess.SessionUsage.InputTokens += usage.InputTokens
	sess.SessionUsage.OutputTokens += usage.OutputTokens
	sess.SessionUsage.ThoughtTokens += usage.ThoughtTokens
	sess.SessionUsage.CachedReadTokens += usage.CachedReadTokens
	sess.SessionUsage.CacheWriteTokens += usage.CacheWriteTokens
	sess.SessionUsage.TotalTokens += usage.TotalTokens
	if usage.ContextTokens > 0 {
		sess.SessionUsage.ContextTokens = usage.ContextTokens
	}

	sess.Messages = append(sess.Messages, session.ChatMessage{
		MessageID:      msgID,
		Role:           "assistant",
		Mode:           mode,
		ModelID:        modelID,
		ReasoningLevel: reasoning,
		Status:         status,
		ErrorMessage:   errMsg,
		Content:        text,
		ThoughtContent: thoughtText,
		ToolReads:      reads,
		HandoffActions: handoffs,
		Usage:          &usage,
		CreatedAt:      now,
	})
	sess.UpdatedAt = now
	return s.rt.SessionStore.Save(sess)
}

func (s *ChatService) clearRun(sessionID string) {
	s.rt.runsMu.Lock()
	delete(s.rt.activeRuns, sessionID)
	s.rt.runsMu.Unlock()
}

func (s *ChatService) resolveWorkspaceHash(provided string) string {
	if strings.TrimSpace(provided) != "" {
		return provided
	}
	if ws := s.rt.currentWorkspace(); ws != nil {
		return ws.WorkspaceHash()
	}
	return ""
}

func newShortID(prefix string) string {
	buf := make([]byte, 5)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(buf))
}
