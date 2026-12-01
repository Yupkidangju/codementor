package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"codementor/internal/export"
	"codementor/internal/session"
)

type saveDialogFunc func(suggestedName, filterName, filterPattern string) (string, error)
type locateBrowserFunc func() (name string, exePath string, ok bool)

// ExportService exposes UI-only file exports (DOCX, PNG/JPG, PDF) backed by OS SaveFileDialog.
// Security invariant: ExportService methods MUST NOT be registered in advisor tool schemas.
type ExportService struct {
	rt            *Runtime
	saveDialog    saveDialogFunc
	findBrowse    locateBrowserFunc
	dirMu         sync.Mutex
	lastExportDir string
}

func newExportService(rt *Runtime) *ExportService {
	s := &ExportService{
		rt: rt,
	}
	s.saveDialog = s.defaultSaveFileDialog
	return s
}

func (s *ExportService) resolveBrowsers() []export.SystemBrowser {
	if s.findBrowse != nil {
		if name, exe, ok := s.findBrowse(); ok {
			return []export.SystemBrowser{{Name: name, Path: exe}}
		}
		return nil
	}
	customPath := ""
	if s.rt != nil && s.rt.ConfigStore != nil {
		if cfg, err := s.rt.ConfigStore.LoadConfig(); err == nil {
			customPath = strings.TrimSpace(cfg.Browser.CustomBrowserPath)
		}
	}
	if customPath != "" {
		name, exePath, err := export.ResolveBrowserExecutable(customPath)
		if err != nil {
			return nil
		}
		return []export.SystemBrowser{{Name: name, Path: exePath}}
	}
	return export.LocateAllSystemBrowsers()
}

func (s *ExportService) resolveBrowser() (string, string, bool) {
	browsers := s.resolveBrowsers()
	if len(browsers) == 0 {
		return "", "", false
	}
	return browsers[0].Name, browsers[0].Path, true
}

// GetExportCapabilities reports whether direct headless browser PDF export is available locally.
func (s *ExportService) GetExportCapabilities() (export.Capabilities, error) {
	name, exePath, ok := s.resolveBrowser()
	return export.Capabilities{
		PDFDirectAvailable: ok,
		BrowserName:        name,
		BrowserPath:        exePath,
		Formats:            []string{"docx", "png", "jpg", "pdf"},
	}, nil
}

// ExportDOCX builds a pure-Go OOXML Word document and writes it to a user-selected path.
func (s *ExportService) ExportDOCX(req export.DocxExportRequest) (export.ExportResult, error) {
	docxBytes, err := export.BuildDOCX(req)
	if err != nil {
		return export.ExportResult{}, err
	}
	suggested := sanitizeExportFilename(req.SuggestedName, "codementor_export", ".docx")
	destPath, canceled, err := s.promptSavePath(suggested, "Word Document (*.docx)", "*.docx", ".docx")
	if err != nil {
		return export.ExportResult{}, err
	}
	if canceled {
		return export.ExportResult{Canceled: true}, nil
	}
	if err := session.AtomicWriteFile(destPath, docxBytes, 0o600); err != nil {
		return export.ExportResult{}, err
	}
	s.rememberExportDir(destPath)
	return export.ExportResult{
		SavedPath:    destPath,
		BytesWritten: int64(len(docxBytes)),
		Message:      "DOCX 파일로 저장했습니다.",
	}, nil
}

// ExportImage validates magic bytes + 25 MiB cap and writes a 2x captured PNG/JPG to a user-selected path.
func (s *ExportService) ExportImage(req export.ImageExportRequest) (export.ExportResult, error) {
	imgBytes, ext, err := export.DecodeValidatedImage(req)
	if err != nil {
		return export.ExportResult{}, err
	}
	filterName := "PNG Image (*.png)"
	filterPattern := "*.png"
	if ext == ".jpg" {
		filterName = "JPEG Image (*.jpg;*.jpeg)"
		filterPattern = "*.jpg;*.jpeg"
	}
	suggested := sanitizeExportFilename(req.SuggestedName, "codementor_capture", ext)
	destPath, canceled, err := s.promptSavePath(suggested, filterName, filterPattern, ext)
	if err != nil {
		return export.ExportResult{}, err
	}
	if canceled {
		return export.ExportResult{Canceled: true}, nil
	}
	if err := session.AtomicWriteFile(destPath, imgBytes, 0o600); err != nil {
		return export.ExportResult{}, err
	}
	s.rememberExportDir(destPath)
	return export.ExportResult{
		SavedPath:    destPath,
		BytesWritten: int64(len(imgBytes)),
		Message:      strings.ToUpper(strings.TrimPrefix(ext, ".")) + " 이미지로 저장했습니다.",
	}, nil
}

// ExportPDF renders sanitized HTML via an isolated headless Edge/Chrome process with JavaScript disabled,
// or signals FallbackPrintRequired=true when no supported system browser is installed.
func (s *ExportService) ExportPDF(req export.PDFExportRequest) (export.ExportResult, error) {
	if strings.TrimSpace(req.BodyHTML) == "" {
		return export.ExportResult{}, export.ErrEmptyExportContent
	}
	browsers := s.resolveBrowsers()
	if len(browsers) == 0 {
		return export.ExportResult{
			FallbackPrintRequired: true,
			Message:               "설치된 Edge/Chrome 브라우저가 없어 기본 인쇄(Microsoft Print to PDF) 대화상자로 전환합니다.",
		}, nil
	}

	suggested := sanitizeExportFilename(req.SuggestedName, "codementor_export", ".pdf")
	destPath, canceled, err := s.promptSavePath(suggested, "PDF Document (*.pdf)", "*.pdf", ".pdf")
	if err != nil {
		return export.ExportResult{}, err
	}
	if canceled {
		return export.ExportResult{Canceled: true}, nil
	}

	tmpBaseDir := filepath.Join(s.rt.Paths.BaseDir, "tmp_export")
	var pdfBytes []byte
	var renderErr error
	for _, br := range browsers {
		pdfBytes, renderErr = export.RenderPDFWithBrowser(context.Background(), br.Path, tmpBaseDir, req)
		if renderErr == nil {
			break
		}
	}
	if renderErr != nil {
		return export.ExportResult{}, renderErr
	}
	if err := session.AtomicWriteFile(destPath, pdfBytes, 0o600); err != nil {
		return export.ExportResult{}, err
	}
	s.rememberExportDir(destPath)
	return export.ExportResult{
		SavedPath:    destPath,
		BytesWritten: int64(len(pdfBytes)),
		Message:      "PDF 파일로 저장했습니다.",
	}, nil
}

func (s *ExportService) promptSavePath(suggestedName, filterName, filterPattern, wantedExt string) (string, bool, error) {
	dlgFn := s.saveDialog
	if dlgFn == nil {
		dlgFn = s.defaultSaveFileDialog
	}
	selected, err := dlgFn(suggestedName, filterName, filterPattern)
	if err != nil {
		return "", false, err
	}
	trimmed := strings.TrimSpace(selected)
	if trimmed == "" {
		return "", true, nil
	}
	clean := filepath.Clean(trimmed)
	if filepath.Ext(clean) == "" && wantedExt != "" {
		clean += wantedExt
	}
	return clean, false, nil
}

func (s *ExportService) resolveInitialExportDir() string {
	s.dirMu.Lock()
	cached := s.lastExportDir
	s.dirMu.Unlock()

	candidate := cached
	if s.rt != nil && s.rt.ConfigStore != nil {
		if cfg, err := s.rt.ConfigStore.LoadConfig(); err == nil {
			if cfgDir := strings.TrimSpace(cfg.LastExportDir); cfgDir != "" {
				candidate = cfgDir
				s.dirMu.Lock()
				s.lastExportDir = cfgDir
				s.dirMu.Unlock()
			}
		}
	}
	if candidate != "" {
		clean := filepath.Clean(candidate)
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			return clean
		}
	}
	return userDocumentsDir()
}

func (s *ExportService) rememberExportDir(savedPath string) {
	cleanFile := filepath.Clean(strings.TrimSpace(savedPath))
	if cleanFile == "" || cleanFile == "." {
		return
	}
	dir := filepath.Clean(filepath.Dir(cleanFile))
	if dir == "" || dir == "." {
		return
	}
	if absDir, err := filepath.Abs(dir); err == nil && absDir != "" {
		dir = absDir
	}
	s.dirMu.Lock()
	s.lastExportDir = dir
	s.dirMu.Unlock()
	if s.rt != nil && s.rt.ConfigStore != nil {
		_ = s.rt.ConfigStore.SetLastExportDir(dir)
	}
}

func (s *ExportService) defaultSaveFileDialog(suggestedName, filterName, filterPattern string) (string, error) {
	a := s.rt.app()
	if a == nil {
		return "", errors.New("Wails application is not initialized")
	}
	dlg := a.Dialog.SaveFile().
		SetFilename(suggestedName).
		AddFilter(filterName, filterPattern)
	if initDir := s.resolveInitialExportDir(); initDir != "" {
		dlg.SetDirectory(initDir)
	}
	if win := s.rt.window(); win != nil {
		dlg.AttachToWindow(win)
	}
	return dlg.PromptForSingleSelection()
}

func userDocumentsDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	docs := filepath.Join(home, "Documents")
	if info, err := os.Stat(docs); err == nil && info.IsDir() {
		return docs
	}
	if info, err := os.Stat(home); err == nil && info.IsDir() {
		return home
	}
	return ""
}

func sanitizeExportFilename(raw, fallbackBase, wantedExt string) string {
	s := strings.TrimSpace(raw)
	replacer := strings.NewReplacer(
		"\r", "",
		"\n", "",
		"\t", "_",
		"/", "_",
		"\\", "_",
		":", "_",
		"*", "_",
		"?", "_",
		"\"", "_",
		"<", "_",
		">", "_",
		"|", "_",
	)
	s = replacer.Replace(s)
	s = strings.Trim(s, ". ")
	if strings.EqualFold(filepath.Ext(s), wantedExt) {
		s = strings.TrimSuffix(s, filepath.Ext(s))
	}
	s = strings.Trim(s, ". ")
	if s == "" {
		s = fallbackBase
	}
	runes := []rune(s)
	if len(runes) > 72 {
		s = strings.TrimSpace(string(runes[:72]))
	}
	return s + wantedExt
}
