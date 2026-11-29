package workspace

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"

	"codementor/internal/session"
)

const (
	MaxReadLines       = 300
	MaxReadBytes       = 64 * 1024
	MaxSearchMatches   = 50
	MaxSearchFileBytes = 1024 * 1024
)

var (
	ErrDeniedPath = errors.New("path is blocked by security denylist or gitignore")
	ErrBinaryFile = errors.New("file is binary and cannot be read as UTF-8 text")
	ErrPathEscape = errors.New("invalid or escaping relative path")
	ErrFileTooBig = errors.New("file exceeds allowed size limit")
)

// ReadFileResult represents a bounded slice of lines read from a workspace text file.
type ReadFileResult struct {
	RelPath    string `json:"relPath"`
	StartLine  int    `json:"startLine"`
	EndLine    int    `json:"endLine"`
	TotalLines int    `json:"totalLines"`
	Truncated  bool   `json:"truncated"`
	BytesRead  int    `json:"bytesRead"`
	Content    string `json:"content"`
}

// TextMatch represents a single line hit from SearchText.
type TextMatch struct {
	RelPath    string `json:"relPath"`
	LineNumber int    `json:"lineNumber"`
	Snippet    string `json:"snippet"`
}

// ReadFileLines reads a bounded 1-based line range from relPath via verified os.Root regular-file checks.
// Enforces Hard Denylist, .gitignore, link/reparse block, binary detection, MaxReadLines (300), and MaxReadBytes (64 KiB).
func (w *Workspace) ReadFileLines(relPath string, startLine, endLine int) (ReadFileResult, error) {
	if startLine <= 0 {
		startLine = 1
	}
	if endLine <= 0 || endLine < startLine {
		endLine = startLine + MaxReadLines - 1
	}
	if endLine-startLine+1 > MaxReadLines {
		endLine = startLine + MaxReadLines - 1
	}

	f, norm, err := w.openSafeRegularFile(relPath)
	if err != nil {
		return ReadFileResult{}, err
	}
	defer f.Close()

	// Inspect initial chunk for NUL bytes / binary content.
	head := make([]byte, 8192)
	headN, headErr := f.Read(head)
	if headErr != nil && !errors.Is(headErr, io.EOF) {
		return ReadFileResult{}, fmt.Errorf("read header %s: %w", norm, headErr)
	}
	if !IsLikelyText(head[:headN]) {
		return ReadFileResult{}, fmt.Errorf("%w: %s", ErrBinaryFile, norm)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return ReadFileResult{}, fmt.Errorf("seek %s: %w", norm, err)
	}

	scanner := bufio.NewScanner(f)
	// Allow long minified lines up to MaxSearchFileBytes before failing.
	scanner.Buffer(make([]byte, 16*1024), MaxSearchFileBytes)

	var out strings.Builder
	lineNo := 0
	actualStart := 0
	actualEnd := 0
	truncated := false

	for scanner.Scan() {
		lineNo++
		if lineNo < startLine {
			continue
		}
		if lineNo > endLine {
			truncated = true
			continue
		}

		lineText := scanner.Text()
		addLen := len(lineText) + 1
		if out.Len()+addLen > MaxReadBytes {
			truncated = true
			break
		}
		if actualStart == 0 {
			actualStart = lineNo
		}
		actualEnd = lineNo
		out.WriteString(lineText)
		out.WriteByte('\n')
	}
	if err := scanner.Err(); err != nil {
		return ReadFileResult{}, fmt.Errorf("scan %s: %w", norm, err)
	}

	return ReadFileResult{
		RelPath:    norm,
		StartLine:  actualStart,
		EndLine:    actualEnd,
		TotalLines: lineNo,
		Truncated:  truncated,
		BytesRead:  out.Len(),
		Content:    out.String(),
	}, nil
}

// SearchText performs case-insensitive literal substring search across eligible text files.
// Enforces Hard Denylist, .gitignore, 1 MiB/file cap, 50-match cap, and ctx deadline/cancellation.
func (w *Workspace) SearchText(ctx context.Context, query string, globFilter string) ([]TextMatch, bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, false, errors.New("search query must not be empty")
	}
	qLower := strings.ToLower(q)

	var matches []TextMatch
	truncated := false

	w.mu.RLock()
	files := make([]FileEntry, len(w.files))
	copy(files, w.files)
	w.mu.RUnlock()

	for _, f := range files {
		select {
		case <-ctx.Done():
			return matches, true, ctx.Err()
		default:
		}

		if f.Kind != session.KindText || f.SizeBytes > MaxSearchFileBytes {
			continue
		}
		if globFilter != "" {
			okBase, _ := path.Match(globFilter, path.Base(f.RelPath))
			okFull, _ := path.Match(globFilter, f.RelPath)
			if !okBase && !okFull {
				continue
			}
		}

		fileMatches, err := w.searchOneFile(ctx, f.RelPath, qLower, MaxSearchMatches-len(matches))
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return matches, true, err
			}
			continue
		}
		matches = append(matches, fileMatches...)
		if len(matches) >= MaxSearchMatches {
			matches = matches[:MaxSearchMatches]
			truncated = true
			break
		}
	}

	return matches, truncated, nil
}

func (w *Workspace) searchOneFile(ctx context.Context, relPath string, qLower string, remaining int) ([]TextMatch, error) {
	if remaining <= 0 {
		return nil, nil
	}
	f, _, err := w.openSafeRegularFile(relPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.Size() > MaxSearchFileBytes {
		return nil, ErrFileTooBig
	}

	head := make([]byte, 4096)
	n, _ := f.Read(head)
	if !IsLikelyText(head[:n]) {
		return nil, ErrBinaryFile
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 16*1024), MaxSearchFileBytes)

	var out []TextMatch
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		if lineNo%200 == 0 {
			select {
			case <-ctx.Done():
				return out, ctx.Err()
			default:
			}
		}
		line := scanner.Text()
		if strings.Contains(strings.ToLower(line), qLower) {
			snippet := strings.TrimSpace(line)
			if len(snippet) > 200 {
				snippet = string(TrimTrailingPartialUTF8([]byte(snippet[:200]))) + "..."
			}
			out = append(out, TextMatch{
				RelPath:    relPath,
				LineNumber: lineNo,
				Snippet:    snippet,
			})
			if len(out) >= remaining {
				break
			}
		}
	}
	return out, scanner.Err()
}

// InspectAttachment safely opens relPath via os.Root regular-file checks, reads the live
// size and up to 512 header bytes, and re-classifies its media/document identity (IMP-F005).
func (w *Workspace) InspectAttachment(relPath string) (FileEntry, error) {
	f, norm, err := w.openSafeRegularFile(relPath)
	if err != nil {
		return FileEntry{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return FileEntry{}, fmt.Errorf("stat %s: %w", norm, err)
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return FileEntry{}, fmt.Errorf("%w: not a regular file %s", ErrPathEscape, norm)
	}

	var headBuf [512]byte
	headN, headErr := io.ReadFull(f, headBuf[:])
	if headErr != nil && !errors.Is(headErr, io.EOF) && !errors.Is(headErr, io.ErrUnexpectedEOF) {
		return FileEntry{}, fmt.Errorf("read header %s: %w", norm, headErr)
	}
	head := headBuf[:headN]
	kind, mime, ok := ClassifyFile(norm, head)
	if !ok {
		return FileEntry{}, fmt.Errorf("%w: unsupported or spoofed file type %s", ErrBinaryFile, norm)
	}

	return FileEntry{
		RelPath:       norm,
		Name:          path.Base(norm),
		IsDir:         false,
		SizeBytes:     info.Size(),
		Kind:          kind,
		MimeType:      mime,
		EstimatedToks: EstimateTokens(kind, info.Size(), 0),
		ModifiedAt:    info.ModTime().Format(time.RFC3339),
	}, nil
}

// ReadBoundedMedia reads a user-attached file strictly through verified os.Root regular-file checks.
func (w *Workspace) ReadBoundedMedia(relPath string, maxBytes int64) ([]byte, string, session.AttachmentKind, error) {
	f, norm, err := w.openSafeRegularFile(relPath)
	if err != nil {
		return nil, "", "", err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, "", "", fmt.Errorf("stat %s: %w", norm, err)
	}
	if info.IsDir() {
		return nil, "", "", fs.ErrInvalid
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, "", "", fmt.Errorf("%w: %d > %d", ErrFileTooBig, info.Size(), maxBytes)
	}

	limit := info.Size() + 1
	if maxBytes > 0 && maxBytes+1 < limit {
		limit = maxBytes + 1
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, "", "", fmt.Errorf("read %s: %w", norm, err)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, "", "", fmt.Errorf("%w: exceeded %d bytes", ErrFileTooBig, maxBytes)
	}

	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	kind, mime, ok := ClassifyFile(norm, head)
	if !ok {
		return nil, "", "", fmt.Errorf("%w: unsupported or spoofed file type %s", ErrBinaryFile, norm)
	}
	return data, mime, kind, nil
}

func (w *Workspace) isIgnored(rel string, isDir bool) bool {
	w.mu.RLock()
	m := w.gitignore
	w.mu.RUnlock()
	return m.Match(rel, isDir)
}
