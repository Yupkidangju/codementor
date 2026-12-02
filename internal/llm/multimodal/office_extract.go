package multimodal

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"codementor/internal/session"
	"codementor/internal/workspace"
)

const (
	MaxOfficeArchiveBytes      = 25 * 1024 * 1024 // 25 MiB raw archive cap
	MaxOfficeDecompressedBytes = 50 * 1024 * 1024 // 50 MiB total decompressed Zip-Bomb cap
	MaxOfficeEntries           = 500              // max ZIP entries
	MaxXlsxSheets              = 20               // max sheets extracted per workbook
	MaxXlsxRowsPerSheet        = 2000             // max rows extracted per sheet
	MaxXlsxColsPerRow          = 256              // max columns extracted per row
	maxExcelColIndex           = 16384            // Excel XFD column limit (1-based)
	MaxPptxSlides              = 100              // max slides extracted per presentation
	MaxHwpxSections            = 50               // max sections extracted per HWPX document
	MaxNotebookBytes           = 10 * 1024 * 1024 // 10 MiB raw .ipynb JSON cap
	MaxNotebookCells           = 300              // max cells extracted per notebook
	MaxNotebookOutputBytes     = 1024             // max 1 KiB text output per notebook cell
	MaxExtractedTextBytes      = 64 * 1024        // 64 KiB default extracted text cap
	MinExtractedTextBytes      = 8 * 1024         // 8 KiB floor for constrained local models
)

var (
	rePptxSlideEntry  = regexp.MustCompile(`(?i)^ppt/slides/slide([0-9]+)\.xml$`)
	reHwpxSectionFile = regexp.MustCompile(`(?i)^contents/section([0-9]+)\.xml$`)
	reANSIEscape      = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
)

// EffectiveExtractedTextCap computes the UTF-8 byte ceiling for extracted documents,
// scaling down to 40% of UsableInputBudget (floored at 8 KiB, capped at 64 KiB) for smaller local models.
func EffectiveExtractedTextCap(spec session.ModelSpec) int {
	if spec.Provider == "" && spec.ID == "" {
		return MaxExtractedTextBytes
	}
	b := EvaluateBudget(spec, 0)
	// UsableInputBudget * 3.5 bytes/token * 0.40
	scaled := int(float64(b.UsableInputBudget) * 3.5 * 0.40)
	if scaled < MinExtractedTextBytes {
		return MinExtractedTextBytes
	}
	if scaled > MaxExtractedTextBytes {
		return MaxExtractedTextBytes
	}
	return scaled
}

func trimUTF8StringMax(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	return string(workspace.TrimTrailingPartialUTF8([]byte(s[:maxBytes])))
}

// CapExtractedDocument prepends a structural outline (sheet/slide/section/cell summary) and caps
// the total extracted UTF-8 output to maxBytes on a valid UTF-8 rune boundary.
func CapExtractedDocument(outline, body string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = MaxExtractedTextBytes
	}
	cleanOutline := strings.TrimSpace(outline)
	cleanBody := strings.TrimSpace(body)

	if cleanOutline != "" {
		maxOutline := maxBytes / 4
		if maxOutline < 256 {
			maxOutline = min(maxBytes/2, 256)
		}
		if len(cleanOutline) > maxOutline && maxOutline > 16 {
			cleanOutline = strings.TrimSpace(trimUTF8StringMax(cleanOutline, maxOutline-3)) + "..."
		} else if len(cleanOutline) > maxOutline {
			cleanOutline = ""
		}
	}

	prefix := ""
	if cleanOutline != "" {
		prefix = cleanOutline + "\n\n"
	}
	full := prefix + cleanBody
	if cleanBody == "" {
		full = cleanOutline
	}
	origBytes := len(full)
	if origBytes <= maxBytes {
		return full
	}

	// Reserve worst-case footer width first so kept + notice never exceeds maxBytes.
	worstNotice := fmt.Sprintf("\n\n[truncated at %d / %d bytes]", origBytes, origBytes)
	availForPrefixAndBody := maxBytes - len(worstNotice)
	if availForPrefixAndBody <= 0 {
		return trimUTF8StringMax(full, maxBytes)
	}
	if len(prefix) >= availForPrefixAndBody {
		// Edge case when maxBytes is tiny: trim combined document safely.
		return trimUTF8StringMax(full, availForPrefixAndBody) + fmt.Sprintf("\n\n[truncated at %d / %d bytes]", availForPrefixAndBody, origBytes)
	}

	availBody := availForPrefixAndBody - len(prefix)
	bodySlice := trimUTF8StringMax(cleanBody, availBody)
	kept := len(prefix) + len(bodySlice)
	notice := fmt.Sprintf("\n\n[truncated at %d / %d bytes]", kept, origBytes)
	for len(prefix)+len(bodySlice)+len(notice) > maxBytes && len(bodySlice) > 0 {
		over := len(prefix) + len(bodySlice) + len(notice) - maxBytes
		if over >= len(bodySlice) {
			bodySlice = ""
			break
		}
		bodySlice = trimUTF8StringMax(bodySlice, len(bodySlice)-over)
		kept = len(prefix) + len(bodySlice)
		notice = fmt.Sprintf("\n\n[truncated at %d / %d bytes]", kept, origBytes)
	}
	return prefix + bodySlice + notice
}

var (
	// ErrArchiveLimit indicates a malformed or overly large OOXML archive (Zip-Bomb defense).
	ErrArchiveLimit = errors.New("ERR_ARCHIVE_LIMIT: office archive exceeds safety limits")
	ErrInvalidOOXML = errors.New("invalid OOXML document structure")
)

func openBoundedZip(data []byte) (*zip.Reader, error) {
	if int64(len(data)) > MaxOfficeArchiveBytes {
		return nil, fmt.Errorf("%w: archive size %d > %d", ErrArchiveLimit, len(data), MaxOfficeArchiveBytes)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidOOXML, err)
	}
	if len(zr.File) > MaxOfficeEntries {
		return nil, fmt.Errorf("%w: entry count %d > %d", ErrArchiveLimit, len(zr.File), MaxOfficeEntries)
	}
	return zr, nil
}

func readZipEntryBounded(f *zip.File, totalRead *int64) ([]byte, error) {
	remaining := MaxOfficeDecompressedBytes - *totalRead
	if remaining <= 0 {
		return nil, fmt.Errorf("%w: decompressed byte limit exceeded", ErrArchiveLimit)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	b, err := io.ReadAll(io.LimitReader(rc, remaining+1))
	if err != nil {
		return nil, err
	}
	*totalRead += int64(len(b))
	if int64(len(b)) > remaining || *totalRead > MaxOfficeDecompressedBytes {
		return nil, fmt.Errorf("%w: decompressed size exceeds %d bytes", ErrArchiveLimit, MaxOfficeDecompressedBytes)
	}
	return b, nil
}

func findZipEntry(zr *zip.Reader, name string) *zip.File {
	clean := path.Clean(strings.ReplaceAll(name, `\`, `/`))
	for _, f := range zr.File {
		if strings.EqualFold(path.Clean(strings.ReplaceAll(f.Name, `\`, `/`)), clean) {
			return f
		}
	}
	return nil
}

// ExtractDocx extracts paragraphs, headings, and tables from word/document.xml into capped Markdown.
func ExtractDocx(data []byte) (string, error) {
	outline, body, err := extractDocxRaw(data)
	if err != nil {
		return "", err
	}
	return CapExtractedDocument(outline, body, MaxExtractedTextBytes), nil
}

func extractDocxRaw(data []byte) (string, string, error) {
	zr, err := openBoundedZip(data)
	if err != nil {
		return "", "", err
	}
	docFile := findZipEntry(zr, "word/document.xml")
	if docFile == nil {
		return "", "", fmt.Errorf("%w: missing word/document.xml", ErrInvalidOOXML)
	}
	var totalRead int64
	xmlBytes, err := readZipEntryBounded(docFile, &totalRead)
	if err != nil {
		return "", "", err
	}
	body, err := parseDocxXML(xmlBytes)
	if err != nil {
		return "", "", err
	}
	var headings []string
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "#") {
			headings = append(headings, strings.TrimSpace(line))
			if len(headings) >= 12 {
				break
			}
		}
	}
	outline := "[Document Outline: DOCX]"
	if len(headings) > 0 {
		outline += "\nHeadings: " + strings.Join(headings, " | ")
	}
	return outline, body, nil
}

func parseDocxXML(xmlBytes []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var out strings.Builder

	var inParagraph bool
	var pStyle string
	var pBuf strings.Builder

	var inTable bool
	var tableRows [][]string
	var currentRow []string
	var inCell bool
	var cellBuf strings.Builder

	flushParagraph := func() {
		text := strings.TrimSpace(pBuf.String())
		pBuf.Reset()
		if text == "" {
			pStyle = ""
			return
		}
		if inCell {
			if cellBuf.Len() > 0 {
				cellBuf.WriteString(" / ")
			}
			cellBuf.WriteString(strings.ReplaceAll(text, "|", "\\|"))
			pStyle = ""
			return
		}

		prefix := ""
		switch strings.ToLower(pStyle) {
		case "heading1", "title":
			prefix = "# "
		case "heading2":
			prefix = "## "
		case "heading3":
			prefix = "### "
		case "heading4":
			prefix = "#### "
		}
		out.WriteString(prefix)
		out.WriteString(text)
		out.WriteString("\n\n")
		pStyle = ""
	}

	flushTable := func() {
		if len(tableRows) == 0 {
			return
		}
		cols := 0
		for _, r := range tableRows {
			if len(r) > cols {
				cols = len(r)
			}
		}
		if cols == 0 {
			tableRows = nil
			return
		}
		for rIdx, r := range tableRows {
			out.WriteByte('|')
			for c := 0; c < cols; c++ {
				val := ""
				if c < len(r) {
					val = strings.TrimSpace(r[c])
				}
				out.WriteByte(' ')
				out.WriteString(val)
				out.WriteString(" |")
			}
			out.WriteByte('\n')
			if rIdx == 0 {
				out.WriteByte('|')
				for c := 0; c < cols; c++ {
					out.WriteString(" --- |")
				}
				out.WriteByte('\n')
			}
		}
		out.WriteByte('\n')
		tableRows = nil
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("%w: parse document.xml: %v", ErrInvalidOOXML, err)
		}

		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "tbl":
				inTable = true
				tableRows = nil
			case "tr":
				if inTable {
					currentRow = nil
				}
			case "tc":
				if inTable {
					inCell = true
					cellBuf.Reset()
				}
			case "p":
				inParagraph = true
				pStyle = ""
				pBuf.Reset()
			case "pStyle":
				if inParagraph {
					for _, a := range el.Attr {
						if a.Name.Local == "val" {
							pStyle = a.Value
						}
					}
				}
			case "tab":
				if inParagraph {
					pBuf.WriteByte('\t')
				}
			case "br":
				if inParagraph {
					pBuf.WriteByte('\n')
				}
			case "oMath", "oMathPara":
				if inParagraph {
					ommlTxt, oerr := decodeDocxOMMLElement(dec, el.Name.Local)
					if oerr != nil {
						return "", fmt.Errorf("%w: %v", ErrInvalidOOXML, oerr)
					}
					pBuf.WriteString(ommlTxt)
				}
			case "t":
				if inParagraph {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return "", fmt.Errorf("%w: %v", ErrInvalidOOXML, err)
					}
					pBuf.WriteString(s)
				}
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "p":
				if inParagraph {
					flushParagraph()
					inParagraph = false
				}
			case "tc":
				if inCell {
					currentRow = append(currentRow, strings.TrimSpace(cellBuf.String()))
					cellBuf.Reset()
					inCell = false
				}
			case "tr":
				if inTable {
					tableRows = append(tableRows, currentRow)
					currentRow = nil
				}
			case "tbl":
				if inTable {
					flushTable()
					inTable = false
				}
			}
		}
	}

	return strings.TrimSpace(out.String()), nil
}

func decodeDocxOMMLElement(dec *xml.Decoder, rootLocal string) (string, error) {
	depth := 1
	type ommlFrame struct {
		local   string
		text    strings.Builder
		num     string
		den     string
		deg     string
		base    string
		sub     string
		sup     string
		begChr  string
		endChr  string
		inChild string
	}
	var parseNode func(local string) (string, error)
	parseNode = func(local string) (string, error) {
		switch local {
		case "f":
			var numStr, denStr strings.Builder
			cur := ""
			for {
				tok, err := dec.Token()
				if err != nil {
					return "", err
				}
				switch el := tok.(type) {
				case xml.StartElement:
					switch el.Name.Local {
					case "num":
						cur = "num"
					case "den":
						cur = "den"
					case "oMath", "f", "rad", "sSup", "sSub", "sSubSup", "d", "acc", "bar":
						sub, serr := parseNode(el.Name.Local)
						if serr != nil {
							return "", serr
						}
						if cur == "num" {
							numStr.WriteString(sub)
						} else if cur == "den" {
							denStr.WriteString(sub)
						}
					case "t":
						var s string
						if serr := dec.DecodeElement(&s, &el); serr != nil {
							return "", serr
						}
						if cur == "num" {
							numStr.WriteString(s)
						} else if cur == "den" {
							denStr.WriteString(s)
						}
					}
				case xml.EndElement:
					if el.Name.Local == "num" || el.Name.Local == "den" {
						cur = ""
					} else if el.Name.Local == "f" {
						n := strings.TrimSpace(numStr.String())
						d := strings.TrimSpace(denStr.String())
						if strings.ContainsAny(n, "+-*/ ") {
							n = "(" + n + ")"
						}
						if strings.ContainsAny(d, "+-*/ ") {
							d = "(" + d + ")"
						}
						return n + "/" + d, nil
					}
				}
			}

		case "rad":
			var degStr, baseStr strings.Builder
			cur := ""
			for {
				tok, err := dec.Token()
				if err != nil {
					return "", err
				}
				switch el := tok.(type) {
				case xml.StartElement:
					switch el.Name.Local {
					case "deg":
						cur = "deg"
					case "e":
						cur = "e"
					case "oMath", "f", "rad", "sSup", "sSub", "sSubSup", "d", "acc", "bar":
						sub, serr := parseNode(el.Name.Local)
						if serr != nil {
							return "", serr
						}
						if cur == "deg" {
							degStr.WriteString(sub)
						} else if cur == "e" {
							baseStr.WriteString(sub)
						}
					case "t":
						var s string
						if serr := dec.DecodeElement(&s, &el); serr != nil {
							return "", serr
						}
						if cur == "deg" {
							degStr.WriteString(s)
						} else if cur == "e" {
							baseStr.WriteString(s)
						}
					}
				case xml.EndElement:
					if el.Name.Local == "deg" || el.Name.Local == "e" {
						cur = ""
					} else if el.Name.Local == "rad" {
						d := strings.TrimSpace(degStr.String())
						e := strings.TrimSpace(baseStr.String())
						if d != "" {
							return "sqrt[" + d + "](" + e + ")", nil
						}
						return "sqrt(" + e + ")", nil
					}
				}
			}

		case "sSup", "sSub", "sSubSup":
			var baseStr, subStr, supStr strings.Builder
			cur := ""
			for {
				tok, err := dec.Token()
				if err != nil {
					return "", err
				}
				switch el := tok.(type) {
				case xml.StartElement:
					switch el.Name.Local {
					case "e":
						cur = "e"
					case "sub":
						cur = "sub"
					case "sup":
						cur = "sup"
					case "oMath", "f", "rad", "sSup", "sSub", "sSubSup", "d", "acc", "bar":
						nested, serr := parseNode(el.Name.Local)
						if serr != nil {
							return "", serr
						}
						switch cur {
						case "e":
							baseStr.WriteString(nested)
						case "sub":
							subStr.WriteString(nested)
						case "sup":
							supStr.WriteString(nested)
						}
					case "t":
						var s string
						if serr := dec.DecodeElement(&s, &el); serr != nil {
							return "", serr
						}
						switch cur {
						case "e":
							baseStr.WriteString(s)
						case "sub":
							subStr.WriteString(s)
						case "sup":
							supStr.WriteString(s)
						}
					}
				case xml.EndElement:
					if el.Name.Local == "e" || el.Name.Local == "sub" || el.Name.Local == "sup" {
						cur = ""
					} else if el.Name.Local == local {
						out := baseStr.String()
						if s := strings.TrimSpace(subStr.String()); s != "" {
							if len([]rune(s)) > 1 {
								out += "_(" + s + ")"
							} else {
								out += "_" + s
							}
						}
						if s := strings.TrimSpace(supStr.String()); s != "" {
							if len([]rune(s)) > 1 {
								out += "^(" + s + ")"
							} else {
								out += "^" + s
							}
						}
						return out, nil
					}
				}
			}

		case "d":
			beg, end := "(", ")"
			var body strings.Builder
			for {
				tok, err := dec.Token()
				if err != nil {
					return "", err
				}
				switch el := tok.(type) {
				case xml.StartElement:
					switch el.Name.Local {
					case "begChr":
						for _, a := range el.Attr {
							if a.Name.Local == "val" {
								beg = a.Value
							}
						}
					case "endChr":
						for _, a := range el.Attr {
							if a.Name.Local == "val" {
								end = a.Value
							}
						}
					case "f", "rad", "sSup", "sSub", "sSubSup", "d", "acc", "bar":
						nested, serr := parseNode(el.Name.Local)
						if serr != nil {
							return "", serr
						}
						body.WriteString(nested)
					case "t":
						var s string
						if serr := dec.DecodeElement(&s, &el); serr != nil {
							return "", serr
						}
						body.WriteString(s)
					}
				case xml.EndElement:
					if el.Name.Local == "d" {
						return beg + body.String() + end, nil
					}
				}
			}

		case "acc":
			chr := "\u0302"
			var baseStr strings.Builder
			inElem := false
			for {
				tok, err := dec.Token()
				if err != nil {
					return "", err
				}
				switch el := tok.(type) {
				case xml.StartElement:
					switch el.Name.Local {
					case "chr":
						for _, a := range el.Attr {
							if a.Name.Local == "val" && a.Value != "" {
								chr = a.Value
							}
						}
					case "e":
						inElem = true
					case "oMath", "f", "rad", "sSup", "sSub", "sSubSup", "d", "acc", "bar":
						nested, serr := parseNode(el.Name.Local)
						if serr != nil {
							return "", serr
						}
						if inElem {
							baseStr.WriteString(nested)
						}
					case "t":
						var s string
						if serr := dec.DecodeElement(&s, &el); serr != nil {
							return "", serr
						}
						if inElem {
							baseStr.WriteString(s)
						}
					}
				case xml.EndElement:
					if el.Name.Local == "e" {
						inElem = false
					} else if el.Name.Local == "acc" {
						fnName := "acc"
						switch chr {
						case "\u0302", "^", "\u02c6":
							fnName = "hat"
						case "\u0304", "\u00af", "\u02c9":
							fnName = "bar"
						case "\u0303", "~", "\u02dc":
							fnName = "tilde"
						case "\u20d7", "\u2192":
							fnName = "vec"
						case "\u0307", "\u02d9":
							fnName = "dot"
						case "\u0308", "¨":
							fnName = "ddot"
						case "\u030c", "\u02c7":
							fnName = "check"
						case "\u0306", "\u02d8":
							fnName = "breve"
						case "\u0301", "´":
							fnName = "acute"
						case "\u0300", "`":
							fnName = "grave"
						}
						return fnName + "(" + strings.TrimSpace(baseStr.String()) + ")", nil
					}
				}
			}

		case "bar":
			pos := "top"
			var baseStr strings.Builder
			inElem := false
			for {
				tok, err := dec.Token()
				if err != nil {
					return "", err
				}
				switch el := tok.(type) {
				case xml.StartElement:
					switch el.Name.Local {
					case "pos":
						for _, a := range el.Attr {
							if a.Name.Local == "val" && a.Value != "" {
								pos = strings.ToLower(strings.TrimSpace(a.Value))
							}
						}
					case "e":
						inElem = true
					case "oMath", "f", "rad", "sSup", "sSub", "sSubSup", "d", "acc", "bar":
						nested, serr := parseNode(el.Name.Local)
						if serr != nil {
							return "", serr
						}
						if inElem {
							baseStr.WriteString(nested)
						}
					case "t":
						var s string
						if serr := dec.DecodeElement(&s, &el); serr != nil {
							return "", serr
						}
						if inElem {
							baseStr.WriteString(s)
						}
					}
				case xml.EndElement:
					if el.Name.Local == "e" {
						inElem = false
					} else if el.Name.Local == "bar" {
						fnName := "overline"
						if pos == "bot" {
							fnName = "underline"
						}
						return fnName + "(" + strings.TrimSpace(baseStr.String()) + ")", nil
					}
				}
			}

		default:
			var out strings.Builder
			localDepth := depth
			_ = localDepth
			for {
				tok, err := dec.Token()
				if err != nil {
					return "", err
				}
				switch el := tok.(type) {
				case xml.StartElement:
					switch el.Name.Local {
					case "f", "rad", "sSup", "sSub", "sSubSup", "d", "acc", "bar", "oMath":
						nested, serr := parseNode(el.Name.Local)
						if serr != nil {
							return "", serr
						}
						out.WriteString(nested)
					case "t":
						var s string
						if serr := dec.DecodeElement(&s, &el); serr != nil {
							return "", serr
						}
						out.WriteString(s)
					}
				case xml.EndElement:
					if el.Name.Local == local {
						return out.String(), nil
					}
				}
			}
		}
	}
	_ = ommlFrame{}
	return parseNode(rootLocal)
}

// ExtractXlsx extracts worksheets into labeled CSV blocks capped at MaxXlsxSheets, MaxXlsxRowsPerSheet, and CapExtractedDocument.
func ExtractXlsx(data []byte) (string, error) {
	outline, body, err := extractXlsxRaw(data)
	if err != nil {
		return "", err
	}
	return CapExtractedDocument(outline, body, MaxExtractedTextBytes), nil
}

func extractXlsxRaw(data []byte) (string, string, error) {
	zr, err := openBoundedZip(data)
	if err != nil {
		return "", "", err
	}

	var totalRead int64
	var sharedStrings []string
	if ssFile := findZipEntry(zr, "xl/sharedStrings.xml"); ssFile != nil {
		ssBytes, err := readZipEntryBounded(ssFile, &totalRead)
		if err != nil {
			return "", "", err
		}
		sharedStrings, err = parseSharedStrings(ssBytes)
		if err != nil {
			return "", "", err
		}
	}

	sheets, err := resolveXlsxSheets(zr, &totalRead)
	if err != nil {
		return "", "", err
	}
	if len(sheets) == 0 {
		return "", "", fmt.Errorf("%w: no worksheets found", ErrInvalidOOXML)
	}

	totalSheets := len(sheets)
	var out strings.Builder
	truncatedSheets := false
	if len(sheets) > MaxXlsxSheets {
		sheets = sheets[:MaxXlsxSheets]
		truncatedSheets = true
	}

	var sheetNames []string
	for idx, sh := range sheets {
		zf := findZipEntry(zr, sh.path)
		if zf == nil {
			continue
		}
		rawSheet, err := readZipEntryBounded(zf, &totalRead)
		if err != nil {
			return "", "", err
		}
		rows, truncatedRows, truncatedCols, err := parseWorksheetRows(rawSheet, sharedStrings)
		if err != nil {
			return "", "", err
		}
		sheetNames = append(sheetNames, sh.name)
		if idx > 0 {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "## Sheet: %s\n```csv\n", sh.name)
		cw := csv.NewWriter(&out)
		for _, r := range rows {
			_ = cw.Write(r)
		}
		cw.Flush()
		if truncatedRows {
			fmt.Fprintf(&out, "# [truncated after %d rows]\n", MaxXlsxRowsPerSheet)
		}
		if truncatedCols {
			fmt.Fprintf(&out, "# [truncated after %d columns]\n", MaxXlsxColsPerRow)
		}
		out.WriteString("```\n")
	}
	if truncatedSheets {
		fmt.Fprintf(&out, "\n# [truncated after %d sheets]\n", MaxXlsxSheets)
	}

	outline := fmt.Sprintf("[Document Outline: XLSX (%d of %d sheets): %s]", len(sheetNames), totalSheets, strings.Join(sheetNames, ", "))
	return outline, strings.TrimSpace(out.String()), nil
}

type xlsxSheetRef struct {
	name string
	path string
}

func resolveXlsxSheets(zr *zip.Reader, totalRead *int64) ([]xlsxSheetRef, error) {
	wbFile := findZipEntry(zr, "xl/workbook.xml")
	relsFile := findZipEntry(zr, "xl/_rels/workbook.xml.rels")

	rels := map[string]string{}
	if relsFile != nil {
		raw, err := readZipEntryBounded(relsFile, totalRead)
		if err != nil {
			return nil, err
		}
		type relItem struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		}
		var parsed struct {
			Items []relItem `xml:"Relationship"`
		}
		if err := xml.Unmarshal(raw, &parsed); err == nil {
			for _, it := range parsed.Items {
				t := strings.TrimPrefix(strings.ReplaceAll(it.Target, `\`, `/`), "/")
				if !strings.HasPrefix(t, "xl/") {
					t = path.Clean("xl/" + t)
				}
				rels[it.ID] = t
			}
		}
	}

	if wbFile != nil {
		raw, err := readZipEntryBounded(wbFile, totalRead)
		if err != nil {
			return nil, err
		}
		dec := xml.NewDecoder(bytes.NewReader(raw))
		var out []xlsxSheetRef
		for {
			tok, err := dec.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "sheet" {
				var name, rID string
				for _, a := range se.Attr {
					switch a.Name.Local {
					case "name":
						name = a.Value
					case "id":
						rID = a.Value
					}
				}
				if p, ok := rels[rID]; ok {
					if name == "" {
						name = path.Base(p)
					}
					out = append(out, xlsxSheetRef{name: name, path: p})
				}
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}

	// Fallback: enumerate xl/worksheets/sheet*.xml in sorted order.
	var paths []string
	for _, f := range zr.File {
		clean := path.Clean(strings.ReplaceAll(f.Name, `\`, `/`))
		if strings.HasPrefix(strings.ToLower(clean), "xl/worksheets/sheet") && strings.HasSuffix(strings.ToLower(clean), ".xml") {
			paths = append(paths, clean)
		}
	}
	sort.Strings(paths)
	out := make([]xlsxSheetRef, 0, len(paths))
	for _, p := range paths {
		out = append(out, xlsxSheetRef{name: strings.TrimSuffix(path.Base(p), ".xml"), path: p})
	}
	return out, nil
}

func parseSharedStrings(raw []byte) ([]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out []string
	var inSI bool
	var buf strings.Builder

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: sharedStrings: %v", ErrInvalidOOXML, err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "si":
				inSI = true
				buf.Reset()
			case "t":
				if inSI {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return nil, err
					}
					buf.WriteString(s)
				}
			}
		case xml.EndElement:
			if el.Name.Local == "si" && inSI {
				out = append(out, buf.String())
				buf.Reset()
				inSI = false
			}
		}
	}
	return out, nil
}

func parseWorksheetRows(raw []byte, shared []string) ([][]string, bool, bool, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var rows [][]string
	truncatedRows := false
	truncatedCols := false

	var inRow bool
	var curRow []string

	var inCell bool
	var cellType string
	var cellCol int
	var cellRef string
	var cellVal string
	var cellFormula string

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, false, fmt.Errorf("%w: worksheet: %v", ErrInvalidOOXML, err)
		}

		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "row":
				if len(rows) >= MaxXlsxRowsPerSheet {
					truncatedRows = true
					return rows, truncatedRows, truncatedCols, nil
				}
				inRow = true
				curRow = curRow[:0]
			case "c":
				if inRow {
					inCell = true
					cellType = ""
					cellVal = ""
					cellRef = ""
					cellFormula = ""
					cellCol = len(curRow)
					for _, a := range el.Attr {
						switch a.Name.Local {
						case "t":
							cellType = a.Value
						case "r":
							cellRef = strings.TrimSpace(a.Value)
							idx, perr := parseColumnIndex(a.Value)
							if perr != nil {
								return nil, false, false, perr
							}
							if idx >= 0 {
								cellCol = idx
							}
						}
					}
				}
			case "v":
				if inCell {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return nil, false, false, err
					}
					cellVal = s
				}
			case "f":
				if inCell {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return nil, false, false, err
					}
					cellFormula = strings.TrimSpace(s)
				}
			case "t":
				if inCell && cellType == "inlineStr" {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return nil, false, false, err
					}
					cellVal += s
				}
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "c":
				if inCell {
					if cellCol >= MaxXlsxColsPerRow {
						truncatedCols = true
						inCell = false
						continue
					}
					resolved := cellVal
					if cellType == "s" {
						if idx, err := strconv.Atoi(strings.TrimSpace(cellVal)); err == nil && idx >= 0 && idx < len(shared) {
							resolved = shared[idx]
						}
					}
					if resolved == "" && cellFormula != "" {
						expr := strings.TrimPrefix(cellFormula, "=")
						refLabel := cellRef
						if refLabel == "" {
							refLabel = fmt.Sprintf("col%d", cellCol+1)
						}
						resolved = fmt.Sprintf("[formula %s: =%s (uncached)]", refLabel, expr)
					}
					for len(curRow) <= cellCol {
						curRow = append(curRow, "")
					}
					curRow[cellCol] = resolved
					inCell = false
				}
			case "row":
				if inRow {
					rowCopy := make([]string, len(curRow))
					copy(rowCopy, curRow)
					rows = append(rows, rowCopy)
					inRow = false
				}
			}
		}
	}

	return rows, truncatedRows, truncatedCols, nil
}

func parseColumnIndex(cellRef string) (int, error) {
	col := 0
	letters := 0
	for i := 0; i < len(cellRef); i++ {
		ch := cellRef[i]
		if ch >= 'a' && ch <= 'z' {
			ch = ch - 'a' + 'A'
		}
		if ch >= 'A' && ch <= 'Z' {
			letters++
			if letters > 3 {
				return -1, fmt.Errorf("%w: XLSX column reference %q exceeds Excel maximum XFD", ErrArchiveLimit, cellRef)
			}
			col = col*26 + int(ch-'A'+1)
			if col > maxExcelColIndex {
				return -1, fmt.Errorf("%w: XLSX column reference %q exceeds Excel maximum XFD", ErrArchiveLimit, cellRef)
			}
		} else {
			break
		}
	}
	if letters == 0 {
		return -1, nil
	}
	return col - 1, nil
}

type numberedZipEntry struct {
	num  int
	path string
	file *zip.File
}

type nestedTableFrame struct {
	rows    [][]string
	curRow  []string
	inRow   bool
	inCell  bool
	cellBuf strings.Builder
}

func renderMarkdownTable(out *strings.Builder, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return
	}
	for rIdx, r := range rows {
		out.WriteByte('|')
		for c := 0; c < cols; c++ {
			val := ""
			if c < len(r) {
				val = strings.TrimSpace(r[c])
			}
			out.WriteByte(' ')
			out.WriteString(val)
			out.WriteString(" |")
		}
		out.WriteByte('\n')
		if rIdx == 0 {
			out.WriteByte('|')
			for c := 0; c < cols; c++ {
				out.WriteString(" --- |")
			}
			out.WriteByte('\n')
		}
	}
	out.WriteByte('\n')
}

func flattenTableRowsText(rows [][]string) string {
	var rowParts []string
	for _, r := range rows {
		var cells []string
		for _, c := range r {
			t := strings.TrimSpace(c)
			if t != "" {
				cells = append(cells, t)
			}
		}
		if len(cells) > 0 {
			rowParts = append(rowParts, strings.Join(cells, " | "))
		}
	}
	return strings.Join(rowParts, "; ")
}

// parsePresentationOrHwpxXML parses streaming OOXML (<a:p>/<a:t>/<a:tbl>/<a:tr>/<a:tc>)
// and HWPX (<hp:p>/<hp:t>/<hp:tbl>/<hp:tr>/<hp:tc>) XML fragments, flattening nested tables safely.
func parsePresentationOrHwpxXML(xmlBytes []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var out strings.Builder

	var pStack []*strings.Builder
	var tblStack []*nestedTableFrame

	flushTopParagraph := func() {
		if len(pStack) == 0 {
			return
		}
		topP := pStack[len(pStack)-1]
		text := strings.TrimSpace(topP.String())
		topP.Reset()
		if text == "" {
			return
		}
		if len(tblStack) > 0 {
			topT := tblStack[len(tblStack)-1]
			if topT.inCell {
				if topT.cellBuf.Len() > 0 {
					topT.cellBuf.WriteString(" / ")
				}
				topT.cellBuf.WriteString(strings.ReplaceAll(text, "|", "\\|"))
				return
			}
		}
		out.WriteString(text)
		out.WriteString("\n\n")
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("%w: parse xml content: %v", ErrInvalidOOXML, err)
		}

		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "tbl":
				// Emit any pending outer paragraph text before entering nested/top table.
				flushTopParagraph()
				tblStack = append(tblStack, &nestedTableFrame{})
			case "tr":
				if len(tblStack) > 0 {
					topT := tblStack[len(tblStack)-1]
					topT.inRow = true
					topT.curRow = nil
				}
			case "tc":
				if len(tblStack) > 0 {
					topT := tblStack[len(tblStack)-1]
					if topT.inRow {
						topT.inCell = true
						topT.cellBuf.Reset()
					}
				}
			case "p":
				pStack = append(pStack, &strings.Builder{})
			case "tab":
				if len(pStack) > 0 {
					pStack[len(pStack)-1].WriteByte('\t')
				}
			case "br", "lineBreak":
				if len(pStack) > 0 {
					pStack[len(pStack)-1].WriteByte('\n')
				}
			case "t":
				if len(pStack) > 0 {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return "", fmt.Errorf("%w: decode text element: %v", ErrInvalidOOXML, err)
					}
					pStack[len(pStack)-1].WriteString(s)
				}
			}

		case xml.EndElement:
			switch el.Name.Local {
			case "p":
				if len(pStack) > 0 {
					flushTopParagraph()
					pStack = pStack[:len(pStack)-1]
				}
			case "tc":
				if len(tblStack) > 0 {
					topT := tblStack[len(tblStack)-1]
					if topT.inCell {
						topT.curRow = append(topT.curRow, strings.TrimSpace(topT.cellBuf.String()))
						topT.cellBuf.Reset()
						topT.inCell = false
					}
				}
			case "tr":
				if len(tblStack) > 0 {
					topT := tblStack[len(tblStack)-1]
					if topT.inRow {
						topT.rows = append(topT.rows, topT.curRow)
						topT.curRow = nil
						topT.inRow = false
					}
				}
			case "tbl":
				if len(tblStack) > 0 {
					doneT := tblStack[len(tblStack)-1]
					tblStack = tblStack[:len(tblStack)-1]
					if len(tblStack) == 0 {
						renderMarkdownTable(&out, doneT.rows)
					} else {
						parentT := tblStack[len(tblStack)-1]
						flat := flattenTableRowsText(doneT.rows)
						if flat != "" && parentT.inCell {
							if parentT.cellBuf.Len() > 0 {
								parentT.cellBuf.WriteString(" / ")
							}
							parentT.cellBuf.WriteString(strings.ReplaceAll(flat, "|", "\\|"))
						}
					}
				}
			}
		}
	}

	return strings.TrimSpace(out.String()), nil
}

// ExtractPptx extracts slide text, tables, and speaker notes from a PPTX archive into capped Markdown.
func ExtractPptx(data []byte) (string, error) {
	outline, body, err := extractPptxRaw(data)
	if err != nil {
		return "", err
	}
	return CapExtractedDocument(outline, body, MaxExtractedTextBytes), nil
}

type pptxSlideTarget struct {
	fileNum int
	path    string
	file    *zip.File
}

type ooxmlRel struct {
	ID         string `xml:"Id,attr"`
	Type       string `xml:"Type,attr"`
	Target     string `xml:"Target,attr"`
	TargetMode string `xml:"TargetMode,attr"`
}

func parseOOXMLRels(raw []byte) ([]ooxmlRel, error) {
	var parsed struct {
		Items []ooxmlRel `xml:"Relationship"`
	}
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	return parsed.Items, nil
}

func resolveOOXMLRelTarget(basePartPath, target, targetMode string) string {
	if strings.EqualFold(strings.TrimSpace(targetMode), "External") {
		return ""
	}
	cleanTarget := strings.ReplaceAll(strings.TrimSpace(target), `\`, `/`)
	if cleanTarget == "" || strings.Contains(cleanTarget, ":") {
		return ""
	}
	var joined string
	if strings.HasPrefix(cleanTarget, "/") {
		joined = strings.TrimPrefix(path.Clean(cleanTarget), "/")
	} else if basePartPath == "" || basePartPath == "." {
		joined = path.Clean(cleanTarget)
	} else {
		joined = path.Clean(path.Dir(basePartPath) + "/" + cleanTarget)
	}
	joined = strings.TrimPrefix(joined, "./")
	if joined == "" || joined == "." || strings.HasPrefix(joined, "..") || strings.HasPrefix(joined, "/") {
		return ""
	}
	return joined
}

func relsPathForPart(partPath string) string {
	clean := path.Clean(strings.ReplaceAll(partPath, `\`, `/`))
	dir := path.Dir(clean)
	base := path.Base(clean)
	if dir == "." || dir == "" {
		return "_rels/" + base + ".rels"
	}
	return dir + "/_rels/" + base + ".rels"
}

func extractPptxSlideNum(cleanPath string) int {
	m := rePptxSlideEntry.FindStringSubmatch(cleanPath)
	if len(m) != 2 {
		return 0
	}
	num, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	return num
}

func parsePresentationSlideRelIDs(presXML []byte) []string {
	dec := xml.NewDecoder(bytes.NewReader(presXML))
	inSldIdLst := 0
	var relIDs []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if strings.EqualFold(t.Name.Local, "sldIdLst") {
				inSldIdLst++
			} else if inSldIdLst > 0 && strings.EqualFold(t.Name.Local, "sldId") {
				for _, attr := range t.Attr {
					if !strings.EqualFold(attr.Name.Local, "id") {
						continue
					}
					space := strings.ToLower(attr.Name.Space)
					if space == "r" || strings.Contains(space, "relationships") {
						if rid := strings.TrimSpace(attr.Value); rid != "" {
							relIDs = append(relIDs, rid)
						}
						break
					}
				}
			}
		case xml.EndElement:
			if strings.EqualFold(t.Name.Local, "sldIdLst") && inSldIdLst > 0 {
				inSldIdLst--
			}
		}
	}
	return relIDs
}

func resolvePptxPresentationSlides(zr *zip.Reader, totalRead *int64) ([]pptxSlideTarget, error) {
	presPath := "ppt/presentation.xml"
	if rootRelsFile := findZipEntry(zr, "_rels/.rels"); rootRelsFile != nil {
		rawRootRels, err := readZipEntryBounded(rootRelsFile, totalRead)
		if err != nil {
			return nil, err
		}
		if items, uerr := parseOOXMLRels(rawRootRels); uerr == nil {
			for _, it := range items {
				if strings.HasSuffix(strings.ToLower(it.Type), "/officedocument") {
					if target := resolveOOXMLRelTarget("", it.Target, it.TargetMode); target != "" {
						presPath = target
						break
					}
				}
			}
		}
	}

	presFile := findZipEntry(zr, presPath)
	if presFile == nil {
		return nil, nil
	}
	presXML, err := readZipEntryBounded(presFile, totalRead)
	if err != nil {
		return nil, err
	}
	relIDs := parsePresentationSlideRelIDs(presXML)
	if len(relIDs) == 0 {
		return nil, nil
	}

	presRelsFile := findZipEntry(zr, relsPathForPart(presPath))
	if presRelsFile == nil {
		return nil, nil
	}
	rawPresRels, err := readZipEntryBounded(presRelsFile, totalRead)
	if err != nil {
		return nil, err
	}
	relItems, err := parseOOXMLRels(rawPresRels)
	if err != nil {
		return nil, nil
	}

	slideTargetByID := make(map[string]string, len(relItems))
	for _, it := range relItems {
		target := resolveOOXMLRelTarget(presPath, it.Target, it.TargetMode)
		if target == "" {
			continue
		}
		lowerType := strings.ToLower(strings.TrimSpace(it.Type))
		if strings.HasSuffix(lowerType, "/slide") || (lowerType == "" && strings.HasSuffix(strings.ToLower(target), ".xml")) {
			if it.ID != "" {
				slideTargetByID[it.ID] = target
			}
		}
	}

	var ordered []pptxSlideTarget
	seenPaths := make(map[string]bool, len(relIDs))
	for _, rid := range relIDs {
		targetPath, ok := slideTargetByID[rid]
		if !ok {
			continue
		}
		key := strings.ToLower(targetPath)
		if seenPaths[key] {
			continue
		}
		sf := findZipEntry(zr, targetPath)
		if sf == nil {
			continue
		}
		seenPaths[key] = true
		cleanEntry := path.Clean(strings.ReplaceAll(sf.Name, `\`, `/`))
		ordered = append(ordered, pptxSlideTarget{
			fileNum: extractPptxSlideNum(cleanEntry),
			path:    cleanEntry,
			file:    sf,
		})
	}
	return ordered, nil
}

func extractPptxRaw(data []byte) (string, string, error) {
	zr, err := openBoundedZip(data)
	if err != nil {
		return "", "", err
	}

	var totalRead int64
	slides, err := resolvePptxPresentationSlides(zr, &totalRead)
	if err != nil {
		return "", "", err
	}

	// Fallback to slideN.xml numeric ascending order when presentation.xml/sldIdLst rels are absent.
	if len(slides) == 0 {
		for _, f := range zr.File {
			clean := path.Clean(strings.ReplaceAll(f.Name, `\`, `/`))
			num := extractPptxSlideNum(clean)
			if num <= 0 {
				continue
			}
			slides = append(slides, pptxSlideTarget{fileNum: num, path: clean, file: f})
		}
		sort.Slice(slides, func(i, j int) bool {
			if slides[i].fileNum != slides[j].fileNum {
				return slides[i].fileNum < slides[j].fileNum
			}
			return slides[i].path < slides[j].path
		})
	}
	if len(slides) == 0 {
		return "", "", fmt.Errorf("%w: missing ppt/slides/slide*.xml", ErrInvalidOOXML)
	}

	totalSlides := len(slides)
	truncatedSlides := false
	if len(slides) > MaxPptxSlides {
		slides = slides[:MaxPptxSlides]
		truncatedSlides = true
	}

	var out strings.Builder
	var slideTitles []string

	for idx, sl := range slides {
		displayNum := idx + 1
		slideXML, err := readZipEntryBounded(sl.file, &totalRead)
		if err != nil {
			return "", "", err
		}
		slideText, err := parsePresentationOrHwpxXML(slideXML)
		if err != nil {
			return "", "", fmt.Errorf("slide %d: %w", displayNum, err)
		}

		notesText := ""
		notesPath, err := resolvePptxNotesPath(zr, sl.path, sl.fileNum, &totalRead)
		if err != nil {
			return "", "", err
		}
		if notesPath != "" {
			if nf := findZipEntry(zr, notesPath); nf != nil {
				rawNotes, err := readZipEntryBounded(nf, &totalRead)
				if err != nil {
					return "", "", err
				}
				parsedNotes, err := parsePresentationOrHwpxXML(rawNotes)
				if err == nil {
					notesText = strings.TrimSpace(parsedNotes)
				}
			}
		}

		if idx > 0 {
			out.WriteString("\n\n")
		}
		fmt.Fprintf(&out, "## Slide %d\n", displayNum)
		if slideText != "" {
			out.WriteString(slideText)
			out.WriteByte('\n')
			firstLine := strings.TrimSpace(strings.SplitN(slideText, "\n", 2)[0])
			if firstLine != "" {
				slideTitles = append(slideTitles, fmt.Sprintf("S%d: %s", displayNum, trimUTF8StringMax(firstLine, 48)))
			}
		} else {
			out.WriteString("(empty slide)\n")
		}
		if notesText != "" {
			out.WriteString("\n### Speaker Notes\n")
			out.WriteString(notesText)
			out.WriteByte('\n')
		}
	}

	if truncatedSlides {
		fmt.Fprintf(&out, "\n[truncated after %d slides (total %d)]\n", MaxPptxSlides, totalSlides)
	}

	outline := fmt.Sprintf("[Document Outline: PPTX (%d of %d slides)]", len(slides), totalSlides)
	if len(slideTitles) > 0 {
		limit := min(len(slideTitles), 10)
		outline += "\nSlides: " + strings.Join(slideTitles[:limit], " | ")
	}
	return outline, strings.TrimSpace(out.String()), nil
}

func resolvePptxNotesPath(zr *zip.Reader, slidePath string, slideFileNum int, totalRead *int64) (string, error) {
	relsPath := relsPathForPart(slidePath)
	if rf := findZipEntry(zr, relsPath); rf != nil {
		raw, err := readZipEntryBounded(rf, totalRead)
		if err != nil {
			return "", err
		}
		if items, uerr := parseOOXMLRels(raw); uerr == nil {
			for _, it := range items {
				if strings.HasSuffix(strings.ToLower(it.Type), "/notesslide") {
					if target := resolveOOXMLRelTarget(slidePath, it.Target, it.TargetMode); target != "" {
						return target, nil
					}
				}
			}
		}
		return "", nil
	}
	if slideFileNum > 0 {
		return fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", slideFileNum), nil
	}
	return "", nil
}

// ExtractHwpx extracts sections and paragraphs/tables (including nested tables) from an HWPX archive into capped Markdown.
func ExtractHwpx(data []byte) (string, error) {
	outline, body, err := extractHwpxRaw(data)
	if err != nil {
		return "", err
	}
	return CapExtractedDocument(outline, body, MaxExtractedTextBytes), nil
}

func extractHwpxRaw(data []byte) (string, string, error) {
	zr, err := openBoundedZip(data)
	if err != nil {
		return "", "", err
	}

	var totalRead int64
	hasValidMime := false
	if mimeEntry := findZipEntry(zr, "mimetype"); mimeEntry != nil {
		rawMime, err := readZipEntryBounded(mimeEntry, &totalRead)
		if err != nil {
			return "", "", err
		}
		if strings.TrimSpace(string(rawMime)) != "application/hwp+zip" {
			return "", "", fmt.Errorf("%w: invalid HWPX mimetype %q", ErrInvalidOOXML, strings.TrimSpace(string(rawMime)))
		}
		hasValidMime = true
	}

	var sections []numberedZipEntry
	for _, f := range zr.File {
		clean := path.Clean(strings.ReplaceAll(f.Name, `\`, `/`))
		m := reHwpxSectionFile.FindStringSubmatch(clean)
		if len(m) != 2 {
			continue
		}
		num, convErr := strconv.Atoi(m[1])
		if convErr != nil {
			continue
		}
		sections = append(sections, numberedZipEntry{num: num, path: clean, file: f})
	}
	if len(sections) == 0 {
		return "", "", fmt.Errorf("%w: missing Contents/section*.xml", ErrInvalidOOXML)
	}
	if !hasValidMime && findZipEntry(zr, "Contents/section0.xml") == nil {
		return "", "", fmt.Errorf("%w: missing HWPX mimetype and Contents/section0.xml", ErrInvalidOOXML)
	}

	sort.Slice(sections, func(i, j int) bool {
		if sections[i].num != sections[j].num {
			return sections[i].num < sections[j].num
		}
		return sections[i].path < sections[j].path
	})

	totalSections := len(sections)
	truncatedSections := false
	if len(sections) > MaxHwpxSections {
		sections = sections[:MaxHwpxSections]
		truncatedSections = true
	}

	var out strings.Builder
	var secNames []string
	for idx, sec := range sections {
		rawXML, err := readZipEntryBounded(sec.file, &totalRead)
		if err != nil {
			return "", "", err
		}
		parsed, err := parsePresentationOrHwpxXML(rawXML)
		if err != nil {
			return "", "", fmt.Errorf("section%d: %w", sec.num, err)
		}
		secNames = append(secNames, fmt.Sprintf("section%d", sec.num))
		if idx > 0 {
			out.WriteString("\n\n")
		}
		fmt.Fprintf(&out, "## Section %d\n", sec.num)
		if parsed != "" {
			out.WriteString(parsed)
			out.WriteByte('\n')
		}
	}
	if truncatedSections {
		fmt.Fprintf(&out, "\n[truncated after %d sections (total %d)]\n", MaxHwpxSections, totalSections)
	}

	outline := fmt.Sprintf("[Document Outline: HWPX (%d of %d sections): %s]", len(sections), totalSections, strings.Join(secNames, ", "))
	return outline, strings.TrimSpace(out.String()), nil
}

// ExtractIpynb extracts Markdown, code cells, and short text/error outputs from a Jupyter notebook,
// stripping all binary image/HTML/base64 outputs cleanly.
func ExtractIpynb(data []byte) (string, error) {
	outline, body, err := extractIpynbRaw(data)
	if err != nil {
		return "", err
	}
	return CapExtractedDocument(outline, body, MaxExtractedTextBytes), nil
}

type ipynbOutput struct {
	OutputType string                     `json:"output_type"`
	Name       string                     `json:"name"`
	Text       json.RawMessage            `json:"text"`
	Data       map[string]json.RawMessage `json:"data"`
	Ename      string                     `json:"ename"`
	Evalue     string                     `json:"evalue"`
	Traceback  []string                   `json:"traceback"`
}

type ipynbCell struct {
	CellType string          `json:"cell_type"`
	Source   json.RawMessage `json:"source"`
	Outputs  []ipynbOutput   `json:"outputs"`
}

func decodeIpynbStringField(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return s
	}
	var lines []string
	if json.Unmarshal(trimmed, &lines) == nil {
		return strings.Join(lines, "")
	}
	return ""
}

func sanitizeNotebookLang(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '+' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "python"
	}
	return b.String()
}

func extractIpynbRaw(data []byte) (string, string, error) {
	if int64(len(data)) > MaxNotebookBytes {
		return "", "", fmt.Errorf("%w: notebook size %d > %d", ErrArchiveLimit, len(data), MaxNotebookBytes)
	}
	clean := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	var doc struct {
		Cells    []ipynbCell `json:"cells"`
		Metadata struct {
			Kernelspec struct {
				Language string `json:"language"`
			} `json:"kernelspec"`
			LanguageInfo struct {
				Name string `json:"name"`
			} `json:"language_info"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(clean, &doc); err != nil {
		return "", "", fmt.Errorf("%w: parse ipynb JSON: %v", ErrInvalidOOXML, err)
	}
	if doc.Cells == nil {
		return "", "", fmt.Errorf("%w: ipynb missing required cells array", ErrInvalidOOXML)
	}

	lang := sanitizeNotebookLang(doc.Metadata.Kernelspec.Language)
	if strings.TrimSpace(doc.Metadata.Kernelspec.Language) == "" && strings.TrimSpace(doc.Metadata.LanguageInfo.Name) != "" {
		lang = sanitizeNotebookLang(doc.Metadata.LanguageInfo.Name)
	}

	totalCells := len(doc.Cells)
	truncatedCells := false
	cells := doc.Cells
	if len(cells) > MaxNotebookCells {
		cells = cells[:MaxNotebookCells]
		truncatedCells = true
	}

	var mdCount, codeCount, otherCount int
	var out strings.Builder

	for idx, cell := range cells {
		cellType := strings.ToLower(strings.TrimSpace(cell.CellType))
		src := strings.TrimRight(decodeIpynbStringField(cell.Source), "\r\n")
		if idx > 0 {
			out.WriteString("\n\n")
		}
		switch cellType {
		case "markdown":
			mdCount++
			fmt.Fprintf(&out, "### Cell %d (markdown)\n", idx+1)
			if src != "" {
				out.WriteString(src)
			}
		case "code":
			codeCount++
			fmt.Fprintf(&out, "### Cell %d (code)\n```%s\n%s\n```", idx+1, lang, src)
			if cellOut := formatIpynbCellOutputs(cell.Outputs); cellOut != "" {
				fmt.Fprintf(&out, "\nOutput:\n```text\n%s\n```", cellOut)
			}
		default:
			otherCount++
			if cellType == "" {
				cellType = "raw"
			}
			fmt.Fprintf(&out, "### Cell %d (%s)\n%s", idx+1, cellType, src)
		}
	}

	if truncatedCells {
		fmt.Fprintf(&out, "\n\n[truncated after %d cells (total %d)]", MaxNotebookCells, totalCells)
	}

	outline := fmt.Sprintf("[Document Outline: Jupyter Notebook (%s) — %d of %d cells (%d code, %d markdown)]",
		lang, len(cells), totalCells, codeCount, mdCount)
	return outline, strings.TrimSpace(out.String()), nil
}

func formatIpynbCellOutputs(outputs []ipynbOutput) string {
	if len(outputs) == 0 {
		return ""
	}
	var buf strings.Builder
	for _, o := range outputs {
		ot := strings.ToLower(strings.TrimSpace(o.OutputType))
		var piece string
		switch ot {
		case "stream":
			piece = decodeIpynbStringField(o.Text)
		case "error":
			var eb strings.Builder
			if o.Ename != "" || o.Evalue != "" {
				fmt.Fprintf(&eb, "%s: %s\n", o.Ename, o.Evalue)
			}
			for i, tb := range o.Traceback {
				if i >= 6 {
					eb.WriteString("...\n")
					break
				}
				eb.WriteString(reANSIEscape.ReplaceAllString(tb, ""))
				eb.WriteByte('\n')
			}
			piece = eb.String()
		case "execute_result", "display_data":
			// Only keep concise text/plain; completely strip image/*, text/html, application/vnd.*, base64 blobs.
			if rawText, ok := o.Data["text/plain"]; ok {
				cand := strings.TrimSpace(decodeIpynbStringField(rawText))
				if cand != "" && !strings.HasPrefix(strings.ToLower(cand), "data:image/") && !looksLikeLargeBase64Blob(cand) {
					piece = cand
				}
			}
		}
		piece = strings.TrimSpace(piece)
		if piece == "" {
			continue
		}
		if buf.Len() > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(piece)
		if buf.Len() > MaxNotebookOutputBytes {
			break
		}
	}
	combined := strings.TrimSpace(buf.String())
	if len(combined) > MaxNotebookOutputBytes {
		marker := "\n[output truncated at 1 KiB]"
		avail := MaxNotebookOutputBytes - len(marker)
		if avail < 0 {
			avail = MaxNotebookOutputBytes
		}
		combined = trimUTF8StringMax(combined, avail) + marker
	}
	return combined
}

func looksLikeLargeBase64Blob(s string) bool {
	if len(s) < 256 {
		return false
	}
	if strings.ContainsAny(s[:min(len(s), 256)], " \t\n\r") {
		return false
	}
	return strings.HasPrefix(s, "iVBORw0KGgo") || strings.HasPrefix(s, "/9j/") || strings.HasPrefix(s, "PHN2Zw") || len(s) > 512
}
