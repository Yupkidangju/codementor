package export

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"strings"
	"unicode/utf8"
)

const (
	MaxDocxImages       = 20
	MaxDocxImageBytes   = 5 * 1024 * 1024
	docxPortraitW       = 11906
	docxPortraitH       = 16838
	docxMarginTwips     = 907 // ~16mm margins
	docxPortraitBodyW   = docxPortraitW - 2*docxMarginTwips
	docxLandscapeBodyW  = docxPortraitH - 2*docxMarginTwips
	maxDocxWidthEMU     = 6126480 // ~6.7 inches (portrait printable width)
	maxDocxHeightEMU    = 8229600 // ~9.0 inches
	maxDocxLandWidthEMU = 9144000 // ~10.0 inches (landscape printable width)
	maxDocxLandHeight   = 5486400 // ~6.0 inches
)

func maxDocxTableCols(blocks []ExportBlock) int {
	maxCols := 0
	for _, b := range blocks {
		if b.Kind != BlockTable {
			continue
		}
		for _, r := range b.Rows {
			if len(r) > maxCols {
				maxCols = len(r)
			}
		}
	}
	return maxCols
}

func docxDisplayWidth(s string) int {
	w := 0
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			continue
		}
		if r >= 0x1100 {
			w += 2
		} else {
			w += 1
		}
	}
	return w
}

var (
	ErrEmptyExportContent = errors.New("ERR_EXPORT_EMPTY: 내보낼 콘텐츠가 비어 있습니다")
	ErrTooManyImages      = errors.New("ERR_EXPORT_IMAGE_LIMIT: DOCX 내보내기 이미지는 최대 20개까지 지원됩니다")
)

type docxMedia struct {
	fileName string
	relID    string
	data     []byte
	cxEMU    int64
	cyEMU    int64
	alt      string
}

// BuildDOCX generates a valid OOXML (.docx) archive with pure Go stdlib (0 external dependencies).
func BuildDOCX(req DocxExportRequest) ([]byte, error) {
	if len(req.Blocks) == 0 && strings.TrimSpace(req.Title) == "" {
		return nil, ErrEmptyExportContent
	}

	var mediaList []docxMedia
	var docBody strings.Builder
	isLandscape := maxDocxTableCols(req.Blocks) >= 5
	contentWidthTwips := docxPortraitBodyW
	imgMaxWEMU := int64(maxDocxWidthEMU)
	imgMaxHEMU := int64(maxDocxHeightEMU)
	if isLandscape {
		contentWidthTwips = docxLandscapeBodyW
		imgMaxWEMU = maxDocxLandWidthEMU
		imgMaxHEMU = maxDocxLandHeight
	}

	if title := SanitizeXMLText(strings.TrimSpace(req.Title)); title != "" {
		writeStyledParagraph(&docBody, "Heading1", title, false)
	}

	for _, b := range req.Blocks {
		switch b.Kind {
		case BlockHeading:
			txt := SanitizeXMLText(strings.TrimSpace(b.Text))
			if txt == "" {
				continue
			}
			lvl := b.Level
			if lvl < 1 {
				lvl = 1
			}
			if lvl > 4 {
				lvl = 4
			}
			writeStyledParagraph(&docBody, fmt.Sprintf("Heading%d", lvl), txt, false)

		case BlockParagraph:
			if hasNonEmptyRuns(b.Runs) {
				for _, lineRuns := range splitRunsByNewline(b.Runs) {
					writeStyledParagraphRuns(&docBody, "Normal", lineRuns, "")
				}
				continue
			}
			txt := SanitizeXMLText(b.Text)
			if strings.TrimSpace(txt) == "" {
				continue
			}
			for _, line := range strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n") {
				writeStyledParagraph(&docBody, "Normal", line, true)
			}

		case BlockList:
			if len(b.ListItems) > 0 {
				for i, item := range b.ListItems {
					depth := item.Depth
					if depth < 0 {
						depth = 0
					}
					if depth > 6 {
						depth = 6
					}
					leftTwips := 360 * (depth + 1)
					idx := item.Index
					if item.Ordered && idx <= 0 {
						idx = i + 1
					}
					prefix := listItemPrefix(item.Ordered, depth, idx)
					writeDocxListItem(&docBody, prefix, leftTwips, item.Runs, item.Text)
				}
				continue
			}
			maxItems := max(len(b.Items), len(b.ItemRuns))
			for i := 0; i < maxItems; i++ {
				var runs []TextRun
				if i < len(b.ItemRuns) {
					runs = b.ItemRuns[i]
				}
				fallbackText := ""
				if i < len(b.Items) {
					fallbackText = b.Items[i]
				}
				prefix := listItemPrefix(b.Ordered, 0, i+1)
				writeDocxListItem(&docBody, prefix, 360, runs, fallbackText)
			}

		case BlockBlockquote:
			const quotePPr = `<w:pPr><w:pBdr><w:left w:val="single" w:sz="18" w:space="8" w:color="0F4C81"/></w:pBdr><w:shd w:val="clear" w:color="auto" w:fill="ECEFF2"/><w:ind w:left="280" w:right="120"/><w:spacing w:before="60" w:after="60"/></w:pPr>`
			if hasNonEmptyRuns(b.Runs) {
				for _, lineRuns := range splitRunsByNewline(b.Runs) {
					docBody.WriteString(`<w:p>` + quotePPr)
					for _, r := range lineRuns {
						writeFormattedRun(&docBody, r, "57606A")
					}
					docBody.WriteString(`</w:p>`)
				}
				continue
			}
			clean := SanitizeXMLText(strings.TrimSpace(b.Text))
			if clean == "" {
				continue
			}
			for _, line := range strings.Split(strings.ReplaceAll(clean, "\r\n", "\n"), "\n") {
				docBody.WriteString(`<w:p>` + quotePPr)
				writeFormattedRun(&docBody, TextRun{Text: line}, "57606A")
				docBody.WriteString(`</w:p>`)
			}

		case BlockCode:
			clean := SanitizeXMLText(strings.ReplaceAll(b.Text, "\r\n", "\n"))
			lang := SanitizeXMLText(strings.TrimSpace(b.Language))
			if lang != "" {
				docBody.WriteString(`<w:p><w:pPr><w:shd w:val="clear" w:color="auto" w:fill="ECEFF2"/><w:spacing w:before="80" w:after="0"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:b/><w:sz w:val="18"/><w:color w:val="57606A"/></w:rPr><w:t xml:space="preserve">`)
				docBody.WriteString(xmlEscape(lang))
				docBody.WriteString(`</w:t></w:r></w:p>`)
			}
			for _, line := range strings.Split(strings.TrimRight(clean, "\n"), "\n") {
				docBody.WriteString(`<w:p><w:pPr><w:pBdr><w:left w:val="single" w:sz="4" w:space="6" w:color="D8DDE3"/></w:pBdr><w:shd w:val="clear" w:color="auto" w:fill="F6F7F8"/><w:ind w:left="140" w:right="140"/><w:spacing w:before="0" w:after="20"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:eastAsia="Malgun Gothic" w:cs="Consolas"/><w:sz w:val="18"/><w:color w:val="111315"/></w:rPr><w:t xml:space="preserve">`)
				docBody.WriteString(xmlEscape(line))
				docBody.WriteString(`</w:t></w:r></w:p>`)
			}

		case BlockTable:
			writeDocxTable(&docBody, b.Rows, b.HasHeader, contentWidthTwips)

		case BlockImagePNG:
			if len(mediaList) >= MaxDocxImages {
				return nil, ErrTooManyImages
			}
			imgBytes, err := decodeValidatedPNGForDocx(b.PNGDataBase64)
			if err != nil {
				return nil, err
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(imgBytes))
			if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
				return nil, ErrInvalidImagePayload
			}
			cx := int64(cfg.Width) * 9525
			cy := int64(cfg.Height) * 9525
			if cx > imgMaxWEMU {
				cy = (cy * imgMaxWEMU) / cx
				cx = imgMaxWEMU
			}
			if cy > imgMaxHEMU {
				cx = (cx * imgMaxHEMU) / cy
				cy = imgMaxHEMU
			}
			if cx < 95250 {
				cx = 95250
			}
			if cy < 95250 {
				cy = 95250
			}
			idx := len(mediaList) + 1
			m := docxMedia{
				fileName: fmt.Sprintf("image%d.png", idx),
				relID:    fmt.Sprintf("rId%d", idx+1),
				data:     imgBytes,
				cxEMU:    cx,
				cyEMU:    cy,
				alt:      SanitizeXMLText(b.Alt),
			}
			if m.alt == "" {
				m.alt = fmt.Sprintf("Image %d", idx)
			}
			mediaList = append(mediaList, m)
			writeDocxImage(&docBody, idx, m)
		}
	}

	if docBody.Len() == 0 {
		return nil, ErrEmptyExportContent
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	files := map[string][]byte{
		"[Content_Types].xml":          []byte(buildContentTypesXML(len(mediaList) > 0)),
		"_rels/.rels":                  []byte(rootRelsXML),
		"word/_rels/document.xml.rels": []byte(buildDocumentRelsXML(mediaList)),
		"word/styles.xml":              []byte(wordStylesXML),
		"word/document.xml":            []byte(buildDocumentXML(docBody.String(), isLandscape)),
	}
	for _, m := range mediaList {
		files["word/media/"+m.fileName] = m.data
	}

	orderedNames := []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"word/_rels/document.xml.rels",
		"word/styles.xml",
		"word/document.xml",
	}
	for _, m := range mediaList {
		orderedNames = append(orderedNames, "word/media/"+m.fileName)
	}
	for _, name := range orderedNames {
		fw, err := zw.Create(name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := fw.Write(files[name]); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeValidatedPNGForDocx(raw string) ([]byte, error) {
	cleaned := strings.TrimSpace(raw)
	if idx := strings.Index(cleaned, ";base64,"); idx >= 0 {
		prefix := strings.ToLower(cleaned[:idx])
		if !strings.HasPrefix(prefix, "data:image/png") {
			return nil, ErrInvalidImagePayload
		}
		cleaned = cleaned[idx+len(";base64,"):]
	}
	if cleaned == "" {
		return nil, ErrInvalidImagePayload
	}
	rawBytes, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, ErrInvalidImagePayload
	}
	if len(rawBytes) > MaxDocxImageBytes {
		return nil, fmt.Errorf("%w: PNG image exceeds %d bytes", ErrImageTooLarge, MaxDocxImageBytes)
	}
	if !bytes.HasPrefix(rawBytes, pngMagic) {
		return nil, ErrInvalidImagePayload
	}
	return rawBytes, nil
}

func listItemPrefix(ordered bool, depth, index int) string {
	if ordered {
		if index <= 0 {
			index = 1
		}
		return fmt.Sprintf("%d. ", index)
	}
	switch {
	case depth >= 2:
		return "▪ "
	case depth == 1:
		return "◦ "
	default:
		return "• "
	}
}

func writeDocxListItem(sb *strings.Builder, prefix string, leftTwips int, runs []TextRun, fallbackText string) {
	if hasNonEmptyRuns(runs) {
		for lIdx, lineRuns := range splitRunsByNewline(runs) {
			fmt.Fprintf(sb, `<w:p><w:pPr><w:ind w:left="%d" w:hanging="180"/><w:spacing w:after="60"/></w:pPr>`, leftTwips)
			if lIdx == 0 {
				writeFormattedRun(sb, TextRun{Text: prefix}, "")
			}
			for _, r := range lineRuns {
				writeFormattedRun(sb, r, "")
			}
			sb.WriteString(`</w:p>`)
		}
		return
	}
	clean := SanitizeXMLText(strings.TrimSpace(fallbackText))
	if clean == "" {
		return
	}
	fmt.Fprintf(sb, `<w:p><w:pPr><w:ind w:left="%d" w:hanging="180"/><w:spacing w:after="60"/></w:pPr>`, leftTwips)
	writeFormattedRun(sb, TextRun{Text: prefix + clean}, "")
	sb.WriteString(`</w:p>`)
}

func hasNonEmptyRuns(runs []TextRun) bool {
	for _, r := range runs {
		if strings.TrimSpace(SanitizeXMLText(r.Text)) != "" || strings.TrimSpace(SanitizeXMLText(r.MathTex)) != "" {
			return true
		}
	}
	return false
}

func splitRunsByNewline(runs []TextRun) [][]TextRun {
	lines := [][]TextRun{{}}
	for _, run := range runs {
		if strings.TrimSpace(SanitizeXMLText(run.MathTex)) != "" {
			last := len(lines) - 1
			lines[last] = append(lines[last], run)
			continue
		}
		clean := SanitizeXMLText(strings.ReplaceAll(run.Text, "\r\n", "\n"))
		clean = strings.ReplaceAll(clean, "\r", "\n")
		parts := strings.Split(clean, "\n")
		for idx, part := range parts {
			if idx > 0 {
				lines = append(lines, []TextRun{})
			}
			if part != "" {
				copied := run
				copied.Text = part
				last := len(lines) - 1
				lines[last] = append(lines[last], copied)
			}
		}
	}
	return lines
}

func writeFormattedRun(sb *strings.Builder, run TextRun, baseColor string) {
	if strings.TrimSpace(run.MathTex) != "" {
		if omml := latexToOMML(run.MathTex); omml != "" {
			sb.WriteString(omml)
			return
		}
	}
	txt := SanitizeXMLText(run.Text)
	if txt == "" {
		return
	}
	sb.WriteString(`<w:r>`)
	if run.Code || run.Bold || run.Italic || run.Strike || baseColor != "" {
		sb.WriteString(`<w:rPr>`)
		if run.Code {
			sb.WriteString(`<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:eastAsia="Malgun Gothic" w:cs="Consolas"/>`)
		}
		if run.Bold {
			sb.WriteString(`<w:b/><w:bCs/>`)
		}
		if run.Italic {
			sb.WriteString(`<w:i/><w:iCs/>`)
		}
		if run.Strike {
			sb.WriteString(`<w:strike/>`)
		}
		if baseColor != "" {
			fmt.Fprintf(sb, `<w:color w:val="%s"/>`, xmlEscape(baseColor))
		}
		if run.Code {
			sb.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="F1F3F5"/>`)
		}
		sb.WriteString(`</w:rPr>`)
	}
	sb.WriteString(`<w:t xml:space="preserve">`)
	sb.WriteString(xmlEscape(txt))
	sb.WriteString(`</w:t></w:r>`)
}

func writeStyledParagraphRuns(sb *strings.Builder, styleID string, runs []TextRun, baseColor string) {
	sb.WriteString(`<w:p><w:pPr><w:pStyle w:val="`)
	sb.WriteString(xmlEscape(styleID))
	sb.WriteString(`"/></w:pPr>`)
	if len(runs) == 1 && strings.TrimSpace(runs[0].MathTex) != "" && runs[0].MathDisplay {
		if omml := latexToOMML(runs[0].MathTex); omml != "" {
			sb.WriteString(`<m:oMathPara>` + omml + `</m:oMathPara></w:p>`)
			return
		}
	}
	for _, r := range runs {
		writeFormattedRun(sb, r, baseColor)
	}
	sb.WriteString(`</w:p>`)
}

func writeStyledParagraph(sb *strings.Builder, styleID, text string, preserveSpace bool) {
	sb.WriteString(`<w:p><w:pPr><w:pStyle w:val="`)
	sb.WriteString(xmlEscape(styleID))
	sb.WriteString(`"/></w:pPr><w:r><w:t`)
	if preserveSpace {
		sb.WriteString(` xml:space="preserve"`)
	}
	sb.WriteString(`>`)
	sb.WriteString(xmlEscape(text))
	sb.WriteString(`</w:t></w:r></w:p>`)
}

func computeDocxColWidths(rows [][]string, cols, totalWidthTwips int) []int {
	weights := make([]int, cols)
	sumW := 0
	for c := 0; c < cols; c++ {
		maxLen := 4
		for _, r := range rows {
			if c < len(r) {
				if l := docxDisplayWidth(strings.TrimSpace(r[c])); l > maxLen {
					maxLen = l
				}
			}
		}
		w := min(max(maxLen, 6), 64) + 4
		weights[c] = w
		sumW += w
	}
	widths := make([]int, cols)
	assigned := 0
	minCol := max(720, totalWidthTwips/(cols*3))
	if minCol*cols > totalWidthTwips {
		minCol = totalWidthTwips / cols
	}
	for c := 0; c < cols; c++ {
		w := (totalWidthTwips * weights[c]) / max(sumW, 1)
		if w < minCol {
			w = minCol
		}
		widths[c] = w
		assigned += w
	}
	// Normalize proportionally if minCol bumps exceeded totalWidthTwips, keeping exact total.
	if assigned != totalWidthTwips && assigned > 0 {
		diff := assigned - totalWidthTwips
		// Re-scale to fit exact contentWidthTwips.
		scaledTotal := 0
		for c := 0; c < cols; c++ {
			if diff > 0 {
				widths[c] = max(480, (widths[c]*totalWidthTwips)/assigned)
			}
			scaledTotal += widths[c]
		}
		widths[cols-1] = max(240, widths[cols-1]+totalWidthTwips-scaledTotal)
	}
	return widths
}

func writeDocxTable(sb *strings.Builder, rows [][]string, hasHeader bool, contentWidthTwips int) {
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
	colWidths := computeDocxColWidths(rows, cols, contentWidthTwips)

	fmt.Fprintf(sb, `<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/><w:tblLayout w:type="autofit"/><w:tblBorders>`, contentWidthTwips)
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		fmt.Fprintf(sb, `<w:%s w:val="single" w:sz="6" w:space="0" w:color="D8DDE3"/>`, side)
	}
	sb.WriteString(`</w:tblBorders><w:tblCellMar><w:top w:w="60" w:type="dxa"/><w:left w:w="100" w:type="dxa"/><w:bottom w:w="60" w:type="dxa"/><w:right w:w="100" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
	for _, cw := range colWidths {
		fmt.Fprintf(sb, `<w:gridCol w:w="%d"/>`, cw)
	}
	sb.WriteString(`</w:tblGrid>`)

	for rIdx, row := range rows {
		isHdr := hasHeader && rIdx == 0
		sb.WriteString(`<w:tr><w:trPr><w:cantSplit/>`)
		if isHdr {
			sb.WriteString(`<w:tblHeader/>`)
		}
		sb.WriteString(`</w:trPr>`)
		for cIdx := 0; cIdx < cols; cIdx++ {
			cellText := ""
			if cIdx < len(row) {
				cellText = SanitizeXMLText(strings.TrimSpace(row[cIdx]))
			}
			fmt.Fprintf(sb, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, colWidths[cIdx])
			if isHdr {
				sb.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="F1F3F5"/>`)
			}
			sb.WriteString(`</w:tcPr><w:p><w:pPr><w:spacing w:before="20" w:after="20"/></w:pPr><w:r>`)
			if isHdr {
				sb.WriteString(`<w:rPr><w:b/></w:rPr>`)
			}
			sb.WriteString(`<w:t xml:space="preserve">`)
			sb.WriteString(xmlEscape(cellText))
			sb.WriteString(`</w:t></w:r></w:p></w:tc>`)
		}
		sb.WriteString(`</w:tr>`)
	}
	sb.WriteString(`</w:tbl>`)
}

func writeDocxImage(sb *strings.Builder, imgID int, m docxMedia) {
	fmt.Fprintf(
		sb,
		`<w:p><w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0">`+
			`<wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="%s"/>`+
			`<a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">`+
			`<a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
			`<pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
			`<pic:nvPicPr><pic:cNvPr id="%d" name="%s"/><pic:cNvPicPr/></pic:nvPicPr>`+
			`<pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
			`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr>`+
			`</pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
		m.cxEMU, m.cyEMU, imgID, xmlEscape(m.alt),
		imgID, xmlEscape(m.fileName),
		xmlEscape(m.relID),
		m.cxEMU, m.cyEMU,
	)
}

// SanitizeXMLText strips invalid XML 1.0 characters (control bytes 0x00..0x08, 0x0B, 0x0C, 0x0E..0x1F,
// noncharacters 0xFFFE/0xFFFF, and unpaired UTF-8/surrogates) to prevent malformed OOXML.
func SanitizeXMLText(s string) string {
	if s == "" {
		return ""
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	var out strings.Builder
	out.Grow(len(s))
	for _, r := range s {
		if r == 0x09 || r == 0x0A || r == 0x0D ||
			(r >= 0x20 && r <= 0xD7FF) ||
			(r >= 0xE000 && r <= 0xFFFD) ||
			(r >= 0x10000 && r <= 0x10FFFF) {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func xmlEscape(s string) string {
	s = SanitizeXMLText(s)
	var r strings.Builder
	r.Grow(len(s))
	for _, ch := range s {
		switch ch {
		case '&':
			r.WriteString("&amp;")
		case '<':
			r.WriteString("&lt;")
		case '>':
			r.WriteString("&gt;")
		case '"':
			r.WriteString("&quot;")
		case '\'':
			r.WriteString("&apos;")
		default:
			r.WriteRune(ch)
		}
	}
	return r.String()
}

func buildContentTypesXML(hasImages bool) string {
	extra := ""
	if hasImages {
		extra = `<Default Extension="png" ContentType="image/png"/>`
	}
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		extra +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
		`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
		`</Types>`
}

const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
	`</Relationships>`

func buildDocumentRelsXML(mediaList []docxMedia) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	sb.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	sb.WriteString(`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`)
	for _, m := range mediaList {
		fmt.Fprintf(&sb, `<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/%s"/>`, xmlEscape(m.relID), xmlEscape(m.fileName))
	}
	sb.WriteString(`</Relationships>`)
	return sb.String()
}

const wordStylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
	`<w:docDefaults><w:rPrDefault><w:rPr>` +
	`<w:rFonts w:ascii="Malgun Gothic" w:hAnsi="Malgun Gothic" w:eastAsia="Malgun Gothic" w:cs="Malgun Gothic"/>` +
	`<w:sz w:val="20"/><w:szCs w:val="20"/><w:color w:val="111315"/>` +
	`</w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="100" w:line="320" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
	`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="200" w:after="100"/><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="4" w:color="D8DDE3"/></w:pBdr></w:pPr><w:rPr><w:b/><w:sz w:val="32"/><w:szCs w:val="32"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="180" w:after="80"/></w:pPr><w:rPr><w:b/><w:sz w:val="28"/><w:szCs w:val="28"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading3"><w:name w:val="heading 3"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="140" w:after="60"/></w:pPr><w:rPr><w:b/><w:sz w:val="24"/><w:szCs w:val="24"/></w:rPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Heading4"><w:name w:val="heading 4"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="120" w:after="40"/></w:pPr><w:rPr><w:b/><w:sz w:val="21"/><w:szCs w:val="21"/><w:color w:val="57606A"/></w:rPr></w:style>` +
	`</w:styles>`

func buildDocumentXML(body string, isLandscape bool) string {
	sect := fmt.Sprintf(`<w:sectPr><w:pgSz w:w="%d" w:h="%d"/><w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d"/></w:sectPr>`,
		docxPortraitW, docxPortraitH, docxMarginTwips, docxMarginTwips, docxMarginTwips, docxMarginTwips)
	if isLandscape {
		sect = fmt.Sprintf(`<w:sectPr><w:pgSz w:w="%d" w:h="%d" w:orient="landscape"/><w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d"/></w:sectPr>`,
			docxPortraitH, docxPortraitW, docxMarginTwips, docxMarginTwips, docxMarginTwips, docxMarginTwips)
	}
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
		`xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math" ` +
		`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" ` +
		`xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing">` +
		`<w:body>` + body +
		sect +
		`</w:body></w:document>`
}
