package workspace

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"codementor/internal/session"
)

const (
	MaxReadLines          = 300
	MaxReadBytes          = 64 * 1024
	MaxTotalLineScanBytes = 4 * 1024 * 1024
	MaxSearchMatches      = 50
	MaxSearchFileBytes    = 1024 * 1024
	MaxSearchRegexRunes   = 200
	MaxSearchContextLines = 2
)

var (
	ErrDeniedPath = errors.New("path is blocked by security denylist or gitignore")
	ErrBinaryFile = errors.New("file is binary and cannot be read as UTF-8 text")
	ErrPathEscape = errors.New("invalid or escaping relative path")
	ErrFileTooBig = errors.New("file exceeds allowed size limit")
)

// ReadFileResult represents a bounded slice of lines read from a workspace text file.
type ReadFileResult struct {
	RelPath         string `json:"relPath"`
	StartLine       int    `json:"startLine"`
	EndLine         int    `json:"endLine"`
	TotalLines      int    `json:"totalLines"`
	TotalLinesKnown bool   `json:"totalLinesKnown"`
	Truncated       bool   `json:"truncated"`
	BytesRead       int    `json:"bytesRead"`
	Content         string `json:"content"`
}

// TextMatch represents a single line hit from SearchText / SearchTextWithOptions.
type TextMatch struct {
	RelPath       string   `json:"relPath"`
	LineNumber    int      `json:"lineNumber"`
	Snippet       string   `json:"snippet"`
	ContextBefore []string `json:"contextBefore,omitempty"`
	ContextAfter  []string `json:"contextAfter,omitempty"`
}

// SearchTextOptions configures SearchTextWithOptions behavior.
type SearchTextOptions struct {
	Query        string `json:"query"`
	GlobFilter   string `json:"glob_filter,omitempty"`
	Regex        bool   `json:"regex,omitempty"`
	PathPrefix   string `json:"path_prefix,omitempty"`
	ContextLines int    `json:"context_lines,omitempty"`
}

// readLinePrefix reads one logical line from r, storing up to maxKeep bytes (excluding trailing CR/LF)
// without failing on arbitrarily long single lines, while counting the full line byte length and trailing LF.
func readLinePrefix(r *bufio.Reader, maxKeep int) (prefix []byte, fullLen int, rawBytes int, endedWithLF bool, eof bool, err error) {
	var buf []byte
	for {
		frag, rerr := r.ReadSlice('\n')
		if len(frag) > 0 {
			fullLen += len(frag)
			rawBytes += len(frag)
			endedWithLF = frag[len(frag)-1] == '\n'
			if len(buf) < maxKeep+2 {
				need := (maxKeep + 2) - len(buf)
				if len(frag) > need {
					buf = append(buf, frag[:need]...)
				} else {
					buf = append(buf, frag...)
				}
			}
		}
		if rerr == bufio.ErrBufferFull {
			continue
		}
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, fullLen, rawBytes, endedWithLF, false, rerr
		}
		if errors.Is(rerr, io.EOF) && fullLen == 0 {
			return nil, 0, 0, false, true, nil
		}
		break
	}
	if fullLen > 0 && len(buf) > 0 {
		if buf[len(buf)-1] == '\n' {
			buf = buf[:len(buf)-1]
			fullLen--
		}
		if len(buf) > 0 && buf[len(buf)-1] == '\r' {
			buf = buf[:len(buf)-1]
			fullLen--
		}
	}
	return buf, fullLen, rawBytes, endedWithLF, false, nil
}

func countRemainingLines(r *bufio.Reader, lineNo int, lastLineHadLF bool, remainingBudget int64) (int, bool, error) {
	total := lineNo
	if !lastLineHadLF {
		return total, true, nil
	}
	if remainingBudget <= 0 {
		return total, false, nil
	}
	buf := make([]byte, 32*1024)
	pendingUnterminated := false
	for remainingBudget > 0 {
		toRead := len(buf)
		if int64(toRead) > remainingBudget {
			toRead = int(remainingBudget)
		}
		n, rerr := r.Read(buf[:toRead])
		if n > 0 {
			chunk := buf[:n]
			remainingBudget -= int64(n)
			total += bytes.Count(chunk, []byte{'\n'})
			pendingUnterminated = chunk[n-1] != '\n'
		}
		if errors.Is(rerr, io.EOF) {
			if pendingUnterminated {
				total++
			}
			return total, true, nil
		}
		if rerr != nil {
			return total, false, rerr
		}
	}
	var probe [1]byte
	n, rerr := r.Read(probe[:])
	if n == 0 && errors.Is(rerr, io.EOF) {
		if pendingUnterminated {
			total++
		}
		return total, true, nil
	}
	if pendingUnterminated {
		total++
	}
	return total, false, nil
}

func clipSnippetUTF8(raw string, maxBytes int) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) <= maxBytes {
		return trimmed
	}
	return string(TrimTrailingPartialUTF8([]byte(trimmed[:maxBytes]))) + "..."
}

// ReadFileLines reads a bounded 1-based line range from relPath via verified os.Root regular-file checks.
// Enforces Hard Denylist, .gitignore, link/reparse block, binary detection, MaxReadLines (300), and MaxReadBytes (64 KiB).
// Single lines exceeding MaxReadBytes return a UTF-8 safe prefix + notice instead of empty 0-byte output.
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

	reader := bufio.NewReaderSize(f, 32*1024)
	const singleLineNotice = "\n[single line truncated at 64 KiB]\n"

	var out strings.Builder
	lineNo := 0
	actualStart := 0
	actualEnd := 0
	truncated := false
	stopAppending := false
	totalKnown := true
	var bytesScanned int64

	for {
		lineBytes, fullLineLen, rawBytes, endedWithLF, eof, rerr := readLinePrefix(reader, MaxReadBytes)
		if rerr != nil {
			return ReadFileResult{}, fmt.Errorf("scan %s: %w", norm, rerr)
		}
		if eof {
			break
		}
		bytesScanned += int64(rawBytes)
		lineNo++
		if lineNo < startLine {
			continue
		}
		if stopAppending || lineNo > endLine {
			truncated = true
			total, known, cerr := countRemainingLines(reader, lineNo, endedWithLF, int64(MaxTotalLineScanBytes)-bytesScanned)
			if cerr != nil {
				return ReadFileResult{}, fmt.Errorf("scan remaining %s: %w", norm, cerr)
			}
			lineNo = total
			totalKnown = known
			break
		}

		addLen := fullLineLen + 1
		if fullLineLen > MaxReadBytes || out.Len()+addLen > MaxReadBytes {
			if out.Len() == 0 {
				maxPrefix := MaxReadBytes - len(singleLineNotice)
				if maxPrefix < 0 {
					maxPrefix = MaxReadBytes
				}
				cut := lineBytes
				if len(cut) > maxPrefix {
					cut = cut[:maxPrefix]
				}
				cut = TrimTrailingPartialUTF8(cut)
				actualStart = lineNo
				actualEnd = lineNo
				out.Write(cut)
				out.WriteString(singleLineNotice)
				truncated = true
				stopAppending = true
				total, known, cerr := countRemainingLines(reader, lineNo, endedWithLF, int64(MaxTotalLineScanBytes)-bytesScanned)
				if cerr != nil {
					return ReadFileResult{}, fmt.Errorf("scan remaining %s: %w", norm, cerr)
				}
				lineNo = total
				totalKnown = known
				break
			}
			truncated = true
			total, known, cerr := countRemainingLines(reader, lineNo, endedWithLF, int64(MaxTotalLineScanBytes)-bytesScanned)
			if cerr != nil {
				return ReadFileResult{}, fmt.Errorf("scan remaining %s: %w", norm, cerr)
			}
			lineNo = total
			totalKnown = known
			break
		}
		if actualStart == 0 {
			actualStart = lineNo
		}
		actualEnd = lineNo
		out.Write(lineBytes)
		out.WriteByte('\n')
	}

	return ReadFileResult{
		RelPath:         norm,
		StartLine:       actualStart,
		EndLine:         actualEnd,
		TotalLines:      lineNo,
		TotalLinesKnown: totalKnown,
		Truncated:       truncated,
		BytesRead:       out.Len(),
		Content:         out.String(),
	}, nil
}

// SearchText performs case-insensitive literal substring search across eligible text files.
// Enforces Hard Denylist, .gitignore, 1 MiB/file cap, 50-match cap, and ctx deadline/cancellation.
func (w *Workspace) SearchText(ctx context.Context, query string, globFilter string) ([]TextMatch, bool, error) {
	return w.SearchTextWithOptions(ctx, SearchTextOptions{
		Query:      query,
		GlobFilter: globFilter,
	})
}

// SearchTextWithOptions performs case-insensitive literal or Go RE2 regex search across eligible text files
// with optional path_prefix scoping and context_lines (0..2).
func (w *Workspace) SearchTextWithOptions(ctx context.Context, opts SearchTextOptions) ([]TextMatch, bool, error) {
	q := strings.TrimSpace(opts.Query)
	if q == "" {
		return nil, false, errors.New("search query must not be empty")
	}

	var re *regexp.Regexp
	qLower := ""
	if opts.Regex {
		if utf8.RuneCountInString(q) > MaxSearchRegexRunes {
			return nil, false, fmt.Errorf("regex query exceeds max %d characters", MaxSearchRegexRunes)
		}
		var err error
		re, err = regexp.Compile("(?i)" + q)
		if err != nil {
			return nil, false, fmt.Errorf("invalid regex pattern: %w", err)
		}
	} else {
		qLower = strings.ToLower(q)
	}

	normPrefix := ""
	if trimmedPref := strings.TrimSpace(opts.PathPrefix); trimmedPref != "" {
		slashPref := strings.TrimPrefix(strings.ReplaceAll(trimmedPref, `\`, `/`), "./")
		slashPref = strings.TrimRight(slashPref, "/")
		if slashPref != "" && slashPref != "." {
			validated, perr := NormalizeRelPath(slashPref)
			if perr != nil {
				return nil, false, perr
			}
			if werr := w.ensureGitIgnoreVerifiedForPath(validated, true); werr != nil {
				return nil, false, werr
			}
			if IsHardDenied(validated) || w.isIgnored(validated, true) {
				return nil, false, fmt.Errorf("%w: %s", ErrDeniedPath, validated)
			}
			normPrefix = validated
		}
	}
	if werr := w.ensureGitIgnoreVerifiedForPath(normPrefix, true); werr != nil {
		return nil, false, werr
	}

	ctxLines := opts.ContextLines
	if ctxLines < 0 {
		ctxLines = 0
	}
	if ctxLines > MaxSearchContextLines {
		ctxLines = MaxSearchContextLines
	}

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
		if w.isUnverifiedScope(f.RelPath) {
			continue
		}
		if normPrefix != "" && f.RelPath != normPrefix && !strings.HasPrefix(f.RelPath, normPrefix+"/") {
			continue
		}
		if opts.GlobFilter != "" {
			okBase, _ := path.Match(opts.GlobFilter, path.Base(f.RelPath))
			okFull, _ := path.Match(opts.GlobFilter, f.RelPath)
			if !okBase && !okFull {
				continue
			}
		}

		fileMatches, err := w.searchOneFileWithOptions(ctx, f.RelPath, qLower, re, ctxLines, MaxSearchMatches-len(matches))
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

func (w *Workspace) searchOneFileWithOptions(
	ctx context.Context,
	relPath string,
	qLower string,
	re *regexp.Regexp,
	ctxLines int,
	remaining int,
) ([]TextMatch, error) {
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

	reader := bufio.NewReaderSize(f, 32*1024)
	var out []TextMatch
	var beforeRing []string
	type pendingMatch struct {
		idx       int
		remaining int
	}
	var pending []pendingMatch
	lineNo := 0
	reachedCap := false

	for {
		lineBytes, _, _, _, eof, rerr := readLinePrefix(reader, MaxSearchFileBytes)
		if rerr != nil {
			return out, rerr
		}
		if eof {
			break
		}
		lineNo++
		if lineNo%200 == 0 {
			select {
			case <-ctx.Done():
				return out, ctx.Err()
			default:
			}
		}

		line := string(bytes.ToValidUTF8(lineBytes, []byte("")))
		clipped := clipSnippetUTF8(line, 200)

		if len(pending) > 0 {
			nextPending := pending[:0]
			for _, pm := range pending {
				out[pm.idx].ContextAfter = append(out[pm.idx].ContextAfter, clipped)
				pm.remaining--
				if pm.remaining > 0 {
					nextPending = append(nextPending, pm)
				}
			}
			pending = nextPending
		}

		if reachedCap {
			if len(pending) == 0 {
				break
			}
			continue
		}

		matched := false
		if re != nil {
			matched = re.MatchString(line)
		} else {
			matched = strings.Contains(strings.ToLower(line), qLower)
		}
		if matched {
			m := TextMatch{
				RelPath:    relPath,
				LineNumber: lineNo,
				Snippet:    clipped,
			}
			if ctxLines > 0 && len(beforeRing) > 0 {
				m.ContextBefore = append([]string(nil), beforeRing...)
			}
			out = append(out, m)
			if ctxLines > 0 {
				pending = append(pending, pendingMatch{idx: len(out) - 1, remaining: ctxLines})
			}
			if len(out) >= remaining {
				reachedCap = true
				if len(pending) == 0 {
					break
				}
			}
		}

		if ctxLines > 0 {
			if len(beforeRing) >= ctxLines {
				copy(beforeRing, beforeRing[1:])
				beforeRing[len(beforeRing)-1] = clipped
			} else {
				beforeRing = append(beforeRing, clipped)
			}
		}
	}
	return out, nil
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

func (w *Workspace) isUnverifiedScope(rel string) bool {
	w.mu.RLock()
	m := w.gitignore
	w.mu.RUnlock()
	if m == nil {
		return false
	}
	_, bad := m.UnverifiedReason(rel)
	return bad
}
