package multimodal

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	MaxOfficeArchiveBytes      = 25 * 1024 * 1024 // 25 MiB raw archive cap
	MaxOfficeDecompressedBytes = 50 * 1024 * 1024 // 50 MiB total decompressed Zip-Bomb cap
	MaxOfficeEntries           = 500              // max ZIP entries
	MaxXlsxSheets              = 20               // max sheets extracted per workbook
	MaxXlsxRowsPerSheet        = 2000             // max rows extracted per sheet
	MaxXlsxColsPerRow          = 256              // max columns extracted per row
	maxExcelColIndex           = 16384            // Excel XFD column limit (1-based)
)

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

// ExtractDocx extracts paragraphs, headings, and tables from word/document.xml into Markdown.
func ExtractDocx(data []byte) (string, error) {
	zr, err := openBoundedZip(data)
	if err != nil {
		return "", err
	}
	docFile := findZipEntry(zr, "word/document.xml")
	if docFile == nil {
		return "", fmt.Errorf("%w: missing word/document.xml", ErrInvalidOOXML)
	}
	var totalRead int64
	xmlBytes, err := readZipEntryBounded(docFile, &totalRead)
	if err != nil {
		return "", err
	}
	return parseDocxXML(xmlBytes)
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

// ExtractXlsx extracts worksheets into labeled CSV blocks capped at MaxXlsxSheets and MaxXlsxRowsPerSheet.
func ExtractXlsx(data []byte) (string, error) {
	zr, err := openBoundedZip(data)
	if err != nil {
		return "", err
	}

	var totalRead int64
	var sharedStrings []string
	if ssFile := findZipEntry(zr, "xl/sharedStrings.xml"); ssFile != nil {
		ssBytes, err := readZipEntryBounded(ssFile, &totalRead)
		if err != nil {
			return "", err
		}
		sharedStrings, err = parseSharedStrings(ssBytes)
		if err != nil {
			return "", err
		}
	}

	sheets, err := resolveXlsxSheets(zr, &totalRead)
	if err != nil {
		return "", err
	}
	if len(sheets) == 0 {
		return "", fmt.Errorf("%w: no worksheets found", ErrInvalidOOXML)
	}

	var out strings.Builder
	truncatedSheets := false
	if len(sheets) > MaxXlsxSheets {
		sheets = sheets[:MaxXlsxSheets]
		truncatedSheets = true
	}

	for idx, sh := range sheets {
		zf := findZipEntry(zr, sh.path)
		if zf == nil {
			continue
		}
		rawSheet, err := readZipEntryBounded(zf, &totalRead)
		if err != nil {
			return "", err
		}
		rows, truncatedRows, truncatedCols, err := parseWorksheetRows(rawSheet, sharedStrings)
		if err != nil {
			return "", err
		}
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

	return strings.TrimSpace(out.String()), nil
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
	var cellVal string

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
					cellCol = len(curRow)
					for _, a := range el.Attr {
						switch a.Name.Local {
						case "t":
							cellType = a.Value
						case "r":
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
