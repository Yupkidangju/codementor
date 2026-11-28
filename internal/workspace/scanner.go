package workspace

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"codementor/internal/session"
)

const (
	// MaxIndexedFiles caps workspace file indexing per spec.md §10.1.
	MaxIndexedFiles = 10000
	// DefaultProjectMapDepth caps project map tree depth per spec.md §9.1.
	DefaultProjectMapDepth = 4
	// DefaultProjectMapTokens caps project map tokens per spec.md §9.1.
	DefaultProjectMapTokens = 2000
)

var priorityMapDocs = []string{
	"README.md",
	"spec.md",
	"go.mod",
	"package.json",
	"Cargo.toml",
	"pyproject.toml",
}

// Rescan walks the workspace via os.Root, applying Hard Denylist and .gitignore filters.
func (w *Workspace) Rescan() error {
	var matcher *GitIgnoreMatcher
	if f, err := w.root.Open(".gitignore"); err == nil {
		matcher = ParseGitIgnore(f)
		_ = f.Close()
	} else {
		matcher = &GitIgnoreMatcher{}
	}

	var entries []FileEntry
	skipped := 0
	truncated := false
	handoffCount := 0

	rootFS := w.root.FS()
	err := fs.WalkDir(rootFS, ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			skipped++
			return nil
		}
		if rel == "." {
			return nil
		}

		// Never follow symlinks or Windows reparse points (junctions) during indexing.
		lstatInfo, lerr := w.root.Lstat(rel)
		if d.Type()&os.ModeSymlink != 0 || d.Type()&os.ModeIrregular != 0 || lerr != nil || isReparseOrSymlink(lstatInfo) {
			skipped++
			if d.IsDir() || (lstatInfo != nil && lstatInfo.IsDir()) {
				return fs.SkipDir
			}
			return nil
		}

		if IsHardDenied(rel) || matcher.Match(rel, d.IsDir()) {
			skipped++
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			return nil
		}

		if !lstatInfo.Mode().IsRegular() {
			skipped++
			return nil
		}

		if len(entries) >= MaxIndexedFiles {
			truncated = true
			return fs.SkipAll
		}

		info := lstatInfo

		kind, mime, supported := ClassifyFile(rel, nil)
		if !supported {
			// Check first 512 bytes for extensionless text files without loading large binaries.
			if info.Size() <= 256*1024 {
				if head := w.readHeadSafe(rel, 512); len(head) > 0 {
					kind, mime, supported = ClassifyFile(rel, head)
				}
			}
		}
		if !supported {
			skipped++
			return nil
		}

		if strings.HasPrefix(rel, HandoffDirName+"/") && strings.HasSuffix(strings.ToLower(rel), ".md") {
			handoffCount++
		}

		entries = append(entries, FileEntry{
			RelPath:       rel,
			Name:          d.Name(),
			IsDir:         false,
			SizeBytes:     info.Size(),
			Kind:          kind,
			MimeType:      mime,
			EstimatedToks: EstimateTokens(kind, info.Size(), 0),
			ModifiedAt:    info.ModTime().Format(time.RFC3339),
		})
		return nil
	})
	if err != nil {
		return fmt.Errorf("walk workspace: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].RelPath < entries[j].RelPath
	})

	w.mu.Lock()
	w.gitignore = matcher
	w.files = entries
	w.mu.Unlock()

	grounding, rulePrompt, ruleToks, ruleFiles := w.detectGrounding()

	w.mu.Lock()
	w.rulePrompt = rulePrompt
	w.ruleTokens = ruleToks
	w.ruleFiles = ruleFiles
	w.summary = WorkspaceSummary{
		RootPath:      w.rootPath,
		WorkspaceHash: w.workspaceHash,
		TotalFiles:    len(entries),
		SkippedCount:  skipped,
		Truncated:     truncated,
		ReadOnly:      true,
		HandoffDir:    filepath.Join(w.rootPath, HandoffDirName),
		HandoffCount:  handoffCount,
		Grounding:     grounding,
	}
	w.mu.Unlock()
	return nil
}

func (w *Workspace) readHeadSafe(rel string, n int) []byte {
	f, _, err := w.openSafeRegularFile(rel)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf := make([]byte, n)
	readN, _ := f.Read(buf)
	return buf[:readN]
}

// GetTree builds a nested directory/file tree capped at maxDepth (<= 0 means unlimited).
func (w *Workspace) GetTree(maxDepth int) []FileEntry {
	w.mu.RLock()
	files := make([]FileEntry, len(w.files))
	copy(files, w.files)
	w.mu.RUnlock()

	type dirNode struct {
		entry    FileEntry
		children map[string]*dirNode
		files    []FileEntry
	}

	rootNode := &dirNode{
		children: map[string]*dirNode{},
	}

	for _, f := range files {
		segs := strings.Split(f.RelPath, "/")
		curr := rootNode
		depthReached := false
		for i := 0; i < len(segs)-1; i++ {
			if maxDepth > 0 && i+1 >= maxDepth {
				depthReached = true
				break
			}
			dirName := segs[i]
			child, ok := curr.children[dirName]
			if !ok {
				relDir := strings.Join(segs[:i+1], "/")
				child = &dirNode{
					entry: FileEntry{
						RelPath: relDir,
						Name:    dirName,
						IsDir:   true,
					},
					children: map[string]*dirNode{},
				}
				curr.children[dirName] = child
			}
			curr = child
		}
		if !depthReached {
			curr.files = append(curr.files, f)
		}
	}

	var flatten func(n *dirNode) []FileEntry
	flatten = func(n *dirNode) []FileEntry {
		var dirNames []string
		for k := range n.children {
			dirNames = append(dirNames, k)
		}
		sort.Strings(dirNames)

		out := make([]FileEntry, 0, len(dirNames)+len(n.files))
		for _, dn := range dirNames {
			child := n.children[dn]
			entry := child.entry
			entry.Children = flatten(child)
			out = append(out, entry)
		}
		sort.Slice(n.files, func(i, j int) bool {
			return n.files[i].Name < n.files[j].Name
		})
		out = append(out, n.files...)
		return out
	}

	return flatten(rootNode)
}

// SearchFiles matches indexed files by case-insensitive substring in RelPath.
func (w *Workspace) SearchFiles(query string, limit int) []FileEntry {
	if limit <= 0 {
		limit = 30
	}
	q := strings.ToLower(strings.TrimSpace(query))

	w.mu.RLock()
	defer w.mu.RUnlock()

	out := make([]FileEntry, 0, limit)
	for _, f := range w.files {
		if q == "" || strings.Contains(strings.ToLower(f.RelPath), q) {
			out = append(out, f)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// GetWorkspaceEntriesFlat returns indexed entries under prefix within maxDepth relative levels.
func (w *Workspace) GetWorkspaceEntriesFlat(prefix string, maxDepth int, limit int) []FileEntry {
	if limit <= 0 {
		limit = 200
	}
	normPrefix := strings.Trim(strings.ReplaceAll(strings.TrimSpace(prefix), `\`, `/`), "/")
	w.mu.RLock()
	defer w.mu.RUnlock()

	out := make([]FileEntry, 0, min(limit, len(w.files)))
	for _, f := range w.files {
		rel := f.RelPath
		if normPrefix != "" {
			if !strings.HasPrefix(strings.ToLower(rel), strings.ToLower(normPrefix)+"/") {
				continue
			}
			rel = rel[len(normPrefix)+1:]
		}
		if maxDepth > 0 {
			depth := strings.Count(rel, "/") + 1
			if depth > maxDepth {
				continue
			}
		}
		out = append(out, f)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// FindEntry looks up an indexed FileEntry by exact relative path.
func (w *Workspace) FindEntry(relPath string) (FileEntry, bool) {
	norm, err := NormalizeRelPath(relPath)
	if err != nil {
		return FileEntry{}, false
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	for _, f := range w.files {
		if strings.EqualFold(f.RelPath, norm) {
			return f, true
		}
	}
	return FileEntry{}, false
}

// BuildProjectMap builds a compact directory tree and entry-document summary capped at maxTokens.
func (w *Workspace) BuildProjectMap(maxDepth int, maxTokens int) (string, int, error) {
	if maxDepth <= 0 {
		maxDepth = DefaultProjectMapDepth
	}
	if maxTokens <= 0 {
		maxTokens = DefaultProjectMapTokens
	}

	var b strings.Builder
	summary := w.Summary()
	fmt.Fprintf(&b, "Workspace: %s (READ-ONLY, indexed=%d, skipped=%d, truncated=%v)\n\n[Directory Tree (depth<=%d)]\n",
		summary.RootPath, summary.TotalFiles, summary.SkippedCount, summary.Truncated, maxDepth)

	w.mu.RLock()
	files := make([]FileEntry, len(w.files))
	copy(files, w.files)
	w.mu.RUnlock()

	charBudget := int(float64(maxTokens) * 3.5)
	for _, f := range files {
		depth := strings.Count(f.RelPath, "/") + 1
		if depth > maxDepth {
			continue
		}
		line := fmt.Sprintf("- %s (%s, %dB)\n", f.RelPath, f.Kind, f.SizeBytes)
		if b.Len()+len(line) > charBudget*60/100 {
			b.WriteString("... (tree truncated by project map budget)\n")
			break
		}
		b.WriteString(line)
	}

	// Append entry docs head if budget permits.
	for _, docName := range priorityMapDocs {
		if b.Len() >= charBudget-256 {
			break
		}
		res, err := w.ReadFileLines(docName, 1, 60)
		if err != nil {
			continue
		}
		header := fmt.Sprintf("\n[Entry Doc: %s (L1-%d)]\n", res.RelPath, res.EndLine)
		remaining := charBudget - b.Len() - len(header) - 8
		if remaining <= 128 {
			break
		}
		snippet := res.Content
		if len(snippet) > remaining {
			snippet = snippet[:remaining] + "\n..."
		}
		b.WriteString(header)
		b.WriteString(snippet)
		if !strings.HasSuffix(snippet, "\n") {
			b.WriteByte('\n')
		}
	}

	out := b.String()
	return out, EstimateTokens(session.KindText, int64(len(out)), 0), nil
}
