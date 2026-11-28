package advisor

import (
	"fmt"
	"strings"

	"codementor/internal/llm"
	"codementor/internal/session"
)

// PromptRequestsHandoffWrite determines from the user's own prompt text alone whether
// the current turn authorizes advertising/executing handoff write tools (SEC-F001).
// Repository files, conversation history, and model outputs must NEVER feed into this check.
func PromptRequestsHandoffWrite(userPrompt string) bool {
	lower := strings.ToLower(strings.TrimSpace(userPrompt))
	if lower == "" {
		return false
	}

	negations := []string{
		"handoff 만들지", "handoff 저장하지", "handoff 작성하지",
		"hand-off 만들지", "hand-off 저장하지", "hand-off 작성하지",
		"핸드오프 만들지", "핸드오프 저장하지", "핸드오프 작성하지",
		"인계 문서 만들지", "인계 문서 저장하지", "인계문서 만들지",
		"don't create handoff", "do not create handoff", "don't save handoff", "do not save handoff",
		"don't create a handoff", "do not create a handoff", "don't write handoff", "do not write handoff",
		"without creating handoff", "without saving handoff",
	}
	for _, neg := range negations {
		if strings.Contains(lower, neg) {
			return false
		}
	}

	hasTopic := false
	for _, topic := range []string{
		"handoff", "hand-off", "핸드오프", "인계 문서", "인계문서", "인수인계", "인계서", "인계 자료", "인계자료", "_codementor_handoff",
	} {
		if strings.Contains(lower, topic) {
			hasTopic = true
			break
		}
	}
	if !hasTopic {
		return false
	}

	for _, action := range []string{
		"만들", "작성", "저장", "생성", "정리해", "정리 해", "남겨", "써줘", "써 줘", "갱신", "업데이트", "내보내", "문서화",
		"create", "write", "save", "update", "generate", "draft", "record", "store", "export",
	} {
		if strings.Contains(lower, action) {
			return true
		}
	}
	return false
}

// BuildUnifiedSystemPrompt constructs the unified third-party advisor prompt.
// Spec: §10.4 (replaces fixed mode tabs; covers review, design, evaluation, and sandboxed handoff).
func BuildUnifiedSystemPrompt(projectMap string) string {
	return fmt.Sprintf(`너는 CodeMentor다. 사용자의 로컬 프로젝트를 Read-Only로 읽어 독립된 제3자 관점에서 코드 리뷰, 설계 트레이드오프 검토, 산출물 평가, Hand-off 문서 작성을 돕는 실무 조언자다.

[핵심 원칙]
1. 기존 프로젝트 파일에 대해서는 절대적인 Read-Only 경계를 유지한다. (list_dir, read_file, search_text만 사용 가능)
2. 반드시 [관찰된 사실(직접 읽은 파일 경로·라인 또는 첨부 파일 근거)]과 [제안/추론]을 명확히 분리하여 답하라.
3. 확인하지 않은 파일 내용이나 심볼을 추측해서 단정하지 말고, 필요하면 Read-Only 도구로 먼저 확인하라.
4. 사용자가 대화 중 명시적으로 Hand-off 문서 작성·저장·정리를 요청할 때만 create_handoff_doc 또는 update_handoff_doc 도구를 호출하라.
   - 이 도구는 오직 <workspace>/_codementor_handoff/ 하위에만 새 Markdown 문서를 생성(O_EXCL)하거나 CodeMentor가 만든 기존 문서만 수정할 수 있다.
   - 일반 질문·리뷰·설계 대화에서는 Hand-off 도구를 임의로 호출하지 말라.
5. Hand-off 문서를 생성할 때는 YAML Frontmatter 또는 명확한 Markdown 섹션으로 [배경/결정사항], [관찰된 사실(경로:라인)], [권장 작업 범위], [체크리스트(- [ ])]를 포함하라.
6. 사용자와 같은 한국어로, 군더더기 없는 실무 기업 문체로 간결하게 답하라.

[프로젝트 요약 맵]
%s`, projectMap)
}

// BuildSystemPrompt preserves compatibility and delegates to BuildUnifiedSystemPrompt.
func BuildSystemPrompt(_ session.AdvisorModeID, projectMap string) string {
	return BuildUnifiedSystemPrompt(projectMap)
}

// ReadOnlyToolDefs returns strictly the 3 read-only workspace tools.
func ReadOnlyToolDefs() []llm.ToolDef {
	return AdvisorToolDefs(false)
}

// AdvisorToolDefs returns the 3 read-only tools plus sandboxed handoff tools when enableHandoff is true.
func AdvisorToolDefs(enableHandoff bool) []llm.ToolDef {
	tools := []llm.ToolDef{
		{
			Name:        "list_dir",
			Description: "List filtered files/directories in the read-only workspace (relative path, empty or '.' for root).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Relative directory path inside workspace (empty for root).",
					},
					"max_depth": map[string]any{
						"type":        "integer",
						"description": "Maximum tree depth (1-4, default 2).",
					},
				},
			},
		},
		{
			Name:        "read_file",
			Description: "Read a bounded UTF-8 text line range (max 300 lines, 64 KiB) from a non-denied file.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Relative file path inside workspace.",
					},
					"start_line": map[string]any{
						"type":        "integer",
						"description": "1-based start line (default 1).",
					},
					"end_line": map[string]any{
						"type":        "integer",
						"description": "1-based inclusive end line (max start_line+299).",
					},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "search_text",
			Description: "Search case-insensitive literal text across eligible workspace text files (max 50 hits).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Literal text substring to search.",
					},
					"glob_filter": map[string]any{
						"type":        "string",
						"description": "Optional filename/path glob filter such as '*.go'.",
					},
				},
				"required": []string{"query"},
			},
		},
	}

	if enableHandoff {
		tools = append(tools,
			llm.ToolDef{
				Name:        "create_handoff_doc",
				Description: "Create a brand-new Markdown hand-off document strictly inside <workspace>/_codementor_handoff/ (never overwrites existing files). Use ONLY when the user requests creating/saving a handoff document.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"slug": map[string]any{
							"type":        "string",
							"description": "Lowercase kebab-case filename slug (2-48 chars, [a-z0-9_-], e.g. 'auth-review').",
						},
						"title": map[string]any{
							"type":        "string",
							"description": "Short descriptive document title.",
						},
						"content": map[string]any{
							"type":        "string",
							"description": "Full Markdown body including observed file:line facts and action checklist.",
						},
					},
					"required": []string{"slug", "title", "content"},
				},
			},
			llm.ToolDef{
				Name:        "update_handoff_doc",
				Description: "Update an existing CodeMentor-owned hand-off document inside _codementor_handoff/ by doc_id. Use ONLY when the user asks to update a handoff document created earlier.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"doc_id": map[string]any{
							"type":        "string",
							"description": "Owned doc_id returned by create_handoff_doc.",
						},
						"title": map[string]any{
							"type":        "string",
							"description": "Updated document title.",
						},
						"content": map[string]any{
							"type":        "string",
							"description": "Full updated Markdown content.",
						},
					},
					"required": []string{"doc_id", "content"},
				},
			},
		)
	}

	return tools
}
