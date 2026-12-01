package advisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"codementor/internal/browser"
	"codementor/internal/handoff"
	"codementor/internal/llm"
	"codementor/internal/llm/multimodal"
	"codementor/internal/search"
	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/skills"
	"codementor/internal/workspace"
)

const (
	// MaxToolCallsPerTurn caps read-only/handoff tool calls per turn when web search and skills are OFF (spec.md §10.1).
	MaxToolCallsPerTurn = 8
	// MaxToolOutputBytesPerTurn caps cumulative tool output bytes per turn when web search and skills are OFF (spec.md §10.1).
	MaxToolOutputBytesPerTurn = 48000
	// MaxWebToolCallsPerTurn caps web_search + web_extract calls per turn when web search is ON (spec.md §10.5).
	MaxWebToolCallsPerTurn = 4
	// MaxToolCallsPerTurnWithWeb caps combined tool calls per turn when web search (or skills alone) is ON.
	MaxToolCallsPerTurnWithWeb = 10
	// MaxToolOutputBytesPerTurnWithWeb caps cumulative tool output bytes per turn when web search (or skills alone) is ON.
	MaxToolOutputBytesPerTurnWithWeb = 64000
	// MaxToolCallsPerTurnWithSkills caps combined tool calls per turn when skills are ON.
	MaxToolCallsPerTurnWithSkills = 10
	// MaxToolOutputBytesPerTurnWithSkills caps cumulative tool output bytes per turn when skills are ON.
	MaxToolOutputBytesPerTurnWithSkills = 64000
	// MaxToolCallsPerTurnWithWebAndSkills caps combined tool calls per turn when both web search and skills are ON.
	MaxToolCallsPerTurnWithWebAndSkills = 12
	// MaxToolOutputBytesPerTurnWithWebAndSkills caps cumulative tool output bytes per turn when both web search and skills are ON.
	MaxToolOutputBytesPerTurnWithWebAndSkills = 80000
	// MaxBrowserToolCallsPerTurn caps browser_* calls per turn when Agent Browser is active.
	MaxBrowserToolCallsPerTurn = 6
	// MaxBrowserScreenshotsPerTurn caps viewport screenshots per turn.
	MaxBrowserScreenshotsPerTurn = 2
	// BrowserBonusToolCalls expands combined turn call budget when Agent Browser is enabled.
	BrowserBonusToolCalls = 4
	// BrowserBonusOutputBytes expands cumulative turn tool output cap when Agent Browser is enabled.
	BrowserBonusOutputBytes = 24000
)

// TurnCallbacks surfaces live state, streaming text/thoughts, media uploads, reads, web searches, skill reads/drafts, browser reads, handoff writes, and created remote refs.
type TurnCallbacks struct {
	OnState             func(state session.ChatRunState, detail string)
	OnDelta             func(textDelta string)
	OnThoughtDelta      func(thoughtDelta string)
	OnToolRead          func(rec session.ToolReadRecord)
	OnSearchRead        func(rec session.SearchReadRecord)
	OnSkillRead         func(rec session.SkillReadRecord)
	OnSkillDraft        func(draft skills.SkillDraft)
	OnBrowserRead       func(rec session.BrowserReadRecord)
	OnHandoffAction     func(act session.HandoffActionRecord)
	OnRemoteRefUpdate   func(ref session.RemoteFileRef) error
	OnRemoteRefsCreated func(refs []session.RemoteFileRef)
	OnMediaStatus       multimodal.MediaStatusFunc
}

// TurnRequest defines all inputs required to execute one advisor turn.
type TurnRequest struct {
	Workspace                    *workspace.Workspace
	HandoffStore                 *handoff.Store
	AllowHandoffWrite            bool
	Provider                     llm.Provider
	ProviderID                   session.ProviderID
	BaseURL                      string
	Model                        session.ModelSpec
	MediaPrefs                   session.MediaPreferences
	Vault                        *secret.Vault
	FilesClient                  *multimodal.GeminiFilesClient
	Mode                         session.AdvisorModeID
	ReasoningLevel               session.ReasoningLevel
	IncludeThoughts              bool
	PromptProfileID              string
	PromptProfileName            string
	MasterPrompt                 string
	ProfileSwitched              bool
	AutoLoadWorkspaceRules       bool
	PinnedProjectMap             string
	PinnedProjectMapToks         int
	PinnedWorkspaceRules         string
	PinnedWorkspaceRulesToks     int
	PinnedWorkspaceRuleFiles     []string
	PinnedWorkspaceRulesCaptured bool
	SearchRouter                 *search.Router
	SearchConfig                 session.SearchConfig
	SearchCaps                   *search.SearchCapabilities
	SkillStore                   *skills.Store
	EnabledSkillIDs              []string
	SkillsCatalog                string
	ExplicitSkills               []string
	Browser                      BrowserController
	BrowserConfig                session.BrowserConfig
	History                      []session.ChatMessage
	ExistingRefs                 []session.RemoteFileRef
	UserPrompt                   string
	AttachPaths                  []string
}

// TurnResult returns the completed assistant reply, thinking summary, tool records, web search records, skill reads/drafts, browser reads, handoff actions,
// pinned prefix map & workspace rules (if newly generated), learned reasoning param mode, and token telemetry.
type TurnResult struct {
	AssistantText                string
	ThoughtText                  string
	Attachments                  []session.AttachmentInput
	NewRemoteRefs                []session.RemoteFileRef
	ToolReads                    []session.ToolReadRecord
	SearchReads                  []session.SearchReadRecord
	SkillReads                   []session.SkillReadRecord
	SkillDrafts                  []skills.SkillDraft
	BrowserReads                 []session.BrowserReadRecord
	HandoffActions               []session.HandoffActionRecord
	PinnedProjectMap             string
	PinnedProjectMapToks         int
	PinnedWorkspaceRules         string
	PinnedWorkspaceRulesToks     int
	PinnedWorkspaceRuleFiles     []string
	PinnedWorkspaceRulesCaptured bool
	LearnedReasoningParamMode    string
	FinishReason                 string
	Usage                        session.TokenUsage
}

// PromptAssembly holds the assembled layered system prompt, pinned snapshots, and backend budget evaluation
// shared by ExecuteTurn and pre-send UI budget estimation (IMP-F005, IMP-F006).
type PromptAssembly struct {
	SystemPrompt                 string
	ProjectMap                   string
	ProjectMapToks               int
	PinnedWorkspaceRules         string
	PinnedWorkspaceRulesToks     int
	PinnedWorkspaceRuleFiles     []string
	PinnedWorkspaceRulesCaptured bool
	InjectedWorkspaceRules       string
	InjectedWorkspaceRulesToks   int
	BrowserCaps                  *BrowserPromptContext
	HistoryTokens                int
	TotalEstTokens               int
	Budget                       multimodal.BudgetCheckResult
}

// AssembleAndEvaluateBudget constructs the exact prompt and evaluates model context budget once,
// ensuring prefix/empty-rule pinning (IMP-F006) and UI/backend parity (IMP-F005).
func AssembleAndEvaluateBudget(req TurnRequest, attachmentEstTokens int) PromptAssembly {
	projectMap := req.PinnedProjectMap
	projectMapToks := req.PinnedProjectMapToks
	if projectMap == "" {
		if req.Workspace != nil {
			pm, toks, err := req.Workspace.BuildProjectMap(workspace.DefaultProjectMapDepth, workspace.DefaultProjectMapTokens)
			if err == nil {
				projectMap = pm
				projectMapToks = toks
			}
		} else {
			projectMap = "(열린 로컬 폴더 없음)"
		}
	}

	rulesCaptured := req.PinnedWorkspaceRulesCaptured || req.PinnedWorkspaceRules != "" || req.PinnedProjectMap != ""
	pinnedRules := req.PinnedWorkspaceRules
	pinnedRulesToks := req.PinnedWorkspaceRulesToks
	pinnedRuleFiles := append([]string(nil), req.PinnedWorkspaceRuleFiles...)

	if !rulesCaptured {
		if req.Workspace != nil {
			rulesText, rToks, rFiles := req.Workspace.BuildWorkspaceRulesPrompt()
			pinnedRules = rulesText
			pinnedRulesToks = rToks
			pinnedRuleFiles = make([]string, 0, len(rFiles))
			for _, rf := range rFiles {
				pinnedRuleFiles = append(pinnedRuleFiles, rf.RelPath)
			}
		}
		rulesCaptured = true
	}

	injectedRules := ""
	injectedRulesToks := 0
	if req.AutoLoadWorkspaceRules {
		injectedRules = pinnedRules
		injectedRulesToks = pinnedRulesToks
	}

	caps := multimodal.ResolveCapabilities(req.Model)
	var browserCaps *BrowserPromptContext
	if req.Browser != nil {
		st := req.Browser.Status()
		if st.Mode != "" && st.Mode != browser.ModeOff {
			browserCaps = &BrowserPromptContext{
				Mode:                      st.Mode,
				ApprovedLocalOrigin:       st.ApprovedOrigin,
				AllowArbitraryPublicHttps: req.BrowserConfig.AllowArbitraryPublicHttps,
				SupportsVision:            caps.SupportsVision,
				CurrentURL:                secret.Sanitize(st.CurrentURL),
				PageTitle:                 secret.Sanitize(st.PageTitle),
				Viewport:                  st.Viewport,
				DefaultViewport:           req.BrowserConfig.DefaultViewport,
			}
		}
	}

	sysPrompt := BuildLayeredSystemPromptFull(LayeredPromptInput{
		ProjectMap:      projectMap,
		WorkspaceRules:  injectedRules,
		MasterPrompt:    req.MasterPrompt,
		ProfileName:     req.PromptProfileName,
		ProfileSwitched: req.ProfileSwitched,
		SearchCaps:      req.SearchCaps,
		SkillsCatalog:   req.SkillsCatalog,
		ExplicitSkills:  req.ExplicitSkills,
		BrowserCaps:     browserCaps,
	})

	historyTokens := 0
	for _, h := range req.History {
		historyTokens += workspace.EstimateTokens(session.KindText, int64(len(h.Content)), 0)
	}

	// sysPrompt already includes projectMap and injectedRules (IMP-F001: count once).
	totalEstTokens := workspace.EstimateTokens(session.KindText, int64(len(sysPrompt)), 0) +
		historyTokens +
		attachmentEstTokens +
		workspace.EstimateTokens(session.KindText, int64(len(req.UserPrompt)), 0)

	budget := multimodal.EvaluateBudget(req.Model, totalEstTokens)
	return PromptAssembly{
		SystemPrompt:                 sysPrompt,
		ProjectMap:                   projectMap,
		ProjectMapToks:               projectMapToks,
		PinnedWorkspaceRules:         pinnedRules,
		PinnedWorkspaceRulesToks:     pinnedRulesToks,
		PinnedWorkspaceRuleFiles:     pinnedRuleFiles,
		PinnedWorkspaceRulesCaptured: rulesCaptured,
		InjectedWorkspaceRules:       injectedRules,
		InjectedWorkspaceRulesToks:   injectedRulesToks,
		BrowserCaps:                  browserCaps,
		HistoryTokens:                historyTokens,
		TotalEstTokens:               totalEstTokens,
		Budget:                       budget,
	}
}

// ExecuteTurn prepares explicit attachments, enforces context budget, preserves prompt prefix for caching,
// adapts reasoning parameters on HTTP 400 rejection, and runs the tool loop.
func ExecuteTurn(ctx context.Context, req TurnRequest, cb TurnCallbacks) (TurnResult, error) {
	if req.Provider == nil {
		return TurnResult{}, errors.New("LLM provider is not configured")
	}

	emitState := func(st session.ChatRunState, detail string) {
		if cb.OnState != nil {
			cb.OnState(st, detail)
		}
	}

	var allRefs []session.RemoteFileRef
	var prep multimodal.PrepareResult
	var err error
	if len(req.AttachPaths) > 0 {
		emitState(session.RunStatePreparingAttachments, "첨부 파일 검증 및 준비 중")
		prep, err = prepareWithStateUpdates(ctx, req, false, emitState, cb.OnMediaStatus, cb.OnRemoteRefUpdate)
		if len(prep.NewRemoteRefs) > 0 {
			allRefs = append(allRefs, prep.NewRemoteRefs...)
			if cb.OnRemoteRefsCreated != nil {
				cb.OnRemoteRefsCreated(append([]session.RemoteFileRef(nil), prep.NewRemoteRefs...))
			}
		}
		if err != nil {
			return TurnResult{
				Attachments:   prep.Attachments,
				NewRemoteRefs: allRefs,
			}, err
		}
	}

	res, err := runChatAndToolLoop(ctx, req, prep, emitState, cb)
	if err != nil && errors.Is(err, llm.ErrUnsupportedMIME) &&
		req.ProviderID == session.ProviderGemini && req.MediaPrefs.EnableGeminiNativeOffice && len(req.AttachPaths) > 0 {
		emitState(session.RunStatePreparingAttachments, "Office 문서 텍스트 추출 폴백으로 재시도 중")
		prepFallback, prepErr := prepareWithStateUpdates(ctx, req, true, emitState, cb.OnMediaStatus, cb.OnRemoteRefUpdate)
		if len(prepFallback.NewRemoteRefs) > 0 {
			allRefs = append(allRefs, prepFallback.NewRemoteRefs...)
			if cb.OnRemoteRefsCreated != nil {
				cb.OnRemoteRefsCreated(append([]session.RemoteFileRef(nil), prepFallback.NewRemoteRefs...))
			}
		}
		if prepErr != nil {
			res.Attachments = prepFallback.Attachments
			res.NewRemoteRefs = allRefs
			return res, prepErr
		}
		res, err = runChatAndToolLoop(ctx, req, prepFallback, emitState, cb)
		res.Attachments = prepFallback.Attachments
		res.NewRemoteRefs = allRefs
		return res, err
	}

	res.Attachments = prep.Attachments
	res.NewRemoteRefs = allRefs
	return res, err
}

func prepareWithStateUpdates(
	ctx context.Context,
	req TurnRequest,
	forcePureGoOffice bool,
	emitState func(session.ChatRunState, string),
	onMedia multimodal.MediaStatusFunc,
	onRefUpdate multimodal.RemoteRefUpdateFunc,
) (multimodal.PrepareResult, error) {
	wrappedMedia := func(relPath, remoteName string, st session.RemoteFileState, pct int, msg string) {
		switch st {
		case session.RemoteStateUploading:
			emitState(session.RunStateUploadingMedia, fmt.Sprintf("%s 업로드 중 (%d%%)", relPath, pct))
		case session.RemoteStateProcessing:
			emitState(session.RunStateWaitingMediaActive, fmt.Sprintf("%s 서버 처리 대기 (PROCESSING)", relPath))
		}
		if onMedia != nil {
			onMedia(relPath, remoteName, st, pct, msg)
		}
	}

	return multimodal.PrepareAttachments(ctx, multimodal.PrepareRequest{
		Workspace:          req.Workspace,
		Provider:           req.ProviderID,
		BaseURL:            req.BaseURL,
		Model:              req.Model,
		MediaPrefs:         req.MediaPrefs,
		Vault:              req.Vault,
		FilesClient:        req.FilesClient,
		RelPaths:           req.AttachPaths,
		ExistingRemoteRefs: req.ExistingRefs,
		ForcePureGoOffice:  forcePureGoOffice,
		OnMediaStatus:      wrappedMedia,
		OnRemoteRefUpdate:  onRefUpdate,
	})
}

func runChatAndToolLoop(
	ctx context.Context,
	req TurnRequest,
	prep multimodal.PrepareResult,
	emitState func(session.ChatRunState, string),
	cb TurnCallbacks,
) (result TurnResult, _ error) {
	// Prefix Pinning & Single Budget Source (ADR-009, ADR-012, IMP-F005, IMP-F006).
	assembly := AssembleAndEvaluateBudget(req, prep.EstimatedTokens)
	sysPrompt := assembly.SystemPrompt

	msgs := make([]llm.Message, 0, len(req.History)+1)
	for _, h := range req.History {
		msgs = append(msgs, llm.Message{
			Role:  h.Role,
			Parts: []llm.ContentPart{{Kind: llm.PartText, Text: h.Content}},
		})
	}

	userParts := make([]llm.ContentPart, 0, len(prep.Parts)+1)
	userParts = append(userParts, prep.Parts...)
	if strings.TrimSpace(req.UserPrompt) != "" {
		userParts = append(userParts, llm.ContentPart{Kind: llm.PartText, Text: req.UserPrompt})
	}
	msgs = append(msgs, llm.Message{
		Role:  "user",
		Parts: userParts,
	})

	if assembly.Budget.IsBudgetBlocked {
		return TurnResult{}, fmt.Errorf("프롬프트 예상 토큰(%d)이 모델 가용 예산(%d)의 95%%를 초과했습니다. 첨부를 줄이거나 새 대화를 시작하세요.",
			assembly.Budget.EstimatedPromptTokens, assembly.Budget.UsableInputBudget)
	}

	caps := multimodal.ResolveCapabilities(req.Model)
	// SEC-F001: Authorize handoff write tools solely from trusted user turn request/prompt, never from model or repo content.
	allowHandoffWrite := req.HandoffStore != nil && (req.AllowHandoffWrite || PromptRequestsHandoffWrite(req.UserPrompt))
	searchEnabled := req.SearchRouter != nil && req.SearchCaps != nil && strings.TrimSpace(req.SearchConfig.ActiveEngine) != ""
	var activeSearchCaps *search.SearchCapabilities
	if searchEnabled {
		activeSearchCaps = req.SearchCaps
	}
	enabledSkillSet := make(map[string]bool, len(req.EnabledSkillIDs))
	for _, id := range req.EnabledSkillIDs {
		norm := strings.ToLower(strings.TrimSpace(id))
		if norm != "" {
			enabledSkillSet[norm] = true
		}
	}
	skillsEnabled := req.SkillStore != nil && len(enabledSkillSet) > 0
	skillProposalEnabled := req.SkillStore != nil

	browserMode := browser.ModeOff
	browserApprovedOrigin := ""
	if assembly.BrowserCaps != nil {
		browserMode = assembly.BrowserCaps.Mode
		browserApprovedOrigin = assembly.BrowserCaps.ApprovedLocalOrigin
	}
	browserEnabled := req.Browser != nil && browserMode != "" && browserMode != browser.ModeOff

	maxCalls := MaxToolCallsPerTurn
	maxTotalBytes := MaxToolOutputBytesPerTurn
	switch {
	case searchEnabled && skillsEnabled:
		maxCalls = MaxToolCallsPerTurnWithWebAndSkills
		maxTotalBytes = MaxToolOutputBytesPerTurnWithWebAndSkills
	case searchEnabled:
		maxCalls = MaxToolCallsPerTurnWithWeb
		maxTotalBytes = MaxToolOutputBytesPerTurnWithWeb
	case skillsEnabled:
		maxCalls = MaxToolCallsPerTurnWithSkills
		maxTotalBytes = MaxToolOutputBytesPerTurnWithSkills
	}
	if browserEnabled {
		maxCalls += BrowserBonusToolCalls
		maxTotalBytes += BrowserBonusOutputBytes
	}

	var tools []llm.ToolDef
	if req.Workspace != nil && caps.SupportsTools {
		tools = AdvisorToolDefsWithOptions(AdvisorToolOptions{
			EnableHandoff:       allowHandoffWrite,
			SearchCaps:          activeSearchCaps,
			EnableSkillRead:     skillsEnabled,
			EnableSkillProposal: skillProposalEnabled,
			BrowserMode:         browserMode,
			BrowserVision:       caps.SupportsVision,
		})
	}
	currentToolNames := make([]string, 0, len(tools))
	for _, td := range tools {
		currentToolNames = append(currentToolNames, td.Name)
	}

	reasoningLevel := req.ReasoningLevel
	if !session.IsValidReasoningLevel(reasoningLevel) {
		reasoningLevel = session.ReasoningDefault
	}
	paramMode := req.Model.ReasoningParamMode
	learnedParamMode := ""

	result = TurnResult{
		PinnedProjectMap:             assembly.ProjectMap,
		PinnedProjectMapToks:         assembly.ProjectMapToks,
		PinnedWorkspaceRules:         assembly.PinnedWorkspaceRules,
		PinnedWorkspaceRulesToks:     assembly.PinnedWorkspaceRulesToks,
		PinnedWorkspaceRuleFiles:     assembly.PinnedWorkspaceRuleFiles,
		PinnedWorkspaceRulesCaptured: assembly.PinnedWorkspaceRulesCaptured,
	}
	var fullText strings.Builder
	var fullThought strings.Builder
	// DBG-F001/002: Ensure any text/thought streamed before cancellation or provider error is preserved in result.
	defer func() {
		result.AssistantText = fullText.String()
		result.ThoughtText = fullThought.String()
	}()
	totalToolBytes := 0
	toolCallsCount := 0
	webCallsCount := 0
	browserCallsCount := 0
	browserScreenshotsCount := 0
	failedSearchEngines := map[search.EngineID]bool{}

	for iteration := 0; iteration <= maxCalls; iteration++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		emitState(session.RunStateStreaming, "응답 생성 중")

		activeTools := tools
		if toolCallsCount >= maxCalls || totalToolBytes >= maxTotalBytes {
			activeTools = nil
		} else if len(tools) > 0 && ((searchEnabled && webCallsCount >= MaxWebToolCallsPerTurn) ||
			(browserEnabled && (browserCallsCount >= MaxBrowserToolCallsPerTurn || browserScreenshotsCount >= MaxBrowserScreenshotsPerTurn))) {
			filtered := make([]llm.ToolDef, 0, len(tools))
			for _, td := range tools {
				if searchEnabled && webCallsCount >= MaxWebToolCallsPerTurn && (td.Name == "web_search" || td.Name == "web_extract") {
					continue
				}
				if browserEnabled && browserCallsCount >= MaxBrowserToolCallsPerTurn && isBrowserToolName(td.Name) {
					continue
				}
				if browserEnabled && browserScreenshotsCount >= MaxBrowserScreenshotsPerTurn && td.Name == "browser_screenshot" {
					continue
				}
				filtered = append(filtered, td)
			}
			activeTools = filtered
		}

		var turnDelta strings.Builder
		var turnThoughtDelta strings.Builder
		chatResp, err := streamWithAdaptiveReasoning(ctx, req, caps, paramMode, &learnedParamMode, &paramMode, sysPrompt, msgs, activeTools, llm.StreamCallbacks{
			OnDelta: func(d string) {
				turnDelta.WriteString(d)
				fullText.WriteString(d)
				if cb.OnDelta != nil {
					cb.OnDelta(d)
				}
			},
			OnThoughtDelta: func(d string) {
				turnThoughtDelta.WriteString(d)
				fullThought.WriteString(d)
				if cb.OnThoughtDelta != nil {
					cb.OnThoughtDelta(d)
				}
			},
		}, &turnDelta, &turnThoughtDelta)
		if turnDelta.Len() == 0 && chatResp.Text != "" {
			fullText.WriteString(chatResp.Text)
			if cb.OnDelta != nil {
				cb.OnDelta(chatResp.Text)
			}
		}
		if turnThoughtDelta.Len() == 0 && chatResp.ThoughtText != "" {
			fullThought.WriteString(chatResp.ThoughtText)
			if cb.OnThoughtDelta != nil {
				cb.OnThoughtDelta(chatResp.ThoughtText)
			}
		}
		result.Usage.InputTokens += chatResp.Usage.InputTokens
		result.Usage.OutputTokens += chatResp.Usage.OutputTokens
		result.Usage.ThoughtTokens += chatResp.Usage.ThoughtTokens
		result.Usage.CachedReadTokens += chatResp.Usage.CachedReadTokens
		result.Usage.CacheWriteTokens += chatResp.Usage.CacheWriteTokens
		result.Usage.TotalTokens += chatResp.Usage.TotalTokens
		if chatResp.Usage.ContextTokens > 0 {
			result.Usage.ContextTokens = chatResp.Usage.ContextTokens
		}
		if err != nil {
			return result, err
		}

		result.FinishReason = chatResp.FinishReason
		result.LearnedReasoningParamMode = learnedParamMode

		if len(chatResp.ToolCalls) == 0 || req.Workspace == nil {
			return result, nil
		}

		var assistantParts []llm.ContentPart
		if chatResp.Text != "" {
			assistantParts = append(assistantParts, llm.ContentPart{Kind: llm.PartText, Text: chatResp.Text})
		}
		msgs = append(msgs, llm.Message{
			Role:             "assistant",
			Parts:            assistantParts,
			ThoughtSignature: chatResp.ThoughtSignature,
			AssistantBlocks:  chatResp.AssistantBlocks,
			ToolCalls:        chatResp.ToolCalls,
		})

		for _, tc := range chatResp.ToolCalls {
			if toolCallsCount >= maxCalls || totalToolBytes >= maxTotalBytes {
				msgs = append(msgs, llm.Message{
					Role: "tool",
					ToolResult: &llm.ToolResult{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: fmt.Sprintf("Tool budget exhausted (max %d calls or %d bytes reached); provide final answer using already gathered facts.", maxCalls, maxTotalBytes),
						IsError: true,
					},
				})
				continue
			}

			if tc.Name == "web_search" || tc.Name == "web_extract" {
				if !searchEnabled {
					msgs = append(msgs, llm.Message{
						Role: "tool",
						ToolResult: &llm.ToolResult{
							CallID:  tc.ID,
							Name:    tc.Name,
							Content: "web search is disabled for this turn",
							IsError: true,
						},
					})
					continue
				}
				if webCallsCount >= MaxWebToolCallsPerTurn {
					msgs = append(msgs, llm.Message{
						Role: "tool",
						ToolResult: &llm.ToolResult{
							CallID:  tc.ID,
							Name:    tc.Name,
							Content: fmt.Sprintf("Web search budget exhausted (max %d web tool calls per turn); answer using already gathered facts.", MaxWebToolCallsPerTurn),
							IsError: true,
						},
					})
					continue
				}

				toolCallsCount++
				webCallsCount++
				emitState(session.RunStateToolReading, fmt.Sprintf("WEB SEARCH · %s", req.SearchCaps.DisplayName))

				output, sRec, isErr := executeSearchTool(ctx, req.SearchRouter, req.SearchConfig, tc, failedSearchEngines)
				output = boundTurnToolOutput(output, &totalToolBytes, maxTotalBytes)

				result.SearchReads = append(result.SearchReads, sRec)
				if cb.OnSearchRead != nil {
					cb.OnSearchRead(sRec)
				}
				msgs = append(msgs, llm.Message{
					Role: "tool",
					ToolResult: &llm.ToolResult{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: output,
						IsError: isErr,
					},
				})
				continue
			}

			if tc.Name == "read_skill" || tc.Name == "read_skill_resource" {
				if !skillsEnabled {
					msgs = append(msgs, llm.Message{
						Role: "tool",
						ToolResult: &llm.ToolResult{
							CallID:  tc.ID,
							Name:    tc.Name,
							Content: "skills are disabled for this turn",
							IsError: true,
						},
					})
					continue
				}
				toolCallsCount++
				output, skRec, isErr := executeSkillReadTool(req.SkillStore, enabledSkillSet, currentToolNames, tc, emitState)
				output = boundTurnToolOutput(output, &totalToolBytes, maxTotalBytes)

				result.SkillReads = append(result.SkillReads, skRec)
				if cb.OnSkillRead != nil {
					cb.OnSkillRead(skRec)
				}
				msgs = append(msgs, llm.Message{
					Role: "tool",
					ToolResult: &llm.ToolResult{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: output,
						IsError: isErr,
					},
				})
				continue
			}

			if tc.Name == "propose_skill_draft" {
				if !skillProposalEnabled {
					msgs = append(msgs, llm.Message{
						Role: "tool",
						ToolResult: &llm.ToolResult{
							CallID:  tc.ID,
							Name:    tc.Name,
							Content: "skill draft proposals are unavailable without a SkillStore",
							IsError: true,
						},
					})
					continue
				}
				toolCallsCount++
				output, draft, isErr := executeProposeSkillDraftTool(tc, emitState)
				output = boundTurnToolOutput(output, &totalToolBytes, maxTotalBytes)
				if draft != nil {
					result.SkillDrafts = append(result.SkillDrafts, *draft)
					if cb.OnSkillDraft != nil {
						cb.OnSkillDraft(*draft)
					}
				}
				msgs = append(msgs, llm.Message{
					Role: "tool",
					ToolResult: &llm.ToolResult{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: output,
						IsError: isErr,
					},
				})
				continue
			}

			if isBrowserToolName(tc.Name) {
				if !browserEnabled {
					bRec := session.BrowserReadRecord{
						ToolName:  tc.Name,
						Mode:      string(browser.ModeOff),
						ErrorCode: browser.CodeBrowserDisabled,
					}
					result.BrowserReads = append(result.BrowserReads, bRec)
					if cb.OnBrowserRead != nil {
						cb.OnBrowserRead(bRec)
					}
					msgs = append(msgs, llm.Message{
						Role: "tool",
						ToolResult: &llm.ToolResult{
							CallID:  tc.ID,
							Name:    tc.Name,
							Content: browser.ErrBrowserDisabled.Error(),
							IsError: true,
						},
					})
					continue
				}
				if browserCallsCount >= MaxBrowserToolCallsPerTurn {
					msgs = append(msgs, llm.Message{
						Role: "tool",
						ToolResult: &llm.ToolResult{
							CallID:  tc.ID,
							Name:    tc.Name,
							Content: fmt.Sprintf("Browser tool budget exhausted (max %d browser tool calls per turn); answer using already gathered facts.", MaxBrowserToolCallsPerTurn),
							IsError: true,
						},
					})
					continue
				}
				if tc.Name == "browser_screenshot" && browserScreenshotsCount >= MaxBrowserScreenshotsPerTurn {
					msgs = append(msgs, llm.Message{
						Role: "tool",
						ToolResult: &llm.ToolResult{
							CallID:  tc.ID,
							Name:    tc.Name,
							Content: fmt.Sprintf("Browser screenshot budget exhausted (max %d screenshots per turn); inspect already captured screenshots or call browser_snapshot.", MaxBrowserScreenshotsPerTurn),
							IsError: true,
						},
					})
					continue
				}

				toolCallsCount++
				browserCallsCount++
				output, extraParts, bRec, isErr := executeBrowserTool(
					ctx,
					req,
					browserMode,
					browserApprovedOrigin,
					caps.SupportsVision,
					result.SearchReads,
					tc,
					&browserScreenshotsCount,
					emitState,
				)
				output = boundTurnToolOutput(output, &totalToolBytes, maxTotalBytes)
				result.BrowserReads = append(result.BrowserReads, bRec)
				if cb.OnBrowserRead != nil {
					cb.OnBrowserRead(bRec)
				}
				msgs = append(msgs, llm.Message{
					Role: "tool",
					ToolResult: &llm.ToolResult{
						CallID:  tc.ID,
						Name:    tc.Name,
						Content: output,
						Parts:   extraParts,
						IsError: isErr,
					},
				})
				continue
			}

			toolCallsCount++
			emitState(session.RunStateToolReading, fmt.Sprintf("도구 실행: %s", tc.Name))
			output, rec, hAct, isErr := executeAdvisorTool(ctx, req.Workspace, req.HandoffStore, allowHandoffWrite, tc)

			output = boundTurnToolOutput(output, &totalToolBytes, maxTotalBytes)

			if rec != nil {
				result.ToolReads = append(result.ToolReads, *rec)
				if cb.OnToolRead != nil {
					cb.OnToolRead(*rec)
				}
			}
			if hAct != nil {
				result.HandoffActions = append(result.HandoffActions, *hAct)
				if cb.OnHandoffAction != nil {
					cb.OnHandoffAction(*hAct)
				}
			}

			msgs = append(msgs, llm.Message{
				Role: "tool",
				ToolResult: &llm.ToolResult{
					CallID:  tc.ID,
					Name:    tc.Name,
					Content: output,
					IsError: isErr,
				},
			})
		}
	}

	result.AssistantText = fullText.String()
	result.ThoughtText = fullThought.String()
	return result, nil
}

func streamWithAdaptiveReasoning(
	ctx context.Context,
	req TurnRequest,
	caps multimodal.EffectiveCapabilities,
	initialMode string,
	learnedOut *string,
	activeModeOut *string,
	sysPrompt string,
	msgs []llm.Message,
	tools []llm.ToolDef,
	cb llm.StreamCallbacks,
	turnDelta *strings.Builder,
	turnThoughtDelta *strings.Builder,
) (llm.ChatResponse, error) {
	reasoningLevel := req.ReasoningLevel
	if !session.IsValidReasoningLevel(reasoningLevel) {
		reasoningLevel = session.ReasoningDefault
	}

	mode := initialMode
	for attempt := 0; attempt < 3; attempt++ {
		chatResp, err := req.Provider.StreamChat(ctx, llm.ChatRequest{
			ModelID:            req.Model.ID,
			SystemPrompt:       sysPrompt,
			Messages:           msgs,
			Tools:              tools,
			MaxOutputTokens:    caps.OutputTokenLimit,
			ReasoningLevel:     reasoningLevel,
			ReasoningParamMode: mode,
			SupportsReasoning:  caps.SupportsReasoning,
			IncludeThoughts:    req.IncludeThoughts,
		}, cb)
		if err == nil {
			*activeModeOut = mode
			return chatResp, nil
		}
		if !errors.Is(err, llm.ErrUnsupportedReasoningParam) || turnDelta.Len() > 0 || turnThoughtDelta.Len() > 0 {
			return chatResp, err
		}

		// Automatic parameter adaptation on HTTP 400 rejection.
		if req.ProviderID == session.ProviderGemini && (mode == "" || mode == "level") {
			mode = "budget"
			*learnedOut = "budget"
			continue
		}
		if mode != "none" {
			mode = "none"
			*learnedOut = "none"
			continue
		}
		return chatResp, err
	}
	return llm.ChatResponse{}, llm.ErrUnsupportedReasoningParam
}

func executeSearchTool(
	ctx context.Context,
	router *search.Router,
	cfg session.SearchConfig,
	tc llm.ToolCall,
	failed map[search.EngineID]bool,
) (string, session.SearchReadRecord, bool) {
	switch tc.Name {
	case "web_search":
		var args struct {
			Query          string   `json:"query"`
			MaxResults     int      `json:"max_results"`
			TimeRange      string   `json:"time_range"`
			IncludeDomains []string `json:"include_domains"`
			ExcludeDomains []string `json:"exclude_domains"`
			Category       string   `json:"category"`
			SearchDepth    string   `json:"search_depth"`
			Vertical       string   `json:"vertical"`
			Country        string   `json:"country"`
			Language       string   `json:"language"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			return "invalid JSON arguments: " + err.Error(), session.SearchReadRecord{
				ToolName:  "web_search",
				EngineID:  cfg.ActiveEngine,
				ErrorCode: search.ErrCodeSearchUpstream,
			}, true
		}
		return router.ExecuteSearch(ctx, cfg, search.SearchRequest{
			Query:          args.Query,
			MaxResults:     args.MaxResults,
			TimeRange:      args.TimeRange,
			IncludeDomains: args.IncludeDomains,
			ExcludeDomains: args.ExcludeDomains,
			Category:       args.Category,
			SearchDepth:    args.SearchDepth,
			Vertical:       args.Vertical,
			Country:        args.Country,
			Language:       args.Language,
		}, failed)

	case "web_extract":
		var args struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			return "invalid JSON arguments: " + err.Error(), session.SearchReadRecord{
				ToolName:  "web_extract",
				EngineID:  cfg.ActiveEngine,
				ErrorCode: search.ErrCodeSearchUpstream,
			}, true
		}
		return router.ExecuteExtract(ctx, cfg, args.URL, failed)

	default:
		return "unsupported web tool", session.SearchReadRecord{ToolName: tc.Name, ErrorCode: search.ErrCodeSearchUpstream}, true
	}
}

func boundTurnToolOutput(output string, totalToolBytes *int, maxTotalBytes int) string {
	remaining := maxTotalBytes - *totalToolBytes
	if len(output) > remaining {
		if remaining <= 0 {
			output = "[truncated by per-turn tool output cap]"
		} else {
			cut, _ := search.TruncateUTF8Bytes(output, remaining)
			output = cut + "\n[truncated by per-turn tool output cap]"
		}
	}
	*totalToolBytes += len(output)
	return output
}

func executeSkillReadTool(
	store *skills.Store,
	enabledSet map[string]bool,
	currentToolNames []string,
	tc llm.ToolCall,
	emitState func(session.ChatRunState, string),
) (string, session.SkillReadRecord, bool) {
	start := time.Now()
	rec := session.SkillReadRecord{ToolName: tc.Name}
	switch tc.Name {
	case "read_skill":
		var args struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			rec.DurationMs = time.Since(start).Milliseconds()
			rec.ErrorCode = skills.ErrSkillInvalid.Error()
			return "invalid JSON arguments: " + err.Error(), rec, true
		}
		name := strings.ToLower(strings.TrimSpace(args.Name))
		rec.SkillName = name
		emitState(session.RunStateToolReading, "SKILL · "+name)

		detail, bytesRead, truncated, err := store.ReadSkillBody(name, enabledSet)
		rec.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			rec.ErrorCode = classifySkillError(err)
			return fmt.Sprintf("read_skill error: %v", err), rec, true
		}
		rec.BytesRead = bytesRead

		var b strings.Builder
		fmt.Fprintf(&b, "[Skill: %s (Read-Only · scripts/ execution disabled, truncated=%v)]\n", detail.Meta.Name, truncated)
		if len(detail.Meta.AllowedTools) > 0 {
			narrowed := skills.IntersectAllowedTools(detail.Meta.AllowedTools, currentToolNames)
			fmt.Fprintf(&b, "[Allowed Read-Only Tools (advisory narrowed intersection; write/shell escalation blocked): %s]\n", strings.Join(narrowed, ", "))
		}
		var availRes []string
		for _, r := range detail.Resources {
			if r.Kind == "reference" || r.Kind == "asset" {
				availRes = append(availRes, r.RelPath)
			}
		}
		if len(availRes) > 0 {
			fmt.Fprintf(&b, "[Available Resources (via read_skill_resource): %s]\n", strings.Join(availRes, ", "))
		}
		if detail.Meta.HasScripts {
			b.WriteString("[Note: skill contains scripts/ which are strictly disabled and non-executable in CodeMentor]\n")
		}
		b.WriteByte('\n')
		b.WriteString(detail.Body)
		return b.String(), rec, false

	case "read_skill_resource":
		var args struct {
			Name    string `json:"name"`
			RelPath string `json:"rel_path"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			rec.DurationMs = time.Since(start).Milliseconds()
			rec.ErrorCode = skills.ErrSkillInvalid.Error()
			return "invalid JSON arguments: " + err.Error(), rec, true
		}
		name := strings.ToLower(strings.TrimSpace(args.Name))
		rec.SkillName = name
		rec.RelPath = strings.TrimSpace(args.RelPath)
		emitState(session.RunStateToolReading, fmt.Sprintf("SKILL · %s/%s", name, rec.RelPath))

		content, bytesRead, truncated, err := store.ReadSkillResource(name, args.RelPath, enabledSet)
		rec.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			rec.ErrorCode = classifySkillError(err)
			return fmt.Sprintf("read_skill_resource error: %v", err), rec, true
		}
		rec.BytesRead = bytesRead
		return fmt.Sprintf("[Skill Resource: %s/%s (truncated=%v)]\n%s", name, rec.RelPath, truncated, content), rec, false

	default:
		rec.DurationMs = time.Since(start).Milliseconds()
		rec.ErrorCode = skills.ErrSkillInvalid.Error()
		return "unsupported skill tool", rec, true
	}
}

func executeProposeSkillDraftTool(
	tc llm.ToolCall,
	emitState func(session.ChatRunState, string),
) (string, *skills.SkillDraft, bool) {
	var args struct {
		Name          string          `json:"name"`
		Description   string          `json:"description"`
		License       string          `json:"license"`
		Compatibility string          `json:"compatibility"`
		AllowedTools  []string        `json:"allowed_tools"`
		Body          string          `json:"body"`
		Resources     json.RawMessage `json:"resources"`
	}
	if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
		return "invalid JSON arguments for propose_skill_draft: " + err.Error(), nil, true
	}
	parsedResources, resErr := parseSkillDraftResources(args.Resources)
	if resErr != nil {
		return "invalid resources argument for propose_skill_draft: " + resErr.Error(), nil, true
	}
	emitState(session.RunStateToolReading, "SKILL DRAFT · "+strings.TrimSpace(args.Name))

	validated := skills.ValidateSkillDraft(skills.SkillDraft{
		Name:          args.Name,
		Description:   args.Description,
		License:       args.License,
		Compatibility: args.Compatibility,
		AllowedTools:  args.AllowedTools,
		Body:          args.Body,
		Resources:     parsedResources,
	})
	if !validated.Valid {
		return fmt.Sprintf("Skill draft presented for user editing with validation warnings (%s). NOT written to disk.", strings.Join(validated.ValidationErrors, "; ")), &validated, false
	}
	return fmt.Sprintf("Skill draft %q passed agentskills.io validation and was presented to the user as an in-chat approval card. NOT written to disk until the user clicks Save.", validated.Name), &validated, false
}

type skillDraftResourceItem struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// parseSkillDraftResources decodes the Gemini-safe array schema ([{path, content}]),
// legacy path->content JSON object maps, or JSON-encoded string wrappers uniformly.
func parseSkillDraftResources(raw json.RawMessage) (map[string]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	return decodeSkillDraftResourcesText(trimmed, 0)
}

func decodeSkillDraftResourcesText(trimmed string, depth int) (map[string]string, error) {
	if depth > 1 {
		return nil, errors.New("expected array of {path, content} objects or path->content object")
	}
	switch trimmed[0] {
	case '[':
		var items []skillDraftResourceItem
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return nil, err
		}
		if len(items) == 0 {
			return nil, nil
		}
		out := make(map[string]string, len(items))
		for i, item := range items {
			p := strings.TrimSpace(item.Path)
			if p == "" {
				return nil, fmt.Errorf("resources[%d].path must not be empty", i)
			}
			out[p] = item.Content
		}
		return out, nil
	case '{':
		var obj map[string]string
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return nil, err
		}
		return obj, nil
	case '"':
		var inner string
		if err := json.Unmarshal([]byte(trimmed), &inner); err != nil {
			return nil, err
		}
		innerTrimmed := strings.TrimSpace(inner)
		if innerTrimmed == "" || innerTrimmed == "null" {
			return nil, nil
		}
		return decodeSkillDraftResourcesText(innerTrimmed, depth+1)
	default:
		return nil, errors.New("expected array of {path, content} objects or path->content object")
	}
}

func classifySkillError(err error) string {
	switch {
	case errors.Is(err, skills.ErrPathEscape):
		return skills.ErrPathEscape.Error()
	case errors.Is(err, skills.ErrSkillExists):
		return skills.ErrSkillExists.Error()
	case errors.Is(err, skills.ErrSkillNotFound):
		return skills.ErrSkillNotFound.Error()
	default:
		return skills.ErrSkillInvalid.Error()
	}
}

func executeAdvisorTool(
	ctx context.Context,
	ws *workspace.Workspace,
	hs *handoff.Store,
	allowHandoffWrite bool,
	tc llm.ToolCall,
) (string, *session.ToolReadRecord, *session.HandoffActionRecord, bool) {
	switch tc.Name {
	case "create_handoff_doc":
		if !allowHandoffWrite {
			return "ERR_HANDOFF_WRITE_NOT_AUTHORIZED: handoff write tools are disabled unless requested by the user in this turn", nil, nil, true
		}
		if hs == nil {
			return "handoff store is not configured", nil, nil, true
		}
		var args struct {
			Slug    string `json:"slug"`
			Title   string `json:"title"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			return "invalid JSON arguments: " + err.Error(), nil, nil, true
		}
		slug := sanitizeHandoffSlug(args.Slug)
		detail, err := createUniqueHandoff(hs, ws.RootPath(), ws.WorkspaceHash(), ws.IsRemote(), slug, args.Title, args.Content)
		if err != nil {
			return fmt.Sprintf("create_handoff_doc error: %v", err), nil, nil, true
		}
		act := &session.HandoffActionRecord{
			Action:   "created",
			DocID:    detail.DocID,
			FileName: detail.FileName,
			RelPath:  detail.RelPath,
			Title:    detail.Title,
		}
		return fmt.Sprintf("Created %s (doc_id=%s)", detail.RelPath, detail.DocID), nil, act, false

	case "update_handoff_doc":
		if !allowHandoffWrite {
			return "ERR_HANDOFF_WRITE_NOT_AUTHORIZED: handoff write tools are disabled unless requested by the user in this turn", nil, nil, true
		}
		if hs == nil {
			return "handoff store is not configured", nil, nil, true
		}
		var args struct {
			DocID   string `json:"doc_id"`
			Title   string `json:"title"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			return "invalid JSON arguments: " + err.Error(), nil, nil, true
		}
		cur, err := hs.ReadForTarget(ws.RootPath(), ws.WorkspaceHash(), args.DocID, ws.IsRemote())
		if err != nil {
			return fmt.Sprintf("update_handoff_doc error: %v", err), nil, nil, true
		}
		detail, err := hs.Update(handoff.UpdateRequest{
			WorkspaceRoot:      ws.RootPath(),
			WorkspaceHash:      ws.WorkspaceHash(),
			IsRemote:           ws.IsRemote(),
			DocID:              args.DocID,
			Title:              args.Title,
			Content:            args.Content,
			ExpectedSHA256:     cur.SHA256,
			ForceAfterConflict: false,
		})
		if err != nil {
			return fmt.Sprintf("update_handoff_doc error: %v", err), nil, nil, true
		}
		act := &session.HandoffActionRecord{
			Action:   "updated",
			DocID:    detail.DocID,
			FileName: detail.FileName,
			RelPath:  detail.RelPath,
			Title:    detail.Title,
		}
		return fmt.Sprintf("Updated %s (doc_id=%s)", detail.RelPath, detail.DocID), nil, act, false

	default:
		out, rec, isErr := executeReadOnlyTool(ctx, ws, tc)
		return out, &rec, nil, isErr
	}
}

func createUniqueHandoff(hs *handoff.Store, rootPath, wsHash string, isRemote bool, baseSlug, title, content string) (handoff.HandoffDocDetail, error) {
	detail, err := hs.Create(handoff.CreateRequest{
		WorkspaceRoot: rootPath,
		WorkspaceHash: wsHash,
		IsRemote:      isRemote,
		Slug:          baseSlug,
		Title:         title,
		Content:       content,
	})
	if !errors.Is(err, handoff.ErrHandoffExists) {
		return detail, err
	}
	for n := 2; n <= 9; n++ {
		suffixed := baseSlug
		suffix := fmt.Sprintf("-%d", n)
		if len(suffixed)+len(suffix) > 49 {
			suffixed = suffixed[:49-len(suffix)]
		}
		suffixed += suffix
		detail, err = hs.Create(handoff.CreateRequest{
			WorkspaceRoot: rootPath,
			WorkspaceHash: wsHash,
			IsRemote:      isRemote,
			Slug:          suffixed,
			Title:         title,
			Content:       content,
		})
		if !errors.Is(err, handoff.ErrHandoffExists) {
			return detail, err
		}
	}
	return handoff.HandoffDocDetail{}, handoff.ErrHandoffExists
}

func sanitizeHandoffSlug(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevDash := false
	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '_' || r == '-' || r == ' ':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
		if b.Len() >= 48 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-_")
	if len(slug) < 2 {
		return "handoff-note"
	}
	if slug[0] == '-' || slug[0] == '_' {
		slug = "h" + slug
	}
	return slug
}

func executeReadOnlyTool(ctx context.Context, ws *workspace.Workspace, tc llm.ToolCall) (string, session.ToolReadRecord, bool) {
	start := time.Now()
	rec := session.ToolReadRecord{ToolName: tc.Name}

	switch tc.Name {
	case "list_dir":
		var args struct {
			Path     string `json:"path"`
			MaxDepth int    `json:"max_depth"`
		}
		_ = json.Unmarshal([]byte(tc.ArgsJSON), &args)
		depth := args.MaxDepth
		if depth <= 0 || depth > 4 {
			depth = 2
		}
		prefix := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(args.Path), `\`, `/`), "./")
		if prefix == "." {
			prefix = ""
		}
		rec.RelPath = prefix
		if rec.RelPath == "" {
			rec.RelPath = "."
		}

		tree := ws.GetWorkspaceEntriesFlat(prefix, depth, 200)
		var b strings.Builder
		for _, e := range tree {
			switch e.Kind {
			case session.KindImage, session.KindPDF, session.KindAudio, session.KindVideo,
				session.KindOfficeDocx, session.KindOfficeXlsx, session.KindOfficePptx, session.KindOfficeHwpx, session.KindNotebookIpynb:
				fmt.Fprintf(&b, "%s (%s, %dB) [MEDIA/DOC: attach explicitly by user to inspect]\n", e.RelPath, e.Kind, e.SizeBytes)
			default:
				fmt.Fprintf(&b, "%s (%s, %dB)\n", e.RelPath, e.Kind, e.SizeBytes)
			}
		}
		if b.Len() == 0 {
			b.WriteString("(no matching entries)\n")
		}
		out := b.String()
		rec.BytesRead = len(out)
		rec.DurationMs = time.Since(start).Milliseconds()
		return out, rec, false

	case "read_file":
		var args struct {
			Path      string `json:"path"`
			StartLine int    `json:"start_line"`
			EndLine   int    `json:"end_line"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			rec.DurationMs = time.Since(start).Milliseconds()
			return "invalid JSON arguments: " + err.Error(), rec, true
		}
		rec.RelPath = args.Path
		res, err := ws.ReadFileLines(args.Path, args.StartLine, args.EndLine)
		if err != nil {
			rec.DurationMs = time.Since(start).Milliseconds()
			return fmt.Sprintf("read_file error: %v", err), rec, true
		}
		rec.RelPath = res.RelPath
		rec.LineRange = fmt.Sprintf("L%d-L%d", res.StartLine, res.EndLine)
		rec.BytesRead = res.BytesRead
		rec.DurationMs = time.Since(start).Milliseconds()
		totalLabel := fmt.Sprintf("total=%d", res.TotalLines)
		if !res.TotalLinesKnown && res.TotalLines > 0 {
			totalLabel = fmt.Sprintf("total>=%d", res.TotalLines)
		}
		header := fmt.Sprintf("[File: %s %s (%s, truncated=%v)]\n", res.RelPath, rec.LineRange, totalLabel, res.Truncated)
		return header + res.Content, rec, false

	case "search_text":
		var args struct {
			Query        string `json:"query"`
			GlobFilter   string `json:"glob_filter"`
			Regex        bool   `json:"regex"`
			PathPrefix   string `json:"path_prefix"`
			ContextLines int    `json:"context_lines"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			rec.DurationMs = time.Since(start).Milliseconds()
			return "invalid JSON arguments: " + err.Error(), rec, true
		}
		if args.PathPrefix != "" {
			rec.RelPath = args.PathPrefix
		} else {
			rec.RelPath = args.GlobFilter
		}
		if rec.RelPath == "" {
			rec.RelPath = "*"
		}
		sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		matches, truncated, err := ws.SearchTextWithOptions(sctx, workspace.SearchTextOptions{
			Query:        args.Query,
			GlobFilter:   args.GlobFilter,
			Regex:        args.Regex,
			PathPrefix:   args.PathPrefix,
			ContextLines: args.ContextLines,
		})
		if err != nil {
			rec.DurationMs = time.Since(start).Milliseconds()
			return fmt.Sprintf("search_text error: %v", err), rec, true
		}
		var b strings.Builder
		for idx, m := range matches {
			if len(m.ContextBefore) > 0 || len(m.ContextAfter) > 0 {
				if idx > 0 {
					b.WriteString("--\n")
				}
				for bi, bl := range m.ContextBefore {
					fmt.Fprintf(&b, "%s:%d- %s\n", m.RelPath, m.LineNumber-len(m.ContextBefore)+bi, bl)
				}
				fmt.Fprintf(&b, "%s:%d: %s\n", m.RelPath, m.LineNumber, m.Snippet)
				for ai, al := range m.ContextAfter {
					fmt.Fprintf(&b, "%s:%d+ %s\n", m.RelPath, m.LineNumber+1+ai, al)
				}
			} else {
				fmt.Fprintf(&b, "%s:%d: %s\n", m.RelPath, m.LineNumber, m.Snippet)
			}
		}
		if truncated {
			b.WriteString("[results truncated at 50 matches]\n")
		}
		if len(matches) == 0 {
			b.WriteString("(no matches)\n")
		}
		out := b.String()
		rec.BytesRead = len(out)
		rec.DurationMs = time.Since(start).Milliseconds()
		return out, rec, false

	default:
		rec.DurationMs = time.Since(start).Milliseconds()
		return fmt.Sprintf("unknown or disallowed tool %q", tc.Name), rec, true
	}
}

func isBrowserToolName(name string) bool {
	switch name {
	case "browser_open", "browser_snapshot", "browser_screenshot", "browser_console_network", "browser_interact":
		return true
	default:
		return false
	}
}

func executeBrowserTool(
	ctx context.Context,
	req TurnRequest,
	mode browser.BrowserMode,
	approvedOrigin string,
	supportsVision bool,
	searchReads []session.SearchReadRecord,
	tc llm.ToolCall,
	screenshotsCount *int,
	emitState func(session.ChatRunState, string),
) (string, []llm.ContentPart, session.BrowserReadRecord, bool) {
	start := time.Now()
	rec := session.BrowserReadRecord{
		ToolName: tc.Name,
		Mode:     string(mode),
	}
	originHint := approvedOrigin
	if st := req.Browser.Status(); st.CurrentURL != "" {
		if k := browser.OriginKey(st.CurrentURL); k != "" {
			originHint = k
		}
		rec.URL = st.CurrentURL
	}

	switch tc.Name {
	case "browser_open":
		var args struct {
			URL      string                 `json:"url"`
			Viewport browser.ViewportPreset `json:"viewport"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			rec.DurationMs = time.Since(start).Milliseconds()
			rec.ErrorCode = browser.ClassifyErrorCode(err)
			return "invalid JSON arguments: " + err.Error(), nil, rec, true
		}
		rec.Action = "open"
		rec.URL = secret.Sanitize(strings.TrimSpace(args.URL))
		rec.Viewport = string(args.Viewport)
		emitState(session.RunStateToolReading, fmt.Sprintf("BROWSER · open %s", rec.URL))

		if mode == browser.ModeExternalWeb {
			grounded := ExtractGroundedHTTPSOrigins(req.History, req.UserPrompt, searchReads)
			if err := ValidateModeAGroundedURL(args.URL, req.BrowserConfig.AllowArbitraryPublicHttps, grounded); err != nil {
				rec.DurationMs = time.Since(start).Milliseconds()
				rec.ErrorCode = browser.ClassifyErrorCode(err)
				return "browser_open error: " + secret.Sanitize(err.Error()), nil, rec, true
			}
		}

		res, err := req.Browser.Open(ctx, args.URL, args.Viewport)
		rec.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			rec.ErrorCode = browser.ClassifyErrorCode(err)
			return "browser_open error: " + secret.Sanitize(err.Error()), nil, rec, true
		}
		rec.URL = secret.Sanitize(res.URL)
		rec.Viewport = string(res.Viewport)
		rec.StatusCode = res.StatusCode
		rec.ConsoleErrs = res.ConsoleErrs
		rec.NetworkErrs = res.NetworkErrs
		wrapped := WrapUntrustedBrowserOutput(mode, browser.OriginKey(rec.URL), res.Summary)
		rec.BytesRead = len(wrapped)
		return wrapped, nil, rec, false

	case "browser_snapshot":
		rec.Action = "snapshot"
		emitState(session.RunStateToolReading, "BROWSER · snapshot")
		res, err := req.Browser.Snapshot(ctx)
		rec.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			rec.ErrorCode = browser.ClassifyErrorCode(err)
			return "browser_snapshot error: " + secret.Sanitize(err.Error()), nil, rec, true
		}
		rec.URL = secret.Sanitize(res.URL)
		rec.Viewport = string(res.Viewport)
		rec.ConsoleErrs = res.ConsoleErrs
		rec.NetworkErrs = res.NetworkErrs
		wrapped := WrapUntrustedBrowserOutput(mode, browser.OriginKey(rec.URL), res.Text)
		rec.BytesRead = len(wrapped)
		return wrapped, nil, rec, false

	case "browser_screenshot":
		var args struct {
			Viewport browser.ViewportPreset `json:"viewport"`
		}
		if strings.TrimSpace(tc.ArgsJSON) != "" {
			if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
				rec.DurationMs = time.Since(start).Milliseconds()
				rec.ErrorCode = browser.ClassifyErrorCode(err)
				return "invalid JSON arguments: " + err.Error(), nil, rec, true
			}
		}
		if !supportsVision {
			rec.Action = "vision_skipped"
			rec.DurationMs = time.Since(start).Milliseconds()
			msg := WrapUntrustedBrowserOutput(mode, originHint,
				"Vision is disabled on this model profile; viewport screenshot image attachment skipped (0 bytes attached). Use browser_snapshot and browser_console_network instead.")
			rec.BytesRead = len(msg)
			return msg, nil, rec, false
		}

		*screenshotsCount++
		rec.Action = "screenshot"
		rec.Viewport = string(args.Viewport)
		emitState(session.RunStateToolReading, "BROWSER · screenshot")

		shot, err := req.Browser.Screenshot(ctx, args.Viewport)
		rec.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			rec.ErrorCode = browser.ClassifyErrorCode(err)
			return "browser_screenshot error: " + secret.Sanitize(err.Error()), nil, rec, true
		}
		safeShotURL := secret.Sanitize(shot.URL)
		rec.URL = safeShotURL
		rec.Viewport = string(shot.Viewport)
		rec.Width = shot.Width
		rec.Height = shot.Height
		rec.CaptureID = shot.CaptureID
		rec.MimeType = shot.MimeType
		rec.BytesRead = shot.SizeBytes

		meta := fmt.Sprintf("Captured viewport screenshot %s (%dx%d, %s, %d bytes, capture_id=%s). Attached visual image part for inspection.",
			shot.Viewport, shot.Width, shot.Height, shot.MimeType, shot.SizeBytes, shot.CaptureID)
		wrapped := WrapUntrustedBrowserOutput(mode, browser.OriginKey(safeShotURL), meta)
		parts := []llm.ContentPart{
			{
				Kind:          llm.PartInlineBinary,
				MimeType:      shot.MimeType,
				Data:          shot.Data,
				SourceRelPath: safeShotURL,
			},
		}
		return wrapped, parts, rec, false

	case "browser_console_network":
		rec.Action = "console_network"
		emitState(session.RunStateToolReading, "BROWSER · console & network")
		res, err := req.Browser.ConsoleAndNetwork(ctx)
		rec.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			rec.ErrorCode = browser.ClassifyErrorCode(err)
			return "browser_console_network error: " + secret.Sanitize(err.Error()), nil, rec, true
		}
		rec.URL = secret.Sanitize(res.URL)
		rec.ConsoleErrs = res.ConsoleErrs
		rec.NetworkErrs = res.NetworkErrs + res.BlockedCount
		wrapped := WrapUntrustedBrowserOutput(mode, browser.OriginKey(rec.URL), res.Text)
		rec.BytesRead = len(wrapped)
		return wrapped, nil, rec, false

	case "browser_interact":
		var args struct {
			Action    browser.InteractAction `json:"action"`
			Direction string                 `json:"direction"`
			Preset    browser.ViewportPreset `json:"preset"`
			TargetID  string                 `json:"target_id"`
		}
		if err := json.Unmarshal([]byte(tc.ArgsJSON), &args); err != nil {
			rec.DurationMs = time.Since(start).Milliseconds()
			rec.ErrorCode = browser.ClassifyErrorCode(err)
			return "invalid JSON arguments: " + err.Error(), nil, rec, true
		}
		rec.Action = string(args.Action)
		emitState(session.RunStateToolReading, fmt.Sprintf("BROWSER · interact (%s)", args.Action))
		res, err := req.Browser.Interact(ctx, browser.InteractRequest{
			Action:    args.Action,
			Direction: args.Direction,
			Preset:    args.Preset,
			TargetID:  args.TargetID,
		})
		rec.DurationMs = time.Since(start).Milliseconds()
		if err != nil {
			rec.ErrorCode = browser.ClassifyErrorCode(err)
			return "browser_interact error: " + secret.Sanitize(err.Error()), nil, rec, true
		}
		rec.URL = secret.Sanitize(res.URL)
		rec.Viewport = string(res.Viewport)
		rec.ConsoleErrs = res.ConsoleErrs
		rec.NetworkErrs = res.NetworkErrs
		wrapped := WrapUntrustedBrowserOutput(mode, browser.OriginKey(res.URL), res.Summary)
		rec.BytesRead = len(wrapped)
		return wrapped, nil, rec, false

	default:
		rec.DurationMs = time.Since(start).Milliseconds()
		rec.ErrorCode = "ERR_BROWSER_INTERNAL"
		return fmt.Sprintf("unsupported browser tool %q", tc.Name), nil, rec, true
	}
}
