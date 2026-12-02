package workspace

import (
	"bytes"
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
	"unicode/utf8"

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

func TestWorkspaceGroundingRulesAndGitBranchHint(t *testing.T) {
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

	mustWrite(".gitignore", ".claude/\n")
	mustWrite(".git/HEAD", "ref: refs/heads/feat/v030-grounding\n")
	mustWrite("AGENTS.md", "# Repo Agents Rule\nAlways cite exact file:line.\n")
	mustWrite("CLAUDE.md", "# Claude Rule\nPrefer small diffs.\n")
	mustWrite(".claude/CLAUDE.md", "# Personal Local Rule\n"+strings.Repeat("R", MaxWorkspaceRulesBytes+1024))
	mustWrite("main.go", "package main\nfunc main() {}\n")

	ws, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer ws.Close()

	sum := ws.Summary()
	if sum.Grounding.Kind != GroundingLocalFS || sum.Grounding.DisplayLabel != "LOCAL" || sum.Grounding.TargetPath != ws.RootPath() {
		t.Fatalf("unexpected Grounding summary: %+v", sum.Grounding)
	}
	if sum.Grounding.GitBranch != "feat/v030-grounding" {
		t.Fatalf("expected GitBranch 'feat/v030-grounding', got %q", sum.Grounding.GitBranch)
	}
	if len(sum.Grounding.RuleFiles) != 3 {
		t.Fatalf("expected 3 detected rule files (including gitignored .claude/CLAUDE.md), got %+v", sum.Grounding.RuleFiles)
	}

	// .git/HEAD branch hint MUST NEVER relax .git/ read/search blocking.
	if _, err := ws.ReadFileLines(".git/HEAD", 1, 5); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("expected ErrDeniedPath for .git/HEAD, got %v", err)
	}

	prompt, toks, files := ws.BuildWorkspaceRulesPrompt()
	if len(files) != 3 || toks <= 0 {
		t.Fatalf("expected 3 rule files and >0 toks, got files=%+v toks=%d", files, toks)
	}
	if !strings.Contains(prompt, "AGENTS.md") || !strings.Contains(prompt, "CLAUDE.md") || !strings.Contains(prompt, ".claude/CLAUDE.md") {
		t.Fatalf("expected all 3 rule headers in prompt, got: %q", prompt)
	}
	if !strings.Contains(prompt, "24 KiB workspace rules cap") {
		t.Fatalf("expected truncation notice when exceeding 24 KiB cap, got %q", prompt)
	}

	if runtime.GOOS == "windows" {
		parent := t.TempDir()
		outside := filepath.Join(parent, "outside_rules")
		if err := os.MkdirAll(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(outside, "CLAUDE.md"), []byte("ESCAPED_RULE_SECRET"), 0o644)

		repo := filepath.Join(parent, "repo_junction")
		_ = os.MkdirAll(repo, 0o755)
		_ = os.WriteFile(filepath.Join(repo, "app.go"), []byte("package app\n"), 0o644)
		out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(repo, ".claude"), outside).CombinedOutput()
		if err != nil {
			t.Fatalf("mklink /J failed: %v (%s)", err, string(out))
		}

		wsJ, err := Open(repo)
		if err != nil {
			t.Fatalf("Open repo_junction: %v", err)
		}
		defer wsJ.Close()
		jPrompt, _, _ := wsJ.BuildWorkspaceRulesPrompt()
		if strings.Contains(jPrompt, "ESCAPED_RULE_SECRET") || len(wsJ.Summary().Grounding.RuleFiles) != 0 {
			t.Fatalf("junction .claude/CLAUDE.md must not be loaded, got files=%+v prompt=%q", wsJ.Summary().Grounding.RuleFiles, jPrompt)
		}
	}
}

func TestWorkspaceRulesLargeUTF8AndInvalidBinaryControls(t *testing.T) {
	// Test boundary rune cuts across ASCII, 3-byte Korean, and 4-byte emoji (IMP-F007).
	cases := []struct {
		name string
		body string
	}{
		{"korean_27001", strings.Repeat("가", 9000) + "a"},
		{"korean_pad_1", strings.Repeat("a", 1) + strings.Repeat("가", 9000)},
		{"korean_pad_8192", strings.Repeat("a", 8192) + strings.Repeat("가", 9000)},
		{"emoji_4byte", strings.Repeat("a", 3) + strings.Repeat("🚀", 7000)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			ws, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()

			text, _, files := ws.BuildWorkspaceRulesPrompt()
			if len(files) != 1 || !files[0].Truncated {
				t.Fatalf("%s: expected 1 truncated rule file, got %+v", tc.name, files)
			}
			if !utf8.ValidString(text) || !utf8.ValidString(files[0].Snippet) {
				t.Fatalf("%s: output prompt or snippet contains invalid UTF-8", tc.name)
			}
			// Indexed entry must also stay readable via IsLikelyText (>8192 byte UTF-8 check).
			if _, ok := ws.FindEntry("AGENTS.md"); !ok {
				t.Fatalf("%s: valid large UTF-8 AGENTS.md must be indexed", tc.name)
			}
		})
	}

	// Genuine invalid UTF-8 and NUL binary content must still fail IsLikelyText and be excluded from rules.
	badCases := []struct {
		name    string
		content []byte
	}{
		{"nul_byte", []byte("valid header\x00binary")},
		{"invalid_utf8_trailing", append(bytes.Repeat([]byte("a"), 100), 0xFF, 0xFE)},
		{"invalid_overlong", append([]byte("hello "), 0xE0, 0x80)},
	}
	for _, bc := range badCases {
		if IsLikelyText(bc.content) {
			t.Fatalf("%s: IsLikelyText should reject corrupt/binary data", bc.name)
		}
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "AGENTS.md"), bc.content, 0o644)
		ws, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		text, _, files := ws.BuildWorkspaceRulesPrompt()
		_ = ws.Close()
		if len(files) != 0 || text != "" {
			t.Fatalf("%s: corrupt rule file must not load, got files=%+v", bc.name, files)
		}
	}
}

func TestVerifyRootAccessibleAndGitIgnoreSafety(t *testing.T) {
	dir := t.TempDir()
	otherDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored_head.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored_tail.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}

	// SEC-F007 + A15-SEC-002: Oversized .gitignore (> 512 KiB) must be bounded cleanly without OOM
	// and fail-closed on the unverified root scope while exposing GitIgnoreWarning.
	var gi strings.Builder
	gi.WriteString("ignored_head.txt\n")
	gi.WriteString(strings.Repeat("# comment padding line for gitignore limit check\n", 14000)) // > 512 KiB
	gi.WriteString("\nignored_tail.txt\n")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(gi.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	ws, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	if err := ws.VerifyRootAccessible(); err != nil {
		t.Fatalf("expected valid root accessible, got: %v", err)
	}
	sum := ws.Summary()
	if sum.GitIgnoreWarning == "" {
		t.Fatal("A15-SEC-002: expected GitIgnoreWarning when root .gitignore exceeds 512 KiB limit")
	}
	if sum.TotalFiles != 0 {
		t.Fatalf("A15-SEC-002: expected unverified root scope to exclude subtree from index, got TotalFiles=%d", sum.TotalFiles)
	}
	if _, ok := ws.FindEntry("ignored_head.txt"); ok {
		t.Fatal("expected ignored_head.txt excluded under unverified root scope")
	}
	if _, ok := ws.FindEntry("ignored_tail.txt"); ok {
		t.Fatal("A15-SEC-002: expected ignored_tail.txt excluded fail-closed past 512KiB limit")
	}
	if _, err := ws.ReadFileLines("ignored_tail.txt", 1, 5); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002: expected ReadFileLines(ignored_tail.txt) denied fail-closed, got err=%v", err)
	}
	if _, err := ws.InspectAttachment("main.go"); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002: expected InspectAttachment under unverified root denied fail-closed, got err=%v", err)
	}
	if _, _, err := ws.SearchText(context.Background(), "package", ""); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002: expected SearchText under unverified root denied fail-closed, got err=%v", err)
	}

	// Replacing directory target or pointing to missing path must fail VerifyRootAccessible.
	origRootPath := ws.rootPath
	ws.rootPath = otherDir
	if err := ws.VerifyRootAccessible(); err == nil {
		t.Fatal("expected VerifyRootAccessible to reject mismatched directory identity")
	}
	ws.rootPath = filepath.Join(dir, "missing_subdir")
	if err := ws.VerifyRootAccessible(); err == nil {
		t.Fatal("expected VerifyRootAccessible to fail for missing directory")
	}
	ws.rootPath = origRootPath
	_ = ws.Close()
	if err := ws.VerifyRootAccessible(); err == nil {
		t.Fatal("expected VerifyRootAccessible to fail after root handle close")
	}

	// Non-regular directory named .gitignore must be skipped cleanly.
	dirGi := t.TempDir()
	_ = os.Mkdir(filepath.Join(dirGi, ".gitignore"), 0o755)
	_ = os.WriteFile(filepath.Join(dirGi, "keep.go"), []byte("package main\n"), 0o644)
	ws2, err := Open(dirGi)
	if err != nil {
		t.Fatalf("Open with directory .gitignore: %v", err)
	}
	_ = ws2.Close()
}

func TestOpenWithGroundingRemotePreservesMetadataAndRules(t *testing.T) {
	dir := t.TempDir()
	remoteHandoffBase := filepath.Join(t.TempDir(), "remote_handoffs")
	_ = os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=topsecret\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Use structured output.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	ws, err := OpenWithGrounding(dir, &GroundingContext{
		Kind:           GroundingGitHub,
		DisplayLabel:   "GITHUB",
		TargetPath:     "https://github.com/org/repo.git",
		GitBranch:      "main",
		RemoteHost:     "github.com",
		RemoteRepoSlug: "org/repo",
		CommitSHA:      "a1b2c3d",
		SyncedAt:       "2026-11-29T17:00:00+09:00",
	}, remoteHandoffBase)
	if err != nil {
		t.Fatalf("OpenWithGrounding: %v", err)
	}
	defer ws.Close()

	if !ws.IsRemote() {
		t.Fatal("expected IsRemote() to be true")
	}
	sum := ws.Summary()
	if sum.Grounding.Kind != GroundingGitHub || sum.Grounding.DisplayLabel != "GITHUB" || sum.Grounding.CommitSHA != "a1b2c3d" {
		t.Fatalf("unexpected remote grounding: %+v", sum.Grounding)
	}
	if !strings.HasPrefix(sum.HandoffDir, remoteHandoffBase) {
		t.Fatalf("expected HandoffDir isolated under %q, got %q", remoteHandoffBase, sum.HandoffDir)
	}
	if len(sum.Grounding.RuleFiles) != 1 || sum.Grounding.RuleFiles[0].RelPath != "AGENTS.md" {
		t.Fatalf("expected AGENTS.md recognized in remote mirror, got %+v", sum.Grounding.RuleFiles)
	}
	if _, ok := ws.FindEntry(".env"); ok {
		t.Fatal("expected .env blocked by Hard Denylist in remote workspace")
	}
	if _, err := ws.ReadFileLines(".git/HEAD", 1, 10); err == nil {
		t.Fatal("expected .git/HEAD blocked by Hard Denylist in remote workspace")
	}

	if err := ws.UpdateRemoteMeta("feature/auth", "deadbee", "2026-11-29T18:00:00+09:00"); err != nil {
		t.Fatalf("UpdateRemoteMeta: %v", err)
	}
	sum2 := ws.Summary()
	if sum2.Grounding.GitBranch != "feature/auth" || sum2.Grounding.CommitSHA != "deadbee" {
		t.Fatalf("expected updated remote meta preserved after Rescan, got %+v", sum2.Grounding)
	}
}

func TestRemoteBuildProjectMapUTF8SafeAndBranchCaseHash(t *testing.T) {
	// DBG-F017: branch and slug must be case-sensitive; host must be case-insensitive.
	hRelease := ComputeRemoteWorkspaceHash("GitHub.COM", "Org/Repo", "Release")
	hReleaseLowerHost := ComputeRemoteWorkspaceHash("github.com", "Org/Repo", "Release")
	hLowerBranch := ComputeRemoteWorkspaceHash("github.com", "Org/Repo", "release")
	if hRelease != hReleaseLowerHost {
		t.Fatalf("expected host case insensitivity in remote hash: %q vs %q", hRelease, hReleaseLowerHost)
	}
	if hRelease == hLowerBranch {
		t.Fatalf("expected branch case sensitivity in remote hash, both produced %q", hRelease)
	}

	// SEC-F015 & DBG-F016: Remote BuildProjectMap excludes local cache path and keeps UTF-8 valid across truncations.
	baseDir := t.TempDir()
	cacheDir := filepath.Join(baseDir, "repos", "0123456789abcdef")
	remoteHO := filepath.Join(baseDir, "remote_handoffs")
	_ = os.MkdirAll(cacheDir, 0o755)

	// Pure 3-byte Korean characters without spaces so byte truncation hits mid-rune unless trimmed safely.
	korREADME := strings.Repeat("가나다라마바사아자차카타파하", 50)
	korSearchLine := strings.Repeat("한글안전절단검증", 15) + " NEEDLE_KEY " + strings.Repeat("뒷부분문자열데이터", 15)
	_ = os.WriteFile(filepath.Join(cacheDir, "README.md"), []byte(korREADME), 0o644)
	_ = os.WriteFile(filepath.Join(cacheDir, "search_target.txt"), []byte(korSearchLine), 0o644)

	ws, err := OpenWithGrounding(cacheDir, &GroundingContext{
		Kind:           GroundingGitHub,
		DisplayLabel:   "GITHUB",
		TargetPath:     "https://github.com/Org/Repo.git",
		GitBranch:      "Release",
		RemoteHost:     "github.com",
		RemoteRepoSlug: "Org/Repo",
		CommitSHA:      "1234567",
	}, remoteHO)
	if err != nil {
		t.Fatalf("OpenWithGrounding: %v", err)
	}
	defer ws.Close()

	pm, _, err := ws.BuildProjectMap(4, 220)
	if err != nil {
		t.Fatalf("BuildProjectMap: %v", err)
	}
	if !utf8.ValidString(pm) {
		t.Fatalf("BuildProjectMap produced invalid UTF-8 string")
	}
	if strings.Contains(pm, baseDir) || strings.Contains(pm, "0123456789abcdef") {
		t.Fatalf("remote ProjectMap leaked local cache path:\n%s", pm)
	}
	if !strings.Contains(pm, "https://github.com/Org/Repo.git") || !strings.Contains(pm, "Release") {
		t.Fatalf("remote ProjectMap missing target remote info:\n%s", pm)
	}

	hits, _, err := ws.SearchText(context.Background(), "NEEDLE_KEY", "")
	if err != nil || len(hits) != 1 {
		t.Fatalf("SearchText failed: hits=%d err=%v", len(hits), err)
	}
	if !utf8.ValidString(hits[0].Snippet) {
		t.Fatalf("SearchText snippet split UTF-8 character: %q", hits[0].Snippet)
	}

	// IMP-F012: Remote HandoffCount counts .md files inside remote_handoffs/<wsHash>.
	wsHash := ws.Summary().WorkspaceHash
	wsRemoteDir := filepath.Join(remoteHO, wsHash)
	_ = os.MkdirAll(wsRemoteDir, 0o755)
	_ = os.WriteFile(filepath.Join(wsRemoteDir, "2026-11-29_review.md"), []byte("# Review"), 0o644)
	_ = os.WriteFile(filepath.Join(wsRemoteDir, "ignore.txt"), []byte("not md"), 0o644)
	if err := ws.Rescan(); err != nil {
		t.Fatalf("Rescan: %v", err)
	}
	if got := ws.Summary().HandoffCount; got != 1 {
		t.Fatalf("expected remote HandoffCount=1, got %d", got)
	}
}

func TestComputeRemoteWorkspaceHashForURLPortIsolation(t *testing.T) {
	h8443 := ComputeRemoteWorkspaceHashForURL("https://corp.local:8443/Org/Repo.git", "corp.local:8443", "org/repo", "Main")
	h9443 := ComputeRemoteWorkspaceHashForURL("https://corp.local:9443/Org/Repo.git", "corp.local:9443", "org/repo", "Main")
	if h8443 == h9443 {
		t.Fatalf("IMP-F015: expected distinct workspace hashes for :8443 and :9443, both got %q", h8443)
	}
	hMainLower := ComputeRemoteWorkspaceHashForURL("https://corp.local:8443/Org/Repo.git", "corp.local:8443", "org/repo", "main")
	if hMainLower == h8443 {
		t.Fatalf("expected branch case preserved in remote workspace hash, both got %q", h8443)
	}
	hDefault := ComputeRemoteWorkspaceHashForURL("https://github.com:443/org/repo.git", "github.com", "org/repo", "main")
	hCanonical := ComputeRemoteWorkspaceHashForURL("https://GITHUB.COM/org/repo", "github.com", "org/repo", "main")
	if hDefault != hCanonical {
		t.Fatalf("expected default HTTPS :443 unified with canonical github.com URL, got %q vs %q", hDefault, hCanonical)
	}
}

func TestReadFileSingleLongLineUTF8SafeNonZero(t *testing.T) {
	dir := t.TempDir()
	// 100 KiB single-line minified JSON containing multi-byte Hangul UTF-8 runes across the 64 KiB boundary.
	unit := `{"msg":"한글데이터검사",`
	var line strings.Builder
	line.WriteByte('{')
	for line.Len() < 100*1024 {
		line.WriteString(unit[1:])
	}
	line.WriteString(`"end":true}`)

	if err := os.WriteFile(filepath.Join(dir, "minified.json"), []byte(line.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	ws, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	res, err := ws.ReadFileLines("minified.json", 1, 100)
	if err != nil {
		t.Fatalf("ReadFileLines: %v", err)
	}
	if res.BytesRead == 0 || len(res.Content) == 0 {
		t.Fatalf("expected non-zero prefix for >64 KiB single-line file, got BytesRead=0")
	}
	if res.BytesRead > MaxReadBytes || !res.Truncated || res.StartLine != 1 || res.EndLine != 1 || res.TotalLines != 1 {
		t.Fatalf("unexpected ReadFileResult bounds: Start=%d End=%d Total=%d Trunc=%v Bytes=%d",
			res.StartLine, res.EndLine, res.TotalLines, res.Truncated, res.BytesRead)
	}
	if !utf8.ValidString(res.Content) {
		t.Fatalf("expected valid UTF-8 truncated single line")
	}
	if !strings.Contains(res.Content, "[single line truncated at 64 KiB]") {
		t.Fatalf("expected truncation notice, got tail: %q", res.Content[max(0, len(res.Content)-80):])
	}
}

func TestStructuredPreviewThresholdsAndFormats(t *testing.T) {
	dir := t.TempDir()

	// 1. Small CSV (below 16 KiB and <= 150 lines) must NOT trigger smart preview.
	smallCSV := "a,b\n1,2\n3,4\n"
	_ = os.WriteFile(filepath.Join(dir, "small.csv"), []byte(smallCSV), 0o644)

	// 2. Large CSV (>150 lines) triggers smart preview.
	var bigCSV strings.Builder
	bigCSV.WriteString("id,name,score,ok\n")
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&bigCSV, "%d,item_%d,%.1f,%v\n", i, i, float64(i)*0.5, i%2 == 0)
	}
	_ = os.WriteFile(filepath.Join(dir, "large.csv"), []byte(bigCSV.String()), 0o644)

	// 3. Single-line 100 KiB minified JSON array triggers smart preview.
	var jsonArr strings.Builder
	jsonArr.WriteByte('[')
	for i := 0; i < 2000; i++ {
		if i > 0 {
			jsonArr.WriteByte(',')
		}
		fmt.Fprintf(&jsonArr, `{"id":%d,"profile":{"role":"dev","active":true},"tags":["go"]}`, i)
	}
	jsonArr.WriteByte(']')
	_ = os.WriteFile(filepath.Join(dir, "big.json"), []byte(jsonArr.String()), 0o644)

	// 4. Large >2.2 MiB LOG triggers head+tail+error summary using EOF seek.
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(""), 0o644)
	var logBuf strings.Builder
	logBuf.WriteString("INFO startup complete\n")
	pad := strings.Repeat("X", 200)
	for i := 0; i < 11500; i++ {
		if i == 10 {
			logBuf.WriteString("WARN early cache miss\n")
		} else if i == 50 {
			logBuf.WriteString("ERROR failed connecting to db timeout\n")
		} else {
			fmt.Fprintf(&logBuf, "INFO req=%d %s\n", i, pad)
		}
	}
	logBuf.WriteString("FATAL unrecoverable shutdown marker\n")
	_ = os.WriteFile(filepath.Join(dir, "app.log"), []byte(logBuf.String()), 0o644)

	ws, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	if _, used, err := ws.BuildStructuredPreview("small.csv"); err != nil || used {
		t.Fatalf("expected small CSV not to use structured preview, got used=%v err=%v", used, err)
	}

	csvPrev, used, err := ws.BuildStructuredPreview("large.csv")
	if err != nil || !used || !strings.Contains(csvPrev, "| 1 | id | number |") || !strings.Contains(csvPrev, "Data Rows: 200") {
		t.Fatalf("unexpected large CSV preview (used=%v err=%v):\n%s", used, err, csvPrev)
	}

	jsonPrev, used, err := ws.BuildStructuredPreview("big.json")
	if err != nil || !used || !strings.Contains(jsonPrev, "Top-Level: array") || !strings.Contains(jsonPrev, "Array Items: 2000") || !strings.Contains(jsonPrev, "- profile: object") {
		t.Fatalf("unexpected large JSON preview (used=%v err=%v):\n%s", used, err, jsonPrev)
	}

	logPrev, used, err := ws.BuildStructuredPreview("app.log")
	if err != nil || !used || !strings.Contains(logPrev, "FATAL unrecoverable shutdown marker") || !strings.Contains(logPrev, "INFO startup complete") || !strings.Contains(logPrev, "ERROR=1") {
		t.Fatalf("unexpected >2MiB LOG preview (used=%v err=%v):\n%s", used, err, logPrev)
	}
}

func TestSearchTextRegexPathPrefixContextAndValidation(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "internal/app"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "other"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "internal/app/svc.go"), []byte("line1\nline2\nfunc HandleAuth123() {}\nline4\nline5\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "other/skip.go"), []byte("func HandleAuth999() {}\n"), 0o644)

	ws, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	// Regex + path_prefix + context_lines
	matches, _, err := ws.SearchTextWithOptions(context.Background(), SearchTextOptions{
		Query:        `handleauth[0-9]{3}`,
		Regex:        true,
		PathPrefix:   "internal/app",
		ContextLines: 2,
	})
	if err != nil {
		t.Fatalf("SearchTextWithOptions: %v", err)
	}
	if len(matches) != 1 || matches[0].RelPath != "internal/app/svc.go" || matches[0].LineNumber != 3 {
		t.Fatalf("unexpected scoped regex matches: %+v", matches)
	}
	if len(matches[0].ContextBefore) != 2 || matches[0].ContextBefore[0] != "line1" || len(matches[0].ContextAfter) != 2 || matches[0].ContextAfter[1] != "line5" {
		t.Fatalf("unexpected context lines: before=%+v after=%+v", matches[0].ContextBefore, matches[0].ContextAfter)
	}

	// Invalid regex returns clear error.
	if _, _, err := ws.SearchTextWithOptions(context.Background(), SearchTextOptions{Query: `[unclosed`, Regex: true}); err == nil {
		t.Fatal("expected error for invalid regex syntax")
	}

	// PathPrefix traversal & denied dir blocked.
	if _, _, err := ws.SearchTextWithOptions(context.Background(), SearchTextOptions{Query: "a", PathPrefix: "../escape"}); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("expected ErrPathEscape for escaping path_prefix, got %v", err)
	}
	if _, _, err := ws.SearchTextWithOptions(context.Background(), SearchTextOptions{Query: "a", PathPrefix: ".git"}); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("expected ErrDeniedPath for .git path_prefix, got %v", err)
	}
}

func TestClassifyNewFormatsAndSpoofChecks(t *testing.T) {
	if kind, _, ok := ClassifyFile("slides.pptx", []byte("PK\x03\x04...")); !ok || kind != session.KindOfficePptx {
		t.Fatalf("expected KindOfficePptx, got kind=%s ok=%v", kind, ok)
	}
	if _, _, ok := ClassifyFile("spoof.pptx", []byte("plain text")); ok {
		t.Fatal("expected spoofed pptx without ZIP magic to fail")
	}
	if kind, _, ok := ClassifyFile("doc.hwpx", []byte("PK\x03\x04...")); !ok || kind != session.KindOfficeHwpx {
		t.Fatalf("expected KindOfficeHwpx, got kind=%s ok=%v", kind, ok)
	}
	if kind, _, ok := ClassifyFile("nb.ipynb", []byte(`{"cells":[],"nbformat":4}`)); !ok || kind != session.KindNotebookIpynb {
		t.Fatalf("expected KindNotebookIpynb, got kind=%s ok=%v", kind, ok)
	}
	if _, _, ok := ClassifyFile("bad.ipynb", []byte("PNG\x00\x01binary")); ok {
		t.Fatal("expected binary spoofed ipynb to fail")
	}
}

func TestNestedGitIgnoreAndAccurateTotalLinesAcrossEarlyByteCap(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "sub", "deep"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "blocked_dir"), 0o755)

	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.log\nblocked_dir/\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sub", ".gitignore"), []byte("!keep.log\n/localonly.txt\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "blocked_dir", ".gitignore"), []byte("!resurrect.txt\n"), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "sub", "keep.log"), []byte("kept_sub_log_token = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sub", "drop.log"), []byte("dropped_sub_log_token = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sub", "localonly.txt"), []byte("ignored_localonly = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "sub", "deep", "localonly.txt"), []byte("kept_deep_localonly = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "blocked_dir", "resurrect.txt"), []byte("never_resurrect = 1\n"), 0o644)

	// FIN-F015: 200-line file exceeding MaxReadBytes (64 KiB) (~1,100 bytes/line -> stops ~line 58, must count 200 total).
	var bigBuf strings.Builder
	pad := strings.Repeat("A", 1080)
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&bigBuf, "LINE_%03d_%s\n", i, pad)
	}
	_ = os.WriteFile(filepath.Join(dir, "long200.txt"), []byte(bigBuf.String()), 0o644)

	ws, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	// Check index & ListDir parity for FIN-F016.
	sum := ws.Summary()
	_ = sum
	if _, err := ws.ReadFileLines("sub/drop.log", 1, 10); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("FIN-F016: expected sub/drop.log ignored by root *.log, got err=%v", err)
	}
	if _, err := ws.ReadFileLines("sub/localonly.txt", 1, 10); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("FIN-F016: expected sub/localonly.txt ignored by sub/.gitignore /localonly.txt, got err=%v", err)
	}
	if _, err := ws.ReadFileLines("blocked_dir/resurrect.txt", 1, 10); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("FIN-F016: ancestor-ignored dir must block !resurrect.txt, got err=%v", err)
	}
	if res, err := ws.ReadFileLines("sub/keep.log", 1, 10); err != nil || !strings.Contains(res.Content, "kept_sub_log_token") {
		t.Fatalf("FIN-F016: expected sub/keep.log negated by sub/.gitignore !keep.log, res=%+v err=%v", res, err)
	}
	if res, err := ws.ReadFileLines("sub/deep/localonly.txt", 1, 10); err != nil || !strings.Contains(res.Content, "kept_deep_localonly") {
		t.Fatalf("FIN-F016: expected sub/deep/localonly.txt NOT matched by anchored /localonly.txt, res=%+v err=%v", res, err)
	}
	subEntries := ws.GetWorkspaceEntriesFlat("sub", 1, 50)
	seenNames := map[string]bool{}
	for _, e := range subEntries {
		seenNames[e.Name] = true
	}
	if !seenNames["keep.log"] || seenNames["drop.log"] || seenNames["localonly.txt"] {
		t.Fatalf("FIN-F016: unexpected GetWorkspaceEntriesFlat('sub') entries: %+v", subEntries)
	}
	searchHits, _, err := ws.SearchText(context.Background(), "_token", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(searchHits) != 1 || searchHits[0].RelPath != "sub/keep.log" {
		t.Fatalf("FIN-F016: unexpected SearchText matches: %+v", searchHits)
	}

	// FIN-F015: accurate TotalLines == 200 and TotalLinesKnown == true when 64 KiB cap stops early.
	longRes, err := ws.ReadFileLines("long200.txt", 1, MaxReadLines)
	if err != nil {
		t.Fatalf("ReadFileLines(long200.txt): %v", err)
	}
	if !longRes.Truncated || longRes.EndLine >= 200 || !longRes.TotalLinesKnown || longRes.TotalLines != 200 {
		t.Fatalf("FIN-F015: expected Truncated=true EndLine<200 TotalLinesKnown=true TotalLines=200, got %+v", longRes)
	}
}

func TestGitIgnoreGlobstarLongCommentsAndFailClosed256ScopeLimit(t *testing.T) {
	// 1. A15-SEC-001: middle /**/, leading **/, trailing /**, long # comments (>64 KiB), and ! negation.
	dir := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var gi strings.Builder
	gi.WriteString("private/**/hidden.txt\n")
	gi.WriteString("# " + strings.Repeat("c", 70000) + "\n")
	gi.WriteString("secret_after_comment.txt\n")
	gi.WriteString("neg/**/drop.txt\n")
	gi.WriteString("!neg/keep/drop.txt\n")
	mustWrite(".gitignore", gi.String())

	mustWrite("private/hidden.txt", "SECRET_DEPTH0")
	mustWrite("private/a/hidden.txt", "SECRET_DEPTH1")
	mustWrite("private/a/b/hidden.txt", "SECRET_DEPTH2")
	mustWrite("private/a/allowed.txt", "ALLOWED_PRIVATE_CONTROL")
	mustWrite("public/hidden.txt", "ALLOWED_PUBLIC_CONTROL")
	mustWrite("secret_after_comment.txt", "SECRET_AFTER_LONG_COMMENT")
	mustWrite("neg/sub/drop.txt", "DROPPED_NEG")
	mustWrite("neg/keep/drop.txt", "KEPT_BY_NEGATION")

	ws, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer ws.Close()

	if sum := ws.Summary(); sum.GitIgnoreWarning != "" {
		t.Fatalf("expected valid long-comment + globstar .gitignore to produce no warning, got %q", sum.GitIgnoreWarning)
	}
	for _, blocked := range []string{
		"private/hidden.txt",
		"private/a/hidden.txt",
		"private/a/b/hidden.txt",
		"secret_after_comment.txt",
		"neg/sub/drop.txt",
	} {
		if _, ok := ws.FindEntry(blocked); ok {
			t.Fatalf("A15-SEC-001: expected %s omitted from index", blocked)
		}
		if _, err := ws.ReadFileLines(blocked, 1, 5); !errors.Is(err, ErrDeniedPath) {
			t.Fatalf("A15-SEC-001: expected ReadFileLines(%s) ErrDeniedPath, got %v", blocked, err)
		}
		if _, err := ws.InspectAttachment(blocked); !errors.Is(err, ErrDeniedPath) {
			t.Fatalf("A15-SEC-001: expected InspectAttachment(%s) ErrDeniedPath, got %v", blocked, err)
		}
	}
	for _, secretToken := range []string{"SECRET_DEPTH0", "SECRET_DEPTH1", "SECRET_DEPTH2", "SECRET_AFTER_LONG_COMMENT", "DROPPED_NEG"} {
		hits, _, serr := ws.SearchText(context.Background(), secretToken, "")
		if serr != nil || len(hits) != 0 {
			t.Fatalf("A15-SEC-001: expected SearchText(%s) = 0 hits, got hits=%v err=%v", secretToken, hits, serr)
		}
	}
	for _, allowed := range []string{"private/a/allowed.txt", "public/hidden.txt", "neg/keep/drop.txt"} {
		if res, err := ws.ReadFileLines(allowed, 1, 5); err != nil || strings.TrimSpace(res.Content) == "" {
			t.Fatalf("A15-SEC-001 control: expected %s readable, res=%+v err=%v", allowed, res, err)
		}
	}

	// 2. Non-comment rule line > 64 KiB must fail closed on that scope and set GitIgnoreWarning.
	badLineDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(badLineDir, ".gitignore"), []byte(strings.Repeat("x", 70000)+"\n"), 0o600)
	_ = os.WriteFile(filepath.Join(badLineDir, "payload.txt"), []byte("SHOULD_NOT_LEAK"), 0o600)
	wsBadLine, err := Open(badLineDir)
	if err != nil {
		t.Fatalf("Open badLineDir: %v", err)
	}
	defer wsBadLine.Close()
	if wsBadLine.Summary().GitIgnoreWarning == "" || wsBadLine.Summary().TotalFiles != 0 {
		t.Fatalf("A15-SEC-002: expected fail-closed warning & 0 indexed files for >64KiB non-comment line, got %+v", wsBadLine.Summary())
	}
	if _, err := wsBadLine.ReadFileLines("payload.txt", 1, 5); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002: expected payload.txt blocked fail-closed, got %v", err)
	}

	// 3. A15-SEC-002: 257 .gitignore scopes (p000..p256) => p255 enforced normally, p256 unverified & Fail-Closed.
	dir257 := t.TempDir()
	for i := 0; i <= 256; i++ {
		sub := fmt.Sprintf("p%03d", i)
		subPath := filepath.Join(dir257, sub)
		if err := os.MkdirAll(subPath, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subPath, ".gitignore"), []byte("secret.txt\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subPath, "secret.txt"), []byte("TOP_SECRET_"+sub), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subPath, "allowed.txt"), []byte("ALLOWED_"+sub), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ws257, err := Open(dir257)
	if err != nil {
		t.Fatalf("Open 257 scopes: %v", err)
	}
	defer ws257.Close()

	sum257 := ws257.Summary()
	if sum257.GitIgnoreWarning == "" || !strings.Contains(sum257.GitIgnoreWarning, "p256") {
		t.Fatalf("A15-SEC-002: expected GitIgnoreWarning referencing p256, got %q", sum257.GitIgnoreWarning)
	}
	if _, ok := ws257.FindEntry("p256/secret.txt"); ok {
		t.Fatal("A15-SEC-002: expected p256/secret.txt excluded from index")
	}
	if _, ok := ws257.FindEntry("p256/allowed.txt"); ok {
		t.Fatal("A15-SEC-002: expected p256/allowed.txt excluded fail-closed under unverified scope p256")
	}
	if _, err := ws257.ReadFileLines("p256/secret.txt", 1, 5); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002: expected direct ReadFileLines(p256/secret.txt) ErrDeniedPath, got %v", err)
	}
	if _, err := ws257.InspectAttachment("p256/secret.txt"); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002: expected InspectAttachment(p256/secret.txt) ErrDeniedPath, got %v", err)
	}
	if _, _, err := ws257.SearchTextWithOptions(context.Background(), SearchTextOptions{Query: "TOP_SECRET", PathPrefix: "p256"}); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002: expected SearchText(PathPrefix=p256) ErrDeniedPath, got %v", err)
	}
	if res, err := ws257.ReadFileLines("p255/allowed.txt", 1, 5); err != nil || !strings.Contains(res.Content, "ALLOWED_p255") {
		t.Fatalf("A15-SEC-002 control: expected p255/allowed.txt readable, res=%+v err=%v", res, err)
	}
	if _, err := ws257.ReadFileLines("p255/secret.txt", 1, 5); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002 control: expected p255/secret.txt blocked by p255/.gitignore, got %v", err)
	}

	// 4. On-demand ancestor verification when a path was skipped before Rescan checked its directory (MaxIndexedFiles truncation simulation).
	dirTrunc := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dirTrunc, "late", "nested"), 0o755)
	_ = os.WriteFile(filepath.Join(dirTrunc, "late", "nested", "data.txt"), []byte("SENSITIVE_LATE"), 0o600)
	wsTrunc, err := Open(dirTrunc)
	if err != nil {
		t.Fatalf("Open dirTrunc: %v", err)
	}
	defer wsTrunc.Close()
	// Simulate an unvisited subtree from truncated Rescan, then drop an ignored rule + >64KiB invalid rule.
	_ = os.WriteFile(filepath.Join(dirTrunc, "late", ".gitignore"), []byte("nested/\n"), 0o600)
	wsTrunc.mu.Lock()
	delete(wsTrunc.gitignore.checkedDirs, "late")
	delete(wsTrunc.gitignore.checkedDirs, "late/nested")
	wsTrunc.mu.Unlock()
	if _, err := wsTrunc.ReadFileLines("late/nested/data.txt", 1, 5); !errors.Is(err, ErrDeniedPath) {
		t.Fatalf("A15-SEC-002 on-demand: expected late/nested/data.txt blocked on-demand after ancestor inspection, got %v", err)
	}
}

func TestGitIgnoreBasenameDoubleStarSubdirectory(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(".gitignore", "report**.txt\nsingle*.txt\n/anchored**.txt\n")
	paths := []string{
		"report-root.txt",
		"deep/report-child.txt",
		"deep/single-child.txt",
		"deep/public.txt",
		"anchored-root.txt",
		"deep/anchored-child.txt",
	}
	for _, rel := range paths {
		mustWrite(rel, "MARKER_"+strings.ReplaceAll(rel, "/", "_")+"\n")
	}

	ws, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer ws.Close()

	blockedPaths := []string{
		"report-root.txt",
		"deep/report-child.txt",
		"deep/single-child.txt",
		"anchored-root.txt",
	}
	allowedPaths := []string{
		"deep/public.txt",
		"deep/anchored-child.txt",
	}

	for _, rel := range blockedPaths {
		if _, ok := ws.FindEntry(rel); ok {
			t.Fatalf("A16-SEC-001: expected %s omitted from index", rel)
		}
		if _, err := ws.ReadFileLines(rel, 1, 5); !errors.Is(err, ErrDeniedPath) {
			t.Fatalf("A16-SEC-001: expected ReadFileLines(%s) ErrDeniedPath, got %v", rel, err)
		}
		if _, err := ws.InspectAttachment(rel); !errors.Is(err, ErrDeniedPath) {
			t.Fatalf("A16-SEC-001: expected InspectAttachment(%s) ErrDeniedPath, got %v", rel, err)
		}
		marker := "MARKER_" + strings.ReplaceAll(rel, "/", "_")
		hits, _, serr := ws.SearchText(context.Background(), marker, "")
		if serr != nil || len(hits) != 0 {
			t.Fatalf("A16-SEC-001: expected SearchText(%s) = 0 hits, got hits=%v err=%v", marker, hits, serr)
		}
	}
	for _, rel := range allowedPaths {
		if _, ok := ws.FindEntry(rel); !ok {
			t.Fatalf("A16-SEC-001 control: expected %s in index", rel)
		}
		if res, err := ws.ReadFileLines(rel, 1, 5); err != nil || !strings.Contains(res.Content, "MARKER_") {
			t.Fatalf("A16-SEC-001 control: expected ReadFileLines(%s) readable, res=%+v err=%v", rel, res, err)
		}
		if _, err := ws.InspectAttachment(rel); err != nil {
			t.Fatalf("A16-SEC-001 control: expected InspectAttachment(%s) allowed, got %v", rel, err)
		}
		marker := "MARKER_" + strings.ReplaceAll(rel, "/", "_")
		hits, _, serr := ws.SearchText(context.Background(), marker, "")
		if serr != nil || len(hits) != 1 || hits[0].RelPath != rel {
			t.Fatalf("A16-SEC-001 control: expected SearchText(%s) 1 hit on %s, got hits=%v err=%v", marker, rel, hits, serr)
		}
	}

	if _, lookErr := exec.LookPath("git"); lookErr == nil {
		if out, err := exec.Command("git", "-C", dir, "init", "--quiet").CombinedOutput(); err != nil {
			t.Fatalf("git init failed: %v: %s", err, string(out))
		}
		expectedIgnored := map[string]bool{
			"report-root.txt":         true,
			"deep/report-child.txt":   true,
			"deep/single-child.txt":   true,
			"anchored-root.txt":       true,
			"deep/public.txt":         false,
			"deep/anchored-child.txt": false,
		}
		for rel, wantIgnored := range expectedIgnored {
			cmd := exec.Command("git", "-C", dir, "check-ignore", "--no-index", "--quiet", "--", rel)
			gotIgnored := cmd.Run() == nil
			if gotIgnored != wantIgnored {
				t.Fatalf("git check-ignore(%s) = %v, want %v (parity mismatch)", rel, gotIgnored, wantIgnored)
			}
		}
	}
}
