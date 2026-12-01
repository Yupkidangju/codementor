package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codementor/internal/advisor"
	"codementor/internal/export"
	"codementor/internal/llm/multimodal"
	"codementor/internal/search"
	"codementor/internal/session"
)

func TestExportServiceUIOnlyAndSafety(t *testing.T) {
	// 1. Verify ExportService tools are NEVER exposed in AdvisorToolDefsWithOptions (even with all options enabled).
	allCaps := search.SearchCapabilities{
		EngineID:               search.EngineExa,
		DisplayName:            "Exa",
		SupportsContentExtract: true,
		SupportsTimeRange:      true,
		SupportsDomainFilter:   true,
	}
	toolDefs := advisor.AdvisorToolDefsWithOptions(advisor.AdvisorToolOptions{
		EnableHandoff:       true,
		SearchCaps:          &allCaps,
		EnableSkillRead:     true,
		EnableSkillProposal: true,
	})
	for _, td := range toolDefs {
		lower := strings.ToLower(td.Name)
		if strings.Contains(lower, "export") || strings.Contains(lower, "docx") || strings.Contains(lower, "pdf") || strings.Contains(lower, "image") || strings.Contains(lower, "save_file") {
			t.Fatalf("security violation: export-like tool %q exposed in AdvisorToolDefsWithOptions", td.Name)
		}
	}

	appDir := t.TempDir()
	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()

	outDir := t.TempDir()

	// 2. ExportDOCX cancel + save + round-trip verification.
	rt.ExportService.saveDialog = func(_, _, _ string) (string, error) { return "", nil }
	canceledRes, err := rt.ExportService.ExportDOCX(export.DocxExportRequest{
		Title:  "Canceled Doc",
		Blocks: []export.ExportBlock{{Kind: export.BlockParagraph, Text: "Hello"}},
	})
	if err != nil || !canceledRes.Canceled {
		t.Fatalf("expected Canceled=true, got %+v err=%v", canceledRes, err)
	}

	docxPath := filepath.Join(outDir, "report_out")
	rt.ExportService.saveDialog = func(suggested, _, _ string) (string, error) {
		if !strings.HasSuffix(suggested, ".docx") {
			t.Fatalf("expected .docx suggested suffix, got %q", suggested)
		}
		return docxPath, nil
	}
	docxRes, err := rt.ExportService.ExportDOCX(export.DocxExportRequest{
		SuggestedName: "아키텍처:리뷰",
		Title:         "내보내기 통합 테스트",
		Blocks: []export.ExportBlock{
			{Kind: export.BlockParagraph, Text: "App ExportService DOCX 검증 문단입니다."},
		},
	})
	if err != nil {
		t.Fatalf("ExportDOCX: %v", err)
	}
	expectedDocxPath := docxPath + ".docx"
	if docxRes.SavedPath != expectedDocxPath || docxRes.BytesWritten <= 0 {
		t.Fatalf("unexpected docx ExportResult: %+v", docxRes)
	}
	rawDocx, err := os.ReadFile(expectedDocxPath)
	if err != nil {
		t.Fatal(err)
	}
	extracted, err := multimodal.ExtractDocx(rawDocx)
	if err != nil || !strings.Contains(extracted, "App ExportService DOCX 검증 문단입니다.") {
		t.Fatalf("unexpected ExtractDocx output from ExportDOCX file: %q err=%v", extracted, err)
	}

	// 3. ExportImage PNG atomic write & invalid magic rejection.
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(outDir, "shot.png")
	rt.ExportService.saveDialog = func(_, _, _ string) (string, error) { return pngPath, nil }
	imgRes, err := rt.ExportService.ExportImage(export.ImageExportRequest{
		Format:     export.ImagePNG,
		DataBase64: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuf.Bytes()),
	})
	if err != nil || imgRes.SavedPath != pngPath {
		t.Fatalf("ExportImage valid PNG failed: %+v err=%v", imgRes, err)
	}
	savedImg, err := os.ReadFile(pngPath)
	if err != nil || !bytes.Equal(savedImg, pngBuf.Bytes()) {
		t.Fatalf("saved PNG bytes mismatch")
	}
	if _, err := rt.ExportService.ExportImage(export.ImageExportRequest{
		Format:     export.ImagePNG,
		DataBase64: base64.StdEncoding.EncodeToString([]byte("bad-magic")),
	}); err == nil {
		t.Fatalf("expected invalid image magic error")
	}

	// 4. ExportPDF returns FallbackPrintRequired=true cleanly when no browser is found.
	rt.ExportService.findBrowse = func() (string, string, bool) { return "", "", false }
	caps, err := rt.ExportService.GetExportCapabilities()
	if err != nil || caps.PDFDirectAvailable {
		t.Fatalf("expected PDFDirectAvailable=false when browser absent, got %+v err=%v", caps, err)
	}
	pdfFallbackRes, err := rt.ExportService.ExportPDF(export.PDFExportRequest{
		Title:    "Fallback",
		BodyHTML: "<p>Test PDF Fallback</p>",
	})
	if err != nil || !pdfFallbackRes.FallbackPrintRequired {
		t.Fatalf("expected FallbackPrintRequired=true, got %+v err=%v", pdfFallbackRes, err)
	}
}
