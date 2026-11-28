package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"codementor/internal/session"
)

const HandoffDirName = "_codementor_handoff"

// WorkspaceSummary describes an opened read-only workspace folder.
// Spec: §11.2.
type WorkspaceSummary struct {
	RootPath      string           `json:"rootPath"`
	WorkspaceHash string           `json:"workspaceHash"`
	TotalFiles    int              `json:"totalFiles"`
	SkippedCount  int              `json:"skippedCount"`
	Truncated     bool             `json:"truncated"`
	ReadOnly      bool             `json:"readOnly"`
	HandoffDir    string           `json:"handoffDir"`
	HandoffCount  int              `json:"handoffCount"`
	Grounding     GroundingContext `json:"grounding"`
}

// FileEntry describes a file or folder node in the filtered workspace index.
type FileEntry struct {
	RelPath       string                 `json:"relPath"`
	Name          string                 `json:"name"`
	IsDir         bool                   `json:"isDir"`
	SizeBytes     int64                  `json:"sizeBytes"`
	Kind          session.AttachmentKind `json:"kind"`
	MimeType      string                 `json:"mimeType"`
	EstimatedToks int                    `json:"estimatedToks"`
	ModifiedAt    string                 `json:"modifiedAt"`
	Children      []FileEntry            `json:"children,omitempty"`
}

// Workspace enforces strict read-only access rooted at a user-selected directory
// using Go's os.Root to prevent symlink escapes and path traversal.
type Workspace struct {
	root          *os.Root
	rootPath      string
	workspaceHash string
	gitignore     *GitIgnoreMatcher
	files         []FileEntry
	rulePrompt    string
	ruleTokens    int
	ruleFiles     []WorkspaceRuleFile
	summary       WorkspaceSummary
	mu            sync.RWMutex
}

// Open opens dirPath read-only via os.OpenRoot and indexes eligible files without creating any files inside dirPath.
func Open(dirPath string) (*Workspace, error) {
	if strings.TrimSpace(dirPath) == "" {
		return nil, errors.New("workspace path is empty")
	}

	absPath, err := filepath.Abs(dirPath)
	if err != nil {
		return nil, fmt.Errorf("resolve absolute path: %w", err)
	}
	absPath = filepath.Clean(absPath)

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("stat workspace: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("workspace path is not a directory: %s", absPath)
	}

	root, err := os.OpenRoot(absPath)
	if err != nil {
		return nil, fmt.Errorf("open workspace root: %w", err)
	}

	ws := &Workspace{
		root:          root,
		rootPath:      absPath,
		workspaceHash: ComputeWorkspaceHash(absPath),
	}
	if err := ws.Rescan(); err != nil {
		_ = root.Close()
		return nil, err
	}
	return ws, nil
}

// ComputeWorkspaceHash returns the deterministic 16-char hex hash of absPath.
func ComputeWorkspaceHash(absPath string) string {
	norm := strings.ToLower(filepath.Clean(absPath))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}

// Summary returns the latest WorkspaceSummary snapshot.
func (w *Workspace) Summary() WorkspaceSummary {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.summary
}

// RootPath returns the normalized absolute directory path.
func (w *Workspace) RootPath() string {
	return w.rootPath
}

// WorkspaceHash returns the 16-char workspace identifier.
func (w *Workspace) WorkspaceHash() string {
	return w.workspaceHash
}

// Close releases the underlying os.Root handle.
func (w *Workspace) Close() error {
	if w == nil || w.root == nil {
		return nil
	}
	return w.root.Close()
}

// NormalizeRelPath validates and converts a relative path into slash-delimited form.
// Rejects empty paths, drive letters, Windows ADS colons (':'), NUL bytes, trailing dots/spaces, and '..' traversal.
func NormalizeRelPath(rel string) (string, error) {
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

// openSafeRegularFile validates relPath across three independent layers before returning an open handle:
//  1. String-level Hard Denylist / .gitignore + Windows ADS/dot-alias normalization
//  2. Per-segment Lstat + ReparsePoint (junction/symlink) rejection inside os.Root
//  3. Canonical resolved target check ensuring the final resolved path stays inside canonical root and passes Denylist
func (w *Workspace) openSafeRegularFile(relPath string) (*os.File, string, error) {
	return w.openSafeRegularFileOpts(relPath, false)
}

func (w *Workspace) openSafeRegularFileOpts(relPath string, bypassGitIgnore bool) (*os.File, string, error) {
	norm, err := NormalizeRelPath(relPath)
	if err != nil {
		return nil, "", err
	}
	if IsHardDenied(norm) || (!bypassGitIgnore && w.isIgnored(norm, false)) {
		return nil, "", fmt.Errorf("%w: %s", ErrDeniedPath, norm)
	}
	if w.root == nil {
		return nil, "", ErrPathEscape
	}

	segs := strings.Split(norm, "/")
	var lastInfo os.FileInfo
	for i := range segs {
		prefix := strings.Join(segs[:i+1], "/")
		isDirSeg := i < len(segs)-1
		if IsHardDenied(prefix) || (!bypassGitIgnore && w.isIgnored(prefix, isDirSeg)) {
			return nil, "", fmt.Errorf("%w: %s", ErrDeniedPath, prefix)
		}
		info, lerr := w.root.Lstat(prefix)
		if lerr != nil {
			return nil, "", fmt.Errorf("stat %s: %w", prefix, lerr)
		}
		if isReparseOrSymlink(info) {
			return nil, "", fmt.Errorf("%w: reparse point or symlink blocked (%s)", ErrPathEscape, prefix)
		}
		if isDirSeg && !info.IsDir() {
			return nil, "", fmt.Errorf("%w: expected directory at %s", ErrPathEscape, prefix)
		}
		if !isDirSeg && !info.Mode().IsRegular() {
			return nil, "", fmt.Errorf("%w: target is not a regular file (%s)", ErrPathEscape, prefix)
		}
		lastInfo = info
	}

	canonRoot, rerr := filepath.EvalSymlinks(w.rootPath)
	if rerr != nil {
		return nil, "", fmt.Errorf("resolve canonical workspace root: %w", rerr)
	}
	canonTarget, terr := filepath.EvalSymlinks(filepath.Join(w.rootPath, filepath.FromSlash(norm)))
	if terr != nil {
		return nil, "", fmt.Errorf("resolve target %s: %w", norm, terr)
	}
	relCanon, cerr := filepath.Rel(canonRoot, canonTarget)
	if cerr != nil || relCanon == "." || strings.HasPrefix(relCanon, "..") || filepath.IsAbs(relCanon) {
		return nil, "", fmt.Errorf("%w: canonical escape for %s", ErrPathEscape, norm)
	}
	resolvedRel := filepath.ToSlash(relCanon)
	if IsHardDenied(resolvedRel) || (!bypassGitIgnore && w.isIgnored(resolvedRel, false)) {
		return nil, "", fmt.Errorf("%w: %s", ErrDeniedPath, resolvedRel)
	}

	f, err := w.root.Open(norm)
	if err != nil {
		return nil, "", fmt.Errorf("open %s: %w", norm, err)
	}
	fdInfo, serr := f.Stat()
	if serr != nil || isReparseOrSymlink(fdInfo) || !fdInfo.Mode().IsRegular() || !os.SameFile(lastInfo, fdInfo) {
		_ = f.Close()
		return nil, "", fmt.Errorf("%w: file identity mismatch for %s", ErrPathEscape, norm)
	}
	return f, resolvedRel, nil
}
