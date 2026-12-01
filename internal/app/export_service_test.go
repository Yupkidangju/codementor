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

	// 5. LastExportDir persistence across saves & fallback when saved dir is deleted.
	exportDirA := filepath.Join(outDir, "exports_a")
	exportDirB := filepath.Join(outDir, "exports_b")
	if err := os.MkdirAll(exportDirA, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(exportDirB, 0o700); err != nil {
		t.Fatal(err)
	}
	rt.ExportService.saveDialog = func(_, _, _ string) (string, error) {
		return filepath.Join(exportDirA, "first.docx"), nil
	}
	if _, err := rt.ExportService.ExportDOCX(export.DocxExportRequest{
		Title:  "DirA",
		Blocks: []export.ExportBlock{{Kind: export.BlockParagraph, Text: "Alpha"}},
	}); err != nil {
		t.Fatalf("ExportDOCX DirA: %v", err)
	}
	if got := rt.ExportService.resolveInitialExportDir(); !strings.EqualFold(got, exportDirA) {
		t.Fatalf("resolveInitialExportDir after DirA save = %q, want %q", got, exportDirA)
	}
	if cfg, err := rt.ConfigStore.LoadConfig(); err != nil || !strings.EqualFold(cfg.LastExportDir, exportDirA) {
		t.Fatalf("persisted LastExportDir = %q (err=%v), want %q", cfg.LastExportDir, err, exportDirA)
	}

	// Verify fresh ExportService (simulating app restart) restores LastExportDir from config.json.
	restartedSvc := newExportService(rt)
	if got := restartedSvc.resolveInitialExportDir(); !strings.EqualFold(got, exportDirA) {
		t.Fatalf("restarted resolveInitialExportDir = %q, want %q", got, exportDirA)
	}

	// Save to DirB updates remembered directory, and deleting DirB falls back without returning missing dir.
	restartedSvc.saveDialog = func(_, _, _ string) (string, error) {
		return filepath.Join(exportDirB, "second.png"), nil
	}
	if _, err := restartedSvc.ExportImage(export.ImageExportRequest{
		Format:     export.ImagePNG,
		DataBase64: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuf.Bytes()),
	}); err != nil {
		t.Fatalf("ExportImage DirB: %v", err)
	}
	if got := restartedSvc.resolveInitialExportDir(); !strings.EqualFold(got, exportDirB) {
		t.Fatalf("resolveInitialExportDir after DirB save = %q, want %q", got, exportDirB)
	}
	if err := os.RemoveAll(exportDirB); err != nil {
		t.Fatal(err)
	}
	if got := restartedSvc.resolveInitialExportDir(); strings.EqualFold(got, exportDirB) {
		t.Fatalf("expected fallback away from deleted directory %q, got %q", exportDirB, got)
	}

	// 6. NewRuntime startup cleanup removes stale orphan directories in tmp_export.
	tmpExportDir := filepath.Join(appDir, "tmp_export")
	staleOrphan := filepath.Join(tmpExportDir, "pdf-stale-orphan")
	if err := os.MkdirAll(staleOrphan, 0o700); err != nil {
		t.Fatal(err)
	}
	rt2, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	rt2.Shutdown()
	if _, err := os.Stat(staleOrphan); !os.IsNotExist(err) {
		t.Fatalf("expected NewRuntime startup cleanup to remove stale orphan dir, stat err=%v", err)
	}
}
