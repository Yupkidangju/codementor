package multimodal

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

const (
	MaxPDFArchiveBytes           = 25 * 1024 * 1024 // 25 MiB max local PDF extraction size
	MaxPDFPages                  = 100              // max PDF pages extracted
	maxPDFStreamDecompressed     = 16 * 1024 * 1024 // 16 MiB per-stream zlib limit
	maxPDFTotalDecompressed      = 50 * 1024 * 1024 // 50 MiB total decompressed limit
	maxPDFCMapEntries            = 100000
	maxPDFBFRangeSpan            = 65536
	maxPDFFormDepth              = 8
	maxPDFFormCallsPerPage       = 256
	maxPDFPageOutputBytes        = MaxExtractedTextBytes * 2
	minPDFExtractedNonSpaceRunes = 40
)

var (
	ErrPDFEncrypted     = errors.New("ERR_PDF_ENCRYPTED: 암호화된 PDF는 로컬 텍스트 추출을 지원하지 않습니다")
	ErrPDFScannedNoText = errors.New("ERR_PDF_SCANNED_NO_TEXT: 추출 가능한 텍스트가 매우 적거나(40자 미만) 텍스트 레이어가 없는 스캔 PDF입니다. 짧은 문서이거나 스캔본이라면 Vision/PDF 지원 모델을 사용하세요")
	ErrPDFCorrupt       = errors.New("ERR_PDF_CORRUPT: 손상되었거나 유효하지 않은 PDF 구조입니다")
)

type pdfRef struct {
	num int
	gen int
}

type pdfStream struct {
	dict map[string]any
	raw  []byte
}

type pdfDocument struct {
	data             []byte
	objs             map[int]any
	decompressedUsed int64
}

// ExtractPDFText extracts PDF text layers in pure Go (no external dependencies) and caps output via CapExtractedDocument.
func ExtractPDFText(data []byte) (string, error) {
	outline, body, err := extractPDFRaw(data)
	if err != nil {
		return "", err
	}
	return CapExtractedDocument(outline, body, MaxExtractedTextBytes), nil
}

func extractPDFRaw(data []byte) (outline string, body string, err error) {
	defer func() {
		if r := recover(); r != nil {
			outline = ""
			body = ""
			err = fmt.Errorf("%w: recovered panic during PDF parse", ErrPDFCorrupt)
		}
	}()

	if len(data) == 0 {
		return "", "", ErrPDFCorrupt
	}
	if len(data) > MaxPDFArchiveBytes {
		return "", "", fmt.Errorf("%w: PDF exceeds %d bytes", ErrArchiveLimit, MaxPDFArchiveBytes)
	}
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return "", "", ErrPDFCorrupt
	}

	doc := &pdfDocument{
		data: data,
		objs: make(map[int]any, 64),
	}
	if parseErr := doc.parseAllObjects(); parseErr != nil {
		return "", "", parseErr
	}
	if doc.hasEncryption() {
		return "", "", ErrPDFEncrypted
	}

	pageIDs := doc.collectPages()
	if len(pageIDs) == 0 {
		return "", "", ErrPDFCorrupt
	}

	totalPages := len(pageIDs)
	truncatedPages := false
	if len(pageIDs) > MaxPDFPages {
		pageIDs = pageIDs[:MaxPDFPages]
		truncatedPages = true
	}

	fontCache := make(map[int]*pdfFontDecoder)
	var formatted strings.Builder
	rawNonSpaceRunes := 0

	for i, pid := range pageIDs {
		txt, pageErr := doc.extractPageText(pid, fontCache)
		if pageErr != nil {
			if errors.Is(pageErr, ErrArchiveLimit) {
				return "", "", pageErr
			}
			continue
		}
		trimmed := strings.TrimSpace(txt)
		if trimmed == "" {
			continue
		}
		// Count non-whitespace runes BEFORE prepending synthetic "## Page N" headings so multi-page
		// scanned PDFs with tiny footer numerals cannot evade the scanned-PDF detector.
		rawNonSpaceRunes += countPDFNonSpaceRunes(trimmed)
		if formatted.Len() > 0 {
			formatted.WriteString("\n\n")
		}
		formatted.WriteString(fmt.Sprintf("## Page %d\n\n%s", i+1, trimmed))
	}

	if rawNonSpaceRunes < minPDFExtractedNonSpaceRunes {
		return "", "", ErrPDFScannedNoText
	}

	if truncatedPages {
		formatted.WriteString(fmt.Sprintf("\n\n[truncated at %d / %d pages]", MaxPDFPages, totalPages))
	}
	outline = fmt.Sprintf("[Document Outline: PDF]\nPages: %d (extracted: %d)", totalPages, len(pageIDs))
	return outline, formatted.String(), nil
}

func countPDFNonSpaceRunes(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

func (d *pdfDocument) parseAllObjects() error {
	data := d.data
	n := len(data)
	i := 0
	for i < n {
		idx := bytes.Index(data[i:], []byte("obj"))
		if idx < 0 {
			break
		}
		pos := i + idx
		num, ok := parsePDFObjHeaderBackward(data, pos)
		if !ok || !isPDFDelimiterOrSpace(peekPDFByte(data, pos+3)) {
			i = pos + 3
			continue
		}
		bodyStart := skipPDFWSAndComments(data, pos+3)
		val, nextPos := parsePDFObject(data, bodyStart)
		afterVal := skipPDFWSAndComments(data, nextPos)
		if dict, isDict := val.(map[string]any); isDict && bytes.HasPrefix(data[afterVal:], []byte("stream")) {
			stStart := afterVal + 6
			if stStart < n && data[stStart] == '\r' {
				stStart++
			}
			if stStart < n && data[stStart] == '\n' {
				stStart++
			}
			endStreamPos := findPDFStreamEnd(data, stStart, dict)
			if endStreamPos >= stStart && endStreamPos <= n {
				val = pdfStream{
					dict: dict,
					raw:  data[stStart:endStreamPos],
				}
				i = endStreamPos
				if endObj := bytes.Index(data[i:min(n, i+64)], []byte("endobj")); endObj >= 0 {
					i += endObj + 6
				}
				d.objs[num] = val
				continue
			}
		}
		if val != nil {
			d.objs[num] = val
		}
		i = max(nextPos, pos+3)
	}

	var objStmNums []int
	for num, v := range d.objs {
		if st, ok := v.(pdfStream); ok && pdfNameVal(st.dict["Type"]) == "ObjStm" {
			objStmNums = append(objStmNums, num)
		}
	}
	sort.Ints(objStmNums)
	for _, num := range objStmNums {
		if err := d.unpackObjStm(d.objs[num].(pdfStream)); errors.Is(err, ErrArchiveLimit) {
			return err
		}
	}
	return nil
}

func (d *pdfDocument) unpackObjStm(st pdfStream) error {
	raw, err := d.decodeStream(st)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	count := pdfIntVal(st.dict["N"])
	first := pdfIntVal(st.dict["First"])
	if count <= 0 || count > 20000 || first <= 0 || first > len(raw) {
		return nil
	}
	tokens := strings.Fields(string(raw[:first]))
	if len(tokens) < count*2 {
		count = len(tokens) / 2
	}
	body := raw[first:]
	for i := 0; i < count; i++ {
		objNum, err1 := strconv.Atoi(tokens[i*2])
		off, err2 := strconv.Atoi(tokens[i*2+1])
		if err1 != nil || err2 != nil || objNum <= 0 || off < 0 || off >= len(body) {
			continue
		}
		end := len(body)
		if i+1 < count {
			if nextOff, err3 := strconv.Atoi(tokens[(i+1)*2+1]); err3 == nil && nextOff > off && nextOff <= len(body) {
				end = nextOff
			}
		}
		slice := body[off:end]
		val, _ := parsePDFObject(slice, skipPDFWSAndComments(slice, 0))
		if val != nil {
			if _, exists := d.objs[objNum]; !exists {
				d.objs[objNum] = val
			}
		}
	}
	return nil
}

func (d *pdfDocument) resolve(v any) any {
	for depth := 0; depth < 16; depth++ {
		ref, ok := v.(pdfRef)
		if !ok {
			return v
		}
		next, exists := d.objs[ref.num]
		if !exists {
			return nil
		}
		v = next
	}
	return nil
}

func (d *pdfDocument) resolveDict(v any) map[string]any {
	r := d.resolve(v)
	if m, ok := r.(map[string]any); ok {
		return m
	}
	if st, ok := r.(pdfStream); ok {
		return st.dict
	}
	return nil
}

func (d *pdfDocument) hasEncryption() bool {
	if !bytes.Contains(d.data, []byte("/Encrypt")) {
		return false
	}
	for _, v := range d.objs {
		if m, ok := v.(map[string]any); ok {
			if _, hasO := m["O"]; hasO {
				if _, hasU := m["U"]; hasU {
					return true
				}
			}
		}
		if st, ok := v.(pdfStream); ok && pdfNameVal(st.dict["Type"]) == "XRef" {
			if _, hasEnc := st.dict["Encrypt"]; hasEnc {
				return true
			}
		}
	}
	if trIdx := bytes.LastIndex(d.data, []byte("trailer")); trIdx >= 0 {
		pos := skipPDFWSAndComments(d.data, trIdx+7)
		if m, _ := parsePDFObject(d.data, pos); m != nil {
			if md, ok := m.(map[string]any); ok {
				if _, hasEnc := md["Encrypt"]; hasEnc {
					return true
				}
			}
		}
	}
	return false
}

func (d *pdfDocument) findRootNum() int {
	for num, v := range d.objs {
		if m, ok := v.(map[string]any); ok && pdfNameVal(m["Type"]) == "Catalog" {
			return num
		}
	}
	for _, v := range d.objs {
		if st, ok := v.(pdfStream); ok && pdfNameVal(st.dict["Type"]) == "XRef" {
			if ref, ok := st.dict["Root"].(pdfRef); ok {
				return ref.num
			}
		}
	}
	return 0
}

func (d *pdfDocument) collectPages() []int {
	if rootNum := d.findRootNum(); rootNum > 0 {
		if rootDict := d.resolveDict(pdfRef{num: rootNum}); rootDict != nil {
			if pagesRef, ok := rootDict["Pages"].(pdfRef); ok {
				var pages []int
				visited := make(map[int]bool)
				d.walkPageTree(pagesRef.num, visited, &pages, 0)
				if len(pages) > 0 {
					return pages
				}
			}
		}
	}
	var pages []int
	for num, v := range d.objs {
		if m, ok := v.(map[string]any); ok && pdfNameVal(m["Type"]) == "Page" {
			pages = append(pages, num)
		}
	}
	sort.Ints(pages)
	return pages
}

func (d *pdfDocument) walkPageTree(nodeNum int, visited map[int]bool, pages *[]int, depth int) {
	if depth > 32 || visited[nodeNum] || len(*pages) >= MaxPDFPages+1 {
		return
	}
	visited[nodeNum] = true
	dict := d.resolveDict(pdfRef{num: nodeNum})
	if dict == nil {
		return
	}
	if pdfNameVal(dict["Type"]) == "Page" {
		*pages = append(*pages, nodeNum)
		return
	}
	if kids, ok := d.resolve(dict["Kids"]).([]any); ok {
		for _, k := range kids {
			if kr, ok := k.(pdfRef); ok {
				d.walkPageTree(kr.num, visited, pages, depth+1)
			}
		}
	}
}

func (d *pdfDocument) mergedPageResources(pageNum int) map[string]any {
	var chain []map[string]any
	seen := make(map[int]bool)
	cur := pageNum
	for cur > 0 && !seen[cur] && len(chain) < 16 {
		seen[cur] = true
		dict := d.resolveDict(pdfRef{num: cur})
		if dict == nil {
			break
		}
		if res := d.resolveDict(dict["Resources"]); res != nil {
			chain = append(chain, res)
		}
		if pRef, ok := dict["Parent"].(pdfRef); ok {
			cur = pRef.num
		} else {
			break
		}
	}
	merged := make(map[string]any)
	for i := len(chain) - 1; i >= 0; i-- {
		for k, v := range chain[i] {
			merged[k] = v
		}
	}
	return merged
}

func (d *pdfDocument) decodeStream(st pdfStream) ([]byte, error) {
	data := st.raw
	var filters []string
	switch f := d.resolve(st.dict["Filter"]).(type) {
	case string:
		filters = []string{f}
	case []any:
		for _, item := range f {
			if s, ok := item.(string); ok {
				filters = append(filters, s)
			}
		}
	}
	var err error
	for _, filter := range filters {
		switch filter {
		case "FlateDecode", "Fl":
			data, err = d.inflateBounded(data)
			if err != nil {
				return nil, err
			}
		case "ASCIIHexDecode", "AHx":
			data = decodePDFASCIIHex(data)
		case "ASCII85Decode", "A85":
			data = decodePDFASCII85(data)
		default:
			return nil, fmt.Errorf("unsupported stream filter: %s", filter)
		}
	}
	return data, nil
}

func (d *pdfDocument) inflateBounded(raw []byte) ([]byte, error) {
	if d.decompressedUsed >= maxPDFTotalDecompressed {
		return nil, fmt.Errorf("%w: total decompressed PDF budget exceeded", ErrArchiveLimit)
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	rem := min(int64(maxPDFStreamDecompressed), maxPDFTotalDecompressed-d.decompressedUsed)
	out, err := io.ReadAll(io.LimitReader(zr, rem+1))
	if err != nil && len(out) == 0 {
		return nil, err
	}
	if int64(len(out)) > rem {
		return nil, fmt.Errorf("%w: PDF stream exceeds %d bytes decompressed limit", ErrArchiveLimit, maxPDFStreamDecompressed)
	}
	d.decompressedUsed += int64(len(out))
	return out, nil
}

type pdfFontDecoder struct {
	codeWidth     int
	cmap1         map[uint32]string
	cmap2         map[uint32]string
	diffs         map[byte]rune
	defaultWidth  float64
	simpleWidths  map[byte]float64
	cidWidths     map[uint32]float64
	spaceWidth    float64
	hasSpaceWidth bool
}

func (d *pdfDocument) buildFontDecoder(fontObj any, cache map[int]*pdfFontDecoder) *pdfFontDecoder {
	if ref, ok := fontObj.(pdfRef); ok {
		if cached, exists := cache[ref.num]; exists {
			return cached
		}
	}
	fd := &pdfFontDecoder{
		codeWidth:    1,
		cmap1:        make(map[uint32]string),
		cmap2:        make(map[uint32]string),
		diffs:        make(map[byte]rune),
		defaultWidth: 500,
		simpleWidths: make(map[byte]float64),
		cidWidths:    make(map[uint32]float64),
		spaceWidth:   280,
	}
	dict := d.resolveDict(fontObj)
	if dict == nil {
		return fd
	}
	if ref, ok := fontObj.(pdfRef); ok {
		cache[ref.num] = fd
	}
	subtype := pdfNameVal(dict["Subtype"])
	encName := pdfNameVal(d.resolve(dict["Encoding"]))
	if subtype == "Type0" || strings.HasPrefix(encName, "Identity-") {
		fd.codeWidth = 2
	}
	if toUniRef := dict["ToUnicode"]; toUniRef != nil {
		if st, ok := d.resolve(toUniRef).(pdfStream); ok {
			if raw, err := d.decodeStream(st); err == nil {
				parsePDFToUnicodeCMap(raw, fd)
			}
		}
	}
	if encDict := d.resolveDict(dict["Encoding"]); encDict != nil {
		if diffs, ok := d.resolve(encDict["Differences"]).([]any); ok {
			code := 0
			for _, item := range diffs {
				switch v := item.(type) {
				case float64:
					code = int(v)
				case int:
					code = v
				case string:
					if code >= 0 && code <= 255 {
						if r := pdfGlyphNameToRune(v); r != 0 {
							fd.diffs[byte(code)] = r
						}
					}
					code++
				}
			}
		}
	}

	if fontDesc := d.resolveDict(dict["FontDescriptor"]); fontDesc != nil {
		if mw, ok := pdfFloatVal(d.resolve(fontDesc["MissingWidth"])); ok && mw > 0 {
			fd.defaultWidth = mw
		}
	}
	if widthsArr, ok := d.resolve(dict["Widths"]).([]any); ok {
		firstChar := pdfIntVal(d.resolve(dict["FirstChar"]))
		if firstChar < 0 {
			firstChar = 0
		}
		for i, item := range widthsArr {
			code := firstChar + i
			if code < 0 || code > 255 {
				continue
			}
			if w, ok := pdfFloatVal(d.resolve(item)); ok && w >= 0 {
				fd.simpleWidths[byte(code)] = w
			}
		}
	}
	if subtype == "Type0" {
		if descArr, ok := d.resolve(dict["DescendantFonts"]).([]any); ok && len(descArr) > 0 {
			if cidDict := d.resolveDict(descArr[0]); cidDict != nil {
				if fd.defaultWidth == 500 {
					fd.defaultWidth = 1000
				}
				if dw, ok := pdfFloatVal(d.resolve(cidDict["DW"])); ok && dw > 0 {
					fd.defaultWidth = dw
				}
				if wArr, ok := d.resolve(cidDict["W"]).([]any); ok {
					for i := 0; i < len(wArr); {
						startCID := pdfIntVal(d.resolve(wArr[i]))
						if startCID < 0 || i+1 >= len(wArr) {
							i++
							continue
						}
						next := d.resolve(wArr[i+1])
						if subArr, ok := next.([]any); ok {
							for j, item := range subArr {
								if w, ok := pdfFloatVal(d.resolve(item)); ok && w >= 0 && startCID+j >= 0 {
									fd.cidWidths[uint32(startCID+j)] = w
								}
							}
							i += 2
						} else if endCID := pdfIntVal(next); endCID >= startCID && i+2 < len(wArr) {
							if w, ok := pdfFloatVal(d.resolve(wArr[i+2])); ok && w >= 0 {
								for cid := startCID; cid <= endCID && cid <= startCID+65536; cid++ {
									fd.cidWidths[uint32(cid)] = w
								}
							}
							i += 3
						} else {
							i++
						}
					}
				}
			}
		}
	}

	for code2, mapped := range fd.cmap2 {
		if mapped == " " {
			if w, ok := fd.cidWidths[code2]; ok && w > 0 {
				fd.spaceWidth = w
				fd.hasSpaceWidth = true
				break
			}
		}
	}
	if !fd.hasSpaceWidth {
		for code1, mapped := range fd.cmap1 {
			if mapped == " " && code1 <= 255 {
				if w, ok := fd.simpleWidths[byte(code1)]; ok && w > 0 {
					fd.spaceWidth = w
					fd.hasSpaceWidth = true
					break
				}
				if w, ok := fd.cidWidths[code1]; ok && w > 0 {
					fd.spaceWidth = w
					fd.hasSpaceWidth = true
					break
				}
			}
		}
	}
	if !fd.hasSpaceWidth {
		if w, ok := fd.simpleWidths[' ']; ok && w > 0 {
			fd.spaceWidth = w
			fd.hasSpaceWidth = true
		}
	}
	return fd
}

func (fd *pdfFontDecoder) glyphWidth1000(code uint32, twoByte bool, txt string) float64 {
	if twoByte {
		if w, ok := fd.cidWidths[code]; ok {
			return w
		}
	} else if code <= 255 {
		if w, ok := fd.simpleWidths[byte(code)]; ok {
			return w
		}
		if w, ok := fd.cidWidths[code]; ok {
			return w
		}
		if txt == " " && !fd.hasSpaceWidth {
			return 280
		}
	}
	if txt == " " && !fd.hasSpaceWidth {
		return 280
	}
	if fd.defaultWidth > 0 {
		return fd.defaultWidth
	}
	return 500
}

func (fd *pdfFontDecoder) decodeBytes(b []byte) string {
	s, _, _, _ := fd.decodeBytesWithMetrics(b)
	return s
}

func (fd *pdfFontDecoder) decodeBytesWithMetrics(b []byte) (text string, width1000 float64, glyphs int, spaceGlyphs int) {
	if len(b) == 0 {
		return "", 0, 0, 0
	}
	var out strings.Builder
	addGlyph := func(code uint32, twoByte bool, s string) {
		out.WriteString(s)
		glyphs++
		if s == " " {
			spaceGlyphs++
		}
		width1000 += fd.glyphWidth1000(code, twoByte, s)
	}

	if (fd.codeWidth == 2 || len(fd.cmap2) > 0) && len(b) >= 2 {
		for i := 0; i < len(b); {
			if i+1 < len(b) {
				code2 := uint32(b[i])<<8 | uint32(b[i+1])
				if mapped, ok := fd.cmap2[code2]; ok {
					addGlyph(code2, true, mapped)
					i += 2
					continue
				}
			}
			code1 := uint32(b[i])
			if mapped, ok := fd.cmap1[code1]; ok {
				addGlyph(code1, false, mapped)
				i++
				continue
			}
			if i+1 < len(b) && len(fd.cmap2) > 0 {
				code2 := uint32(b[i])<<8 | uint32(b[i+1])
				glyphs++
				width1000 += fd.glyphWidth1000(code2, true, "")
				i += 2
				continue
			}
			if r, ok := fd.diffs[b[i]]; ok {
				addGlyph(code1, false, string(r))
			} else if b[i] >= 0x20 && b[i] <= 0x7e {
				addGlyph(code1, false, string(b[i]))
			} else if r := pdfWinAnsiToRune(b[i]); r != 0 {
				addGlyph(code1, false, string(r))
			}
			i++
		}
		return out.String(), width1000, glyphs, spaceGlyphs
	}

	for _, ch := range b {
		code1 := uint32(ch)
		if mapped, ok := fd.cmap1[code1]; ok {
			addGlyph(code1, false, mapped)
			continue
		}
		if r, ok := fd.diffs[ch]; ok {
			addGlyph(code1, false, string(r))
			continue
		}
		if ch >= 0x20 && ch <= 0x7e {
			addGlyph(code1, false, string(ch))
		} else if r := pdfWinAnsiToRune(ch); r != 0 {
			addGlyph(code1, false, string(r))
		}
	}
	return out.String(), width1000, glyphs, spaceGlyphs
}

func parsePDFToUnicodeCMap(raw []byte, fd *pdfFontDecoder) {
	tokens := tokenizePDFCMap(raw)
	totalEntries := 0
	for i := 0; i < len(tokens); i++ {
		if tokens[i] == "beginbfchar" {
			i++
			for i+1 < len(tokens) && tokens[i] != "endbfchar" && totalEntries < maxPDFCMapEntries {
				srcHex := tokens[i]
				dstHex := tokens[i+1]
				i += 2
				srcBytes, srcLen := parsePDFHexToken(srcHex)
				dstStr := decodePDFUTF16Hex(dstHex)
				if srcLen == 2 {
					fd.cmap2[uint32(srcBytes[0])<<8|uint32(srcBytes[1])] = dstStr
					fd.codeWidth = 2
				} else if srcLen == 1 {
					fd.cmap1[uint32(srcBytes[0])] = dstStr
				}
				totalEntries++
			}
		} else if tokens[i] == "beginbfrange" {
			i++
			for i+2 < len(tokens) && tokens[i] != "endbfrange" && totalEntries < maxPDFCMapEntries {
				loHex := tokens[i]
				hiHex := tokens[i+1]
				i += 2
				loBytes, loLen := parsePDFHexToken(loHex)
				hiBytes, hiLen := parsePDFHexToken(hiHex)
				if loLen == 0 || loLen != hiLen || i >= len(tokens) {
					continue
				}
				loVal := pdfBytesToUint32(loBytes)
				hiVal := pdfBytesToUint32(hiBytes)
				if hiVal < loVal || hiVal-loVal > maxPDFBFRangeSpan {
					if tokens[i] == "[" {
						for i < len(tokens) && tokens[i] != "]" {
							i++
						}
					}
					i++
					continue
				}
				if tokens[i] == "[" {
					i++
					offset := uint32(0)
					for i < len(tokens) && tokens[i] != "]" && totalEntries < maxPDFCMapEntries {
						dstStr := decodePDFUTF16Hex(tokens[i])
						if loVal+offset <= hiVal {
							if loLen == 2 {
								fd.cmap2[loVal+offset] = dstStr
								fd.codeWidth = 2
							} else if loLen == 1 {
								fd.cmap1[loVal+offset] = dstStr
							}
							totalEntries++
						}
						offset++
						i++
					}
					i++
				} else {
					dstStartHex := tokens[i]
					i++
					dstBytes, _ := hex.DecodeString(strings.Trim(dstStartHex, "<>"))
					if len(dstBytes) == 0 {
						continue
					}
					for code := loVal; code <= hiVal && totalEntries < maxPDFCMapEntries; code++ {
						curBytes := make([]byte, len(dstBytes))
						copy(curBytes, dstBytes)
						addPDFBigEndianDelta(curBytes, code-loVal)
						dstStr := decodePDFUTF16Bytes(curBytes)
						if loLen == 2 {
							fd.cmap2[code] = dstStr
							fd.codeWidth = 2
						} else if loLen == 1 {
							fd.cmap1[code] = dstStr
						}
						totalEntries++
					}
				}
			}
		}
	}
}

func addPDFBigEndianDelta(b []byte, delta uint32) {
	carry := delta
	for i := len(b) - 1; i >= 0 && carry > 0; i-- {
		sum := uint32(b[i]) + (carry & 0xff)
		b[i] = byte(sum & 0xff)
		carry = (carry >> 8) + (sum >> 8)
	}
}

func decodePDFUTF16Hex(tok string) string {
	b, err := hex.DecodeString(strings.Trim(tok, "<>"))
	if err != nil || len(b) == 0 {
		return ""
	}
	return decodePDFUTF16Bytes(b)
}

func decodePDFUTF16Bytes(b []byte) string {
	if len(b) == 1 {
		return string(rune(b[0]))
	}
	if len(b)%2 != 0 {
		b = append([]byte{0}, b...)
	}
	u16 := make([]uint16, len(b)/2)
	for i := 0; i < len(u16); i++ {
		u16[i] = binary.BigEndian.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u16))
}

func (d *pdfDocument) extractPageText(pageNum int, fontCache map[int]*pdfFontDecoder) (string, error) {
	dict := d.resolveDict(pdfRef{num: pageNum})
	if dict == nil {
		return "", nil
	}
	resources := d.mergedPageResources(pageNum)
	var streamData bytes.Buffer
	switch c := d.resolve(dict["Contents"]).(type) {
	case pdfStream:
		b, err := d.decodeStream(c)
		if err != nil {
			return "", err
		}
		streamData.Write(b)
		streamData.WriteByte('\n')
	case []any:
		for _, item := range c {
			if st, ok := d.resolve(item).(pdfStream); ok {
				b, err := d.decodeStream(st)
				if err != nil {
					return "", err
				}
				streamData.Write(b)
				streamData.WriteByte('\n')
			}
		}
	}
	var out strings.Builder
	activeForms := make(map[int]bool)
	formCalls := 0
	d.evalContentStream(streamData.Bytes(), resources, fontCache, &out, activeForms, &formCalls, 0)
	return out.String(), nil
}

type pdfCSToken struct {
	kind string
	str  string
	raw  []byte
	num  float64
	arr  []pdfCSToken
}

type pdfMat [6]float64

func pdfMulTranslate(m pdfMat, dx, dy float64) pdfMat {
	out := m
	out[4] = dx*m[0] + dy*m[2] + m[4]
	out[5] = dx*m[1] + dy*m[3] + m[5]
	return out
}

func (d *pdfDocument) evalContentStream(stream []byte, resources map[string]any, fontCache map[int]*pdfFontDecoder, out *strings.Builder, activeForms map[int]bool, formCalls *int, depth int) {
	if len(stream) == 0 || depth > maxPDFFormDepth || out.Len() >= maxPDFPageOutputBytes {
		return
	}
	tokens := tokenizePDFContentStream(stream)
	fontMap := d.resolveDict(resources["Font"])
	xobjMap := d.resolveDict(resources["XObject"])

	var curFont *pdfFontDecoder
	curFontSize := 12.0
	charSpace := 0.0
	wordSpace := 0.0
	horizScale := 100.0
	leading := 0.0
	var stack []pdfCSToken
	inText := false
	lineM := pdfMat{1, 0, 0, 1, 0, 0}
	textM := pdfMat{1, 0, 0, 1, 0, 0}
	endX, endY := 0.0, 0.0
	endUnitX, endUnitY := 1.0, 0.0
	hasDraw := false

	currentBasis := func() (scaleX, unitX, unitY float64) {
		scaleX = math.Hypot(textM[0], textM[1])
		if scaleX < 1e-6 {
			return 1.0, 1.0, 0.0
		}
		return scaleX, textM[0] / scaleX, textM[1] / scaleX
	}

	prepareGapBeforeDraw := func() {
		if !hasDraw {
			return
		}
		scaleX, unitX, unitY := currentBasis()
		effSize := curFontSize * scaleX
		if effSize <= 0 {
			effSize = 12.0
		}
		dx := textM[4] - endX
		dy := textM[5] - endY
		perp := math.Abs(-dx*endUnitY + dy*endUnitX)
		gap := dx*endUnitX + dy*endUnitY

		if perp > max(1.0, effSize*0.45) {
			if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
				out.WriteByte('\n')
			}
			_ = unitX
			_ = unitY
			return
		}
		if gap < -effSize*0.5 {
			if out.Len() > 0 && !strings.HasSuffix(out.String(), " ") && !strings.HasSuffix(out.String(), "\n") {
				out.WriteByte(' ')
			}
			return
		}
		hs := horizScale / 100.0
		if hs <= 0 {
			hs = 1.0
		}
		thr := effSize * 0.19 * hs
		if curFont != nil && curFont.hasSpaceWidth {
			fontThr := (curFont.spaceWidth / 1000.0) * effSize * hs * 0.55
			if fontThr > thr {
				thr = fontThr
			}
		}
		if gap > thr && out.Len() > 0 && !strings.HasSuffix(out.String(), " ") && !strings.HasSuffix(out.String(), "\n") {
			out.WriteByte(' ')
		}
	}

	writeText := func(b []byte) {
		if len(b) == 0 || out.Len() >= maxPDFPageOutputBytes {
			return
		}
		prepareGapBeforeDraw()
		dec := curFont
		if dec == nil {
			dec = &pdfFontDecoder{codeWidth: 1, defaultWidth: 500, spaceWidth: 280}
		}
		txt, width1000, glyphs, spaceGlyphs := dec.decodeBytesWithMetrics(b)
		out.WriteString(txt)

		hs := horizScale / 100.0
		if hs <= 0 {
			hs = 1.0
		}
		advTextSpace := ((width1000/1000.0)*curFontSize + float64(glyphs)*charSpace + float64(spaceGlyphs)*wordSpace) * hs
		textM[4] += advTextSpace * textM[0]
		textM[5] += advTextSpace * textM[1]

		_, uX, uY := currentBasis()
		endX = textM[4]
		endY = textM[5]
		endUnitX = uX
		endUnitY = uY
		hasDraw = true
	}

	for _, tok := range tokens {
		if out.Len() >= maxPDFPageOutputBytes {
			break
		}
		if tok.kind != "op" {
			stack = append(stack, tok)
			if len(stack) > 64 {
				stack = stack[len(stack)-64:]
			}
			continue
		}
		switch tok.str {
		case "BT":
			inText = true
			lineM = pdfMat{1, 0, 0, 1, 0, 0}
			textM = lineM
			hasDraw = false
		case "ET":
			inText = false
			hasDraw = false
			if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
				out.WriteByte('\n')
			}
		case "Tc":
			if len(stack) >= 1 && stack[len(stack)-1].kind == "num" {
				charSpace = stack[len(stack)-1].num
			}
		case "Tw":
			if len(stack) >= 1 && stack[len(stack)-1].kind == "num" {
				wordSpace = stack[len(stack)-1].num
			}
		case "Tz":
			if len(stack) >= 1 && stack[len(stack)-1].kind == "num" && stack[len(stack)-1].num > 0 {
				horizScale = stack[len(stack)-1].num
			}
		case "TL":
			if len(stack) >= 1 && stack[len(stack)-1].kind == "num" {
				leading = stack[len(stack)-1].num
			}
		case "Tf":
			if len(stack) >= 2 && stack[len(stack)-2].kind == "name" {
				fname := stack[len(stack)-2].str
				if stack[len(stack)-1].kind == "num" && stack[len(stack)-1].num > 0 {
					curFontSize = stack[len(stack)-1].num
				}
				if fontMap != nil {
					if fObj, ok := fontMap[fname]; ok {
						curFont = d.buildFontDecoder(fObj, fontCache)
					}
				}
			}
		case "Td":
			if inText && len(stack) >= 2 {
				dx := stack[len(stack)-2].num
				dy := stack[len(stack)-1].num
				lineM = pdfMulTranslate(lineM, dx, dy)
				textM = lineM
			}
		case "TD":
			if inText && len(stack) >= 2 {
				dx := stack[len(stack)-2].num
				dy := stack[len(stack)-1].num
				leading = -dy
				lineM = pdfMulTranslate(lineM, dx, dy)
				textM = lineM
			}
		case "Tm":
			if inText && len(stack) >= 6 {
				lineM = pdfMat{
					stack[len(stack)-6].num,
					stack[len(stack)-5].num,
					stack[len(stack)-4].num,
					stack[len(stack)-3].num,
					stack[len(stack)-2].num,
					stack[len(stack)-1].num,
				}
				textM = lineM
			}
		case "T*":
			if inText {
				lineM = pdfMulTranslate(lineM, 0, -leading)
				textM = lineM
				if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
					out.WriteByte('\n')
				}
			}
		case "Tj":
			if len(stack) >= 1 && stack[len(stack)-1].kind == "str" {
				writeText(stack[len(stack)-1].raw)
			}
		case "'":
			if inText {
				lineM = pdfMulTranslate(lineM, 0, -leading)
				textM = lineM
			}
			if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
				out.WriteByte('\n')
			}
			if len(stack) >= 1 && stack[len(stack)-1].kind == "str" {
				writeText(stack[len(stack)-1].raw)
			}
		case "\"":
			if len(stack) >= 3 {
				if stack[len(stack)-3].kind == "num" {
					wordSpace = stack[len(stack)-3].num
				}
				if stack[len(stack)-2].kind == "num" {
					charSpace = stack[len(stack)-2].num
				}
			}
			if inText {
				lineM = pdfMulTranslate(lineM, 0, -leading)
				textM = lineM
			}
			if out.Len() > 0 && !strings.HasSuffix(out.String(), "\n") {
				out.WriteByte('\n')
			}
			if len(stack) >= 3 && stack[len(stack)-1].kind == "str" {
				writeText(stack[len(stack)-1].raw)
			}
		case "TJ":
			if len(stack) >= 1 && stack[len(stack)-1].kind == "[" {
				hs := horizScale / 100.0
				if hs <= 0 {
					hs = 1.0
				}
				for _, item := range stack[len(stack)-1].arr {
					if item.kind == "str" {
						writeText(item.raw)
					} else if item.kind == "num" {
						dispTextSpace := (-item.num / 1000.0) * curFontSize * hs
						textM[4] += dispTextSpace * textM[0]
						textM[5] += dispTextSpace * textM[1]
					}
				}
			}
		case "Do":
			if len(stack) >= 1 && stack[len(stack)-1].kind == "name" && xobjMap != nil {
				xname := stack[len(stack)-1].str
				if ref, ok := xobjMap[xname].(pdfRef); ok && !activeForms[ref.num] && *formCalls < maxPDFFormCallsPerPage && out.Len() < maxPDFPageOutputBytes {
					if st, ok := d.resolve(ref).(pdfStream); ok && pdfNameVal(st.dict["Subtype"]) == "Form" {
						*formCalls++
						activeForms[ref.num] = true
						if b, err := d.decodeStream(st); err == nil {
							subRes := d.resolveDict(st.dict["Resources"])
							if subRes == nil {
								subRes = resources
							}
							beforeLen := out.Len()
							d.evalContentStream(b, subRes, fontCache, out, activeForms, formCalls, depth+1)
							if out.Len() > beforeLen && !strings.HasSuffix(out.String(), "\n") {
								out.WriteByte('\n')
							}
						}
						delete(activeForms, ref.num)
					}
				}
			}
		}
		stack = stack[:0]
	}
}

func tokenizePDFContentStream(src []byte) []pdfCSToken {
	var out []pdfCSToken
	var arrayStack [][]pdfCSToken
	emit := func(t pdfCSToken) {
		if len(arrayStack) > 0 {
			top := len(arrayStack) - 1
			arrayStack[top] = append(arrayStack[top], t)
		} else {
			out = append(out, t)
		}
	}

	n := len(src)
	i := 0
	for i < n {
		c := src[i]
		if isPDFSpace(c) {
			i++
			continue
		}
		if c == '%' {
			for i < n && src[i] != '\n' && src[i] != '\r' {
				i++
			}
			continue
		}
		if c == '(' {
			raw, next := readPDFLiteralString(src, i)
			emit(pdfCSToken{kind: "str", raw: raw})
			i = next
			continue
		}
		if c == '<' {
			if i+1 < n && src[i+1] == '<' {
				_, next := parsePDFDict(src, i)
				emit(pdfCSToken{kind: "dict"})
				i = max(next, i+2)
				continue
			}
			raw, next := readPDFHexString(src, i)
			emit(pdfCSToken{kind: "str", raw: raw})
			i = next
			continue
		}
		if c == '[' {
			arrayStack = append(arrayStack, nil)
			i++
			continue
		}
		if c == ']' {
			if len(arrayStack) > 0 {
				arr := arrayStack[len(arrayStack)-1]
				arrayStack = arrayStack[:len(arrayStack)-1]
				emit(pdfCSToken{kind: "[", arr: arr})
			}
			i++
			continue
		}
		if c == '/' {
			name, next := readPDFName(src, i)
			emit(pdfCSToken{kind: "name", str: name})
			i = next
			continue
		}
		start := i
		for i < n && !isPDFDelimiterOrSpace(src[i]) {
			i++
		}
		word := string(src[start:i])
		if f, err := strconv.ParseFloat(word, 64); err == nil {
			emit(pdfCSToken{kind: "num", num: f, str: word})
		} else if word != "" {
			emit(pdfCSToken{kind: "op", str: word})
		}
	}
	return out
}

func tokenizePDFCMap(raw []byte) []string {
	var toks []string
	n := len(raw)
	i := 0
	for i < n {
		c := raw[i]
		if isPDFSpace(c) {
			i++
			continue
		}
		if c == '%' {
			for i < n && raw[i] != '\n' && raw[i] != '\r' {
				i++
			}
			continue
		}
		if c == '<' {
			j := i + 1
			for j < n && raw[j] != '>' {
				j++
			}
			if j < n {
				j++
			}
			toks = append(toks, string(raw[i:j]))
			i = j
			continue
		}
		if c == '[' || c == ']' {
			toks = append(toks, string(c))
			i++
			continue
		}
		start := i
		for i < n && !isPDFSpace(raw[i]) && raw[i] != '<' && raw[i] != '[' && raw[i] != ']' && raw[i] != '%' {
			i++
		}
		toks = append(toks, string(raw[start:i]))
	}
	return toks
}

func parsePDFHexToken(tok string) ([]byte, int) {
	cleaned := strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
			return r
		}
		return -1
	}, tok)
	if len(cleaned)%2 != 0 {
		cleaned += "0"
	}
	b, err := hex.DecodeString(cleaned)
	if err != nil {
		return nil, 0
	}
	return b, len(b)
}

func pdfBytesToUint32(b []byte) uint32 {
	var v uint32
	for _, x := range b {
		v = (v << 8) | uint32(x)
	}
	return v
}

func parsePDFObject(data []byte, pos int) (any, int) {
	pos = skipPDFWSAndComments(data, pos)
	n := len(data)
	if pos >= n {
		return nil, pos
	}
	c := data[pos]
	switch {
	case c == '<' && pos+1 < n && data[pos+1] == '<':
		return parsePDFDict(data, pos)
	case c == '<':
		b, next := readPDFHexString(data, pos)
		return b, next
	case c == '(':
		b, next := readPDFLiteralString(data, pos)
		return b, next
	case c == '[':
		return parsePDFArray(data, pos)
	case c == '/':
		return readPDFName(data, pos)
	default:
		t1, p1 := readPDFAtom(data, pos)
		if t1 == "true" {
			return true, p1
		}
		if t1 == "false" {
			return false, p1
		}
		if t1 == "null" {
			return nil, p1
		}
		if num1, err := strconv.Atoi(t1); err == nil {
			p2 := skipPDFWSAndComments(data, p1)
			t2, p2End := readPDFAtom(data, p2)
			if gen, err2 := strconv.Atoi(t2); err2 == nil {
				p3 := skipPDFWSAndComments(data, p2End)
				t3, p3End := readPDFAtom(data, p3)
				if t3 == "R" {
					return pdfRef{num: num1, gen: gen}, p3End
				}
			}
			return num1, p1
		}
		if f, err := strconv.ParseFloat(t1, 64); err == nil {
			return f, p1
		}
		return t1, max(p1, pos+1)
	}
}

func parsePDFDict(data []byte, pos int) (map[string]any, int) {
	n := len(data)
	pos += 2
	m := make(map[string]any)
	for pos < n {
		pos = skipPDFWSAndComments(data, pos)
		if pos+1 < n && data[pos] == '>' && data[pos+1] == '>' {
			return m, pos + 2
		}
		if pos >= n || data[pos] != '/' {
			_, next := readPDFAtom(data, pos)
			if next <= pos {
				pos++
			} else {
				pos = next
			}
			continue
		}
		key, next := readPDFName(data, pos)
		val, afterVal := parsePDFObject(data, next)
		m[key] = val
		if afterVal <= pos {
			pos++
		} else {
			pos = afterVal
		}
	}
	return m, pos
}

func parsePDFArray(data []byte, pos int) ([]any, int) {
	n := len(data)
	pos++
	var arr []any
	for pos < n {
		pos = skipPDFWSAndComments(data, pos)
		if pos < n && data[pos] == ']' {
			return arr, pos + 1
		}
		val, next := parsePDFObject(data, pos)
		arr = append(arr, val)
		if next <= pos {
			pos++
		} else {
			pos = next
		}
	}
	return arr, pos
}

func findPDFStreamEnd(data []byte, stStart int, dict map[string]any) int {
	if ln := pdfIntVal(dict["Length"]); ln >= 0 && stStart+ln <= len(data) {
		after := stStart + ln
		probe := data[after:min(len(data), after+16)]
		if bytes.HasPrefix(bytes.TrimLeft(probe, " \t\r\n"), []byte("endstream")) {
			return after
		}
	}
	idx := bytes.Index(data[stStart:], []byte("endstream"))
	if idx < 0 {
		return -1
	}
	end := stStart + idx
	if end > stStart && data[end-1] == '\n' {
		end--
	}
	if end > stStart && data[end-1] == '\r' {
		end--
	}
	return end
}

func parsePDFObjHeaderBackward(data []byte, objPos int) (int, bool) {
	if objPos == 0 || !isPDFSpace(data[objPos-1]) {
		return 0, false
	}
	p := objPos - 1
	for p >= 0 && isPDFSpace(data[p]) {
		p--
	}
	genEnd := p + 1
	for p >= 0 && data[p] >= '0' && data[p] <= '9' {
		p--
	}
	genStart := p + 1
	if genStart >= genEnd || p < 0 || !isPDFSpace(data[p]) {
		return 0, false
	}
	for p >= 0 && isPDFSpace(data[p]) {
		p--
	}
	numEnd := p + 1
	for p >= 0 && data[p] >= '0' && data[p] <= '9' {
		p--
	}
	numStart := p + 1
	if numStart >= numEnd {
		return 0, false
	}
	if p >= 0 && !isPDFDelimiterOrSpace(data[p]) {
		return 0, false
	}
	num, err := strconv.Atoi(string(data[numStart:numEnd]))
	if err != nil || num <= 0 {
		return 0, false
	}
	return num, true
}

func readPDFLiteralString(src []byte, pos int) ([]byte, int) {
	n := len(src)
	pos++
	var out []byte
	depth := 1
	for pos < n && depth > 0 {
		c := src[pos]
		if c == '\\' && pos+1 < n {
			pos++
			esc := src[pos]
			switch esc {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '(', ')', '\\':
				out = append(out, esc)
			case '\r':
				if pos+1 < n && src[pos+1] == '\n' {
					pos++
				}
			case '\n':
			default:
				if esc >= '0' && esc <= '7' {
					oct := string(esc)
					for k := 0; k < 2 && pos+1 < n && src[pos+1] >= '0' && src[pos+1] <= '7'; k++ {
						pos++
						oct += string(src[pos])
					}
					if v, err := strconv.ParseInt(oct, 8, 16); err == nil {
						out = append(out, byte(v))
					}
				} else {
					out = append(out, esc)
				}
			}
			pos++
			continue
		}
		if c == '(' {
			depth++
			out = append(out, c)
		} else if c == ')' {
			depth--
			if depth > 0 {
				out = append(out, c)
			}
		} else {
			out = append(out, c)
		}
		pos++
	}
	return out, pos
}

func readPDFHexString(src []byte, pos int) ([]byte, int) {
	n := len(src)
	pos++
	var hexDigits []byte
	for pos < n && src[pos] != '>' {
		c := src[pos]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			hexDigits = append(hexDigits, c)
		}
		pos++
	}
	if pos < n && src[pos] == '>' {
		pos++
	}
	if len(hexDigits)%2 != 0 {
		hexDigits = append(hexDigits, '0')
	}
	b := make([]byte, len(hexDigits)/2)
	_, _ = hex.Decode(b, hexDigits)
	return b, pos
}

func readPDFName(src []byte, pos int) (string, int) {
	n := len(src)
	if pos >= n || src[pos] != '/' {
		return "", pos
	}
	pos++
	var out []byte
	for pos < n && !isPDFDelimiterOrSpace(src[pos]) {
		if src[pos] == '#' && pos+2 < n {
			if b, err := hex.DecodeString(string(src[pos+1 : pos+3])); err == nil && len(b) == 1 {
				out = append(out, b[0])
				pos += 3
				continue
			}
		}
		out = append(out, src[pos])
		pos++
	}
	return string(out), pos
}

func readPDFAtom(src []byte, pos int) (string, int) {
	n := len(src)
	pos = skipPDFWSAndComments(src, pos)
	start := pos
	for pos < n && !isPDFDelimiterOrSpace(src[pos]) {
		pos++
	}
	return string(src[start:pos]), pos
}

func skipPDFWSAndComments(src []byte, pos int) int {
	n := len(src)
	for pos < n {
		c := src[pos]
		if isPDFSpace(c) {
			pos++
			continue
		}
		if c == '%' {
			for pos < n && src[pos] != '\n' && src[pos] != '\r' {
				pos++
			}
			continue
		}
		break
	}
	return pos
}

func isPDFSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == 0
}

func isPDFDelimiterOrSpace(c byte) bool {
	return isPDFSpace(c) || c == '(' || c == ')' || c == '<' || c == '>' || c == '[' || c == ']' || c == '{' || c == '}' || c == '/' || c == '%'
}

func peekPDFByte(b []byte, pos int) byte {
	if pos < 0 || pos >= len(b) {
		return ' '
	}
	return b[pos]
}

func pdfIntVal(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case float64:
		return int(x)
	default:
		return -1
	}
}

func pdfFloatVal(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	default:
		return 0, false
	}
}

func pdfNameVal(v any) string {
	s, _ := v.(string)
	return s
}

func pdfAbsFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func decodePDFASCIIHex(src []byte) []byte {
	var hexDigits []byte
	for _, c := range src {
		if c == '>' {
			break
		}
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			hexDigits = append(hexDigits, c)
		}
	}
	if len(hexDigits)%2 != 0 {
		hexDigits = append(hexDigits, '0')
	}
	out := make([]byte, len(hexDigits)/2)
	_, _ = hex.Decode(out, hexDigits)
	return out
}

func decodePDFASCII85(src []byte) []byte {
	var out []byte
	var tuple [5]uint32
	count := 0
	for i := 0; i < len(src); i++ {
		c := src[i]
		if c == '~' && i+1 < len(src) && src[i+1] == '>' {
			break
		}
		if isPDFSpace(c) {
			continue
		}
		if c == 'z' && count == 0 {
			out = append(out, 0, 0, 0, 0)
			continue
		}
		if c < '!' || c > 'u' {
			continue
		}
		tuple[count] = uint32(c - '!')
		count++
		if count == 5 {
			var v uint32
			for k := 0; k < 5; k++ {
				v = v*85 + tuple[k]
			}
			out = append(out, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
			count = 0
		}
	}
	if count > 1 {
		for k := count; k < 5; k++ {
			tuple[k] = 84
		}
		var v uint32
		for k := 0; k < 5; k++ {
			v = v*85 + tuple[k]
		}
		for k := 0; k < count-1; k++ {
			out = append(out, byte(v>>(24-8*k)))
		}
	}
	return out
}

func pdfWinAnsiToRune(b byte) rune {
	win1252 := map[byte]rune{
		0x80: '€', 0x82: '‚', 0x83: 'ƒ', 0x84: '„', 0x85: '…', 0x86: '†', 0x87: '‡',
		0x88: 'ˆ', 0x89: '‰', 0x8A: 'Š', 0x8B: '‹', 0x8C: 'Œ', 0x8E: 'Ž',
		0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•', 0x96: '–', 0x97: '—',
		0x98: '˜', 0x99: '™', 0x9A: 'š', 0x9B: '›', 0x9C: 'œ', 0x9E: 'ž', 0x9F: 'Ÿ',
	}
	if r, ok := win1252[b]; ok {
		return r
	}
	if b >= 0xa0 {
		return rune(b)
	}
	return 0
}

func pdfGlyphNameToRune(name string) rune {
	switch name {
	case "space":
		return ' '
	case "hyphen", "endash":
		return '-'
	case "emdash":
		return '—'
	case "bullet":
		return '•'
	}
	return 0
}
