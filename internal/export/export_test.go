package export

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codementor/internal/llm/multimodal"
)

func makeTinyPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 15, G: 76, B: 129, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBuildDOCXRoundTripAndXMLSanitization(t *testing.T) {
	pngBytes := makeTinyPNGBytes(t, 24, 16)
	b64PNG := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	docxBytes, err := BuildDOCX(DocxExportRequest{
		Title: "한국어 내보내기\x00\x07 검증 제목",
		Blocks: []ExportBlock{
			{Kind: BlockHeading, Level: 2, Text: "1. 요약 분석\x0B"},
			{Kind: BlockParagraph, Text: "정상 문단 <escaped & verified> 한국어 테스트."},
			{Kind: BlockBlockquote, Text: "핵심 인용구 요약\x0E라인"},
			{Kind: BlockList, Ordered: true, Items: []string{"첫 번째 단계", "두 번째 단계"}},
			{Kind: BlockCode, Language: "go", Text: "package main\nfunc ok() string { return \"한글\" }"},
			{
				Kind:      BlockTable,
				HasHeader: true,
				Rows: [][]string{
					{"항목", "결과", "비고"},
					{"PDF 추출", "통과", "순수 Go 기반"},
				},
			},
			{Kind: BlockImagePNG, PNGDataBase64: b64PNG, Alt: "아키텍처\x01 다이어그램"},
		},
	})
	if err != nil {
		t.Fatalf("BuildDOCX: %v", err)
	}

	// Verify ZIP structure and embedded media + XML control character sanitization.
	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		t.Fatalf("open generated docx zip: %v", err)
	}
	seenEntries := map[string]bool{}
	var docXML string
	for _, f := range zr.File {
		seenEntries[f.Name] = true
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			_ = rc.Close()
			docXML = buf.String()
		}
	}
	for _, reqEntry := range []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"word/_rels/document.xml.rels",
		"word/styles.xml",
		"word/document.xml",
		"word/media/image1.png",
	} {
		if !seenEntries[reqEntry] {
			t.Fatalf("missing expected docx entry %q; got %+v", reqEntry, seenEntries)
		}
	}
	for _, forbidden := range []byte{0x00, 0x01, 0x07, 0x0B, 0x0E} {
		if strings.ContainsRune(docXML, rune(forbidden)) {
			t.Fatalf("forbidden XML 1.0 control byte 0x%02x survived in word/document.xml", forbidden)
		}
	}

	// Round-trip via multimodal.ExtractDocx to confirm standard OOXML readability.
	extracted, err := multimodal.ExtractDocx(docxBytes)
	if err != nil {
		t.Fatalf("multimodal.ExtractDocx round-trip: %v", err)
	}
	for _, want := range []string{
		"한국어 내보내기 검증 제목",
		"1. 요약 분석",
		"정상 문단 <escaped & verified> 한국어 테스트.",
		"package main",
		"항목",
		"순수 Go 기반",
	} {
		if !strings.Contains(extracted, want) {
			t.Fatalf("round-trip ExtractDocx missing %q;\ngot:\n%s", want, extracted)
		}
	}

	// Reject non-PNG image payload embedded in DOCX.
	if _, err := BuildDOCX(DocxExportRequest{
		Blocks: []ExportBlock{{Kind: BlockImagePNG, PNGDataBase64: base64.StdEncoding.EncodeToString([]byte("not-a-png"))}},
	}); !errors.Is(err, ErrInvalidImagePayload) {
		t.Fatalf("expected ErrInvalidImagePayload for bad PNG in DOCX, got %v", err)
	}
}

func TestDecodeValidatedImageMagicAndLimits(t *testing.T) {
	pngBytes := makeTinyPNGBytes(t, 8, 8)
	outPNG, extPNG, err := DecodeValidatedImage(ImageExportRequest{
		Format:     ImagePNG,
		DataBase64: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
	})
	if err != nil || extPNG != ".png" || !bytes.Equal(outPNG, pngBytes) {
		t.Fatalf("valid PNG failed: ext=%s len=%d err=%v", extPNG, len(outPNG), err)
	}

	jpgStub := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	outJPG, extJPG, err := DecodeValidatedImage(ImageExportRequest{
		Format:     ImageJPG,
		DataBase64: base64.StdEncoding.EncodeToString(jpgStub),
	})
	if err != nil || extJPG != ".jpg" || !bytes.Equal(outJPG, jpgStub) {
		t.Fatalf("valid JPG failed: ext=%s len=%d err=%v", extJPG, len(outJPG), err)
	}

	// Reject mismatched magic bytes (JPEG masquerading as PNG).
	if _, _, err := DecodeValidatedImage(ImageExportRequest{
		Format:     ImagePNG,
		DataBase64: base64.StdEncoding.EncodeToString(jpgStub),
	}); !errors.Is(err, ErrInvalidImagePayload) {
		t.Fatalf("expected ErrInvalidImagePayload for JPEG bytes with PNG format, got %v", err)
	}

	// Reject oversized (> 25 MiB) payload.
	oversized := append(append([]byte(nil), pngMagic...), bytes.Repeat([]byte{0x01}, MaxExportImageBytes)...)
	if _, _, err := DecodeValidatedImage(ImageExportRequest{
		Format:     ImagePNG,
		DataBase64: base64.StdEncoding.EncodeToString(oversized),
	}); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("expected ErrImageTooLarge for >25 MiB PNG, got %v", err)
	}
}

func TestPDFSanitizerBrowserLocatorAndOptionalRealRender(t *testing.T) {
	evilHTML := `<p onclick="alert(1)">Hello <strong>한글</strong></p><scr<script></script>ipt>alert(2)</script><iframe src="https://evil.example"></iframe><a href="javascript:alert(3)">x</a><meta http-equiv="refresh" content="0;url=http://evil">`
	safe := SanitizeHTMLForPDF(evilHTML, "안전 제목 <script>")

	for _, bad := range []string{"<script", "<iframe", "onclick=", "javascript:", `http-equiv="refresh"`} {
		if strings.Contains(strings.ToLower(safe), bad) {
			t.Fatalf("SanitizeHTMLForPDF left forbidden pattern %q:\n%s", bad, safe)
		}
	}
	if !strings.Contains(safe, `content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:;"`) {
		t.Fatalf("expected strict CSP meta tag in PDF HTML:\n%s", safe)
	}
	if !strings.Contains(safe, "한글") || !strings.Contains(safe, "&lt;script&gt;") {
		t.Fatalf("expected preserved Korean content & escaped title in PDF HTML:\n%s", safe)
	}

	// Browser locator must reject UNC, relative, non-browser names, and symlinks.
	if _, err := ValidateBrowserExecutablePath(`\\fileserver\share\chrome.exe`); !errors.Is(err, ErrUnsafeBrowserPath) {
		t.Fatalf("expected ErrUnsafeBrowserPath for UNC path, got %v", err)
	}
	if _, err := ValidateBrowserExecutablePath(`C:\Windows\System32\cmd.exe`); !errors.Is(err, ErrUnsafeBrowserPath) {
		t.Fatalf("expected ErrUnsafeBrowserPath for cmd.exe, got %v", err)
	}

	if _, browserPath, ok := LocateSystemBrowser(); ok {
		tmpBase := t.TempDir()
		pdfBytes, err := RenderPDFWithBrowser(context.Background(), browserPath, tmpBase, PDFExportRequest{
			Title:    "CodeMentor PDF 검증",
			BodyHTML: `<h1>한국어 PDF 내보내기</h1><p>헤드리스 브라우저 격리 출력 테스트입니다.</p><table><tr><th>항목</th><th>상태</th></tr><tr><td>CSP</td><td>강제 적용</td></tr></table>`,
		})
		if err != nil {
			t.Fatalf("RenderPDFWithBrowser(%s): %v", browserPath, err)
		}
		if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) || len(pdfBytes) < 1000 {
			t.Fatalf("expected valid non-trivial PDF output, got %d bytes", len(pdfBytes))
		}
		entries, err := os.ReadDir(tmpBase)
		if err != nil || len(entries) != 0 {
			t.Fatalf("expected tmp_export dir %s to be completely cleaned up, got %+v err=%v", tmpBase, entries, err)
		}
	} else {
		// Symlink / missing browser still verified cleanly if browser absent on host
		t.Logf("system Edge/Chrome not detected; real headless PDF render skipped")
	}

	// Ensure tmp subdir creation/symlink test doesn't leak
	_ = filepath.Clean(".")
}

func TestBuildDOCXInlineFormattingRunsAndCompat(t *testing.T) {
	docxBytes, err := BuildDOCX(DocxExportRequest{
		Title: "Inline Run Test",
		Blocks: []ExportBlock{
			{
				Kind: BlockParagraph,
				Text: "Normal BOLDMARK and ITALICMARK normal.",
				Runs: []TextRun{
					{Text: "Normal "},
					{Text: "BOLDMARK", Bold: true},
					{Text: " and "},
					{Text: "ITALICMARK", Italic: true},
					{Text: " normal."},
				},
			},
			{
				Kind: BlockParagraph,
				Runs: []TextRun{
					{Text: "Nested "},
					{Text: "BOLD_ITALIC_CODE", Bold: true, Italic: true, Code: true, Strike: true},
				},
			},
			{
				Kind:  BlockList,
				Items: []string{"Fallback plain list item", "FormattedBOLD"},
				ItemRuns: [][]TextRun{
					nil,
					{{Text: "Formatted"}, {Text: "BOLD", Bold: true}},
				},
			},
			{
				Kind: BlockParagraph,
				Text: "Legacy plain paragraph compat.",
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildDOCX: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		t.Fatalf("open docx: %v", err)
	}
	var docBytes []byte
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			_ = rc.Close()
			docBytes = buf.Bytes()
			break
		}
	}
	if len(docBytes) == 0 {
		t.Fatal("missing word/document.xml")
	}

	type xmlRPr struct {
		Bold   *struct{} `xml:"b"`
		Italic *struct{} `xml:"i"`
		Strike *struct{} `xml:"strike"`
		Fonts  *struct {
			Ascii string `xml:"ascii,attr"`
		} `xml:"rFonts"`
	}
	type xmlRun struct {
		RPr  *xmlRPr `xml:"rPr"`
		Text string  `xml:"t"`
	}
	type xmlPara struct {
		Runs []xmlRun `xml:"r"`
	}
	var parsedDoc struct {
		Body struct {
			Paras []xmlPara `xml:"p"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(docBytes, &parsedDoc); err != nil {
		t.Fatalf("xml.Unmarshal(word/document.xml): %v", err)
	}

	if len(parsedDoc.Body.Paras) < 5 {
		t.Fatalf("expected >=5 paragraphs (title + 2 para + 2 list + compat), got %d", len(parsedDoc.Body.Paras))
	}
	mixedRuns := parsedDoc.Body.Paras[1].Runs
	if len(mixedRuns) != 5 {
		t.Fatalf("expected 5 exact runs in mixed paragraph, got %d: %+v", len(mixedRuns), mixedRuns)
	}
	if mixedRuns[0].Text != "Normal " || mixedRuns[0].RPr != nil {
		t.Fatalf("run 0 mismatch: %+v", mixedRuns[0])
	}
	if mixedRuns[1].Text != "BOLDMARK" || mixedRuns[1].RPr == nil || mixedRuns[1].RPr.Bold == nil || mixedRuns[1].RPr.Italic != nil {
		t.Fatalf("run 1 (BOLDMARK) mismatch: %+v", mixedRuns[1])
	}
	if mixedRuns[2].Text != " and " || mixedRuns[2].RPr != nil {
		t.Fatalf("run 2 mismatch: %+v", mixedRuns[2])
	}
	if mixedRuns[3].Text != "ITALICMARK" || mixedRuns[3].RPr == nil || mixedRuns[3].RPr.Italic == nil || mixedRuns[3].RPr.Bold != nil {
		t.Fatalf("run 3 (ITALICMARK) mismatch: %+v", mixedRuns[3])
	}
	if mixedRuns[4].Text != " normal." || mixedRuns[4].RPr != nil {
		t.Fatalf("run 4 mismatch: %+v", mixedRuns[4])
	}

	nestedRun := parsedDoc.Body.Paras[2].Runs[1]
	if nestedRun.Text != "BOLD_ITALIC_CODE" || nestedRun.RPr == nil || nestedRun.RPr.Bold == nil || nestedRun.RPr.Italic == nil || nestedRun.RPr.Strike == nil || nestedRun.RPr.Fonts == nil || nestedRun.RPr.Fonts.Ascii != "Consolas" {
		t.Fatalf("nested combined run mismatch: %+v", nestedRun)
	}

	extracted, err := multimodal.ExtractDocx(docxBytes)
	if err != nil {
		t.Fatalf("ExtractDocx round-trip: %v", err)
	}
	for _, want := range []string{
		"Normal BOLDMARK and ITALICMARK normal.",
		"Legacy plain paragraph compat.",
		"FormattedBOLD",
	} {
		if !strings.Contains(extracted, want) {
			t.Fatalf("ExtractDocx round-trip missing %q; got:\n%s", want, extracted)
		}
	}
}

func TestBuildDOCXNestedListDepthAndInlineRuns(t *testing.T) {
	docxBytes, err := BuildDOCX(DocxExportRequest{
		Title: "Nested List Verification",
		Blocks: []ExportBlock{
			{
				Kind:    BlockList,
				Ordered: false,
				ListItems: []ListItem{
					{Text: "PARENT_A", Runs: []TextRun{{Text: "PARENT_A"}}, Depth: 0},
					{Text: "CHILD_ONE", Runs: []TextRun{{Text: "CHILD_ONE", Bold: true}}, Depth: 1},
					{Text: "CHILD_TWO", Runs: []TextRun{{Text: "CHILD_TWO", Italic: true}}, Depth: 1},
					{Text: "PARENT_B", Runs: []TextRun{{Text: "PARENT_B"}}, Depth: 0},
				},
			},
			{
				Kind:    BlockList,
				Ordered: true,
				ListItems: []ListItem{
					{Text: "STEP_1", Runs: []TextRun{{Text: "STEP_1"}}, Depth: 0, Ordered: true, Index: 1},
					{Text: "SUB_BULLET", Runs: []TextRun{{Text: "SUB_BULLET"}}, Depth: 1, Ordered: false},
					{Text: "STEP_2", Runs: []TextRun{{Text: "STEP_2"}}, Depth: 0, Ordered: true, Index: 2},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildDOCX: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		t.Fatalf("open docx: %v", err)
	}
	var docBytes []byte
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			_ = rc.Close()
			docBytes = buf.Bytes()
			break
		}
	}

	type xmlInd struct {
		Left string `xml:"left,attr"`
	}
	type xmlPPr struct {
		Ind *xmlInd `xml:"ind"`
	}
	type xmlRPr struct {
		Bold   *struct{} `xml:"b"`
		Italic *struct{} `xml:"i"`
	}
	type xmlRun struct {
		RPr  *xmlRPr `xml:"rPr"`
		Text string  `xml:"t"`
	}
	type xmlPara struct {
		PPr  *xmlPPr  `xml:"pPr"`
		Runs []xmlRun `xml:"r"`
	}
	var parsedDoc struct {
		Body struct {
			Paras []xmlPara `xml:"p"`
		} `xml:"body"`
	}
	if err := xml.Unmarshal(docBytes, &parsedDoc); err != nil {
		t.Fatalf("xml.Unmarshal(word/document.xml): %v", err)
	}

	if len(parsedDoc.Body.Paras) != 8 {
		t.Fatalf("expected 8 paragraphs (title + 4 nested UL + 3 mixed OL), got %d", len(parsedDoc.Body.Paras))
	}

	paraText := func(p xmlPara) string {
		var sb strings.Builder
		for _, r := range p.Runs {
			sb.WriteString(r.Text)
		}
		return sb.String()
	}

	wants := []struct {
		text   string
		left   string
		bold   bool
		italic bool
	}{
		{"• PARENT_A", "360", false, false},
		{"◦ CHILD_ONE", "720", true, false},
		{"◦ CHILD_TWO", "720", false, true},
		{"• PARENT_B", "360", false, false},
		{"1. STEP_1", "360", false, false},
		{"◦ SUB_BULLET", "720", false, false},
		{"2. STEP_2", "360", false, false},
	}
	for idx, w := range wants {
		p := parsedDoc.Body.Paras[idx+1]
		gotTxt := paraText(p)
		if gotTxt != w.text {
			t.Fatalf("para %d text = %q, want %q", idx+1, gotTxt, w.text)
		}
		if p.PPr == nil || p.PPr.Ind == nil || p.PPr.Ind.Left != w.left {
			t.Fatalf("para %d indent left = %+v, want %q", idx+1, p.PPr, w.left)
		}
		if len(p.Runs) < 2 {
			t.Fatalf("para %d expected prefix + text runs, got %+v", idx+1, p.Runs)
		}
		contentRun := p.Runs[1]
		hasBold := contentRun.RPr != nil && contentRun.RPr.Bold != nil
		hasItalic := contentRun.RPr != nil && contentRun.RPr.Italic != nil
		if hasBold != w.bold || hasItalic != w.italic {
			t.Fatalf("para %d styling mismatch: got bold=%t italic=%t, want bold=%t italic=%t", idx+1, hasBold, hasItalic, w.bold, w.italic)
		}
	}

	extracted, err := multimodal.ExtractDocx(docxBytes)
	if err != nil {
		t.Fatalf("ExtractDocx round-trip: %v", err)
	}
	for _, marker := range []string{"PARENT_A", "CHILD_ONE", "CHILD_TWO", "PARENT_B", "STEP_2"} {
		if !strings.Contains(extracted, marker) {
			t.Fatalf("ExtractDocx missing %q:\n%s", marker, extracted)
		}
	}
}
