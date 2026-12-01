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
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const PDFRenderTimeout = 15 * time.Second

var (
	ErrPDFRenderFailed = errors.New("ERR_EXPORT_PDF_FAILED: 헤드리스 PDF 생성에 실패했습니다")

	reDangerScript   = regexp.MustCompile(`(?is)<\s*script\b[^>]*>.*?<\s*/\s*script\s*>`)
	reDangerStyleTag = regexp.MustCompile(`(?is)<\s*style\b[^>]*>.*?<\s*/\s*style\s*>`)
	reDangerEmbedTag = regexp.MustCompile(`(?is)<\s*/?\s*(?:iframe|object|embed|form|base|link|meta|script|style|foreignObject)\b[^>]*>`)
	reInlineEvent    = regexp.MustCompile(`(?is)(?:[\s/])+on[a-z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	reDangerURI      = regexp.MustCompile(`(?is)(?:href|src|xlink:href)\s*=\s*(?:"\s*(?:javascript|vbscript|data:text/html)[^"]*"|'\s*(?:javascript|vbscript|data:text/html)[^']*'|\s*(?:javascript|vbscript|data:text/html)[^\s>]*)`)
)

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

	return `<!doctype html>
<html lang="ko">
<head>
<meta charset="utf-8" />
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:;" />
<title>` + html.EscapeString(docTitle) + `</title>
<style>
  @page { size: A4; margin: 16mm; }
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
  }
  .export-doc-title {
    margin: 0 0 12px;
    padding-bottom: 6px;
    border-bottom: 1px solid #D8DDE3;
    font-size: 17px;
    font-weight: 700;
    color: #111315;
  }
  h1, h2, h3, h4, pre, table, .md-visual-block, img { break-inside: avoid; page-break-inside: avoid; }
  h1 { font-size: 16px; border-bottom: 1px solid #D8DDE3; padding-bottom: 4px; margin: 14px 0 6px; }
  h2 { font-size: 14.5px; margin: 12px 0 6px; }
  h3 { font-size: 13.5px; margin: 10px 0 4px; }
  h4 { font-size: 13px; color: #57606A; margin: 8px 0 4px; }
  p { margin: 0 0 8px; }
  ul, ol { margin: 0 0 8px; padding-left: 20px; }
  li { margin: 2px 0; }
  blockquote { margin: 8px 0; padding: 6px 12px; border-left: 3px solid #0F4C81; background: #ECEFF2; color: #57606A; }
  table { border-collapse: collapse; width: 100%; margin: 8px 0; font-size: 12px; }
  th, td { border: 1px solid #D8DDE3; padding: 6px 8px; text-align: left; }
  th { background: #F1F3F5; font-weight: 600; }
  pre { background: #F6F7F8; border: 1px solid #D8DDE3; padding: 8px 10px; font-family: Consolas, "Courier New", monospace; font-size: 11.5px; line-height: 1.45; white-space: pre-wrap; margin: 8px 0; }
  code { font-family: Consolas, "Courier New", monospace; font-size: 11.5px; }
  img { display: block; max-width: 100%; height: auto; margin: 8px 0; }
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
	_, _ = rand.Read(rnd[:])
	workDir, err := os.MkdirTemp(tmpBaseDir, "pdf-"+hex.EncodeToString(rnd[:])+"-")
	if err != nil {
		return nil, fmt.Errorf("create work dir: %w", err)
	}
	defer os.RemoveAll(workDir)

	htmlPath := filepath.Join(workDir, "doc.html")
	pdfPath := filepath.Join(workDir, "out.pdf")
	profileDir := filepath.Join(workDir, "profile")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return nil, fmt.Errorf("create browser profile dir: %w", err)
	}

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

	runCtx, cancel := context.WithTimeout(ctx, PDFRenderTimeout)
	defer cancel()

	args := []string{
		"--headless=new",
		"--disable-javascript",
		"--disable-gpu",
		"--disable-extensions",
		"--disable-sync",
		"--disable-background-networking",
		"--no-first-run",
		"--no-pdf-header-footer",
		"--print-to-pdf=" + pdfPath,
		"--user-data-dir=" + profileDir,
		fileURL,
	}
	cmd := exec.CommandContext(runCtx, validBrowser, args...)
	configureHiddenCmd(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 240 {
			msg = msg[:240]
		}
		return nil, fmt.Errorf("%w: %v (%s)", ErrPDFRenderFailed, err, msg)
	}

	pdfBytes, err := os.ReadFile(pdfPath)
	if err != nil {
		return nil, fmt.Errorf("%w: output pdf unreadable: %v", ErrPDFRenderFailed, err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		return nil, fmt.Errorf("%w: generated file is not a valid PDF", ErrPDFRenderFailed)
	}
	return pdfBytes, nil
}
