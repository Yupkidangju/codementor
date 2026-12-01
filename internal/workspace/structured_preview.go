package workspace

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

const (
	// StructuredPreviewThresholdBytes triggers smart preview for large CSV/TSV/JSON/LOG attachments.
	StructuredPreviewThresholdBytes = 16 * 1024
	// StructuredPreviewThresholdLines triggers smart preview when line count exceeds 150.
	StructuredPreviewThresholdLines = 150
	// MaxPreviewScanBytes caps how many leading bytes are scanned to summarize large structured files.
	MaxPreviewScanBytes = 2 * 1024 * 1024
	// MaxStructuredPreviewOutputBytes caps the final UTF-8 smart preview payload returned to models.
	MaxStructuredPreviewOutputBytes = 24 * 1024
)

// BuildStructuredPreview generates a schema/statistical/tail summary for large (>16 KiB or >150 lines)
// .csv, .tsv, .json, and .log attachments via verified os.Root regular-file access.
// Small files return ("", false, nil) so callers keep exact ReadFileLines output.
func (w *Workspace) BuildStructuredPreview(relPath string) (string, bool, error) {
	ext := strings.ToLower(path.Ext(relPath))
	switch ext {
	case ".csv", ".tsv", ".json", ".log":
	default:
		return "", false, nil
	}

	f, norm, err := w.openSafeRegularFile(relPath)
	if err != nil {
		return "", false, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", false, fmt.Errorf("stat %s: %w", norm, err)
	}
	totalBytes := info.Size()

	raw, err := io.ReadAll(io.LimitReader(f, MaxPreviewScanBytes))
	if err != nil {
		return "", false, fmt.Errorf("read %s: %w", norm, err)
	}
	if !IsLikelyText(raw) {
		return "", false, fmt.Errorf("%w: %s", ErrBinaryFile, norm)
	}

	lineCount := bytes.Count(raw, []byte{'\n'})
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		lineCount++
	}
	if totalBytes <= StructuredPreviewThresholdBytes && lineCount <= StructuredPreviewThresholdLines {
		return "", false, nil
	}

	scanTruncated := totalBytes > int64(len(raw))
	var preview string
	switch ext {
	case ".csv", ".tsv":
		preview = summarizeDelimitedFile(norm, raw, ext == ".tsv", totalBytes, scanTruncated)
	case ".json":
		preview = summarizeJSONFile(norm, raw, totalBytes, scanTruncated)
	case ".log":
		tailChunk := raw
		if scanTruncated {
			const tailSeekBytes = 64 * 1024
			offset := totalBytes - tailSeekBytes
			if offset < 0 {
				offset = 0
			}
			if _, serr := f.Seek(offset, io.SeekStart); serr == nil {
				if tb, rerr := io.ReadAll(io.LimitReader(f, tailSeekBytes)); rerr == nil && len(tb) > 0 {
					// Discard partial leading line if we seeked mid-line.
					if offset > 0 {
						if nl := bytes.IndexByte(tb, '\n'); nl >= 0 && nl+1 < len(tb) {
							tb = tb[nl+1:]
						}
					}
					tailChunk = tb
				}
			}
		}
		preview = summarizeLogFile(norm, raw, tailChunk, totalBytes, scanTruncated)
	}

	if len(preview) > MaxStructuredPreviewOutputBytes {
		notice := "\n\n[smart preview truncated at 24 KiB; use read_file or search_text for targeted ranges]"
		avail := MaxStructuredPreviewOutputBytes - len(notice)
		if avail < 0 {
			avail = MaxStructuredPreviewOutputBytes
		}
		preview = string(TrimTrailingPartialUTF8([]byte(preview[:avail]))) + notice
	}
	return preview, true, nil
}

func previewClipUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	return string(TrimTrailingPartialUTF8([]byte(s[:maxBytes]))) + "..."
}

func summarizeDelimitedFile(relPath string, raw []byte, isTSV bool, totalBytes int64, scanTruncated bool) string {
	clean := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if scanTruncated {
		if lastNL := bytes.LastIndexByte(clean, '\n'); lastNL > 0 {
			clean = clean[:lastNL]
		}
	}

	cr := csv.NewReader(bytes.NewReader(clean))
	if isTSV {
		cr.Comma = '\t'
	}
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1

	var rows [][]string
	for {
		rec, err := cr.Read()
		if len(rec) > 0 {
			cp := make([]string, len(rec))
			copy(cp, rec)
			rows = append(rows, cp)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			// Stop cleanly if truncated bytes caused a mid-record error after capturing valid prefix.
			break
		}
	}

	if len(rows) == 0 {
		headText := previewClipUTF8(strings.TrimSpace(string(clean)), 2048)
		return fmt.Sprintf("[Smart Preview (%s): %s | %d bytes | unreadable delimited rows]\n```\n%s\n```",
			strings.ToUpper(strings.TrimPrefix(path.Ext(relPath), ".")), relPath, totalBytes, headText)
	}

	headers := rows[0]
	dataRows := rows[1:]
	type colStats struct {
		missing int
		numCnt  int
		boolCnt int
		strCnt  int
		samples []string
		seen    map[string]bool
	}
	maxCols := min(len(headers), 64)
	stats := make([]colStats, maxCols)
	for i := range stats {
		stats[i].seen = map[string]bool{}
	}

	for _, r := range dataRows {
		for c := 0; c < maxCols; c++ {
			val := ""
			if c < len(r) {
				val = strings.TrimSpace(r[c])
			}
			st := &stats[c]
			if val == "" {
				st.missing++
				continue
			}
			if _, perr := strconv.ParseFloat(val, 64); perr == nil {
				st.numCnt++
			} else if isBoolToken(val) {
				st.boolCnt++
			} else {
				st.strCnt++
			}
			if len(st.samples) < 3 && !st.seen[val] {
				st.seen[val] = true
				st.samples = append(st.samples, strings.ReplaceAll(previewClipUTF8(val, 32), "|", "\\|"))
			}
		}
	}

	kindLabel := "CSV"
	fenceLang := "csv"
	if isTSV {
		kindLabel = "TSV"
		fenceLang = "tsv"
	}

	var b strings.Builder
	rowScope := fmt.Sprintf("%d", len(dataRows))
	if scanTruncated {
		rowScope = fmt.Sprintf("%d+ (scanned first 2 MiB of %d bytes)", len(dataRows), totalBytes)
	}
	fmt.Fprintf(&b, "Format: %s | File: %s | Size: %d bytes | Data Rows: %s | Columns: %d\n\n",
		kindLabel, relPath, totalBytes, rowScope, len(headers))

	b.WriteString("### Column Schema & Statistics\n")
	b.WriteString("| # | Column | Inferred Type | Missing | Samples |\n")
	b.WriteString("| --- | --- | --- | --- | --- |\n")
	for c := 0; c < maxCols; c++ {
		st := &stats[c]
		nonEmpty := st.numCnt + st.boolCnt + st.strCnt
		inferred := "empty"
		switch {
		case nonEmpty == 0:
			inferred = "empty"
		case st.numCnt == nonEmpty:
			inferred = "number"
		case st.boolCnt == nonEmpty:
			inferred = "bool"
		default:
			inferred = "string"
		}
		colName := strings.TrimSpace(headers[c])
		if colName == "" {
			colName = fmt.Sprintf("col_%d", c+1)
		}
		colName = strings.ReplaceAll(previewClipUTF8(colName, 40), "|", "\\|")
		samplesText := "-"
		if len(st.samples) > 0 {
			samplesText = strings.Join(st.samples, ", ")
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %d | %s |\n", c+1, colName, inferred, st.missing, samplesText)
	}
	if len(headers) > maxCols {
		fmt.Fprintf(&b, "\n*(showing %d of %d columns)*\n", maxCols, len(headers))
	}

	sampleLimit := min(len(rows), 21) // header + top 20 data rows
	fmt.Fprintf(&b, "\n### Top %d Data Rows\n```%s\n", max(0, sampleLimit-1), fenceLang)
	var csvBuf strings.Builder
	cw := csv.NewWriter(&csvBuf)
	if isTSV {
		cw.Comma = '\t'
	}
	for i := 0; i < sampleLimit; i++ {
		_ = cw.Write(rows[i])
	}
	cw.Flush()
	b.WriteString(previewClipUTF8(csvBuf.String(), 12*1024))
	if !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}
	b.WriteString("```\n")
	b.WriteString("\nGuidance: Use `read_file(path, start_line, end_line)` to inspect specific row ranges.")
	return b.String()
}

func isBoolToken(s string) bool {
	switch strings.ToLower(s) {
	case "true", "false", "yes", "no":
		return true
	default:
		return false
	}
}

type jsonSchemaNode struct {
	types      map[string]bool
	children   map[string]*jsonSchemaNode
	childOrder []string
}

func newJSONSchemaNode() *jsonSchemaNode {
	return &jsonSchemaNode{
		types:    map[string]bool{},
		children: map[string]*jsonSchemaNode{},
	}
}

type jsonSchemaTracker struct {
	root        *jsonSchemaNode
	uniqueKeys  int
	maxKeys     int
	maxDepth    int
	arrayCount  int
	objectCount int
	samples     []string
}

func summarizeJSONFile(relPath string, raw []byte, totalBytes int64, scanTruncated bool) string {
	clean := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	trimmed := bytes.TrimSpace(clean)

	tracker := &jsonSchemaTracker{
		root:     newJSONSchemaNode(),
		maxKeys:  50,
		maxDepth: 3,
	}

	topType := "unknown"
	if len(trimmed) > 0 {
		switch trimmed[0] {
		case '[':
			topType = "array"
		case '{':
			topType = "object"
		}
	}

	parseJSONStreamSummary(trimmed, tracker)

	var b strings.Builder
	sizeNote := fmt.Sprintf("%d bytes", totalBytes)
	if scanTruncated {
		sizeNote = fmt.Sprintf("%d bytes (scanned first 2 MiB)", totalBytes)
	}
	fmt.Fprintf(&b, "Format: JSON | File: %s | Size: %s | Top-Level: %s", relPath, sizeNote, topType)
	if topType == "array" {
		countText := strconv.Itoa(tracker.arrayCount)
		if scanTruncated {
			countText += "+"
		}
		fmt.Fprintf(&b, " | Array Items: %s", countText)
	} else if topType == "object" {
		countText := strconv.Itoa(tracker.objectCount)
		if scanTruncated {
			countText += "+"
		}
		fmt.Fprintf(&b, " | Top-Level Keys: %s", countText)
	}
	b.WriteString("\n\n")

	if len(tracker.root.childOrder) > 0 {
		b.WriteString("### Key Schema Tree (depth <= 3, max 50 keys)\n```text\n")
		renderJSONSchemaTree(&b, tracker.root, "", 0)
		b.WriteString("```\n\n")
	}

	if len(tracker.samples) > 0 {
		fmt.Fprintf(&b, "### Sample Items (%d)\n```json\n", len(tracker.samples))
		b.WriteString(strings.Join(tracker.samples, "\n---\n"))
		b.WriteString("\n```\n\n")
	} else {
		// Fallback prefix for scalar/unusual JSON
		fmt.Fprintf(&b, "### Prefix Excerpt\n```json\n%s\n```\n\n", previewClipUTF8(string(trimmed), 2048))
	}
	b.WriteString("Guidance: Use `search_text` to locate specific keys/values or `read_file` for targeted slices.")
	return b.String()
}

func parseJSONStreamSummary(data []byte, tr *jsonSchemaTracker) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		tr.root.types[jsonTokenType(tok)] = true
		return
	}

	switch delim {
	case '[':
		elemNode := tr.root.getOrAddChild("[]", tr)
		for dec.More() {
			var v any
			if err := dec.Decode(&v); err != nil {
				// Partial truncated JSON item at 2 MiB boundary: collect prefix fragment as fallback if no samples yet.
				break
			}
			tr.arrayCount++
			observeJSONValue(elemNode, v, 1, tr)
			if len(tr.samples) < 3 {
				if rawItem, merr := json.Marshal(shrinkSampleValue(v, 0)); merr == nil {
					tr.samples = append(tr.samples, previewClipUTF8(string(rawItem), 600))
				}
			}
		}
	case '{':
		for dec.More() {
			ktok, kerr := dec.Token()
			if kerr != nil {
				break
			}
			key, ok := ktok.(string)
			if !ok {
				break
			}
			var v any
			if verr := dec.Decode(&v); verr != nil {
				break
			}
			tr.objectCount++
			child := tr.root.getOrAddChild(key, tr)
			if child != nil {
				observeJSONValue(child, v, 1, tr)
			}
			if len(tr.samples) < 3 {
				if rawVal, merr := json.Marshal(map[string]any{key: shrinkSampleValue(v, 0)}); merr == nil {
					tr.samples = append(tr.samples, previewClipUTF8(string(rawVal), 600))
				}
			}
		}
	}
}

func (n *jsonSchemaNode) getOrAddChild(name string, tr *jsonSchemaTracker) *jsonSchemaNode {
	if existing, ok := n.children[name]; ok {
		return existing
	}
	if tr.uniqueKeys >= tr.maxKeys {
		return nil
	}
	tr.uniqueKeys++
	child := newJSONSchemaNode()
	n.children[name] = child
	n.childOrder = append(n.childOrder, name)
	return child
}

func observeJSONValue(node *jsonSchemaNode, v any, depth int, tr *jsonSchemaTracker) {
	if node == nil {
		return
	}
	switch typed := v.(type) {
	case nil:
		node.types["null"] = true
	case bool:
		node.types["boolean"] = true
	case json.Number, float64, int64:
		node.types["number"] = true
	case string:
		node.types["string"] = true
	case []any:
		node.types["array"] = true
		if depth < tr.maxDepth && len(typed) > 0 {
			itemChild := node.getOrAddChild("[]", tr)
			if itemChild != nil {
				for i := 0; i < min(len(typed), 5); i++ {
					observeJSONValue(itemChild, typed[i], depth+1, tr)
				}
			}
		}
	case map[string]any:
		node.types["object"] = true
		if depth < tr.maxDepth {
			for k, sub := range typed {
				c := node.getOrAddChild(k, tr)
				if c != nil {
					observeJSONValue(c, sub, depth+1, tr)
				}
			}
		}
	}
}

func shrinkSampleValue(v any, depth int) any {
	switch typed := v.(type) {
	case string:
		if len(typed) > 120 {
			return previewClipUTF8(typed, 120)
		}
		return typed
	case []any:
		if depth >= 2 || len(typed) > 3 {
			lim := min(len(typed), 2)
			out := make([]any, 0, lim+1)
			for i := 0; i < lim; i++ {
				out = append(out, shrinkSampleValue(typed[i], depth+1))
			}
			if len(typed) > lim {
				out = append(out, fmt.Sprintf("... (%d more)", len(typed)-lim))
			}
			return out
		}
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = shrinkSampleValue(item, depth+1)
		}
		return out
	case map[string]any:
		if depth >= 3 {
			return "{...}"
		}
		out := make(map[string]any, min(len(typed), 8))
		count := 0
		for k, sub := range typed {
			if count >= 8 {
				out["..."] = fmt.Sprintf("%d more keys", len(typed)-8)
				break
			}
			out[k] = shrinkSampleValue(sub, depth+1)
			count++
		}
		return out
	default:
		return v
	}
}

func renderJSONSchemaTree(b *strings.Builder, node *jsonSchemaNode, indent string, depth int) {
	for _, k := range node.childOrder {
		c := node.children[k]
		typesList := make([]string, 0, len(c.types))
		for _, cand := range []string{"object", "array", "string", "number", "boolean", "null"} {
			if c.types[cand] {
				typesList = append(typesList, cand)
			}
		}
		if len(typesList) == 0 {
			typesList = append(typesList, "any")
		}
		fmt.Fprintf(b, "%s- %s: %s\n", indent, k, strings.Join(typesList, "|"))
		if len(c.childOrder) > 0 && depth < 3 {
			renderJSONSchemaTree(b, c, indent+"  ", depth+1)
		}
	}
}

func jsonTokenType(tok any) string {
	switch tok.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number, float64:
		return "number"
	default:
		return "string"
	}
}

func summarizeLogFile(relPath string, headRaw, tailRaw []byte, totalBytes int64, scanTruncated bool) string {
	headText := strings.ReplaceAll(string(bytes.TrimPrefix(headRaw, []byte{0xEF, 0xBB, 0xBF})), "\r\n", "\n")
	headLines := strings.Split(headText, "\n")
	if len(headLines) > 0 && headLines[len(headLines)-1] == "" {
		headLines = headLines[:len(headLines)-1]
	}

	var fatalCnt, errCnt, warnCnt int
	var recentErrors []string
	appendErrorLine := func(lineRef string) {
		if len(recentErrors) >= 10 {
			copy(recentErrors, recentErrors[1:])
			recentErrors[len(recentErrors)-1] = lineRef
		} else {
			recentErrors = append(recentErrors, lineRef)
		}
	}

	for idx, line := range headLines {
		upper := strings.ToUpper(line)
		hasFatal := strings.Contains(upper, "FATAL")
		hasErr := strings.Contains(upper, "ERROR")
		hasWarn := strings.Contains(upper, "WARN")
		if hasFatal {
			fatalCnt++
		}
		if hasErr {
			errCnt++
		}
		if hasWarn {
			warnCnt++
		}
		if hasFatal || hasErr {
			appendErrorLine(fmt.Sprintf("L%d: %s", idx+1, previewClipUTF8(strings.TrimSpace(line), 220)))
		}
	}

	tailLines := headLines
	tailLabel := "Last 40 Lines"
	if scanTruncated {
		tailText := strings.ReplaceAll(string(tailRaw), "\r\n", "\n")
		tailLines = strings.Split(tailText, "\n")
		if len(tailLines) > 0 && tailLines[len(tailLines)-1] == "" {
			tailLines = tailLines[:len(tailLines)-1]
		}
		tailLabel = "Last 40 Lines (EOF Tail)"
		// Also capture recent FATAL/ERROR hits from EOF tail when head scan stopped at 2 MiB.
		tailStart := max(0, len(tailLines)-200)
		for i := tailStart; i < len(tailLines); i++ {
			upper := strings.ToUpper(tailLines[i])
			if strings.Contains(upper, "FATAL") || strings.Contains(upper, "ERROR") {
				appendErrorLine(fmt.Sprintf("tail+%d: %s", i+1, previewClipUTF8(strings.TrimSpace(tailLines[i]), 220)))
			}
		}
	}

	headEnd := min(len(headLines), 20)
	tailStart := max(0, len(tailLines)-40)

	lineSummary := fmt.Sprintf("%d", len(headLines))
	if scanTruncated {
		lineSummary = fmt.Sprintf("%d+ (head 2 MiB scanned of %d bytes)", len(headLines), totalBytes)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Format: LOG | File: %s | Size: %d bytes | Lines: %s\n", relPath, totalBytes, lineSummary)
	fmt.Fprintf(&b, "Severity Hits (in scanned window): FATAL=%d | ERROR=%d | WARN=%d\n\n", fatalCnt, errCnt, warnCnt)

	b.WriteString("### First 20 Lines (Head)\n```log\n")
	for i := 0; i < headEnd; i++ {
		fmt.Fprintf(&b, "L%d: %s\n", i+1, previewClipUTF8(headLines[i], 240))
	}
	b.WriteString("```\n\n")

	fmt.Fprintf(&b, "### %s\n```log\n", tailLabel)
	for i := tailStart; i < len(tailLines); i++ {
		if scanTruncated {
			fmt.Fprintf(&b, "%s\n", previewClipUTF8(tailLines[i], 240))
		} else {
			fmt.Fprintf(&b, "L%d: %s\n", i+1, previewClipUTF8(tailLines[i], 240))
		}
	}
	b.WriteString("```\n")

	if len(recentErrors) > 0 {
		b.WriteString("\n### Recent FATAL / ERROR Excerpts (up to 10)\n```log\n")
		for _, item := range recentErrors {
			b.WriteString(item)
			b.WriteByte('\n')
		}
		b.WriteString("```\n")
	}

	b.WriteString("\nGuidance: Use `search_text` (with `regex: true`, `context_lines: 2`) or `read_file` for full stack traces.")
	return b.String()
}
