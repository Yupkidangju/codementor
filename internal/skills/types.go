package skills

import "errors"

const (
	SkillFileName               = "SKILL.md"
	MaxSkillFileBytes           = 64 * 1024 // 64 KiB per SKILL.md or resource file
	MaxSkillReadBytes           = 32 * 1024 // 32 KiB per read_skill / read_skill_resource return
	MaxCatalogBytes             = 8 * 1024  // 8 KiB Layer 6 discovery catalog cap
	MaxAuthorSourceBytes        = 24 * 1024 // 24 KiB cap when drafting from an assistant message
	RecommendedMaxEnabledSkills = 20
)

var (
	ErrSkillInvalid  = errors.New("ERR_SKILL_INVALID")
	ErrSkillExists   = errors.New("ERR_SKILL_EXISTS")
	ErrSkillNotFound = errors.New("ERR_SKILL_NOT_FOUND")
	ErrPathEscape    = errors.New("ERR_PATH_ESCAPE")
)

// SkillResourceMeta describes a single file under references/, assets/, or read-only scripts/.
type SkillResourceMeta struct {
	RelPath   string `json:"relPath"`
	Kind      string `json:"kind"` // "reference" | "asset" | "script_readonly"
	SizeBytes int64  `json:"sizeBytes"`
}

// SkillMeta summarizes one SKILL.md entry under %LOCALAPPDATA%\CodeMentor\skills\.
type SkillMeta struct {
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	License         string            `json:"license,omitempty"`
	Compatibility   string            `json:"compatibility,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	AllowedTools    []string          `json:"allowedTools,omitempty"`
	Enabled         bool              `json:"enabled"`
	HasScripts      bool              `json:"hasScripts"`
	Valid           bool              `json:"valid"`
	ValidationError string            `json:"validationError,omitempty"`
	ResourceCount   int               `json:"resourceCount"`
	UpdatedAt       string            `json:"updatedAt,omitempty"`
}

// SkillDetail returns full validated Markdown, parsed body, and resource listing for a skill.
type SkillDetail struct {
	Meta        SkillMeta           `json:"meta"`
	Body        string              `json:"body"`
	RawMarkdown string              `json:"rawMarkdown"`
	Resources   []SkillResourceMeta `json:"resources"`
}

// SkillDraft holds an in-memory validated skill candidate before explicit user save approval.
type SkillDraft struct {
	Name                string            `json:"name"`
	Description         string            `json:"description"`
	License             string            `json:"license,omitempty"`
	Compatibility       string            `json:"compatibility,omitempty"`
	Metadata            map[string]string `json:"metadata,omitempty"`
	AllowedTools        []string          `json:"allowedTools,omitempty"`
	Body                string            `json:"body"`
	Resources           map[string]string `json:"resources,omitempty"`
	DeleteResources     []string          `json:"deleteResources,omitempty"`
	ReplaceAllResources bool              `json:"replaceAllResources,omitempty"`
	RawMarkdown         string            `json:"rawMarkdown"`
	Valid               bool              `json:"valid"`
	ValidationErrors    []string          `json:"validationErrors,omitempty"`
}

// SkillCatalogResult represents Stage 1 discovery text injected into system prompt Layer 6.
type SkillCatalogResult struct {
	Text               string `json:"text"`
	IncludedCount      int    `json:"includedCount"`
	TotalEnabled       int    `json:"totalEnabled"`
	ByteLength         int    `json:"byteLength"`
	Truncated          bool   `json:"truncated"`
	ExceedsRecommended bool   `json:"exceedsRecommended"`
}
