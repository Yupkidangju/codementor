package workspace

import (
	"bufio"
	"bytes"
	"io"
	"math"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"codementor/internal/session"
)

var blockedDirs = map[string]struct{}{
	".git":         {},
	"node_modules": {},
	"vendor":       {},
	"dist":         {},
	"build":        {},
	".next":        {},
	".nuxt":        {},
	"target":       {},
	"__pycache__":  {},
	".venv":        {},
	"venv":         {},
	"bin":          {},
	"obj":          {},
}

var blockedBinaryExts = map[string]struct{}{
	".exe":   {},
	".dll":   {},
	".so":    {},
	".dylib": {},
	".class": {},
	".pyc":   {},
	".o":     {},
	".a":     {},
}

var blockedSecretExts = map[string]struct{}{
	".pem":  {},
	".key":  {},
	".p12":  {},
	".pfx":  {},
	".jks":  {},
	".kdbx": {},
}

var blockedSecretExactNames = map[string]struct{}{
	".env":    {},
	".npmrc":  {},
	".pypirc": {},
	".netrc":  {},
}

// IsHardDenied reports whether relPath is permanently blocked by the security denylist.
// Spec: §10.1 (cannot be overridden by user prompt or tool requests).
func IsHardDenied(relPath string) bool {
	slashPath := strings.ReplaceAll(relPath, `\`, `/`)
	slashPath = strings.TrimPrefix(slashPath, "./")
	if slashPath == "" || slashPath == "." {
		return false
	}

	parts := strings.Split(slashPath, "/")
	for i, seg := range parts {
		if seg == "" {
			continue
		}
		lowerSeg := strings.ToLower(seg)
		if i < len(parts)-1 {
			if _, ok := blockedDirs[lowerSeg]; ok {
				return true
			}
		} else {
			if _, ok := blockedDirs[lowerSeg]; ok {
				return true
			}
		}
	}

	base := strings.ToLower(parts[len(parts)-1])
	if _, ok := blockedSecretExactNames[base]; ok {
		return true
	}
	if strings.HasPrefix(base, ".env.") ||
		strings.HasPrefix(base, "id_rsa") ||
		strings.HasPrefix(base, "id_ed25519") {
		return true
	}
	if strings.Contains(base, ".secret") {
		return true
	}
	if strings.HasSuffix(base, ".json") &&
		(strings.Contains(base, "credentials") || strings.Contains(base, "service-account")) {
		return true
	}

	ext := strings.ToLower(path.Ext(base))
	if _, ok := blockedSecretExts[ext]; ok {
		return true
	}
	if _, ok := blockedBinaryExts[ext]; ok {
		return true
	}
	return false
}

type gitignoreRule struct {
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
	hasSlash bool
}

type gitignoreScope struct {
	dirPrefix string
	rules     []gitignoreRule
}

// GitIgnoreMatcher evaluates workspace .gitignore patterns (including scoped nested
// subdirectory .gitignore files) on slash-separated relative paths.
type GitIgnoreMatcher struct {
	scopes []gitignoreScope
}

func parseGitIgnoreRules(r io.Reader) []gitignoreRule {
	if r == nil {
		return nil
	}
	scanner := bufio.NewScanner(r)
	var rules []gitignoreRule
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r\n")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		rule := gitignoreRule{}
		if strings.HasPrefix(trimmed, "!") {
			rule.negated = true
			trimmed = trimmed[1:]
		}
		if strings.HasSuffix(trimmed, "/") {
			rule.dirOnly = true
			trimmed = strings.TrimSuffix(trimmed, "/")
		}
		if strings.HasPrefix(trimmed, "/") {
			rule.anchored = true
			trimmed = strings.TrimPrefix(trimmed, "/")
		}
		if trimmed == "" {
			continue
		}
		rule.hasSlash = strings.Contains(trimmed, "/")
		rule.pattern = trimmed
		rules = append(rules, rule)
	}
	return rules
}

// ParseGitIgnore builds a GitIgnoreMatcher from the contents of a root .gitignore file.
func ParseGitIgnore(r io.Reader) *GitIgnoreMatcher {
	m := &GitIgnoreMatcher{}
	if r != nil {
		m.AddScope("", r)
	}
	return m
}

// AddScope attaches rules parsed from dirPrefix/.gitignore ("" for workspace root) (FIN-F016).
func (m *GitIgnoreMatcher) AddScope(dirPrefix string, r io.Reader) {
	if m == nil || r == nil {
		return
	}
	cleanDir := strings.Trim(strings.ReplaceAll(dirPrefix, `\`, `/`), "/")
	cleanDir = strings.TrimPrefix(cleanDir, "./")
	if cleanDir == "." {
		cleanDir = ""
	}
	rules := parseGitIgnoreRules(r)
	if len(rules) == 0 {
		return
	}
	m.scopes = append(m.scopes, gitignoreScope{
		dirPrefix: cleanDir,
		rules:     rules,
	})
	sort.SliceStable(m.scopes, func(i, j int) bool {
		return len(m.scopes[i].dirPrefix) < len(m.scopes[j].dirPrefix)
	})
}

// Match reports whether relPath (with isDir) is ignored by root or nested .gitignore rules.
// If any ancestor directory is ignored at its scope level, descendants remain excluded even if a
// deeper scope has a `!` negation rule, matching Git's directory traversal semantics.
func (m *GitIgnoreMatcher) Match(relPath string, isDir bool) bool {
	if m == nil || len(m.scopes) == 0 {
		return false
	}
	rel := strings.TrimPrefix(strings.ReplaceAll(relPath, `\`, `/`), "./")
	rel = strings.TrimSuffix(rel, "/")
	if rel == "" || rel == "." {
		return false
	}

	segs := strings.Split(rel, "/")
	for i := 0; i < len(segs)-1; i++ {
		anc := strings.Join(segs[:i+1], "/")
		if m.evalTarget(anc, true) {
			return true
		}
	}
	return m.evalTarget(rel, isDir)
}

func (m *GitIgnoreMatcher) evalTarget(target string, targetIsDir bool) bool {
	ignored := false
	for _, sc := range m.scopes {
		if len(sc.rules) == 0 {
			continue
		}
		var localRel string
		if sc.dirPrefix == "" {
			localRel = target
		} else {
			prefix := sc.dirPrefix + "/"
			if !strings.HasPrefix(target, prefix) {
				continue
			}
			localRel = strings.TrimPrefix(target, prefix)
		}
		if localRel == "" {
			continue
		}
		for _, r := range sc.rules {
			if matchGitIgnoreRule(r, localRel, targetIsDir) {
				ignored = !r.negated
			}
		}
	}
	return ignored
}

func matchGitIgnoreRule(r gitignoreRule, rel string, isDir bool) bool {
	if r.dirOnly && !isDir {
		// Also ignore files nested inside an ignored directory when walking directly.
		segs := strings.Split(rel, "/")
		for i := 0; i < len(segs)-1; i++ {
			prefix := strings.Join(segs[:i+1], "/")
			if matchRulePath(r, prefix, segs[i]) {
				return true
			}
		}
		return false
	}

	base := path.Base(rel)
	if matchRulePath(r, rel, base) {
		return true
	}

	// If a directory rule without trailing slash matches an ancestor segment, children are ignored.
	segs := strings.Split(rel, "/")
	for i := 0; i < len(segs)-1; i++ {
		prefix := strings.Join(segs[:i+1], "/")
		if matchRulePath(r, prefix, segs[i]) {
			return true
		}
	}
	return false
}

func matchRulePath(r gitignoreRule, rel string, base string) bool {
	pat := r.pattern
	if strings.HasPrefix(pat, "**/") {
		sub := strings.TrimPrefix(pat, "**/")
		if ok, _ := path.Match(sub, base); ok {
			return true
		}
		if ok, _ := path.Match(sub, rel); ok {
			return true
		}
		return false
	}
	if !r.hasSlash && !r.anchored {
		ok, _ := path.Match(pat, base)
		return ok
	}
	ok, _ := path.Match(pat, rel)
	return ok
}

var imageExts = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".heic": "image/heic",
	".heif": "image/heif",
}

var audioExts = map[string]string{
	".wav":  "audio/wav",
	".mp3":  "audio/mpeg",
	".aiff": "audio/aiff",
	".aif":  "audio/aiff",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".flac": "audio/flac",
}

var videoExts = map[string]string{
	".mp4":  "video/mp4",
	".mpeg": "video/mpeg",
	".mpg":  "video/mpeg",
	".mov":  "video/mov",
	".avi":  "video/avi",
	".flv":  "video/flv",
	".webm": "video/webm",
	".wmv":  "video/wmv",
	".3gpp": "video/3gpp",
	".3gp":  "video/3gpp",
}

var knownTextExts = map[string]string{
	".go":     "text/plain",
	".mod":    "text/plain",
	".sum":    "text/plain",
	".ts":     "text/plain",
	".tsx":    "text/plain",
	".js":     "text/plain",
	".jsx":    "text/plain",
	".mjs":    "text/plain",
	".cjs":    "text/plain",
	".svelte": "text/plain",
	".vue":    "text/plain",
	".py":     "text/plain",
	".rs":     "text/plain",
	".java":   "text/plain",
	".kt":     "text/plain",
	".c":      "text/plain",
	".h":      "text/plain",
	".cpp":    "text/plain",
	".hpp":    "text/plain",
	".cs":     "text/plain",
	".rb":     "text/plain",
	".php":    "text/plain",
	".sh":     "text/plain",
	".ps1":    "text/plain",
	".bat":    "text/plain",
	".cmd":    "text/plain",
	".sql":    "text/plain",
	".md":     "text/markdown",
	".txt":    "text/plain",
	".csv":    "text/csv",
	".tsv":    "text/plain",
	".json":   "application/json",
	".yaml":   "text/plain",
	".yml":    "text/plain",
	".toml":   "text/plain",
	".ini":    "text/plain",
	".cfg":    "text/plain",
	".xml":    "text/plain",
	".html":   "text/html",
	".css":    "text/css",
	".scss":   "text/plain",
	".svg":    "text/plain",
	".log":    "text/plain",
}

// ClassifyFile classifies a workspace file across the 4-tier pipeline using extension and optional magic bytes.
// When head is non-empty, magic bytes are validated to block spoofed extensions or binary data disguised as text.
func ClassifyFile(relPath string, head []byte) (session.AttachmentKind, string, bool) {
	ext := strings.ToLower(filepath.Ext(relPath))

	if mime, ok := imageExts[ext]; ok {
		if len(head) > 0 && !matchesImageMagic(ext, head) {
			return "", "", false
		}
		return session.KindImage, mime, true
	}

	if ext == ".pdf" {
		if len(head) > 0 && !bytes.HasPrefix(head, []byte("%PDF-")) {
			return "", "", false
		}
		return session.KindPDF, "application/pdf", true
	}

	if ext == ".docx" {
		if len(head) > 0 && !bytes.HasPrefix(head, []byte("PK\x03\x04")) {
			return "", "", false
		}
		return session.KindOfficeDocx, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", true
	}

	if ext == ".xlsx" {
		if len(head) > 0 && !bytes.HasPrefix(head, []byte("PK\x03\x04")) {
			return "", "", false
		}
		return session.KindOfficeXlsx, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", true
	}

	if ext == ".pptx" {
		if len(head) > 0 && !bytes.HasPrefix(head, []byte("PK\x03\x04")) {
			return "", "", false
		}
		return session.KindOfficePptx, "application/vnd.openxmlformats-officedocument.presentationml.presentation", true
	}

	if ext == ".hwpx" {
		if len(head) > 0 && !bytes.HasPrefix(head, []byte("PK\x03\x04")) {
			return "", "", false
		}
		return session.KindOfficeHwpx, "application/hwp+zip", true
	}

	if ext == ".ipynb" {
		if len(head) > 0 {
			if !IsLikelyText(head) {
				return "", "", false
			}
			trimmed := bytes.TrimPrefix(head, []byte{0xEF, 0xBB, 0xBF})
			trimmed = bytes.TrimLeft(trimmed, " \t\r\n")
			if len(trimmed) == 0 || trimmed[0] != '{' {
				return "", "", false
			}
		}
		return session.KindNotebookIpynb, "application/x-ipynb+json", true
	}

	if mime, ok := audioExts[ext]; ok {
		if len(head) > 0 && !matchesAudioMagic(ext, head) {
			return "", "", false
		}
		return session.KindAudio, mime, true
	}

	if mime, ok := videoExts[ext]; ok {
		if len(head) > 0 && !matchesVideoMagic(ext, head) {
			return "", "", false
		}
		return session.KindVideo, mime, true
	}

	if mime, ok := knownTextExts[ext]; ok {
		if len(head) > 0 && !IsLikelyText(head) {
			return "", "", false
		}
		return session.KindText, mime, true
	}

	// Fallback for extensionless text files (Dockerfile, Makefile, LICENSE, etc.) when head is inspected.
	if len(head) > 0 && IsLikelyText(head) {
		return session.KindText, "text/plain", true
	}
	if ext == "" {
		base := strings.ToLower(filepath.Base(relPath))
		switch base {
		case "dockerfile", "makefile", "license", "readme", ".gitignore", ".editorconfig":
			return session.KindText, "text/plain", true
		}
	}

	return "", "", false
}

// TrimTrailingPartialUTF8 removes at most one incomplete trailing multi-byte UTF-8 sequence
// caused by truncating a stream or fixed-size sample buffer mid-rune, while leaving invalid bytes intact.
func TrimTrailingPartialUTF8(b []byte) []byte {
	n := len(b)
	if n == 0 {
		return b
	}
	cont := 0
	for cont < 3 && n-1-cont >= 0 && (b[n-1-cont]&0xC0) == 0x80 {
		cont++
	}
	leadIdx := n - 1 - cont
	if leadIdx < 0 {
		return b
	}
	lead := b[leadIdx]
	var expectedLen int
	var firstContPad byte = 0x80
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		expectedLen = 2
	case lead >= 0xE0 && lead <= 0xEF:
		expectedLen = 3
		if lead == 0xE0 {
			firstContPad = 0xA0
		}
	case lead >= 0xF0 && lead <= 0xF4:
		expectedLen = 4
		if lead == 0xF0 {
			firstContPad = 0x90
		}
	default:
		return b
	}
	have := n - leadIdx
	if have >= expectedLen {
		return b
	}
	var probe [4]byte
	copy(probe[:], b[leadIdx:])
	if cont == 0 {
		probe[have] = firstContPad
	} else {
		probe[have] = 0x80
	}
	for i := have + 1; i < expectedLen; i++ {
		probe[i] = 0x80
	}
	if utf8.Valid(probe[:expectedLen]) {
		return b[:leadIdx]
	}
	return b
}

// IsLikelyText checks that head contains no NUL bytes and consists of valid UTF-8 text.
func IsLikelyText(head []byte) bool {
	if len(head) == 0 {
		return true
	}
	sample := head
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.IndexByte(sample, 0x00) >= 0 {
		return false
	}
	return utf8.Valid(TrimTrailingPartialUTF8(sample))
}

// EstimateTokens computes estimated prompt tokens per spec.md §13.1.
func EstimateTokens(kind session.AttachmentKind, sizeBytes int64, durationSec float64) int {
	if sizeBytes < 0 {
		sizeBytes = 0
	}
	switch kind {
	case session.KindImage:
		return 768
	case session.KindPDF:
		t := int(math.Ceil(float64(sizeBytes) / 1200.0))
		if t < 258 {
			return 258
		}
		return t
	case session.KindAudio:
		if durationSec > 0 {
			return int(math.Ceil(durationSec * 32.0))
		}
		if sizeBytes == 0 {
			return 0
		}
		return int(math.Ceil(float64(sizeBytes) / 500.0))
	case session.KindVideo:
		if durationSec > 0 {
			return int(math.Ceil(durationSec * 263.0))
		}
		if sizeBytes == 0 {
			return 0
		}
		return int(math.Ceil(float64(sizeBytes) / 2000.0))
	default: // text, office_docx, office_xlsx
		if sizeBytes == 0 {
			return 0
		}
		return int(math.Ceil(float64(sizeBytes) / 3.5))
	}
}

func matchesImageMagic(ext string, head []byte) bool {
	switch ext {
	case ".png":
		return bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n"))
	case ".jpg", ".jpeg":
		return bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF})
	case ".gif":
		return bytes.HasPrefix(head, []byte("GIF87a")) || bytes.HasPrefix(head, []byte("GIF89a"))
	case ".webp":
		return len(head) >= 12 && bytes.Equal(head[0:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP"))
	case ".heic", ".heif":
		return len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp"))
	default:
		return false
	}
}

func matchesAudioMagic(ext string, head []byte) bool {
	switch ext {
	case ".wav":
		return len(head) >= 12 && bytes.Equal(head[0:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WAVE"))
	case ".aiff", ".aif":
		return len(head) >= 12 && bytes.Equal(head[0:4], []byte("FORM"))
	case ".mp3":
		return bytes.HasPrefix(head, []byte("ID3")) || (len(head) >= 2 && head[0] == 0xFF && (head[1]&0xE0) == 0xE0)
	case ".aac":
		return len(head) >= 2 && head[0] == 0xFF && (head[1]&0xF0) == 0xF0
	case ".ogg":
		return bytes.HasPrefix(head, []byte("OggS"))
	case ".flac":
		return bytes.HasPrefix(head, []byte("fLaC"))
	default:
		return false
	}
}

func matchesVideoMagic(ext string, head []byte) bool {
	switch ext {
	case ".mp4", ".mov", ".3gpp", ".3gp":
		return len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp"))
	case ".webm":
		return bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3})
	case ".avi":
		return len(head) >= 12 && bytes.Equal(head[0:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("AVI "))
	case ".flv":
		return bytes.HasPrefix(head, []byte("FLV"))
	case ".wmv":
		return bytes.HasPrefix(head, []byte{0x30, 0x26, 0xB2, 0x75})
	case ".mpeg", ".mpg":
		return bytes.HasPrefix(head, []byte{0x00, 0x00, 0x01, 0xBA}) || bytes.HasPrefix(head, []byte{0x00, 0x00, 0x01, 0xB3})
	default:
		return false
	}
}
