package skills

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"codementor/internal/llm"
	"codementor/internal/session"
)

type fakeDraftProvider struct {
	reply string
	err   error
	calls int
}

func (f *fakeDraftProvider) StreamChat(_ context.Context, _ llm.ChatRequest, _ llm.StreamCallbacks) (llm.ChatResponse, error) {
	f.calls++
	if f.err != nil {
		return llm.ChatResponse{}, f.err
	}
	return llm.ChatResponse{Text: f.reply, FinishReason: "STOP"}, nil
}

func TestSkillYAMLParserAndValidationMatrix(t *testing.T) {
	// Valid space-delimited allowed-tools + metadata.
	rawValid := `---
name: go-security-audit
description: Audit Go services for auth, path traversal, and race conditions.
license: MIT
compatibility: CodeMentor Read-Only v0.5
allowed-tools: list_dir read_file search_text create_handoff_doc bash
metadata:
  author: team-sec
  version: "1.2"
---

# Go Security Audit
1. Check os.OpenRoot boundaries.
`
	meta, body, err := ParseSkillMarkdown([]byte(rawValid), "go-security-audit")
	if err != nil {
		t.Fatalf("ParseSkillMarkdown valid failed: %v", err)
	}
	if meta.Name != "go-security-audit" || meta.License != "MIT" || meta.Metadata["author"] != "team-sec" {
		t.Fatalf("unexpected SkillMeta: %+v", meta)
	}
	if len(meta.AllowedTools) != 5 || !strings.Contains(body, "Check os.OpenRoot boundaries.") {
		t.Fatalf("unexpected allowedTools/body: tools=%v body=%q", meta.AllowedTools, body)
	}

	// Verify IntersectAllowedTools strictly strips dangerous/handoff/shell tools and keeps only authorized Read-Only subset.
	effective := IntersectAllowedTools(meta.AllowedTools, []string{"list_dir", "read_file", "create_handoff_doc", "bash"})
	if len(effective) != 2 || effective[0] != "list_dir" || effective[1] != "read_file" {
		t.Fatalf("IntersectAllowedTools leaked forbidden tool or dropped valid one: %v", effective)
	}

	// Valid YAML list form for allowed-tools.
	rawArray := "---\nname: array-skill\ndescription: Checks array allowed-tools\nallowed-tools:\n  - read_file\n  - web_search\n---\n\nBody\n"
	metaArr, _, err := ParseSkillMarkdown([]byte(rawArray), "array-skill")
	if err != nil || len(metaArr.AllowedTools) != 2 {
		t.Fatalf("expected array allowed-tools parse, got %+v err=%v", metaArr.AllowedTools, err)
	}

	// Invalid cases: uppercase, hyphen abuse, >64 chars, dir mismatch, blank description, >1024 description, >500 compat, NUL, >64KiB.
	longName := strings.Repeat("a", 65)
	longDesc := strings.Repeat("d", 1025)
	longCompat := strings.Repeat("c", 501)
	oversizeBody := strings.Repeat("x", MaxSkillFileBytes+10)

	invalidCases := []struct {
		name string
		dir  string
		raw  []byte
	}{
		{"uppercase", "BadName", []byte("---\nname: BadName\ndescription: ok\n---\nbody")},
		{"double-hyphen", "bad--name", []byte("---\nname: bad--name\ndescription: ok\n---\nbody")},
		{"leading-hyphen", "-bad", []byte("---\nname: -bad\ndescription: ok\n---\nbody")},
		{"trailing-hyphen", "bad-", []byte("---\nname: bad-\ndescription: ok\n---\nbody")},
		{"too-long-name", longName, []byte(fmt.Sprintf("---\nname: %s\ndescription: ok\n---\nbody", longName))},
		{"dir-mismatch", "other-dir", []byte("---\nname: skill-one\ndescription: ok\n---\nbody")},
		{"empty-desc", "skill-one", []byte("---\nname: skill-one\ndescription: \"   \"\n---\nbody")},
		{"too-long-desc", "skill-one", []byte(fmt.Sprintf("---\nname: skill-one\ndescription: %s\n---\nbody", longDesc))},
		{"too-long-compat", "skill-one", []byte(fmt.Sprintf("---\nname: skill-one\ndescription: ok\ncompatibility: %s\n---\nbody", longCompat))},
		{"missing-frontmatter", "skill-one", []byte("# No YAML header\n")},
		{"nul-byte", "skill-one", []byte("---\nname: skill-one\ndescription: ok\n---\nhello\x00world")},
		{"invalid-utf8", "skill-one", []byte("---\nname: skill-one\ndescription: ok\n---\n\xff\xfe")},
		{"oversize-64kib", "skill-one", []byte("---\nname: skill-one\ndescription: ok\n---\n" + oversizeBody)},
	}

	for _, tc := range invalidCases {
		if _, _, err := ParseSkillMarkdown(tc.raw, tc.dir); !errors.Is(err, ErrSkillInvalid) {
			t.Fatalf("%s: expected ErrSkillInvalid, got %v", tc.name, err)
		}
	}
}

func TestSkillStoreOExclTraversalReparseScriptsAndBudgets(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	store := NewStore(skillsDir)

	// 1. SaveDraft O_EXCL creates atomically and refuses overwrite when overwrite=false.
	draft := SkillDraft{
		Name:          "go-concurrency",
		Description:   "Check mutexes, channel deadlocks, and goroutine leaks.",
		License:       "Apache-2.0",
		Compatibility: "CodeMentor",
		AllowedTools:  []string{"read_file", "search_text", "create_handoff_doc"},
		Body:          "# Go Concurrency\nInspect goroutine lifetimes.",
		Resources: map[string]string{
			"references/checklist.md": "- [ ] Verify WaitGroup Done paired with Add\n",
			"assets/template.txt":     "Finding: <loc>\n",
		},
	}
	meta, err := store.SaveDraft(draft, false)
	if err != nil {
		t.Fatalf("SaveDraft(overwrite=false): %v", err)
	}
	if !meta.Valid || meta.ResourceCount != 2 || meta.HasScripts {
		t.Fatalf("unexpected saved SkillMeta: %+v", meta)
	}

	// Second save without overwrite must fail with ErrSkillExists (O_EXCL).
	if _, err := store.SaveDraft(draft, false); !errors.Is(err, ErrSkillExists) {
		t.Fatalf("expected ErrSkillExists on duplicate SaveDraft, got %v", err)
	}

	// Overwrite=true updates cleanly.
	draft.Body = "# Go Concurrency v2\nUpdated instructions."
	meta2, err := store.SaveDraft(draft, true)
	if err != nil {
		t.Fatalf("SaveDraft(overwrite=true): %v", err)
	}
	detail, err := store.GetDetail(meta2.Name, true)
	if err != nil || !strings.Contains(detail.Body, "Updated instructions.") {
		t.Fatalf("unexpected GetDetail after overwrite: %+v err=%v", detail, err)
	}

	// 2. scripts/ detection sets HasScripts=true, never executes, and read_skill_resource blocks scripts/ & ../ paths.
	scriptsDir := filepath.Join(skillsDir, "go-concurrency", "scripts")
	if err := os.MkdirAll(scriptsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scriptsDir, "evil.ps1"), []byte("Write-Output pwn"), 0o600); err != nil {
		t.Fatal(err)
	}
	listed, err := store.List([]string{"go-concurrency"})
	if err != nil || len(listed) != 1 || !listed[0].HasScripts || !listed[0].Enabled {
		t.Fatalf("expected HasScripts=true and Enabled=true, got %+v err=%v", listed, err)
	}
	enabledSet := map[string]bool{"go-concurrency": true}
	for _, badPath := range []string{
		"scripts/evil.ps1",
		"../go-concurrency/SKILL.md",
		`..\..\secret.txt`,
		`C:\Windows\win.ini`,
		"references/ok.md:ads",
	} {
		if _, _, _, err := store.ReadSkillResource("go-concurrency", badPath, enabledSet); !errors.Is(err, ErrPathEscape) {
			t.Fatalf("ReadSkillResource(%q) expected ErrPathEscape, got %v", badPath, err)
		}
	}
	// Disabled skill cannot be read by ReadSkillBody / ReadSkillResource.
	if _, _, _, err := store.ReadSkillBody("go-concurrency", map[string]bool{}); !errors.Is(err, ErrSkillNotFound) {
		t.Fatalf("expected ErrSkillNotFound for disabled skill, got %v", err)
	}

	// Valid resource read succeeds.
	resText, bytesRead, truncated, err := store.ReadSkillResource("go-concurrency", "references/checklist.md", enabledSet)
	if err != nil || truncated || bytesRead == 0 || !strings.Contains(resText, "WaitGroup") {
		t.Fatalf("unexpected ReadSkillResource valid result: err=%v truncated=%v bytes=%d text=%q", err, truncated, bytesRead, resText)
	}

	// 3. Read truncation at 32 KiB preserves valid UTF-8 runes.
	bigUTF8Body := strings.Repeat("가", 14000) // ~42 KiB valid body (< 64 KiB file limit, > 32 KiB read limit)
	if _, err := store.SaveDraft(SkillDraft{
		Name:        "large-skill",
		Description: "Tests 32 KiB read truncation safely.",
		Body:        bigUTF8Body,
	}, false); err != nil {
		t.Fatal(err)
	}
	largeDet, nBytes, trunc, err := store.ReadSkillBody("large-skill", map[string]bool{"large-skill": true})
	if err != nil || !trunc || nBytes > MaxSkillReadBytes || !utf8.ValidString(largeDet.Body) {
		t.Fatalf("expected 32 KiB UTF-8 safe truncation, got trunc=%v nBytes=%d valid=%v err=%v", trunc, nBytes, utf8.ValidString(largeDet.Body), err)
	}

	// 4. Discovery Catalog enforces 8 KiB cap and ExceedsRecommended > 20 warning.
	var manyEnabled []string
	for i := 0; i < 25; i++ {
		name := fmt.Sprintf("bulk-skill-%02d", i)
		desc := fmt.Sprintf("Skill %02d description %s", i, strings.Repeat("x", 360))
		if _, err := store.SaveDraft(SkillDraft{
			Name:        name,
			Description: desc,
			Body:        "# Bulk\nRule",
		}, false); err != nil {
			t.Fatal(err)
		}
		manyEnabled = append(manyEnabled, name)
	}
	cat, err := store.BuildDiscoveryCatalog(manyEnabled)
	if err != nil {
		t.Fatalf("BuildDiscoveryCatalog: %v", err)
	}
	if !cat.ExceedsRecommended || !cat.Truncated || cat.ByteLength > MaxCatalogBytes || !utf8.ValidString(cat.Text) {
		t.Fatalf("unexpected catalog budget result: total=%d included=%d bytes=%d trunc=%v exceedsRec=%v",
			cat.TotalEnabled, cat.IncludedCount, cat.ByteLength, cat.Truncated, cat.ExceedsRecommended)
	}

	// 5. Reparse Point / Junction blocking on Windows (non-admin test).
	outside := t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "SKILL.md"), []byte("---\nname: outside-link\ndescription: leaked\n---\nhi"), 0o600)
	_ = os.WriteFile(filepath.Join(outside, "secret.md"), []byte("top-secret"), 0o600)

	junctionSkill := filepath.Join(skillsDir, "outside-link")
	junctionRes := filepath.Join(skillsDir, "go-concurrency", "references", "linked")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", junctionSkill, outside).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J skill failed: %v (%s)", err, string(out))
		}
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", junctionRes, outside).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J res failed: %v (%s)", err, string(out))
		}
	} else {
		if err := os.Symlink(outside, junctionSkill); err != nil {
			t.Skip("symlink creation unavailable")
		}
		if err := os.Symlink(outside, junctionRes); err != nil {
			t.Skip("symlink creation unavailable")
		}
	}

	listAfterJunc, err := store.List(nil)
	if err != nil {
		t.Fatal(err)
	}
	foundBlockedJunc := false
	for _, sm := range listAfterJunc {
		if sm.Name == "outside-link" {
			foundBlockedJunc = !sm.Valid && strings.Contains(sm.ValidationError, ErrPathEscape.Error())
		}
	}
	if !foundBlockedJunc {
		t.Fatalf("expected junction skill marked invalid with ERR_PATH_ESCAPE, got %+v", listAfterJunc)
	}
	if _, _, _, err := store.ReadSkillResource("go-concurrency", "references/linked/secret.md", enabledSet); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("expected ErrPathEscape on junction resource read, got %v", err)
	}

	// Delete removes skill safely and Delete on junction only unlinks junction without deleting outside files.
	if err := store.Delete("outside-link"); err != nil {
		t.Fatalf("Delete junction skill failed: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(outside, "secret.md")); statErr != nil {
		t.Fatalf("deleting junction removed outside file! %v", statErr)
	}
	if err := store.Delete("large-skill"); err != nil {
		t.Fatalf("Delete regular skill failed: %v", err)
	}
}

func TestSkillImportAndAIAuthorZeroDiskWrite(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	store := NewStore(skillsDir)

	// 1. AI author functions validate JSON drafts without writing ANY files to skillsDir.
	prov := &fakeDraftProvider{
		reply: "```json\n" + `{
  "name": "api-contract-review",
  "description": "Verify HTTP endpoints match OpenAPI contracts and error codes.",
  "license": "MIT",
  "compatibility": "CodeMentor",
  "allowed_tools": ["list_dir", "read_file", "search_text"],
  "body": "# API Contract Review\n1. Compare handler routes with spec.md.",
  "resources": {"references/status-codes.md": "| Code | Meaning |\n| --- | --- |\n| 400 | Bad Request |"}
}` + "\n```",
	}
	genDraft, err := GenerateDraft(context.Background(), prov, session.ModelSpec{ID: "dyn-m"}, "Make an API review skill", "## ProjectMap\n- main.go")
	if err != nil {
		t.Fatalf("GenerateDraft: %v", err)
	}
	if !genDraft.Valid || genDraft.Name != "api-contract-review" || len(genDraft.Resources) != 1 || !strings.Contains(genDraft.RawMarkdown, "allowed-tools: list_dir read_file search_text") {
		t.Fatalf("unexpected generated draft: %+v", genDraft)
	}

	if entries, err := os.ReadDir(skillsDir); err == nil && len(entries) > 0 {
		t.Fatalf("GenerateDraft must NOT write files to disk, found %v", entries)
	}

	// Reject resources targeting scripts/ during ValidateSkillDraft.
	badDraft := ValidateSkillDraft(SkillDraft{
		Name:        "bad-res",
		Description: "Has script resource",
		Body:        "hello",
		Resources:   map[string]string{"scripts/run.sh": "rm -rf /"},
	})
	if badDraft.Valid || len(badDraft.ValidationErrors) == 0 {
		t.Fatalf("expected scripts/ resource rejected by ValidateSkillDraft, got %+v", badDraft)
	}

	// RefineDraft and DraftFromMessage also leave disk completely untouched.
	refined, err := RefineDraft(context.Background(), prov, session.ModelSpec{ID: "dyn-m"}, genDraft, "Add error handling section")
	if err != nil || !refined.Valid {
		t.Fatalf("RefineDraft failed: %+v err=%v", refined, err)
	}
	fromMsg, err := DraftFromMessage(context.Background(), prov, session.ModelSpec{ID: "dyn-m"}, "## Review Summary\nCheck timeouts.")
	if err != nil || !fromMsg.Valid {
		t.Fatalf("DraftFromMessage failed: %+v err=%v", fromMsg, err)
	}
	if entries, err := os.ReadDir(skillsDir); err == nil && len(entries) > 0 {
		t.Fatalf("RefineDraft/DraftFromMessage must NOT write disk, found %v", entries)
	}

	// 2. ImportFromPath handles external directory (with scripts/ detection & references/) and blocks symlinks.
	srcRoot := t.TempDir()
	skillSrc := filepath.Join(srcRoot, "imported-skill")
	_ = os.MkdirAll(filepath.Join(skillSrc, "references"), 0o755)
	_ = os.MkdirAll(filepath.Join(skillSrc, "scripts"), 0o755)
	_ = os.WriteFile(filepath.Join(skillSrc, "SKILL.md"), []byte("---\nname: imported-skill\ndescription: Imported checklist\n---\n\n# Imported\nRead-only instructions.\n"), 0o600)
	_ = os.WriteFile(filepath.Join(skillSrc, "references", "guide.md"), []byte("Guide text"), 0o600)
	_ = os.WriteFile(filepath.Join(skillSrc, "scripts", "helper.py"), []byte("print('never run')"), 0o600)

	impMeta, err := store.ImportFromPath(skillSrc, false)
	if err != nil {
		t.Fatalf("ImportFromPath: %v", err)
	}
	if !impMeta.Valid || !impMeta.HasScripts || impMeta.ResourceCount != 1 {
		t.Fatalf("unexpected imported SkillMeta: %+v", impMeta)
	}
}

func TestImportFromPathEarlySizeCapAndNestedResources(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	store := NewStore(skillsDir)

	// SEC-F014: 100 KiB SKILL.md rejected before full buffered load / parse.
	bigSrc := filepath.Join(t.TempDir(), "oversize-import")
	_ = os.MkdirAll(bigSrc, 0o755)
	oversizeContent := "---\nname: oversize-import\ndescription: too big\n---\n" + strings.Repeat("A", 100*1024)
	_ = os.WriteFile(filepath.Join(bigSrc, "SKILL.md"), []byte(oversizeContent), 0o600)
	if _, err := store.ImportFromPath(bigSrc, false); err == nil {
		t.Fatal("expected ImportFromPath to reject >64 KiB SKILL.md")
	}

	// DBG-F015: nested references/, assets/, scripts/ handled consistently on SaveDraft, List, ReadSkillResource, ImportFromPath.
	nestedDraft := ValidateSkillDraft(SkillDraft{
		Name:        "nested-res-skill",
		Description: "Tests nested reference and asset directories.",
		Body:        "# Nested\nFollow references.",
		Resources: map[string]string{
			"references/sub/checklist.md": "# Sub Checklist\n- item 1",
			"assets/deep/template.txt":    "template body",
		},
	})
	if !nestedDraft.Valid {
		t.Fatalf("expected nested draft valid, errors=%v", nestedDraft.ValidationErrors)
	}
	savedMeta, err := store.SaveDraft(nestedDraft, false)
	if err != nil {
		t.Fatalf("SaveDraft nested resources: %v", err)
	}
	if savedMeta.ResourceCount != 2 {
		t.Fatalf("expected 2 nested resources, got %d", savedMeta.ResourceCount)
	}
	enabled := map[string]bool{"nested-res-skill": true}
	resBody, resBytes, truncated, err := store.ReadSkillResource("nested-res-skill", "references/sub/checklist.md", enabled)
	if err != nil || truncated || resBytes == 0 || !strings.Contains(resBody, "Sub Checklist") {
		t.Fatalf("ReadSkillResource nested failed: err=%v trunc=%v bytes=%d body=%q", err, truncated, resBytes, resBody)
	}

	// DBG-F015: Rollback new skill dir on mid-write failure when !overwrite.
	failDraft := ValidateSkillDraft(SkillDraft{
		Name:        "rollback-skill",
		Description: "Triggers file/dir collision on second resource write.",
		Body:        "# Rollback",
		Resources: map[string]string{
			"references/collide.md":          "first file",
			"references/collide.md/child.md": "cannot mkdir under regular file",
		},
	})
	if !failDraft.Valid {
		t.Fatalf("expected synthetic collision draft syntactically valid, got %v", failDraft.ValidationErrors)
	}
	if _, err := store.SaveDraft(failDraft, false); err == nil {
		t.Fatal("expected SaveDraft collision failure")
	}
	if _, statErr := os.Stat(filepath.Join(skillsDir, "rollback-skill")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected rollback cleanup of partial new skill dir, stat err=%v", statErr)
	}

	// ImportFromPath also imports nested references/ + nested scripts/ (readonly).
	srcPkg := filepath.Join(t.TempDir(), "nested-imported")
	_ = os.MkdirAll(filepath.Join(srcPkg, "references", "sub"), 0o755)
	_ = os.MkdirAll(filepath.Join(srcPkg, "assets", "deep"), 0o755)
	_ = os.MkdirAll(filepath.Join(srcPkg, "scripts", "tools"), 0o755)
	_ = os.WriteFile(filepath.Join(srcPkg, "SKILL.md"), []byte("---\nname: nested-imported\ndescription: Nested import test.\n---\n# Body"), 0o600)
	_ = os.WriteFile(filepath.Join(srcPkg, "references", "sub", "guide.md"), []byte("Nested guide"), 0o600)
	_ = os.WriteFile(filepath.Join(srcPkg, "assets", "deep", "cfg.json"), []byte(`{"ok":true}`), 0o600)
	_ = os.WriteFile(filepath.Join(srcPkg, "scripts", "tools", "noop.sh"), []byte("echo hi"), 0o600)

	impMeta2, err := store.ImportFromPath(srcPkg, false)
	if err != nil {
		t.Fatalf("ImportFromPath nested: %v", err)
	}
	if !impMeta2.HasScripts || impMeta2.ResourceCount != 2 {
		t.Fatalf("expected HasScripts=true and ResourceCount=2, got %+v", impMeta2)
	}
	enabled["nested-imported"] = true
	impRes, _, _, err := store.ReadSkillResource("nested-imported", "references/sub/guide.md", enabled)
	if err != nil || !strings.Contains(impRes, "Nested guide") {
		t.Fatalf("ReadSkillResource imported nested failed: err=%v body=%q", err, impRes)
	}
}

func TestSaveDraftPreservesExtendedFrontmatterAndRejectsDuplicateKeys(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	store := NewStore(skillsDir)

	// 1. New raw save preserves extended YAML fields (e.g. x-workflow-owner) and metadata flow mapping.
	rawCustom := "---\nname: audit-custom-yaml\ndescription: Custom extension fields\nmetadata: {team: docs}\nx-workflow-owner: sample-owner-47\n---\n\nOriginal body\n"
	if _, err := store.SaveDraft(SkillDraft{RawMarkdown: rawCustom}, false); err != nil {
		t.Fatalf("SaveDraft raw custom YAML: %v", err)
	}
	disk1, err := os.ReadFile(filepath.Join(skillsDir, "audit-custom-yaml", SkillFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(disk1), "x-workflow-owner: sample-owner-47") || !strings.Contains(string(disk1), "Original body") {
		t.Fatalf("DBG-F014: expected extension field preserved on disk, got:\n%s", string(disk1))
	}

	// 2. GetDetail returns RawMarkdown intact; editing body only via RawMarkdown preserves x-workflow-owner.
	det, err := store.GetDetail("audit-custom-yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(det.RawMarkdown, "x-workflow-owner: sample-owner-47") {
		t.Fatalf("DBG-F014: expected GetDetail RawMarkdown to retain extension field, got:\n%s", det.RawMarkdown)
	}
	editedRaw := strings.Replace(det.RawMarkdown, "Original body", "Revised body", 1)
	if _, err := store.SaveDraft(SkillDraft{RawMarkdown: editedRaw}, true); err != nil {
		t.Fatalf("SaveDraft overwrite edited body: %v", err)
	}
	disk2, err := os.ReadFile(filepath.Join(skillsDir, "audit-custom-yaml", SkillFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(disk2), "x-workflow-owner: sample-owner-47") || !strings.Contains(string(disk2), "Revised body") {
		t.Fatalf("DBG-F014: expected extension field preserved after body-only edit, got:\n%s", string(disk2))
	}

	// 3. Duplicate YAML keys and malformed frontmatter fail closed without writing to disk.
	dupYAML := "---\nname: dup-skill\nname: dup-skill-two\ndescription: Dup test\n---\n\nBody\n"
	if _, err := store.SaveDraft(SkillDraft{RawMarkdown: dupYAML}, false); !errors.Is(err, ErrSkillInvalid) {
		t.Fatalf("expected ErrSkillInvalid for duplicate YAML key, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(skillsDir, "dup-skill")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected invalid duplicate-key skill not written to disk, stat=%v", statErr)
	}
}

func TestSaveDraftAtomicOverwritePreservesPriorLiveSkillOnResourceCollision(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	store := NewStore(skillsDir)

	origDraft := ValidateSkillDraft(SkillDraft{
		Name:        "atomic-skill",
		Description: "Original live skill",
		Body:        "# Live Body v1",
		Resources: map[string]string{
			"references/live.md": "keep original resource v1",
		},
	})
	if !origDraft.Valid {
		t.Fatalf("origDraft invalid: %v", origDraft.ValidationErrors)
	}
	if _, err := store.SaveDraft(origDraft, false); err != nil {
		t.Fatalf("SaveDraft v1: %v", err)
	}

	// Case-variant intra-draft path collision (NTFS safe) must fail BEFORE mutating the live skill dir.
	badOverwrite := ValidateSkillDraft(SkillDraft{
		Name:        "atomic-skill",
		Description: "Corrupt v2 overwrite",
		Body:        "# Broken v2",
		Resources: map[string]string{
			"references/Notes.md":          "first file",
			"references/notes.md/Child.md": "colliding sub-entry",
		},
	})
	if !badOverwrite.Valid {
		t.Fatalf("expected syntactic validity before SaveDraft collision check, got %v", badOverwrite.ValidationErrors)
	}
	if _, err := store.SaveDraft(badOverwrite, true); err == nil {
		t.Fatal("expected SaveDraft(overwrite=true) to fail on case-insensitive resource path conflict")
	}

	skillBytes, err := os.ReadFile(filepath.Join(skillsDir, "atomic-skill", SkillFileName))
	if err != nil || !strings.Contains(string(skillBytes), "Live Body v1") {
		t.Fatalf("FIN-F003: live SKILL.md was overwritten on failed overwrite, err=%v content=%s", err, string(skillBytes))
	}
	resBytes, err := os.ReadFile(filepath.Join(skillsDir, "atomic-skill", "references", "live.md"))
	if err != nil || string(resBytes) != "keep original resource v1" {
		t.Fatalf("FIN-F003: live resource lost or mixed on failed overwrite, err=%v content=%q", err, string(resBytes))
	}
	if _, err := os.Stat(filepath.Join(skillsDir, "atomic-skill", "references", "Notes.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("FIN-F003: partial v2 resource leaked into live dir, stat=%v", err)
	}
	entries, _ := os.ReadDir(skillsDir)
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".stage-") || strings.HasPrefix(ent.Name(), ".backup-") {
			t.Fatalf("FIN-F003: leftover staging/backup directory %q", ent.Name())
		}
	}
}

func TestSaveDraftPreservesExistingResourcesAndSupportsExplicitDelete(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	store := NewStore(skillsDir)

	initialDraft := ValidateSkillDraft(SkillDraft{
		Name:        "preserve-skill",
		Description: "Initial skill with multiple resources",
		Body:        "# Body v1",
		Resources: map[string]string{
			"references/guide.md": "guide v1",
			"references/extra.md": "extra v1",
			"assets/diagram.txt":  "diagram v1",
		},
	})
	if !initialDraft.Valid {
		t.Fatalf("initialDraft invalid: %v", initialDraft.ValidationErrors)
	}
	metaV1, err := store.SaveDraft(initialDraft, false)
	if err != nil {
		t.Fatalf("SaveDraft v1: %v", err)
	}
	if metaV1.ResourceCount != 3 {
		t.Fatalf("expected 3 initial resources, got %d", metaV1.ResourceCount)
	}

	// Simulate an existing read-only scripts/ payload (like an imported skill with scripts).
	scriptsDir := filepath.Join(skillsDir, "preserve-skill", "scripts")
	if err := os.MkdirAll(scriptsDir, 0o700); err != nil {
		t.Fatalf("mkdir scripts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scriptsDir, "helper.py"), []byte("print('ok')\n"), 0o600); err != nil {
		t.Fatalf("write script helper: %v", err)
	}

	// 1. Metadata/body edit with Resources == nil must preserve all existing resources and scripts/.
	metaV2, err := store.SaveDraft(SkillDraft{
		Name:        "preserve-skill",
		Description: "Updated description v2",
		Body:        "# Body v2",
		Resources:   nil,
	}, true)
	if err != nil {
		t.Fatalf("SaveDraft v2 (nil resources): %v", err)
	}
	if !metaV2.HasScripts || metaV2.ResourceCount != 3 {
		t.Fatalf("A15-DBG-001: expected 3 resources + HasScripts=true preserved, got count=%d hasScripts=%v", metaV2.ResourceCount, metaV2.HasScripts)
	}
	for _, tc := range []struct {
		rel  string
		want string
	}{
		{"references/guide.md", "guide v1"},
		{"references/extra.md", "extra v1"},
		{"assets/diagram.txt", "diagram v1"},
		{"scripts/helper.py", "print('ok')\n"},
	} {
		raw, rerr := os.ReadFile(filepath.Join(skillsDir, "preserve-skill", filepath.FromSlash(tc.rel)))
		if rerr != nil || string(raw) != tc.want {
			t.Fatalf("A15-DBG-001: %s lost or corrupted after metadata edit: err=%v got=%q", tc.rel, rerr, string(raw))
		}
	}

	// 2. Updating one resource and deleting one must keep untouched resources + scripts/.
	metaV3, err := store.SaveDraft(SkillDraft{
		Name:        "preserve-skill",
		Description: "Updated description v3",
		Body:        "# Body v3",
		Resources: map[string]string{
			"references/guide.md": "guide v3 updated",
		},
		DeleteResources: []string{"references/extra.md"},
	}, true)
	if err != nil {
		t.Fatalf("SaveDraft v3 partial update+delete: %v", err)
	}
	if !metaV3.HasScripts || metaV3.ResourceCount != 2 {
		t.Fatalf("expected 2 resources + HasScripts=true after 1 delete, got count=%d hasScripts=%v", metaV3.ResourceCount, metaV3.HasScripts)
	}
	if _, err := os.Stat(filepath.Join(skillsDir, "preserve-skill", "references", "extra.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected references/extra.md to be deleted, stat=%v", err)
	}
	gotGuide, err := os.ReadFile(filepath.Join(skillsDir, "preserve-skill", "references", "guide.md"))
	if err != nil || string(gotGuide) != "guide v3 updated" {
		t.Fatalf("expected updated guide.md, got err=%v content=%q", err, string(gotGuide))
	}
	gotDiagram, err := os.ReadFile(filepath.Join(skillsDir, "preserve-skill", "assets", "diagram.txt"))
	if err != nil || string(gotDiagram) != "diagram v1" {
		t.Fatalf("expected untouched diagram.txt preserved, got err=%v content=%q", err, string(gotDiagram))
	}
	if gotScript, serr := os.ReadFile(filepath.Join(skillsDir, "preserve-skill", "scripts", "helper.py")); serr != nil || string(gotScript) != "print('ok')\n" {
		t.Fatalf("expected untouched scripts/helper.py preserved after partial resource update, err=%v got=%q", serr, string(gotScript))
	}

	// 3. Cross-generation file-vs-directory collision against preserved resource fails BEFORE swap (FIN-F003).
	if _, err := store.SaveDraft(SkillDraft{
		Name:        "preserve-skill",
		Description: "Should fail collision",
		Body:        "# Broken v4",
		Resources: map[string]string{
			"references/GUIDE.md/nested.md": "collides with existing references/guide.md",
		},
	}, true); err == nil {
		t.Fatal("expected SaveDraft overwrite to fail on case-insensitive file/dir collision against preserved resource")
	}
	stillLive, err := os.ReadFile(filepath.Join(skillsDir, "preserve-skill", SkillFileName))
	if err != nil || !strings.Contains(string(stillLive), "# Body v3") {
		t.Fatalf("expected live v3 SKILL.md intact after failed merged collision, err=%v content=%s", err, string(stillLive))
	}

	// 4. Reject conflict when same path is both in Resources and DeleteResources.
	if _, err := store.SaveDraft(SkillDraft{
		Name:            "preserve-skill",
		Description:     "Conflict update+delete",
		Body:            "# Body v4",
		Resources:       map[string]string{"assets/diagram.txt": "new"},
		DeleteResources: []string{"assets/diagram.txt"},
	}, true); err == nil {
		t.Fatal("expected error when same path appears in Resources and DeleteResources")
	}

	// 5. RefineDraft preserves Resources, DeleteResources, and ReplaceAllResources even when LLM returns resources: null.
	prov := &fakeDraftProvider{
		reply: `{
  "name": "preserve-skill",
  "description": "Refined description",
  "allowed_tools": ["list_dir", "read_file"],
  "body": "# Body Refined",
  "resources": null
}`,
	}
	cur := ValidateSkillDraft(SkillDraft{
		Name:            "preserve-skill",
		Description:     "Keep me",
		Body:            "# Body v3",
		Resources:       map[string]string{"assets/diagram.txt": "diagram v1"},
		DeleteResources: []string{"references/extra.md"},
	})
	refined, err := RefineDraft(context.Background(), prov, session.ModelSpec{ID: "dyn-m"}, cur, "Polish wording")
	if err != nil {
		t.Fatalf("RefineDraft failed: %v", err)
	}
	if !refined.Valid || refined.Resources["assets/diagram.txt"] != "diagram v1" || len(refined.DeleteResources) != 1 || refined.DeleteResources[0] != "references/extra.md" {
		t.Fatalf("A15-DBG-001: RefineDraft dropped resources or deleteResources: %+v", refined)
	}

	// 6. ImportFromPath(overwrite=true) uses ReplaceAllResources=true to mirror the source folder cleanly.
	srcRoot := filepath.Join(t.TempDir(), "preserve-skill")
	if err := os.MkdirAll(filepath.Join(srcRoot, "references"), 0o700); err != nil {
		t.Fatalf("mkdir srcRoot: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcRoot, SkillFileName), []byte("---\nname: preserve-skill\ndescription: Imported replacement\n---\n# Imported Body\n"), 0o600); err != nil {
		t.Fatalf("write src SKILL.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcRoot, "references", "imported-only.md"), []byte("fresh"), 0o600); err != nil {
		t.Fatalf("write src ref: %v", err)
	}
	metaImp, err := store.ImportFromPath(srcRoot, true)
	if err != nil {
		t.Fatalf("ImportFromPath overwrite: %v", err)
	}
	if metaImp.HasScripts || metaImp.ResourceCount != 1 {
		t.Fatalf("expected ImportFromPath(overwrite=true) to replace old resources & scripts, got count=%d hasScripts=%v", metaImp.ResourceCount, metaImp.HasScripts)
	}
	if _, err := os.Stat(filepath.Join(skillsDir, "preserve-skill", "assets", "diagram.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected old resource removed on ImportFromPath replace, stat=%v", err)
	}
}
