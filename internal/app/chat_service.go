package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"codementor/internal/advisor"
	"codementor/internal/llm"
	"codementor/internal/llm/multimodal"
	"codementor/internal/llm/providers"
	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/skills"
)

// SendMessageRequest starts one asynchronous advisor turn (supporting per-turn model, reasoning, prompt profile, explicit skills, and handoff write auth).
type SendMessageRequest struct {
	SessionID         string                 `json:"sessionId"`
	Mode              session.AdvisorModeID  `json:"mode"`
	ProviderID        session.ProviderID     `json:"providerId,omitempty"`
	ModelID           string                 `json:"modelId,omitempty"`
	ReasoningLevel    session.ReasoningLevel `json:"reasoningLevel,omitempty"`
	PromptProfileID   string                 `json:"promptProfileId,omitempty"`
	AllowHandoffWrite bool                   `json:"allowHandoffWrite,omitempty"`
	Prompt            string                 `json:"prompt"`
	AttachPaths       []string               `json:"attachPaths"`
	ExplicitSkills    []string               `json:"explicitSkills,omitempty"`
}

// SendMessageAck confirms the async run started and returns its runId.
type SendMessageAck struct {
	SessionID string `json:"sessionId"`
	RunID     string `json:"runId"`
}

// EstimateTurnBudgetRequest computes pre-send token and budget status using the exact backend assembly.
type EstimateTurnBudgetRequest struct {
	SessionID       string             `json:"sessionId,omitempty"`
	ProviderID      session.ProviderID `json:"providerId,omitempty"`
	ModelID         string             `json:"modelId,omitempty"`
	PromptProfileID string             `json:"promptProfileId,omitempty"`
	DraftPrompt     string             `json:"draftPrompt,omitempty"`
	AttachPaths     []string           `json:"attachPaths,omitempty"`
	ExplicitSkills  []string           `json:"explicitSkills,omitempty"`
}

// ChatService orchestrates sessions, streaming advisor turns, cancellation, and remote media cleanup.
type ChatService struct {
	rt *Runtime
}

// EstimateTurnBudget returns backend-computed prompt budget parity with SendMessage (IMP-F005).
func (s *ChatService) EstimateTurnBudget(req EstimateTurnBudgetRequest) (multimodal.BudgetCheckResult, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return multimodal.BudgetCheckResult{}, err
	}

	ws := s.rt.currentWorkspace()
	var sess session.ChatSession
	if ws != nil && strings.TrimSpace(req.SessionID) != "" {
		if loaded, lerr := s.rt.SessionStore.Load(ws.WorkspaceHash(), req.SessionID); lerr == nil {
			sess = loaded
		}
	}

	provID, spec, rerr := s.rt.resolveModelTarget(cfg, sess.ProviderID, sess.ModelID, req.ProviderID, req.ModelID)
	if rerr != nil {
		if !session.IsValidProvider(provID) {
			provID = cfg.ActiveProvider
		}
		if !session.IsValidProvider(provID) {
			provID = session.ProviderGemini
		}
		spec = session.ModelSpec{Provider: provID, ID: req.ModelID}
	}

	reqProfID := strings.TrimSpace(req.PromptProfileID)
	if reqProfID == "" {
		reqProfID = cfg.ActivePromptProfileID
	}
	if reqProfID == "" {
		reqProfID = session.DefaultPromptProfileID
	}
	promptProfile, profErr := s.rt.PromptStore.Get(reqProfID)
	if profErr != nil {
		promptProfile, profErr = s.rt.PromptStore.Get(session.DefaultPromptProfileID)
		if profErr != nil {
			promptProfile = session.DefaultPromptProfiles()[0]
		}
	}

	profileSwitched := false
	for i := len(sess.Messages) - 1; i >= 0; i-- {
		if sess.Messages[i].Role == "assistant" {
			if sess.Messages[i].PromptProfileID != "" && sess.Messages[i].PromptProfileID != promptProfile.ID {
				profileSwitched = true
			}
			break
		}
	}

	attachToks := 0
	attachmentErr := ""
	recordAttachErr := func(msg string) {
		if attachmentErr == "" {
			attachmentErr = secret.Sanitize(msg)
		}
	}
	if ws != nil && len(req.AttachPaths) > 0 {
		seen := make(map[string]struct{}, len(req.AttachPaths))
		inlineBinaryCount := 0
		for _, rp := range req.AttachPaths {
			entry, found := ws.FindEntry(rp)
			if !found {
				recordAttachErr("첨부 대상 파일을 찾을 수 없습니다: " + rp)
				continue
			}
			if _, dup := seen[entry.RelPath]; dup {
				continue
			}
			seen[entry.RelPath] = struct{}{}
			att, estToks, err := multimodal.EstimateSingleAttachment(ws, provID, spec, cfg.Media, entry, false)
			if err != nil {
				recordAttachErr(err.Error())
				continue
			}
			if att.Transport == session.TransportBinaryInline {
				inlineBinaryCount++
				if inlineBinaryCount > multimodal.MaxInlineBinaryPerTurn {
					recordAttachErr(multimodal.ErrTooManyInlineImages.Error())
					continue
				}
			}
			attachToks += estToks
		}
	}

	skillCat, enabledSkillIDs, explicitSkills := s.rt.resolveSkillsTurnContext(cfg, req.ExplicitSkills)
	estPrompt := req.DraftPrompt
	if strings.TrimSpace(estPrompt) == "" && len(explicitSkills) > 0 {
		estPrompt = formatExplicitSkillsPrompt(explicitSkills)
	}

	assembly := advisor.AssembleAndEvaluateBudget(advisor.TurnRequest{
		Workspace:                    ws,
		ProviderID:                   provID,
		Model:                        spec,
		PromptProfileID:              promptProfile.ID,
		PromptProfileName:            promptProfile.Name,
		MasterPrompt:                 promptProfile.Content,
		ProfileSwitched:              profileSwitched,
		AutoLoadWorkspaceRules:       cfg.AutoLoadWorkspaceRules,
		PinnedProjectMap:             sess.PinnedProjectMap,
		PinnedProjectMapToks:         sess.PinnedProjectMapToks,
		PinnedWorkspaceRules:         sess.PinnedWorkspaceRules,
		PinnedWorkspaceRulesToks:     sess.PinnedWorkspaceRulesToks,
		PinnedWorkspaceRuleFiles:     sess.PinnedWorkspaceRuleFiles,
		PinnedWorkspaceRulesCaptured: sess.PinnedWorkspaceRulesCaptured,
		SearchConfig:                 cfg.Search,
		SearchCaps:                   s.rt.resolveActiveSearchCaps(cfg),
		SkillStore:                   s.rt.SkillStore,
		EnabledSkillIDs:              enabledSkillIDs,
		SkillsCatalog:                skillCat.Text,
		ExplicitSkills:               explicitSkills,
		Browser:                      s.rt.BrowserManager,
		BrowserConfig:                cfg.Browser,
		History:                      sess.Messages,
		UserPrompt:                   estPrompt,
	}, attachToks)
	assembly.Budget.AttachmentError = attachmentErr
	return assembly.Budget, nil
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
		SessionID:       newShortID("sess"),
		WorkspaceHash:   wh,
		Title:           "새 대화",
		Mode:            mode,
		ProviderID:      cfg.ActiveProvider,
		ModelID:         modelID,
		ReasoningLevel:  reasoning,
		PromptProfileID: cfg.ActivePromptProfileID,
		Messages:        []session.ChatMessage{},
		RemoteFiles:     []session.RemoteFileRef{},
		CreatedAt:       now,
		UpdatedAt:       now,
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
	return s.rt.SessionStore.Update(wh, sessionID, func(sess *session.ChatSession) error {
		sess.Title = clean
		sess.UpdatedAt = time.Now().Format(time.RFC3339)
		return nil
	})
}

// DeleteSession deletes the local session. Failing closed when preferences or existing session
// metadata cannot be read preserves remote cleanup references (XPF-F002).
func (s *ChatService) DeleteSession(workspaceHash, sessionID string) error {
	wh := s.resolveWorkspaceHash(workspaceHash)
	if wh == "" {
		return errors.New("열린 작업 폴더가 없습니다")
	}
	_ = s.CancelRun(sessionID)

	cfg, cfgErr := s.rt.ConfigStore.LoadConfig()
	if cfgErr != nil {
		return fmt.Errorf("세션 삭제 정책(config.json)을 읽을 수 없어 세션을 보존했습니다: %w", cfgErr)
	}

	sess, loadErr := s.rt.SessionStore.Load(wh, sessionID)
	if loadErr != nil {
		if errors.Is(loadErr, os.ErrNotExist) {
			return s.rt.SessionStore.Delete(wh, sessionID)
		}
		return fmt.Errorf("세션 메타데이터 및 원격 참조를 읽을 수 없어 세션을 보존했습니다: %w", loadErr)
	}

	if cfg.Media.AutoDeleteRemoteOnSessionClose && len(sess.RemoteFiles) > 0 {
		baseURL := cfg.Endpoints[session.ProviderGemini]
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		deletedNames, failedErrors := s.deleteRemoteFilesBatch(ctx, baseURL, sess.RemoteFiles)
		cancel()
		failedCount := len(failedErrors)
		var firstErr error
		for _, ferr := range failedErrors {
			firstErr = ferr
			break
		}
		if len(deletedNames) > 0 || failedCount > 0 {
			_, saveErr := s.rt.SessionStore.Update(wh, sessionID, func(cur *session.ChatSession) error {
				if applyRemoteDeleteOutcomes(cur, deletedNames, failedErrors) {
					cur.UpdatedAt = time.Now().Format(time.RFC3339)
				}
				return nil
			})
			if failedCount > 0 {
				return fmt.Errorf("원격 Gemini 파일 %d건 삭제 실패로 세션을 보존했습니다 (원격정리로 재시도 가능): %w", failedCount, firstErr)
			}
			if saveErr != nil && !errors.Is(saveErr, os.ErrNotExist) {
				return fmt.Errorf("원격 정리 상태 저장 실패로 세션을 보존했습니다: %w", saveErr)
			}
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
	wh := ws.WorkspaceHash()
	sess, err := s.rt.SessionStore.Load(wh, sessionID)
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

	deletedNames, failedErrors := s.deleteRemoteFilesBatch(ctx, baseURL, sess.RemoteFiles)
	deleted := len(deletedNames)
	failed := len(failedErrors)
	var firstErr error
	for _, ferr := range failedErrors {
		firstErr = ferr
		break
	}

	if deleted > 0 || failed > 0 {
		if _, updErr := s.rt.SessionStore.Update(wh, sessionID, func(cur *session.ChatSession) error {
			if applyRemoteDeleteOutcomes(cur, deletedNames, failedErrors) {
				cur.UpdatedAt = time.Now().Format(time.RFC3339)
			}
			return nil
		}); updErr != nil {
			return deleted, updErr
		}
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
	if s.rt.isWorkspaceTransitioning() {
		return SendMessageAck{}, errors.New("워크스페이스 전환 또는 원격 동기화가 진행 중입니다")
	}
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return SendMessageAck{}, errors.New("먼저 로컬 프로젝트 폴더를 선택하세요")
	}
	if err := ws.VerifyRootAccessible(); err != nil {
		s.rt.WorkspaceService.disconnectStaleWorkspace(ws.RootPath())
		return SendMessageAck{}, fmt.Errorf("작업 폴더가 존재하지 않거나 접근할 수 없어 연결이 해제되었습니다: %w", err)
	}
	if strings.TrimSpace(req.Prompt) == "" && len(req.AttachPaths) == 0 && len(req.ExplicitSkills) == 0 {
		return SendMessageAck{}, errors.New("질문, /스킬 또는 첨부 파일을 입력하세요")
	}

	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return SendMessageAck{}, err
	}

	_, _, resolvedExplicit := s.rt.resolveSkillsTurnContext(cfg, req.ExplicitSkills)
	effectivePrompt := req.Prompt
	if strings.TrimSpace(effectivePrompt) == "" {
		if len(resolvedExplicit) > 0 {
			effectivePrompt = formatExplicitSkillsPrompt(resolvedExplicit)
		} else if len(req.AttachPaths) == 0 {
			return SendMessageAck{}, errors.New("선택한 스킬이 비활성화되었거나 유효하지 않습니다")
		}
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
	if provID == session.ProviderAnthropic {
		effCaps := multimodal.ResolveCapabilities(spec)
		if _, _, thinkErr := providers.ResolveAnthropicThinkingBudget(effCaps.OutputTokenLimit, reasoning, spec.ReasoningParamMode); thinkErr != nil {
			return SendMessageAck{}, thinkErr
		}
	}

	reqProfID := strings.TrimSpace(req.PromptProfileID)
	if reqProfID == "" {
		reqProfID = cfg.ActivePromptProfileID
	}
	if reqProfID == "" {
		reqProfID = session.DefaultPromptProfileID
	}
	promptProfile, profErr := s.rt.PromptStore.Get(reqProfID)
	if profErr != nil {
		promptProfile, profErr = s.rt.PromptStore.Get(session.DefaultPromptProfileID)
		if profErr != nil {
			promptProfile = session.DefaultPromptProfiles()[0]
		}
	}

	s.rt.runsMu.Lock()
	if s.rt.wsTransitioning {
		s.rt.runsMu.Unlock()
		return SendMessageAck{}, errors.New("워크스페이스 전환 또는 원격 동기화가 진행 중입니다")
	}
	if s.rt.currentWorkspace() != ws {
		s.rt.runsMu.Unlock()
		return SendMessageAck{}, errors.New("워크스페이스가 변경되어 다시 전송하세요")
	}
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

	profileSwitched := false
	for i := len(priorHistory) - 1; i >= 0; i-- {
		if priorHistory[i].Role == "assistant" {
			if priorHistory[i].PromptProfileID != "" && priorHistory[i].PromptProfileID != promptProfile.ID {
				profileSwitched = true
			}
			break
		}
	}

	pendingTitle := ""
	if strings.TrimSpace(effectivePrompt) != "" {
		title := strings.TrimSpace(effectivePrompt)
		if len([]rune(title)) > 36 {
			title = string([]rune(title)[:36]) + "…"
		}
		pendingTitle = title
	}
	userMsg := session.ChatMessage{
		MessageID:         userMsgID,
		Role:              "user",
		Mode:              mode,
		ModelID:           spec.ID,
		ReasoningLevel:    reasoning,
		PromptProfileID:   promptProfile.ID,
		PromptProfileName: promptProfile.Name,
		Content:           effectivePrompt,
		CreatedAt:         now,
	}

	go func() {
		defer s.clearRun(sessID)
		defer cancel()

		// IMP-F005: Run local attachment validation and budget check before persisting the
		// user message so blocked or unsupported turns do not leave lone orphaned user turns.
		estAttachToks := 0
		if len(req.AttachPaths) > 0 {
			estPrep, estErr := multimodal.EstimateAttachments(multimodal.PrepareRequest{
				Workspace:         ws,
				Provider:          provID,
				Model:             spec,
				MediaPrefs:        cfg.Media,
				RelPaths:          req.AttachPaths,
				ForcePureGoOffice: false,
			})
			if estErr != nil {
				s.rt.emit(EventChatError, ChatErrorEvent{
					SessionID: sessID,
					RunID:     runID,
					Code:      "ERR_CHAT_RUN",
					Message:   secret.Sanitize(estErr.Error()),
					Retryable: true,
				})
				s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateError})
				return
			}
			estAttachToks = estPrep.EstimatedTokens
		}
		activeSearchCaps := s.rt.resolveActiveSearchCaps(cfg)
		skillCat, enabledSkillIDs, explicitSkills := s.rt.resolveSkillsTurnContext(cfg, req.ExplicitSkills)
		preAssembly := advisor.AssembleAndEvaluateBudget(advisor.TurnRequest{
			Workspace:                    ws,
			ProviderID:                   provID,
			Model:                        spec,
			PromptProfileID:              promptProfile.ID,
			PromptProfileName:            promptProfile.Name,
			MasterPrompt:                 promptProfile.Content,
			ProfileSwitched:              profileSwitched,
			AutoLoadWorkspaceRules:       cfg.AutoLoadWorkspaceRules,
			PinnedProjectMap:             sess.PinnedProjectMap,
			PinnedProjectMapToks:         sess.PinnedProjectMapToks,
			PinnedWorkspaceRules:         sess.PinnedWorkspaceRules,
			PinnedWorkspaceRulesToks:     sess.PinnedWorkspaceRulesToks,
			PinnedWorkspaceRuleFiles:     sess.PinnedWorkspaceRuleFiles,
			PinnedWorkspaceRulesCaptured: sess.PinnedWorkspaceRulesCaptured,
			SearchConfig:                 cfg.Search,
			SearchCaps:                   activeSearchCaps,
			SkillStore:                   s.rt.SkillStore,
			EnabledSkillIDs:              enabledSkillIDs,
			SkillsCatalog:                skillCat.Text,
			ExplicitSkills:               explicitSkills,
			Browser:                      s.rt.BrowserManager,
			BrowserConfig:                cfg.Browser,
			History:                      priorHistory,
			UserPrompt:                   effectivePrompt,
		}, estAttachToks)
		if preAssembly.Budget.IsBudgetBlocked {
			msg := fmt.Sprintf("프롬프트 예상 토큰(%d)이 모델 가용 예산(%d)의 95%%를 초과했습니다. 첨부를 줄이거나 새 대화를 시작하세요.",
				preAssembly.Budget.EstimatedPromptTokens, preAssembly.Budget.UsableInputBudget)
			s.rt.emit(EventChatError, ChatErrorEvent{
				SessionID: sessID,
				RunID:     runID,
				Code:      "ERR_CHAT_RUN",
				Message:   msg,
				Retryable: true,
			})
			s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateError})
			return
		}

		updatedSess, saveUserErr := s.rt.SessionStore.Update(ws.WorkspaceHash(), sessID, func(cur *session.ChatSession) error {
			if (len(cur.Messages) == 0 || cur.Title == "새 대화") && pendingTitle != "" {
				cur.Title = pendingTitle
			}
			cur.Mode = mode
			cur.ProviderID = provID
			cur.ModelID = spec.ID
			cur.ReasoningLevel = reasoning
			cur.PromptProfileID = promptProfile.ID
			cur.Messages = append(cur.Messages, userMsg)
			cur.UpdatedAt = time.Now().Format(time.RFC3339)
			return nil
		})
		if saveUserErr != nil {
			s.rt.emit(EventChatError, ChatErrorEvent{
				SessionID: sessID,
				RunID:     runID,
				Code:      "ERR_SESSION_SAVE_FAILED",
				Message:   secret.Sanitize(fmt.Sprintf("세션 저장 실패: %v", saveUserErr)),
				Retryable: false,
			})
			s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateError})
			return
		}
		sess = updatedSess

		var collectedReads []session.ToolReadRecord
		var collectedSearchReads []session.SearchReadRecord
		var collectedSkillReads []session.SkillReadRecord
		var collectedSkillDrafts []skills.SkillDraft
		var collectedBrowserReads []session.BrowserReadRecord
		var collectedHandoffs []session.HandoffActionRecord

		turnRes, turnErr := advisor.ExecuteTurn(runCtx, advisor.TurnRequest{
			Workspace:                    ws,
			HandoffStore:                 s.rt.HandoffStore,
			AllowHandoffWrite:            req.AllowHandoffWrite,
			Provider:                     prov,
			ProviderID:                   provID,
			BaseURL:                      baseURL,
			Model:                        spec,
			MediaPrefs:                   cfg.Media,
			Vault:                        s.rt.Vault,
			FilesClient:                  s.rt.FilesClient,
			Mode:                         mode,
			ReasoningLevel:               reasoning,
			IncludeThoughts:              true,
			PromptProfileID:              promptProfile.ID,
			PromptProfileName:            promptProfile.Name,
			MasterPrompt:                 promptProfile.Content,
			ProfileSwitched:              profileSwitched,
			AutoLoadWorkspaceRules:       cfg.AutoLoadWorkspaceRules,
			PinnedProjectMap:             sess.PinnedProjectMap,
			PinnedProjectMapToks:         sess.PinnedProjectMapToks,
			PinnedWorkspaceRules:         sess.PinnedWorkspaceRules,
			PinnedWorkspaceRulesToks:     sess.PinnedWorkspaceRulesToks,
			PinnedWorkspaceRuleFiles:     sess.PinnedWorkspaceRuleFiles,
			PinnedWorkspaceRulesCaptured: sess.PinnedWorkspaceRulesCaptured,
			SearchRouter:                 s.rt.SearchRouter,
			SearchConfig:                 cfg.Search,
			SearchCaps:                   activeSearchCaps,
			SkillStore:                   s.rt.SkillStore,
			EnabledSkillIDs:              enabledSkillIDs,
			SkillsCatalog:                skillCat.Text,
			ExplicitSkills:               explicitSkills,
			Browser:                      s.rt.BrowserManager,
			BrowserConfig:                cfg.Browser,
			History:                      priorHistory,
			ExistingRefs:                 sess.RemoteFiles,
			UserPrompt:                   effectivePrompt,
			AttachPaths:                  req.AttachPaths,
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
			OnSearchRead: func(rec session.SearchReadRecord) {
				collectedSearchReads = append(collectedSearchReads, rec)
				s.rt.emit(EventChatSearchRead, SearchReadEvent{
					SessionID: sessID,
					RunID:     runID,
					MessageID: assistantMsgID,
					Record:    rec,
				})
			},
			OnSkillRead: func(rec session.SkillReadRecord) {
				collectedSkillReads = append(collectedSkillReads, rec)
				s.rt.emit(EventChatSkillRead, SkillReadEvent{
					SessionID: sessID,
					RunID:     runID,
					MessageID: assistantMsgID,
					Record:    rec,
				})
			},
			OnSkillDraft: func(draft skills.SkillDraft) {
				collectedSkillDrafts = append(collectedSkillDrafts, draft)
				s.rt.emit(EventChatSkillDraft, SkillDraftEvent{
					SessionID: sessID,
					RunID:     runID,
					MessageID: assistantMsgID,
					Draft:     draft,
				})
			},
			OnBrowserRead: func(rec session.BrowserReadRecord) {
				rec.URL = secret.Sanitize(rec.URL)
				collectedBrowserReads = append(collectedBrowserReads, rec)
				s.rt.emit(EventChatBrowserRead, BrowserReadEvent{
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
				if docs, herr := s.rt.HandoffStore.ListForTarget(ws.RootPath(), ws.WorkspaceHash(), ws.IsRemote()); herr == nil {
					s.rt.emit(EventHandoffUpdated, HandoffUpdatedEvent{
						WorkspaceHash: ws.WorkspaceHash(),
						Docs:          docs,
					})
				}
				s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: ws.Summary()})
			},
			OnRemoteRefUpdate: func(ref session.RemoteFileRef) error {
				// DBG-F003: Persist issued/transitioned remote refs per file before notifying UI.
				return s.persistRemoteRefs(ws.WorkspaceHash(), sessID, []session.RemoteFileRef{ref})
			},
			OnRemoteRefsCreated: func(refs []session.RemoteFileRef) {
				// Fallback reconciliation at batch completion.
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
			len(collectedSearchReads) > 0 ||
			len(collectedSkillReads) > 0 ||
			len(collectedSkillDrafts) > 0 ||
			len(collectedBrowserReads) > 0 ||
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
						promptProfile.ID, promptProfile.Name,
						"cancelled", "cancelled", "", partialBody, turnRes.ThoughtText,
						collectedReads, collectedSearchReads, collectedSkillReads, toSkillDraftRecords(collectedSkillDrafts), collectedBrowserReads, collectedHandoffs, turnRes,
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
					Status:          "cancelled",
					FinishReason:    "cancelled",
					Usage:           turnRes.Usage,
					HandoffEligible: hasPartial && strings.TrimSpace(turnRes.AssistantText) != "",
				})
				s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateIdle})
				return
			}

			sanErr := secret.Sanitize(turnErr.Error())
			saveFailed := errors.Is(turnErr, multimodal.ErrRemoteRefPersist)
			if hasPartial {
				partialBody := strings.TrimRight(turnRes.AssistantText, "\n")
				if partialBody != "" {
					partialBody += "\n\n"
				}
				partialBody += fmt.Sprintf("_[오류로 중단됨: %s]_", sanErr)
				if saveErr := s.appendAssistantAndSave(
					ws.WorkspaceHash(), sessID, assistantMsgID, mode, spec.ID, reasoning,
					promptProfile.ID, promptProfile.Name,
					"error", strings.TrimSpace(turnRes.FinishReason), sanErr, partialBody, turnRes.ThoughtText,
					collectedReads, collectedSearchReads, collectedSkillReads, toSkillDraftRecords(collectedSkillDrafts), collectedBrowserReads, collectedHandoffs, turnRes,
				); saveErr != nil {
					saveFailed = true
					sanErr = secret.Sanitize(fmt.Sprintf("%s (부분 답변 저장 실패 — 화면의 응답을 복사해 보존하세요: %v)", sanErr, saveErr))
				}
			} else if !saveFailed {
				if metaErr := s.persistTurnMetadata(ws.WorkspaceHash(), sessID, turnRes); metaErr != nil {
					saveFailed = true
					sanErr = secret.Sanitize(fmt.Sprintf("%s (원격 파일 참조 저장 실패: %v)", sanErr, metaErr))
				}
			}

			errCode := "ERR_CHAT_RUN"
			retryable := true
			if saveFailed {
				errCode = "ERR_SESSION_SAVE_FAILED"
				retryable = false
			}
			s.rt.emit(EventChatError, ChatErrorEvent{
				SessionID: sessID,
				RunID:     runID,
				Code:      errCode,
				Message:   sanErr,
				Retryable: retryable,
			})
			s.rt.emit(EventChatState, ChatStateEvent{SessionID: sessID, RunID: runID, State: session.RunStateError})
			return
		}

		// Persist newly learned reasoning parameter compatibility onto the model profile.
		if turnRes.LearnedReasoningParamMode != "" {
			s.persistLearnedReasoningMode(provID, spec.ID, turnRes.LearnedReasoningParamMode)
		}

		status, finishReason, handoffEligible := classifyFinishOutcome(turnRes.FinishReason)
		if saveErr := s.appendAssistantAndSave(
			ws.WorkspaceHash(), sessID, assistantMsgID, mode, spec.ID, reasoning,
			promptProfile.ID, promptProfile.Name,
			status, finishReason, "", turnRes.AssistantText, turnRes.ThoughtText,
			turnRes.ToolReads, turnRes.SearchReads, turnRes.SkillReads, toSkillDraftRecords(turnRes.SkillDrafts), turnRes.BrowserReads, turnRes.HandoffActions, turnRes,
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

		s.rt.emit(EventChatDone, ChatDoneEvent{
			SessionID:       sessID,
			RunID:           runID,
			MessageID:       assistantMsgID,
			Status:          status,
			FinishReason:    finishReason,
			Usage:           turnRes.Usage,
			HandoffEligible: handoffEligible && strings.TrimSpace(turnRes.AssistantText) != "",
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
	_, err := s.rt.SessionStore.Update(wsHash, sessID, func(sess *session.ChatSession) error {
		sess.RemoteFiles = mergeUniqueRemoteRefs(sess.RemoteFiles, refs)
		sess.UpdatedAt = time.Now().Format(time.RFC3339)
		return nil
	})
	return err
}

func (s *ChatService) persistTurnMetadata(wsHash, sessID string, res advisor.TurnResult) error {
	if res.PinnedProjectMap == "" && !res.PinnedWorkspaceRulesCaptured && res.PinnedWorkspaceRules == "" && len(res.Attachments) == 0 && len(res.NewRemoteRefs) == 0 {
		return nil
	}
	_, err := s.rt.SessionStore.Update(wsHash, sessID, func(sess *session.ChatSession) error {
		if sess.PinnedProjectMap == "" && res.PinnedProjectMap != "" {
			sess.PinnedProjectMap = res.PinnedProjectMap
			sess.PinnedProjectMapToks = res.PinnedProjectMapToks
		}
		if !sess.PinnedWorkspaceRulesCaptured && res.PinnedWorkspaceRulesCaptured {
			sess.PinnedWorkspaceRulesCaptured = true
			sess.PinnedWorkspaceRules = res.PinnedWorkspaceRules
			sess.PinnedWorkspaceRulesToks = res.PinnedWorkspaceRulesToks
			sess.PinnedWorkspaceRuleFiles = append([]string(nil), res.PinnedWorkspaceRuleFiles...)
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
		return nil
	})
	return err
}

func (s *ChatService) appendAssistantAndSave(
	wsHash string,
	sessID string,
	msgID string,
	mode session.AdvisorModeID,
	modelID string,
	reasoning session.ReasoningLevel,
	promptProfileID string,
	promptProfileName string,
	status string,
	finishReason string,
	errMsg string,
	text string,
	thoughtText string,
	reads []session.ToolReadRecord,
	searchReads []session.SearchReadRecord,
	skillReads []session.SkillReadRecord,
	skillDrafts []session.SkillDraftRecord,
	browserReads []session.BrowserReadRecord,
	handoffs []session.HandoffActionRecord,
	res advisor.TurnResult,
) error {
	var cleanBrowserReads []session.BrowserReadRecord
	if len(browserReads) > 0 {
		cleanBrowserReads = make([]session.BrowserReadRecord, len(browserReads))
		copy(cleanBrowserReads, browserReads)
		for i := range cleanBrowserReads {
			cleanBrowserReads[i].URL = secret.Sanitize(cleanBrowserReads[i].URL)
		}
	}

	_, err := s.rt.SessionStore.Update(wsHash, sessID, func(sess *session.ChatSession) error {
		if sess.PinnedProjectMap == "" && res.PinnedProjectMap != "" {
			sess.PinnedProjectMap = res.PinnedProjectMap
			sess.PinnedProjectMapToks = res.PinnedProjectMapToks
		}
		if !sess.PinnedWorkspaceRulesCaptured && res.PinnedWorkspaceRulesCaptured {
			sess.PinnedWorkspaceRulesCaptured = true
			sess.PinnedWorkspaceRules = res.PinnedWorkspaceRules
			sess.PinnedWorkspaceRulesToks = res.PinnedWorkspaceRulesToks
			sess.PinnedWorkspaceRuleFiles = append([]string(nil), res.PinnedWorkspaceRuleFiles...)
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
			MessageID:         msgID,
			Role:              "assistant",
			Mode:              mode,
			ModelID:           modelID,
			ReasoningLevel:    reasoning,
			PromptProfileID:   promptProfileID,
			PromptProfileName: promptProfileName,
			Status:            status,
			FinishReason:      finishReason,
			ErrorMessage:      errMsg,
			Content:           text,
			ThoughtContent:    thoughtText,
			ToolReads:         reads,
			SearchReads:       searchReads,
			SkillReads:        skillReads,
			SkillDrafts:       skillDrafts,
			BrowserReads:      cleanBrowserReads,
			HandoffActions:    handoffs,
			Usage:             &usage,
			CreatedAt:         now,
		})
		sess.UpdatedAt = now
		return nil
	})
	return err
}

func formatExplicitSkillsPrompt(names []string) string {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		clean := strings.TrimSpace(n)
		if clean != "" {
			parts = append(parts, "/"+clean)
		}
	}
	return strings.Join(parts, " ")
}

func toSkillDraftRecords(drafts []skills.SkillDraft) []session.SkillDraftRecord {
	if len(drafts) == 0 {
		return nil
	}
	out := make([]session.SkillDraftRecord, 0, len(drafts))
	for _, d := range drafts {
		var metaCopy map[string]string
		if len(d.Metadata) > 0 {
			metaCopy = make(map[string]string, len(d.Metadata))
			for k, v := range d.Metadata {
				metaCopy[k] = v
			}
		}
		var resCopy map[string]string
		if len(d.Resources) > 0 {
			resCopy = make(map[string]string, len(d.Resources))
			for k, v := range d.Resources {
				resCopy[k] = v
			}
		}
		out = append(out, session.SkillDraftRecord{
			Name:             d.Name,
			Description:      d.Description,
			License:          d.License,
			Compatibility:    d.Compatibility,
			Metadata:         metaCopy,
			AllowedTools:     append([]string(nil), d.AllowedTools...),
			Body:             d.Body,
			Resources:        resCopy,
			RawMarkdown:      d.RawMarkdown,
			Valid:            d.Valid,
			ValidationErrors: append([]string(nil), d.ValidationErrors...),
		})
	}
	return out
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

func (s *ChatService) deleteRemoteFilesBatch(ctx context.Context, baseURL string, refs []session.RemoteFileRef) (map[string]bool, map[string]error) {
	deleted := map[string]bool{}
	failed := map[string]error{}
	seen := map[string]struct{}{}
	for _, rf := range refs {
		if rf.RemoteName == "" {
			continue
		}
		if rf.State != session.RemoteStateActive &&
			rf.State != session.RemoteStateProcessing &&
			rf.State != session.RemoteStateFailed {
			continue
		}
		if _, dup := seen[rf.RemoteName]; dup {
			continue
		}
		seen[rf.RemoteName] = struct{}{}
		if err := s.rt.FilesClient.DeleteFile(ctx, baseURL, s.rt.Vault, rf.RemoteName); err != nil {
			failed[rf.RemoteName] = err
		} else {
			deleted[rf.RemoteName] = true
		}
	}
	return deleted, failed
}

func applyRemoteDeleteOutcomes(sess *session.ChatSession, deleted map[string]bool, failed map[string]error) bool {
	if sess == nil || (len(deleted) == 0 && len(failed) == 0) {
		return false
	}
	changed := false
	for i := range sess.RemoteFiles {
		rf := &sess.RemoteFiles[i]
		if rf.RemoteName == "" {
			continue
		}
		if deleted[rf.RemoteName] {
			rf.State = session.RemoteStateDeleted
			rf.DeleteError = ""
			changed = true
		} else if ferr, ok := failed[rf.RemoteName]; ok {
			rf.State = session.RemoteStateFailed
			rf.DeleteError = secret.Sanitize(ferr.Error())
			changed = true
		}
	}
	return changed
}

func classifyFinishOutcome(rawFinish string) (status string, finishReason string, handoffEligible bool) {
	clean := strings.TrimSpace(rawFinish)
	norm := strings.ToLower(clean)
	switch norm {
	case "max_tokens", "length", "max_output_tokens":
		return "truncated", clean, false
	case "safety", "recitation", "blocklist", "prohibited_content", "spii", "content_filter", "refusal", "image_safety", "image_prohibited_content", "malformed_function_call":
		return "blocked", clean, false
	case "", "stop", "end_turn", "stop_sequence", "tool_use", "tool_calls":
		if clean == "" {
			clean = "stop"
		}
		return "complete", clean, true
	default:
		if strings.Contains(norm, "max_token") || strings.Contains(norm, "length") {
			return "truncated", clean, false
		}
		if strings.Contains(norm, "safety") || strings.Contains(norm, "prohibit") || strings.Contains(norm, "recitation") || strings.Contains(norm, "filter") || strings.Contains(norm, "refusal") {
			return "blocked", clean, false
		}
		return "complete", clean, true
	}
}
