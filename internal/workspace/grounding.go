package workspace

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"codementor/internal/session"
)

// MaxWorkspaceRulesBytes caps combined AGENTS.md / CLAUDE.md bytes injected into the prompt.
const MaxWorkspaceRulesBytes = 24 * 1024

var workspaceRuleCandidates = []string{
	"AGENTS.md",
	"CLAUDE.md",
	".claude/CLAUDE.md",
}

// GroundingKind identifies the active grounding source (local filesystem or passive Git mirror).
type GroundingKind string

const (
	GroundingLocalFS   GroundingKind = "local_fs"
	GroundingGitHub    GroundingKind = "git_github"
	GroundingGitLab    GroundingKind = "git_gitlab"
	GroundingGitCustom GroundingKind = "git_custom"
)

// WorkspaceRuleFile describes a detected workspace instruction file (AGENTS.md / CLAUDE.md).
type WorkspaceRuleFile struct {
	RelPath   string `json:"relPath"`
	SizeBytes int64  `json:"sizeBytes"`
	Truncated bool   `json:"truncated"`
	Snippet   string `json:"snippet"`
}

// GroundingContext describes the active read-only grounding target for UI display and diagnostics.
type GroundingContext struct {
	Kind           GroundingKind       `json:"kind"`
	DisplayLabel   string              `json:"displayLabel"`
	TargetPath     string              `json:"targetPath"`
	GitBranch      string              `json:"gitBranch,omitempty"`
	RemoteHost     string              `json:"remoteHost,omitempty"`
	RemoteRepoSlug string              `json:"remoteRepoSlug,omitempty"`
	CommitSHA      string              `json:"commitSha,omitempty"`
	SyncedAt       string              `json:"syncedAt,omitempty"`
	RuleFiles      []WorkspaceRuleFile `json:"ruleFiles,omitempty"`
}

// detectGrounding inspects .git/HEAD (read-only UI branch hint only) and workspace rule files.
func (w *Workspace) detectGrounding() (GroundingContext, string, int, []WorkspaceRuleFile) {
	gitBranch := w.readGitBranchHint()

	var b strings.Builder
	var ruleFiles []WorkspaceRuleFile
	remaining := MaxWorkspaceRulesBytes

	for _, rel := range workspaceRuleCandidates {
		data, totalBytes, err := w.readRuleFileBounded(rel, remaining+1)
		if err != nil {
			continue
		}
		wasClipped := totalBytes > int64(len(data))
		data, capped := truncateUTF8Bytes(data, remaining)
		truncated := capped || wasClipped
		text := strings.TrimSpace(string(data))
		if text == "" {
			if capped {
				break
			}
			continue
		}
		remaining -= len(data)

		snippet := compactSnippet(text, 140)
		ruleFiles = append(ruleFiles, WorkspaceRuleFile{
			RelPath:   rel,
			SizeBytes: totalBytes,
			Truncated: truncated,
			Snippet:   snippet,
		})

		fmt.Fprintf(&b, "--- [%s] ---\n%s\n", rel, text)
		if truncated {
			b.WriteString("[truncated by 24 KiB workspace rules cap; use read_file if more details are needed]\n")
			break
		}
		b.WriteByte('\n')
		if remaining <= 0 {
			break
		}
	}

	rulesText := strings.TrimSpace(b.String())
	rulesToks := 0
	if rulesText != "" {
		rulesToks = EstimateTokens(session.KindText, int64(len(rulesText)), 0)
	}

	ctx := GroundingContext{
		Kind:         GroundingLocalFS,
		DisplayLabel: "LOCAL",
		TargetPath:   w.rootPath,
		GitBranch:    gitBranch,
		RuleFiles:    ruleFiles,
	}
	w.mu.RLock()
	override := w.groundingOverride
	w.mu.RUnlock()
	if override != nil {
		ctx = *override
		if ctx.Kind == "" {
			ctx.Kind = GroundingLocalFS
		}
		if strings.TrimSpace(ctx.DisplayLabel) == "" {
			ctx.DisplayLabel = "LOCAL"
		}
		if strings.TrimSpace(ctx.TargetPath) == "" {
			ctx.TargetPath = w.rootPath
		}
		if strings.TrimSpace(ctx.GitBranch) == "" {
			ctx.GitBranch = gitBranch
		}
		ctx.RuleFiles = ruleFiles
	}
	return ctx, rulesText, rulesToks, ruleFiles
}

// BuildWorkspaceRulesPrompt returns the cached formatted workspace rules text, token estimate, and metadata.
func (w *Workspace) BuildWorkspaceRulesPrompt() (string, int, []WorkspaceRuleFile) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	copied := make([]WorkspaceRuleFile, len(w.ruleFiles))
	copy(copied, w.ruleFiles)
	return w.rulePrompt, w.ruleTokens, copied
}

func (w *Workspace) readRuleFileBounded(relPath string, maxRead int) ([]byte, int64, error) {
	if maxRead <= 0 {
		return nil, 0, ErrFileTooBig
	}
	// Allow .claude/CLAUDE.md even when .claude/ is listed in .gitignore, while enforcing all
	// os.Root, Hard Denylist, reparse/symlink, and canonical confinement checks.
	bypassGitIgnore := strings.EqualFold(relPath, ".claude/CLAUDE.md")
	f, _, err := w.openSafeRegularFileOpts(relPath, bypassGitIgnore)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(maxRead)))
	if err != nil {
		return nil, 0, err
	}
	if bytes.IndexByte(data, 0x00) >= 0 {
		return nil, 0, ErrBinaryFile
	}
	checked := data
	if info.Size() > int64(len(data)) {
		checked = TrimTrailingPartialUTF8(data)
	}
	if !utf8.Valid(checked) {
		return nil, 0, ErrBinaryFile
	}
	return checked, info.Size(), nil
}

func truncateUTF8Bytes(data []byte, maxBytes int) ([]byte, bool) {
	if maxBytes <= 0 {
		return nil, len(data) > 0
	}
	if len(data) <= maxBytes {
		return data, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(data[cut]) {
		cut--
	}
	return data[:cut], true
}

// readGitBranchHint safely extracts a read-only branch or commit hint from .git/HEAD for WorkspaceStrip.
// .git/ remains permanently blocked for all AI tools, indexing, and attachments.
func (w *Workspace) readGitBranchHint() string {
	if w.root == nil {
		return ""
	}
	gitInfo, err := w.root.Lstat(".git")
	if err != nil || isReparseOrSymlink(gitInfo) || !gitInfo.IsDir() {
		return ""
	}
	headInfo, err := w.root.Lstat(".git/HEAD")
	if err != nil || isReparseOrSymlink(headInfo) || !headInfo.Mode().IsRegular() || headInfo.Size() > 256 {
		return ""
	}

	canonRoot, err := filepath.EvalSymlinks(w.rootPath)
	if err != nil {
		return ""
	}
	canonHead, err := filepath.EvalSymlinks(filepath.Join(w.rootPath, ".git", "HEAD"))
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(canonRoot, canonHead)
	if err != nil || filepath.ToSlash(rel) != ".git/HEAD" {
		return ""
	}

	f, err := w.root.Open(".git/HEAD")
	if err != nil {
		return ""
	}
	defer f.Close()

	fdInfo, err := f.Stat()
	if err != nil || !os.SameFile(headInfo, fdInfo) {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(raw))
	if strings.HasPrefix(line, "ref:") {
		ref := strings.TrimSpace(strings.TrimPrefix(line, "ref:"))
		const headsPrefix = "refs/heads/"
		if strings.HasPrefix(ref, headsPrefix) {
			return strings.TrimPrefix(ref, headsPrefix)
		}
		return filepath.Base(ref)
	}
	if len(line) >= 7 {
		return line[:7]
	}
	return ""
}

func compactSnippet(text string, maxRunes int) string {
	oneLine := strings.Join(strings.Fields(text), " ")
	runes := []rune(oneLine)
	if len(runes) <= maxRunes {
		return oneLine
	}
	return string(runes[:maxRunes]) + "…"
}
