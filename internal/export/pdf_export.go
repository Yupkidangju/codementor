package export

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	activePDFDirsMu sync.Mutex
	activePDFDirs   = map[string]struct{}{}
)

func markPDFDirActive(dir string) {
	key := filepath.Clean(dir)
	activePDFDirsMu.Lock()
	activePDFDirs[key] = struct{}{}
	activePDFDirsMu.Unlock()
}

func unmarkPDFDirActive(dir string) {
	key := filepath.Clean(dir)
	activePDFDirsMu.Lock()
	delete(activePDFDirs, key)
	activePDFDirsMu.Unlock()
}

func isPDFDirActive(dir string) bool {
	key := filepath.Clean(dir)
	activePDFDirsMu.Lock()
	_, ok := activePDFDirs[key]
	activePDFDirsMu.Unlock()
	return ok
}

const PDFRenderTimeout = 30 * time.Second

var (
	ErrPDFRenderFailed = errors.New("ERR_EXPORT_PDF_FAILED: 헤드리스 PDF 생성에 실패했습니다")

	reDangerScript   = regexp.MustCompile(`(?is)<\s*script\b[^>]*>.*?<\s*/\s*script\s*>`)
	reDangerStyleTag = regexp.MustCompile(`(?is)<\s*style\b[^>]*>.*?<\s*/\s*style\s*>`)
	reDangerEmbedTag = regexp.MustCompile(`(?is)<\s*/?\s*(?:iframe|object|embed|form|base|link|meta|script|style|foreignObject)\b[^>]*>`)
	reInlineEvent    = regexp.MustCompile(`(?is)(?:[\s/])+on[a-z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	reDangerURI      = regexp.MustCompile(`(?is)(?:href|src|xlink:href)\s*=\s*(?:"\s*(?:javascript|vbscript|data:text/html)[^"]*"|'\s*(?:javascript|vbscript|data:text/html)[^']*'|\s*(?:javascript|vbscript|data:text/html)[^\s>]*)`)
	reTableRow       = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr>`)
	reTableCell      = regexp.MustCompile(`(?is)<t[hd]\b`)
)

func detectMaxTableColumns(rawHTML string) int {
	maxCols := 0
	for _, row := range reTableRow.FindAllStringSubmatch(rawHTML, -1) {
		if len(row) < 2 {
			continue
		}
		if cols := len(reTableCell.FindAllStringIndex(row[1], -1)); cols > maxCols {
			maxCols = cols
		}
	}
	return maxCols
}

// SanitizeHTMLForPDF performs Go-side defense-in-depth sanitization on DOMPurify HTML and
// wraps it in a standalone Swiss A4 document carrying a locked-down CSP meta tag.
func SanitizeHTMLForPDF(rawHTML, title string) string {
	cleaned := rawHTML
	for pass := 0; pass < 4; pass++ {
		prev := cleaned
		cleaned = reDangerScript.ReplaceAllString(cleaned, "")
		cleaned = reDangerStyleTag.ReplaceAllString(cleaned, "")
		cleaned = reDangerEmbedTag.ReplaceAllString(cleaned, "")
		cleaned = reInlineEvent.ReplaceAllString(cleaned, " ")
		cleaned = reDangerURI.ReplaceAllString(cleaned, `href="#"`)
		if cleaned == prev {
			break
		}
	}

	docTitle := strings.TrimSpace(title)
	if docTitle == "" {
		docTitle = "CodeMentor Export"
	}

	pageRule := "@page { size: A4; margin: 16mm; }"
	maxImgHeight := "235mm"
	if detectMaxTableColumns(cleaned) >= 5 {
		pageRule = "@page { size: A4 landscape; margin: 14mm; }"
		maxImgHeight = "162mm"
	}

	return `<!doctype html>
<html lang="ko">
<head>
<meta charset="utf-8" />
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:;" />
<title>` + html.EscapeString(docTitle) + `</title>
<style>
  ` + pageRule + `
  * { box-sizing: border-box; }
  body {
    margin: 0;
    padding: 0;
    font-family: "Malgun Gothic", "맑은 고딕", "Segoe UI", sans-serif;
    font-size: 13px;
    line-height: 1.55;
    color: #111315;
    background: #FFFFFF;
    word-break: break-word;
    overflow-wrap: anywhere;
    -webkit-print-color-adjust: exact;
    print-color-adjust: exact;
  }
  .export-doc-title {
    margin: 0 0 12px;
    padding-bottom: 6px;
    border-bottom: 1px solid #D8DDE3;
    font-size: 17px;
    font-weight: 700;
    color: #111315;
  }
  h1, h2, h3, h4 { break-after: avoid; page-break-after: avoid; }
  tr, blockquote, .md-visual-block, .md-visual-inlined, img { break-inside: avoid; page-break-inside: avoid; }
  thead { display: table-header-group; }
  h1 { font-size: 16px; border-bottom: 1px solid #D8DDE3; padding-bottom: 4px; margin: 14px 0 6px; }
  h2 { font-size: 14.5px; margin: 12px 0 6px; }
  h3 { font-size: 13.5px; margin: 10px 0 4px; }
  h4 { font-size: 13px; color: #57606A; margin: 8px 0 4px; }
  p { margin: 0 0 8px; }
  ul, ol { margin: 0 0 8px; padding-left: 20px; }
  li { margin: 2px 0; }
  blockquote { margin: 8px 0; padding: 6px 12px; border-left: 3px solid #0F4C81; background: #ECEFF2; color: #57606A; }
  .md-table-wrap, .md-visual-stage, .md-code-block { overflow: visible !important; max-width: none !important; width: 100%; }
  table { border-collapse: collapse; width: 100%; table-layout: auto; margin: 10px 0; font-size: 12px; }
  th, td { border: 1px solid #D8DDE3; padding: 6px 8px; text-align: left; vertical-align: top; overflow-wrap: anywhere; word-break: break-word; }
  th { background: #F1F3F5; font-weight: 600; }
  pre { background: #F6F7F8; border: 1px solid #D8DDE3; padding: 8px 10px; font-family: Consolas, "Courier New", monospace; font-size: 11.5px; line-height: 1.45; white-space: pre-wrap; overflow-wrap: anywhere; word-break: break-word; margin: 8px 0; }
  code { font-family: Consolas, "Courier New", monospace; font-size: 11.5px; }
  img { display: block; max-width: 100%; max-height: ` + maxImgHeight + `; width: auto; height: auto; object-fit: contain; margin: 8px 0; }
</style>
</head>
<body>` +
		renderOptionalTitleHeader(title) +
		cleaned +
		`</body>
</html>`
}

func renderOptionalTitleHeader(title string) string {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return ""
	}
	return `<div class="export-doc-title">` + html.EscapeString(trimmed) + `</div>`
}

// CleanupStaleExportTemp best-effort removes leftover temporary PDF export directories
// created by interrupted or killed headless browser runs, while skipping any directory
// currently locked or tracked by an active export job.
func CleanupStaleExportTemp(tmpBaseDir string) {
	cleanBase := filepath.Clean(strings.TrimSpace(tmpBaseDir))
	if cleanBase == "" || cleanBase == "." || !filepath.IsAbs(cleanBase) {
		return
	}
	entries, err := os.ReadDir(cleanBase)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() && strings.HasPrefix(name, "pdf-") {
			dirPath := filepath.Join(cleanBase, name)
			if isPDFDirActive(dirPath) {
				continue
			}
			lockPath := dirPath + ".lock"
			if _, statErr := os.Lstat(lockPath); statErr == nil {
				f, locked, lerr := tryLockExclusiveFile(lockPath, false)
				if lerr != nil || !locked {
					// Still owned by an active export process or handle.
					continue
				}
				_ = removeAllWithRetry(dirPath, 4)
				unlockAndCloseFile(f)
				_ = removeFileWithRetry(lockPath, 4)
				continue
			} else if !os.IsNotExist(statErr) {
				continue
			}
			// Orphaned legacy pdf-* directory without a lock file.
			_ = removeAllWithRetry(dirPath, 4)
			continue
		}

		if !entry.IsDir() && strings.HasPrefix(name, "pdf-") && strings.HasSuffix(name, ".lock") {
			lockPath := filepath.Join(cleanBase, name)
			dirPath := strings.TrimSuffix(lockPath, ".lock")
			if isPDFDirActive(dirPath) {
				continue
			}
			f, locked, lerr := tryLockExclusiveFile(lockPath, false)
			if lerr != nil || !locked {
				continue
			}
			if _, statErr := os.Lstat(dirPath); statErr == nil {
				_ = removeAllWithRetry(dirPath, 4)
			}
			unlockAndCloseFile(f)
			_ = removeFileWithRetry(lockPath, 4)
		}
	}
}

func removeFileWithRetry(path string, attempts int) error {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		err := os.Remove(path)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		lastErr = err
		if i+1 < attempts {
			time.Sleep(25 * time.Millisecond)
		}
	}
	return lastErr
}

func removeAllWithRetry(dir string, attempts int) error {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := os.RemoveAll(dir); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if i+1 < attempts {
			time.Sleep(150 * time.Millisecond)
		}
	}
	return lastErr
}

func combineBrowserDiag(stdout, stderr string) string {
	combined := strings.TrimSpace(stderr)
	if outTrim := strings.TrimSpace(stdout); outTrim != "" {
		if combined != "" {
			combined += " | " + outTrim
		} else {
			combined = outTrim
		}
	}
	if len(combined) > 240 {
		combined = combined[:240]
	}
	return combined
}

func renderPDFOnce(ctx context.Context, validBrowser, workDir string, attempt int, fileURL string) ([]byte, error) {
	pdfPath := filepath.Join(workDir, fmt.Sprintf("out-%d.pdf", attempt))
	profileDir := filepath.Join(workDir, fmt.Sprintf("profile-%d", attempt))
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return nil, fmt.Errorf("create browser profile dir: %w", err)
	}

	runCtx, cancel := context.WithTimeout(ctx, PDFRenderTimeout)
	defer cancel()

	args := []string{
		"--headless=new",
		"--disable-javascript",
		"--disable-gpu",
		"--disable-extensions",
		"--disable-component-extensions-with-background-pages",
		"--disable-default-apps",
		"--disable-component-update",
		"--disable-sync",
		"--disable-background-networking",
		"--disable-background-timer-throttling",
		"--disable-renderer-backgrounding",
		"--no-first-run",
		"--no-default-browser-check",
		"--mute-audio",
		"--hide-scrollbars",
		"--disable-features=msEdgeSidebarV2,msEdgeShoppingAssist,msHubApps,msEdgeWallet,EdgeWorkspaces,Translate,OptimizationHints",
		"--no-pdf-header-footer",
		"--print-to-pdf=" + pdfPath,
		"--user-data-dir=" + profileDir,
		fileURL,
	}

	stdout, stderr, err := runHiddenBrowserCommand(runCtx, validBrowser, args)
	diag := combineBrowserDiag(stdout, stderr)
	if err != nil {
		if diag != "" {
			return nil, fmt.Errorf("%w: %v (%s)", ErrPDFRenderFailed, err, diag)
		}
		return nil, fmt.Errorf("%w: %v", ErrPDFRenderFailed, err)
	}

	pdfBytes, err := os.ReadFile(pdfPath)
	if err != nil {
		if diag != "" {
			return nil, fmt.Errorf("%w: output pdf unreadable: %v (%s)", ErrPDFRenderFailed, err, diag)
		}
		return nil, fmt.Errorf("%w: output pdf unreadable: %v", ErrPDFRenderFailed, err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		return nil, fmt.Errorf("%w: generated file is not a valid PDF", ErrPDFRenderFailed)
	}
	return pdfBytes, nil
}

// RenderPDFWithBrowser writes sanitized HTML inside a transient workspace under tmpBaseDir,
// invokes headless Edge/Chrome with JavaScript disabled, and cleans up all temporary artifacts via defer.
func RenderPDFWithBrowser(ctx context.Context, browserPath, tmpBaseDir string, req PDFExportRequest) ([]byte, error) {
	if strings.TrimSpace(req.BodyHTML) == "" {
		return nil, ErrEmptyExportContent
	}
	validBrowser, err := ValidateBrowserExecutablePath(browserPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(tmpBaseDir, 0o700); err != nil {
		return nil, fmt.Errorf("create tmp export dir: %w", err)
	}
	var rnd [6]byte
	var workDir, lockPath string
	var lockFile *os.File
	for attemptID := 0; attemptID < 8; attemptID++ {
		if _, rerr := rand.Read(rnd[:]); rerr != nil {
			return nil, fmt.Errorf("generate pdf temp id: %w", rerr)
		}
		jobID := fmt.Sprintf("pdf-%s-%d", hex.EncodeToString(rnd[:]), time.Now().UnixNano()%1000000)
		candidateWork := filepath.Join(tmpBaseDir, jobID)
		candidateLock := candidateWork + ".lock"
		lf, locked, lerr := tryLockExclusiveFile(candidateLock, true)
		if lerr != nil || !locked {
			if lf != nil {
				unlockAndCloseFile(lf)
			}
			continue
		}
		if _, statErr := os.Lstat(candidateWork); os.IsNotExist(statErr) {
			if mkErr := os.Mkdir(candidateWork, 0o700); mkErr == nil {
				workDir = candidateWork
				lockPath = candidateLock
				lockFile = lf
				break
			}
		}
		unlockAndCloseFile(lf)
		_ = removeFileWithRetry(candidateLock, 2)
	}
	if lockFile == nil || workDir == "" {
		return nil, fmt.Errorf("create locked work dir under %s", tmpBaseDir)
	}
	markPDFDirActive(workDir)
	defer func() {
		_ = removeAllWithRetry(workDir, 6)
		unlockAndCloseFile(lockFile)
		_ = removeFileWithRetry(lockPath, 6)
		unmarkPDFDirActive(workDir)
	}()

	htmlPath := filepath.Join(workDir, "doc.html")
	fullHTML := SanitizeHTMLForPDF(req.BodyHTML, req.Title)
	if err := os.WriteFile(htmlPath, []byte(fullHTML), 0o600); err != nil {
		return nil, fmt.Errorf("write sanitized html: %w", err)
	}

	absHTML, err := filepath.Abs(htmlPath)
	if err != nil {
		return nil, err
	}
	slashHTML := filepath.ToSlash(absHTML)
	if !strings.HasPrefix(slashHTML, "/") {
		slashHTML = "/" + slashHTML
	}
	fileURL := "file://" + slashHTML

	var lastErr error
	for attempt := 1; attempt <= 2; attempt++ {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: %v", ErrPDFRenderFailed, ctx.Err())
		}
		pdfBytes, rerr := renderPDFOnce(ctx, validBrowser, workDir, attempt, fileURL)
		if rerr == nil {
			return pdfBytes, nil
		}
		lastErr = rerr
		if attempt == 1 && ctx.Err() == nil {
			select {
			case <-time.After(150 * time.Millisecond):
			case <-ctx.Done():
				return nil, fmt.Errorf("%w: %v", ErrPDFRenderFailed, ctx.Err())
			}
		}
	}
	return nil, lastErr
}
