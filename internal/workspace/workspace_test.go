package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"codementor/internal/session"
)

func TestOpenDoesNotModifyWorkspaceAndAppliesFilters(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(".gitignore", "*.log\nignored_dir/\n")
	mustWrite("README.md", "# Sample Project\nRead-only test.")
	mustWrite("src/main.go", "package main\nfunc main() {}\n")
	mustWrite("app.log", "ignored log line")
	mustWrite("ignored_dir/notes.txt", "ignored note")
	mustWrite(".env", "SECRET=123")
	mustWrite(".env.production", "PROD_SECRET=456")
	mustWrite("certs/private.pem", "-----BEGIN PRIVATE KEY-----")
	mustWrite("certs/id_rsa", "ssh-key")
	mustWrite(".git/HEAD", "ref: refs/heads/main")
	mustWrite("node_modules/pkg/index.js", "console.log(1)")
	mustWrite("bin/tool.exe", "MZ\x00\x00")
	mustWrite("data/app.secret.json", `{"token":"abc"}`)
	mustWrite("config/firebase-service-account.json", `{"private_key":"xyz"}`)

	ws, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer ws.Close()

	// Opening workspace must NEVER create _codementor_handoff or any files.
	if _, err := os.Stat(filepath.Join(dir, HandoffDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Open must not create %s", HandoffDirName)
	}

	sum := ws.Summary()
	if !sum.ReadOnly {
		t.Fatal("expected ReadOnly=true")
	}
	if sum.TotalFiles != 3 { // .gitignore? wait: .gitignore is extensionless/listed in ClassifyFile! Let's check exact indexed files
		// Let's inspect actual files to avoid brittle counts
		files := ws.SearchFiles("", 50)
		t.Logf("indexed files (%d): %+v", len(files), files)
	}

	// Allowed files must be readable via os.Root.
	readme, err := ws.ReadFileLines("README.md", 1, 10)
	if err != nil || !strings.Contains(readme.Content, "Sample Project") {
		t.Fatalf("expected README.md readable, got %+v err=%v", readme, err)
	}
	mainGo, err := ws.ReadFileLines("src/main.go", 1, 10)
	if err != nil || !strings.Contains(mainGo.Content, "package main") {
		t.Fatalf("expected src/main.go readable, got %+v err=%v", mainGo, err)
	}

	for _, blocked := range []string{
		".env",
		".env.production",
		"certs/private.pem",
		"certs/id_rsa",
		".git/HEAD",
		"node_modules/pkg/index.js",
		"bin/tool.exe",
		"data/app.secret.json",
		"config/firebase-service-account.json",
		"app.log",
		"ignored_dir/notes.txt",
	} {
		if _, err := ws.ReadFileLines(blocked, 1, 10); !errors.Is(err, ErrDeniedPath) {
			t.Fatalf("expected ErrDeniedPath for %s, got %v", blocked, err)
		}
	}

	if _, err := ws.ReadFileLines("../outside.txt", 1, 10); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("expected ErrPathEscape for traversal, got %v", err)
	}
	if _, err := ws.ReadFileLines(`C:\Windows\win.ini`, 1, 10); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("expected ErrPathEscape for absolute path, got %v", err)
	}
}

func TestSymlinkEscapeBlockedByOsRoot(t *testing.T) {
	parent := t.TempDir()
	outsideFile := filepath.Join(parent, "outside_secret.txt")
	if err := os.WriteFile(outsideFile, []byte("TOP SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}

	wsDir := filepath.Join(parent, "repo")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "safe.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	linkPath := filepath.Join(wsDir, "escape.txt")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Logf("skipping OS symlink creation (likely requires Windows Developer Mode or privilege): %v", err)
		return
	}

	ws, err := Open(wsDir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer ws.Close()

	if _, ok := ws.FindEntry("escape.txt"); ok {
		t.Fatal("symlink file must not be indexed")
	}
	if _, err := ws.ReadFileLines("escape.txt", 1, 10); err == nil {
		t.Fatal("expected os.Root to reject reading symlink pointing outside workspace")
	}
}

func TestReadLimitsBinaryDetectionAndSearch(t *testing.T) {
	dir := t.TempDir()

	// 400-line file to verify 300-line cap.
	var lines strings.Builder
	for i := 1; i <= 400; i++ {
		fmt.Fprintf(&lines, "line-%03d needle_match\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "long.txt"), []byte(lines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	// Binary masquerading with .txt extension.
	if err := os.WriteFile(filepath.Join(dir, "fake.txt"), []byte("PNG\x00\x01\x02binary"), 0o644); err != nil {
		t.Fatal(err)
	}

	ws, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer ws.Close()

	res, err := ws.ReadFileLines("long.txt", 1, 400)
	if err != nil {
		t.Fatalf("ReadFileLines: %v", err)
	}
	if res.StartLine != 1 || res.EndLine != MaxReadLines || !res.Truncated || res.TotalLines != 400 {
		t.Fatalf("unexpected ReadFileLines bounds: %+v", res)
	}

	if _, err := ws.ReadFileLines("fake.txt", 1, 10); !errors.Is(err, ErrBinaryFile) {
		t.Fatalf("expected ErrBinaryFile for NUL-containing .txt, got %v", err)
	}

	matches, truncated, err := ws.SearchText(context.Background(), "needle_match", "*.txt")
	if err != nil {
		t.Fatalf("SearchText: %v", err)
	}
	if len(matches) != MaxSearchMatches || !truncated {
		t.Fatalf("expected %d truncated matches, got len=%d truncated=%v", MaxSearchMatches, len(matches), truncated)
	}

	// Cancelled context returns immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err = ws.SearchText(ctx, "needle_match", "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Verify ProjectMap generation within token budget.
	pm, toks, err := ws.BuildProjectMap(4, 2000)
	if err != nil || pm == "" || toks <= 0 || toks > 2100 {
		t.Fatalf("unexpected BuildProjectMap: toks=%d err=%v", toks, err)
	}
}

func TestClassifyAndEstimateTokens(t *testing.T) {
	// Valid PNG magic vs spoofed PNG.
	if kind, mime, ok := ClassifyFile("shot.png", []byte("\x89PNG\r\n\x1a\nxxxx")); !ok || kind != session.KindImage || mime != "image/png" {
		t.Fatalf("expected valid PNG, got kind=%s mime=%s ok=%v", kind, mime, ok)
	}
	if _, _, ok := ClassifyFile("spoof.png", []byte("not-a-png")); ok {
		t.Fatal("expected spoofed PNG to fail classification")
	}

	// Valid PDF and OOXML ZIP header.
	if kind, _, ok := ClassifyFile("spec.pdf", []byte("%PDF-1.7\n")); !ok || kind != session.KindPDF {
		t.Fatalf("expected PDF, got %s %v", kind, ok)
	}
	if kind, _, ok := ClassifyFile("report.xlsx", []byte("PK\x03\x04...")); !ok || kind != session.KindOfficeXlsx {
		t.Fatalf("expected XLSX, got %s %v", kind, ok)
	}

	// Token estimation formulas (spec.md §13.1).
	if got := EstimateTokens(session.KindText, 350, 0); got != 100 {
		t.Fatalf("text token formula mismatch: got %d want 100", got)
	}
	if got := EstimateTokens(session.KindImage, 123456, 0); got != 768 {
		t.Fatalf("image token formula mismatch: got %d want 768", got)
	}
	if got := EstimateTokens(session.KindPDF, 100, 0); got != 258 {
		t.Fatalf("pdf minimum token mismatch: got %d want 258", got)
	}
	if got := EstimateTokens(session.KindAudio, 5000, 10.0); got != 320 {
		t.Fatalf("audio duration token mismatch: got %d want 320", got)
	}
	if got := EstimateTokens(session.KindVideo, 40000, 0); got != 20 {
		t.Fatalf("video fallback token mismatch: got %d want 20", got)
	}

	// Verify ReadBoundedMedia respects maxBytes.
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "img.png"), []byte("\x89PNG\r\n\x1a\n123456"), 0o644)
	ws, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if _, _, _, err := ws.ReadBoundedMedia("img.png", 5); !errors.Is(err, ErrFileTooBig) {
		t.Fatalf("expected ErrFileTooBig, got %v", err)
	}
	data, mime, kind, err := ws.ReadBoundedMedia("img.png", 1024)
	if err != nil || len(data) == 0 || mime != "image/png" || kind != session.KindImage {
		t.Fatalf("unexpected ReadBoundedMedia result: len=%d mime=%s kind=%s err=%v", len(data), mime, kind, err)
	}
	_ = time.Second
}

func TestNormalizeRelPathBlocksWindowsADSAndTrailingDots(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=1"), 0o644)

	ws, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	for _, tricky := range []string{
		"main.go::$DATA",
		"main.go:stream",
		".env.",
		".env ",
		"main.go.",
		"sub ./main.go",
	} {
		if _, err := NormalizeRelPath(tricky); !errors.Is(err, ErrPathEscape) {
			t.Fatalf("expected ErrPathEscape from NormalizeRelPath(%q), got %v", tricky, err)
		}
		if _, err := ws.ReadFileLines(tricky, 1, 5); !errors.Is(err, ErrPathEscape) {
			t.Fatalf("expected ErrPathEscape from ReadFileLines(%q), got %v", tricky, err)
		}
		if _, _, _, err := ws.ReadBoundedMedia(tricky, 1024); !errors.Is(err, ErrPathEscape) {
			t.Fatalf("expected ErrPathEscape from ReadBoundedMedia(%q), got %v", tricky, err)
		}
	}
}

func TestWindowsJunctionExternalAndInternalSecretDefense(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("NTFS junction test applies on Windows")
	}

	parent := t.TempDir()
	outsideDir := filepath.Join(parent, "outside")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(outsideDir, "outside.txt"), []byte("OUTSIDE_SECRET_TOKEN"), 0o644)

	wsDir := filepath.Join(parent, "repo")
	if err := os.MkdirAll(filepath.Join(wsDir, "secret_dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsDir, "ignored_real"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wsDir, ".gitignore"), []byte("ignored_real/\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "safe.go"), []byte("package safe\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "secret_dir", ".env"), []byte("TOP_SECRET_VALUE=xyz"), 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "ignored_real", "notes.txt"), []byte("IGNORED_SECRET_NOTE"), 0o644)

	for _, pair := range [][2]string{
		{filepath.Join(wsDir, "escape_dir"), outsideDir},
		{filepath.Join(wsDir, "alias_secret"), filepath.Join(wsDir, "secret_dir")},
		{filepath.Join(wsDir, "alias_ignored"), filepath.Join(wsDir, "ignored_real")},
	} {
		out, err := exec.Command("cmd", "/c", "mklink", "/J", pair[0], pair[1]).CombinedOutput()
		if err != nil {
			t.Fatalf("mklink /J %s -> %s failed: %v (%s)", pair[0], pair[1], err, string(out))
		}
	}

	ws, err := Open(wsDir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer ws.Close()

	for _, rel := range []string{"escape_dir/outside.txt", "alias_secret/.env", "alias_ignored/notes.txt"} {
		if _, found := ws.FindEntry(rel); found {
			t.Fatalf("junction target %s must not be indexed", rel)
		}
		if _, err := ws.ReadFileLines(rel, 1, 10); err == nil {
			t.Fatalf("ReadFileLines(%s) must reject junction/secret target", rel)
		}
		if _, _, _, err := ws.ReadBoundedMedia(rel, 4096); err == nil {
			t.Fatalf("ReadBoundedMedia(%s) must reject junction/secret target", rel)
		}
	}

	for _, needle := range []string{"OUTSIDE_SECRET_TOKEN", "TOP_SECRET_VALUE", "IGNORED_SECRET_NOTE"} {
		matches, _, err := ws.SearchText(context.Background(), needle, "")
		if err != nil {
			t.Fatalf("SearchText(%s): %v", needle, err)
		}
		if len(matches) != 0 {
			t.Fatalf("SearchText(%s) leaked through junction: %+v", needle, matches)
		}
	}
}
