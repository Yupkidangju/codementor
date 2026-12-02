package skills

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

var (
	skillNameRegex = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

	// Hard Read-Only ceiling for allowed-tools intersection (Capabilities by Absence + SEC-F001).
	readOnlyToolCeiling = map[string]bool{
		"list_dir":            true,
		"read_file":           true,
		"search_text":         true,
		"web_search":          true,
		"web_extract":         true,
		"read_skill":          true,
		"read_skill_resource": true,
	}
)

// stringOrList supports both agentskills.io space-delimited allowed-tools and YAML arrays.
type stringOrList []string

func (s *stringOrList) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		var raw string
		if err := value.Decode(&raw); err != nil {
			return err
		}
		*s = splitToolTokens(raw)
		return nil
	case yaml.SequenceNode:
		var arr []string
		if err := value.Decode(&arr); err != nil {
			return err
		}
		var out []string
		for _, item := range arr {
			out = append(out, splitToolTokens(item)...)
		}
		*s = out
		return nil
	default:
		return errors.New("allowed-tools must be a string or list of strings")
	}
}

func splitToolTokens(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ' ' || r == '\t' || r == ',' || r == '\n' || r == '\r'
	})
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		clean := strings.TrimSpace(p)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

type skillFrontmatter struct {
	Name          string            `yaml:"name"`
	Description   string            `yaml:"description"`
	License       string            `yaml:"license,omitempty"`
	Compatibility string            `yaml:"compatibility,omitempty"`
	Metadata      map[string]string `yaml:"metadata,omitempty"`
	AllowedTools  stringOrList      `yaml:"allowed-tools,omitempty"`
}

// ValidateSkillName enforces agentskills.io kebab-case naming (1..64 lowercase alphanumeric segments).
func ValidateSkillName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed != name || trimmed == "" {
		return fmt.Errorf("%w: skill name must not be empty or have surrounding whitespace", ErrSkillInvalid)
	}
	if len(trimmed) > 64 {
		return fmt.Errorf("%w: skill name exceeds 64 characters (%d)", ErrSkillInvalid, len(trimmed))
	}
	if !skillNameRegex.MatchString(trimmed) {
		return fmt.Errorf("%w: skill name %q must match ^[a-z0-9]+(?:-[a-z0-9]+)*$", ErrSkillInvalid, name)
	}
	return nil
}

// ValidateUTF8Text verifies text size <= MaxSkillFileBytes, valid UTF-8, and absence of NUL bytes.
func ValidateUTF8Text(raw []byte, label string) error {
	if len(raw) > MaxSkillFileBytes {
		return fmt.Errorf("%w: %s exceeds 64 KiB limit (%d bytes)", ErrSkillInvalid, label, len(raw))
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return fmt.Errorf("%w: %s contains NUL byte", ErrSkillInvalid, label)
	}
	if !utf8.Valid(raw) {
		return fmt.Errorf("%w: %s is not valid UTF-8", ErrSkillInvalid, label)
	}
	return nil
}

// NormalizeResourceRelPath validates a resource key/path strictly under references/ or assets/.
func NormalizeResourceRelPath(rel string) (string, string, error) {
	norm, err := normalizeCleanRelPath(rel)
	if err != nil {
		return "", "", err
	}
	switch {
	case strings.HasPrefix(norm, "references/") && len(norm) > len("references/"):
		return norm, "reference", nil
	case strings.HasPrefix(norm, "assets/") && len(norm) > len("assets/"):
		return norm, "asset", nil
	default:
		return "", "", fmt.Errorf("%w: skill resource path %q must be inside references/ or assets/", ErrPathEscape, rel)
	}
}

func normalizeDeletableResourceRelPath(rel string) (string, error) {
	norm, err := normalizeCleanRelPath(rel)
	if err != nil {
		return "", err
	}
	switch {
	case strings.HasPrefix(norm, "references/") && len(norm) > len("references/"),
		strings.HasPrefix(norm, "assets/") && len(norm) > len("assets/"),
		strings.HasPrefix(norm, "scripts/") && len(norm) > len("scripts/"):
		return norm, nil
	default:
		return "", fmt.Errorf("%w: deletable skill resource path %q must be inside references/, assets/, or scripts/", ErrPathEscape, rel)
	}
}

func validateDeleteResourcesList(rawList []string, upserts map[string]string) ([]string, []string) {
	if len(rawList) == 0 {
		return nil, nil
	}
	upsertLower := make(map[string]struct{}, len(upserts))
	for k := range upserts {
		upsertLower[strings.ToLower(k)] = struct{}{}
	}
	seen := make(map[string]struct{}, len(rawList))
	var out []string
	var errs []string
	for _, raw := range rawList {
		norm, err := normalizeDeletableResourceRelPath(raw)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		lower := strings.ToLower(norm)
		if _, conflict := upsertLower[lower]; conflict {
			errs = append(errs, fmt.Sprintf("%s: resource %q cannot be both updated and deleted", ErrSkillInvalid, norm))
			continue
		}
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, norm)
	}
	sort.Strings(out)
	return out, errs
}

// normalizeCleanRelPath mirrors workspace path normalization to reject .., drive letters, ADS (:), NUL, trailing dots/spaces.
func normalizeCleanRelPath(rel string) (string, error) {
	if strings.ContainsRune(rel, 0) || strings.ContainsRune(rel, ':') || strings.TrimSpace(rel) == "" {
		return "", ErrPathEscape
	}
	trimmed := strings.TrimLeft(rel, " \t\r\n")
	if strings.TrimRight(trimmed, " \t\r\n") != trimmed {
		return "", ErrPathEscape
	}
	if filepath.VolumeName(trimmed) != "" || strings.HasPrefix(trimmed, `\`) || strings.HasPrefix(trimmed, "/") {
		return "", ErrPathEscape
	}
	slash := strings.ReplaceAll(trimmed, `\`, `/`)
	slash = strings.TrimPrefix(slash, "./")
	if slash == "" || slash == "." {
		return "", ErrPathEscape
	}
	for _, seg := range strings.Split(slash, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return "", ErrPathEscape
		}
	}
	return slash, nil
}

// ParseSkillMarkdown validates and parses agentskills.io YAML frontmatter and Markdown body.
func ParseSkillMarkdown(raw []byte, expectedDirName string) (SkillMeta, string, error) {
	if err := ValidateUTF8Text(raw, SkillFileName); err != nil {
		return SkillMeta{}, "", err
	}
	// Strip UTF-8 BOM if present, then normalize CRLF -> LF.
	clean := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	text := strings.ReplaceAll(string(clean), "\r\n", "\n")

	lines := strings.Split(text, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return SkillMeta{}, "", fmt.Errorf("%w: SKILL.md must start with YAML frontmatter '---'", ErrSkillInvalid)
	}
	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx < 0 {
		return SkillMeta{}, "", fmt.Errorf("%w: missing closing YAML frontmatter '---'", ErrSkillInvalid)
	}

	fmYAML := strings.Join(lines[1:endIdx], "\n")
	body := strings.TrimSpace(strings.Join(lines[endIdx+1:], "\n"))

	var docNode yaml.Node
	if err := yaml.Unmarshal([]byte(fmYAML), &docNode); err != nil {
		return SkillMeta{}, "", fmt.Errorf("%w: invalid YAML frontmatter: %v", ErrSkillInvalid, err)
	}
	if len(docNode.Content) != 1 || docNode.Content[0].Kind != yaml.MappingNode {
		return SkillMeta{}, "", fmt.Errorf("%w: YAML frontmatter root must be a key-value mapping", ErrSkillInvalid)
	}
	rootMap := docNode.Content[0]
	seenTopKeys := make(map[string]bool, len(rootMap.Content)/2)
	for i := 0; i+1 < len(rootMap.Content); i += 2 {
		k := strings.TrimSpace(rootMap.Content[i].Value)
		if seenTopKeys[k] {
			return SkillMeta{}, "", fmt.Errorf("%w: duplicate YAML frontmatter key %q", ErrSkillInvalid, k)
		}
		seenTopKeys[k] = true
		if k == "metadata" && rootMap.Content[i+1].Kind == yaml.MappingNode {
			metaNode := rootMap.Content[i+1]
			seenMetaKeys := make(map[string]bool, len(metaNode.Content)/2)
			for j := 0; j+1 < len(metaNode.Content); j += 2 {
				mk := strings.TrimSpace(metaNode.Content[j].Value)
				if seenMetaKeys[mk] {
					return SkillMeta{}, "", fmt.Errorf("%w: duplicate metadata key %q", ErrSkillInvalid, mk)
				}
				seenMetaKeys[mk] = true
			}
		}
	}

	var fm skillFrontmatter
	if err := rootMap.Decode(&fm); err != nil {
		return SkillMeta{}, "", fmt.Errorf("%w: invalid YAML frontmatter: %v", ErrSkillInvalid, err)
	}

	if err := ValidateSkillName(fm.Name); err != nil {
		return SkillMeta{}, "", err
	}
	if expectedDirName != "" && fm.Name != expectedDirName {
		return SkillMeta{}, "", fmt.Errorf("%w: frontmatter name %q does not match directory name %q", ErrSkillInvalid, fm.Name, expectedDirName)
	}

	desc := strings.TrimSpace(fm.Description)
	if desc == "" {
		return SkillMeta{}, "", fmt.Errorf("%w: description is required", ErrSkillInvalid)
	}
	if utf8.RuneCountInString(desc) > 1024 {
		return SkillMeta{}, "", fmt.Errorf("%w: description exceeds 1024 characters", ErrSkillInvalid)
	}

	compat := strings.TrimSpace(fm.Compatibility)
	if utf8.RuneCountInString(compat) > 500 {
		return SkillMeta{}, "", fmt.Errorf("%w: compatibility exceeds 500 characters", ErrSkillInvalid)
	}

	metaMap := cleanMetadataMap(fm.Metadata)
	allowed := normalizeAllowedToolsList(fm.AllowedTools)

	return SkillMeta{
		Name:          fm.Name,
		Description:   desc,
		License:       strings.TrimSpace(fm.License),
		Compatibility: compat,
		Metadata:      metaMap,
		AllowedTools:  allowed,
		Valid:         true,
	}, body, nil
}

func cleanMetadataMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		ck := strings.TrimSpace(k)
		if ck == "" {
			continue
		}
		out[ck] = strings.TrimSpace(v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeAllowedToolsList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	var out []string
	for _, item := range in {
		for _, tok := range splitToolTokens(item) {
			if !seen[tok] {
				seen[tok] = true
				out = append(out, tok)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// RenderSkillMarkdown formats draft fields into canonical YAML frontmatter + Markdown body.
func RenderSkillMarkdown(draft SkillDraft) string {
	fm := struct {
		Name          string            `yaml:"name"`
		Description   string            `yaml:"description"`
		License       string            `yaml:"license,omitempty"`
		Compatibility string            `yaml:"compatibility,omitempty"`
		AllowedTools  string            `yaml:"allowed-tools,omitempty"`
		Metadata      map[string]string `yaml:"metadata,omitempty"`
	}{
		Name:          strings.TrimSpace(draft.Name),
		Description:   strings.TrimSpace(draft.Description),
		License:       strings.TrimSpace(draft.License),
		Compatibility: strings.TrimSpace(draft.Compatibility),
		Metadata:      cleanMetadataMap(draft.Metadata),
	}
	if len(draft.AllowedTools) > 0 {
		fm.AllowedTools = strings.Join(normalizeAllowedToolsList(draft.AllowedTools), " ")
	}
	yamlBytes, err := yaml.Marshal(fm)
	if err != nil {
		// Fallback minimal header if marshal unexpectedly fails on invalid runes.
		yamlBytes = []byte(fmt.Sprintf("name: %q\ndescription: %q\n", fm.Name, fm.Description))
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString(strings.TrimRight(string(yamlBytes), "\n"))
	b.WriteString("\n---\n\n")
	body := strings.TrimSpace(strings.ReplaceAll(draft.Body, "\r\n", "\n"))
	if body != "" {
		b.WriteString(body)
		b.WriteByte('\n')
	}
	return b.String()
}

func normalizeRawSkillMarkdown(raw string) string {
	clean := strings.TrimPrefix(raw, "\uFEFF")
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	lines := strings.Split(clean, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		trimmed := strings.TrimSpace(clean)
		if trimmed == "" {
			return ""
		}
		return trimmed + "\n"
	}
	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx < 0 {
		return strings.TrimSpace(clean) + "\n"
	}
	fmPart := strings.TrimRight(strings.Join(lines[:endIdx+1], "\n"), "\n")
	bodyPart := strings.TrimSpace(strings.Join(lines[endIdx+1:], "\n"))
	if bodyPart != "" {
		return fmPart + "\n\n" + bodyPart + "\n"
	}
	return fmPart + "\n\n"
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func stringMapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func rawMatchesStructuredDraft(normRaw string, out SkillDraft) bool {
	meta, body, err := ParseSkillMarkdown([]byte(normRaw), out.Name)
	if err != nil {
		return false
	}
	return meta.Name == out.Name &&
		meta.Description == out.Description &&
		meta.License == out.License &&
		meta.Compatibility == out.Compatibility &&
		body == out.Body &&
		stringSlicesEqual(meta.AllowedTools, out.AllowedTools) &&
		stringMapsEqual(meta.Metadata, out.Metadata)
}

// ParseDraftFromRawMarkdown populates a validated SkillDraft from raw SKILL.md text,
// preserving validated extension YAML frontmatter fields losslessly (DBG-F014).
func ParseDraftFromRawMarkdown(rawMarkdown string, resources map[string]string) SkillDraft {
	normRaw := normalizeRawSkillMarkdown(rawMarkdown)
	meta, body, err := ParseSkillMarkdown([]byte(normRaw), "")
	if err != nil {
		return SkillDraft{
			Resources:        resources,
			RawMarkdown:      rawMarkdown,
			Valid:            false,
			ValidationErrors: []string{err.Error()},
		}
	}
	return validateDraftInternal(SkillDraft{
		Name:          meta.Name,
		Description:   meta.Description,
		License:       meta.License,
		Compatibility: meta.Compatibility,
		Metadata:      meta.Metadata,
		AllowedTools:  meta.AllowedTools,
		Body:          body,
		Resources:     resources,
		RawMarkdown:   normRaw,
	}, true)
}

// ValidateSkillDraft validates and normalizes a SkillDraft without touching disk.
func ValidateSkillDraft(draft SkillDraft) SkillDraft {
	// If structured fields are empty but rawMarkdown is supplied, hydrate from rawMarkdown first.
	if strings.TrimSpace(draft.Name) == "" &&
		strings.TrimSpace(draft.Description) == "" &&
		strings.TrimSpace(draft.Body) == "" &&
		strings.TrimSpace(draft.RawMarkdown) != "" {
		out := ParseDraftFromRawMarkdown(draft.RawMarkdown, draft.Resources)
		out.ReplaceAllResources = draft.ReplaceAllResources
		delList, delErrs := validateDeleteResourcesList(draft.DeleteResources, out.Resources)
		out.DeleteResources = delList
		if len(delErrs) > 0 {
			out.ValidationErrors = append(out.ValidationErrors, delErrs...)
			out.Valid = false
		}
		return out
	}
	return validateDraftInternal(draft, false)
}

func validateDraftInternal(draft SkillDraft, preserveRaw bool) SkillDraft {
	out := SkillDraft{
		Name:                strings.TrimSpace(draft.Name),
		Description:         strings.TrimSpace(draft.Description),
		License:             strings.TrimSpace(draft.License),
		Compatibility:       strings.TrimSpace(draft.Compatibility),
		Metadata:            cleanMetadataMap(draft.Metadata),
		AllowedTools:        normalizeAllowedToolsList(draft.AllowedTools),
		Body:                strings.TrimSpace(strings.ReplaceAll(draft.Body, "\r\n", "\n")),
		ReplaceAllResources: draft.ReplaceAllResources,
	}

	var errs []string
	if err := ValidateSkillName(out.Name); err != nil {
		errs = append(errs, err.Error())
	}
	if out.Description == "" {
		errs = append(errs, fmt.Sprintf("%s: description is required", ErrSkillInvalid))
	} else if utf8.RuneCountInString(out.Description) > 1024 {
		errs = append(errs, fmt.Sprintf("%s: description exceeds 1024 characters", ErrSkillInvalid))
	}
	if utf8.RuneCountInString(out.Compatibility) > 500 {
		errs = append(errs, fmt.Sprintf("%s: compatibility exceeds 500 characters", ErrSkillInvalid))
	}
	if out.Body == "" {
		errs = append(errs, fmt.Sprintf("%s: skill body markdown must not be empty", ErrSkillInvalid))
	}

	if len(draft.Resources) > 0 {
		cleanRes := make(map[string]string, len(draft.Resources))
		keys := make([]string, 0, len(draft.Resources))
		for k := range draft.Resources {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, rawKey := range keys {
			content := draft.Resources[rawKey]
			normPath, _, perr := NormalizeResourceRelPath(rawKey)
			if perr != nil {
				errs = append(errs, perr.Error())
				continue
			}
			if verr := ValidateUTF8Text([]byte(content), normPath); verr != nil {
				errs = append(errs, verr.Error())
				continue
			}
			cleanRes[normPath] = content
		}
		if len(cleanRes) > 0 {
			out.Resources = cleanRes
		}
	}
	if delList, delErrs := validateDeleteResourcesList(draft.DeleteResources, out.Resources); len(delList) > 0 || len(delErrs) > 0 {
		out.DeleteResources = delList
		errs = append(errs, delErrs...)
	}

	rawToUse := ""
	if strings.TrimSpace(draft.RawMarkdown) != "" {
		candRaw := normalizeRawSkillMarkdown(draft.RawMarkdown)
		if preserveRaw || rawMatchesStructuredDraft(candRaw, out) {
			rawToUse = candRaw
		}
	}
	if rawToUse == "" {
		rawToUse = RenderSkillMarkdown(out)
	}
	out.RawMarkdown = rawToUse
	if verr := ValidateUTF8Text([]byte(rawToUse), SkillFileName); verr != nil {
		errs = append(errs, verr.Error())
	}
	// Re-verify final YAML frontmatter and body round-trip cleanly.
	if _, _, perr := ParseSkillMarkdown([]byte(rawToUse), out.Name); perr != nil && len(errs) == 0 {
		errs = append(errs, perr.Error())
	}

	out.ValidationErrors = errs
	out.Valid = len(errs) == 0
	return out
}

// IntersectAllowedTools computes the narrow Read-Only intersection between skillAllowed and turnAuthorized.
// Write tools (create_handoff_doc/update_handoff_doc) and shell execution are NEVER returned (SEC-F001 + Capabilities by Absence).
func IntersectAllowedTools(skillAllowed []string, turnAuthorized []string) []string {
	if len(skillAllowed) == 0 {
		return nil
	}
	authSet := make(map[string]bool, len(turnAuthorized))
	for _, t := range turnAuthorized {
		norm := strings.ToLower(strings.TrimSpace(t))
		if readOnlyToolCeiling[norm] {
			authSet[norm] = true
		}
	}
	seen := make(map[string]bool, len(skillAllowed))
	var out []string
	for _, raw := range skillAllowed {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if !readOnlyToolCeiling[norm] || !authSet[norm] || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	sort.Strings(out)
	return out
}

// TruncateUTF8Bytes truncates s at valid UTF-8 rune boundaries so len(out) <= maxBytes.
func TruncateUTF8Bytes(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		return "", len(s) > 0
	}
	if len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	for cut > 0 && !utf8.ValidString(s[:cut]) {
		cut--
	}
	return s[:cut], true
}
