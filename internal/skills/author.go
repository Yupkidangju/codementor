package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"codementor/internal/llm"
	"codementor/internal/session"
)

const authorSystemPrompt = `너는 CodeMentor의 agentskills.io 표준 SKILL.md 설계자다.
사용자의 요청을 바탕으로 재사용 가능하고 검증을 통과하는 표준 SKILL.md 초안을 JSON 객체 하나만으로 출력하라.

[agentskills.io & CodeMentor 보안 규격]
1. name: 1~64자 소문자 영숫자 및 하이픈 케밥케이스(^[a-z0-9]+(?:-[a-z0-9]+)*$, 연속 '--' 또는 앞뒤 '-' 금지).
2. description: 언제/왜 이 스킬을 사용할지 포함한 명확한 설명 (공백 제외 1~1024자).
3. license / compatibility(<=500자): 선택 필드.
4. allowed_tools: CodeMentor의 Read-Only/검색/스킬 도구만 배열로 허용 가능 ("list_dir", "read_file", "search_text", "web_search", "web_extract", "read_skill", "read_skill_resource").
   - 절대 "create_handoff_doc", "update_handoff_doc", 셸 실행, 파일 수정 도구를 포함하지 말라.
   - CodeMentor는 scripts/ 실행을 지원하지 않는다.
5. body: 실무적이고 구체적인 Markdown 지침 본문. 필요 시 CodeMentor 내장 오프라인 렌더러(GFM 표, mermaid, chart JSON, KaTeX) 활용 지침을 포함할 수 있다.
6. resources: 필요 시 "references/<file>.md" 또는 "assets/<file>.txt" 키-값(UTF-8 텍스트)으로 작성. "scripts/" 키는 금지.

반드시 설명 문장 없이 아래 JSON 스키마만 단독으로 출력하라:
{
  "name": "kebab-case-name",
  "description": "간결한 적용 조건과 목적 설명",
  "license": "MIT",
  "compatibility": "CodeMentor Read-Only",
  "allowed_tools": ["list_dir", "read_file", "search_text"],
  "body": "# Skill Title\n\n## 절차\n1. ...",
  "resources": {}
}`

type rawDraftJSON struct {
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	AllowedTools  []string          `json:"allowed_tools,omitempty"`
	AllowedAlt    []string          `json:"allowedTools,omitempty"`
	Body          string            `json:"body"`
	Resources     map[string]string `json:"resources,omitempty"`
}

// GenerateDraft asks the active LLM provider to draft a new SKILL.md without writing anything to disk.
func GenerateDraft(
	ctx context.Context,
	prov llm.Provider,
	model session.ModelSpec,
	prompt string,
	projectMap string,
) (SkillDraft, error) {
	if prov == nil {
		return SkillDraft{}, errors.New("LLM provider is not configured")
	}
	cleanPrompt := strings.TrimSpace(prompt)
	if cleanPrompt == "" {
		return SkillDraft{}, errors.New("스킬 생성 설명을 입력하세요")
	}

	var ub strings.Builder
	ub.WriteString("[사용자 스킬 생성 요청]\n")
	ub.WriteString(cleanPrompt)
	if strings.TrimSpace(projectMap) != "" {
		trimmedMap, _ := TruncateUTF8Bytes(strings.TrimSpace(projectMap), 8*1024)
		ub.WriteString("\n\n[참고 프로젝트 요약 맵 (소스 원문 미포함 · 도메인 참고용)]\n")
		ub.WriteString(trimmedMap)
	}
	return callDraftLLM(ctx, prov, model, ub.String())
}

// RefineDraft asks the active LLM provider to revise an existing draft according to instruction without writing to disk.
func RefineDraft(
	ctx context.Context,
	prov llm.Provider,
	model session.ModelSpec,
	current SkillDraft,
	instruction string,
) (SkillDraft, error) {
	if prov == nil {
		return SkillDraft{}, errors.New("LLM provider is not configured")
	}
	cleanInst := strings.TrimSpace(instruction)
	if cleanInst == "" {
		return SkillDraft{}, errors.New("수정 요청 내용을 입력하세요")
	}

	curValid := ValidateSkillDraft(current)
	var ub strings.Builder
	ub.WriteString("[현재 SKILL.md 초안]\n")
	ub.WriteString(curValid.RawMarkdown)
	ub.WriteString("\n\n[사용자 수정 요청]\n")
	ub.WriteString(cleanInst)
	refined, err := callDraftLLM(ctx, prov, model, ub.String())
	if err != nil {
		return SkillDraft{}, err
	}
	// Preserve untouched existing/in-memory resources during AI refinement (A15-DBG-001).
	if len(curValid.Resources) > 0 {
		mergedRes := make(map[string]string, len(curValid.Resources)+len(refined.Resources))
		for k, v := range curValid.Resources {
			mergedRes[k] = v
		}
		for k, v := range refined.Resources {
			mergedRes[k] = v
		}
		refined.Resources = mergedRes
	}
	if len(curValid.DeleteResources) > 0 {
		refined.DeleteResources = append([]string(nil), curValid.DeleteResources...)
	}
	refined.ReplaceAllResources = curValid.ReplaceAllResources
	return ValidateSkillDraft(refined), nil
}

// DraftFromMessage extracts a reusable SKILL.md draft from an assistant chat message without writing to disk.
func DraftFromMessage(
	ctx context.Context,
	prov llm.Provider,
	model session.ModelSpec,
	messageContent string,
) (SkillDraft, error) {
	if prov == nil {
		return SkillDraft{}, errors.New("LLM provider is not configured")
	}
	cleanMsg := strings.TrimSpace(messageContent)
	if cleanMsg == "" {
		return SkillDraft{}, errors.New("변환할 조언자 응답 내용이 비어 있습니다")
	}
	clipped, _ := TruncateUTF8Bytes(cleanMsg, MaxAuthorSourceBytes)
	var ub strings.Builder
	ub.WriteString("아래 AI 조언자 응답에 담긴 분석 절차·기준·출력 형식을 일반화하여 재사용 가능한 표준 SKILL.md 초안으로 추출하라.\n\n[참고 응답]\n")
	ub.WriteString(clipped)
	return callDraftLLM(ctx, prov, model, ub.String())
}

func callDraftLLM(ctx context.Context, prov llm.Provider, model session.ModelSpec, userText string) (SkillDraft, error) {
	maxOut := model.OutputTokenLimit
	if maxOut <= 0 || maxOut > 4096 {
		maxOut = 4096
	}
	resp, err := prov.StreamChat(ctx, llm.ChatRequest{
		ModelID:        model.ID,
		SystemPrompt:   authorSystemPrompt,
		Messages:       []llm.Message{{Role: "user", Parts: []llm.ContentPart{{Kind: llm.PartText, Text: userText}}}},
		MaxOutputTokens: maxOut,
		ReasoningLevel: session.ReasoningDefault,
	}, llm.StreamCallbacks{})
	if err != nil {
		return SkillDraft{}, fmt.Errorf("AI 스킬 초안 생성 실패: %w", err)
	}
	return ParseDraftJSONResponse(resp.Text)
}

// ParseDraftJSONResponse extracts a JSON skill draft (stripping optional markdown fences) and validates it in memory.
func ParseDraftJSONResponse(rawText string) (SkillDraft, error) {
	jsonStr, ok := extractJSONObject(rawText)
	if !ok {
		return SkillDraft{}, fmt.Errorf("%w: 모델 응답에서 유효한 JSON 객체를 찾을 수 없습니다", ErrSkillInvalid)
	}
	var raw rawDraftJSON
	if err := json.Unmarshal([]byte(jsonStr), &raw); err != nil {
		return SkillDraft{}, fmt.Errorf("%w: 스킬 초안 JSON 파싱 실패: %v", ErrSkillInvalid, err)
	}
	tools := raw.AllowedTools
	if len(tools) == 0 && len(raw.AllowedAlt) > 0 {
		tools = raw.AllowedAlt
	}
	draft := ValidateSkillDraft(SkillDraft{
		Name:          raw.Name,
		Description:   raw.Description,
		License:       raw.License,
		Compatibility: raw.Compatibility,
		Metadata:      raw.Metadata,
		AllowedTools:  tools,
		Body:          raw.Body,
		Resources:     raw.Resources,
	})
	return draft, nil
}

func extractJSONObject(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	// Strip optional markdown code fences cleanly.
	if strings.HasPrefix(trimmed, "```") {
		if nl := strings.IndexByte(trimmed, '\n'); nl >= 0 {
			trimmed = trimmed[nl+1:]
		}
		if end := strings.LastIndex(trimmed, "```"); end >= 0 {
			trimmed = trimmed[:end]
		}
		trimmed = strings.TrimSpace(trimmed)
	}
	start := strings.IndexByte(trimmed, '{')
	if start < 0 {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(trimmed); i++ {
		c := trimmed[i]
		if escaped {
			escaped = false
			continue
		}
		if inString {
			if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return trimmed[start : i+1], true
			}
		}
	}
	return "", false
}
