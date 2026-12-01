package browser

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"codementor/internal/secret"
)

type browserCandidate struct {
	name string
	path string
}

// SystemBrowser describes a validated Chromium-based browser installation.
type SystemBrowser struct {
	Name string
	Path string
}

// LocateAllSystemBrowsers locates all installed Chromium-based Windows system browsers
// (Edge, Chrome) using standard installation paths in priority order, deduplicated by path.
func LocateAllSystemBrowsers() []SystemBrowser {
	var out []SystemBrowser
	seen := make(map[string]bool)
	for _, cand := range systemBrowserCandidates() {
		if strings.TrimSpace(cand.path) == "" {
			continue
		}
		validPath, err := ValidateBrowserExecutablePath(cand.path)
		if err != nil {
			continue
		}
		key := strings.ToLower(filepath.Clean(validPath))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, SystemBrowser{Name: cand.name, Path: validPath})
	}
	return out
}

// LocateSystemBrowser locates an installed Chromium-based Windows system browser (Edge or Chrome)
// using standard installation paths while rejecting UNC paths, symlinks, and NTFS reparse points.
func LocateSystemBrowser() (name string, exePath string, ok bool) {
	all := LocateAllSystemBrowsers()
	if len(all) == 0 {
		return "", "", false
	}
	return all[0].Name, all[0].Path, true
}

// ResolveBrowserExecutable resolves either a validated user-specified browser path (fail-closed:
// no silent fallback when customPath is non-empty) or falls back to standard Windows Edge/Chrome paths.
func ResolveBrowserExecutable(customPath string) (name string, exePath string, err error) {
	trimmed := strings.TrimSpace(customPath)
	if trimmed != "" {
		valid, verr := ValidateBrowserExecutablePath(trimmed)
		if verr != nil {
			return "", "", verr
		}
		return browserDisplayName(valid), valid, nil
	}
	name, exePath, ok := LocateSystemBrowser()
	if !ok {
		return "", "", ErrBrowserUnavailable
	}
	return name, exePath, nil
}

// DiagnoseBrowser probes the configured or system Edge/Chrome installation and sanitizes any error output.
func DiagnoseBrowser(customPath string) Diagnostics {
	trimmed := strings.TrimSpace(customPath)
	name, exePath, err := ResolveBrowserExecutable(trimmed)
	if err != nil {
		return Diagnostics{
			Available:       false,
			UsingCustomPath: trimmed != "",
			Error:           secret.Sanitize(err.Error()),
		}
	}
	return Diagnostics{
		Available:       true,
		BrowserName:     name,
		ExecutablePath:  exePath,
		UsingCustomPath: trimmed != "",
	}
}

func browserDisplayName(exePath string) string {
	switch strings.ToLower(filepath.Base(exePath)) {
	case "msedge.exe":
		return "Microsoft Edge"
	case "chrome.exe":
		return "Google Chrome"
	default:
		return "Chromium Browser"
	}
}

func systemBrowserCandidates() []browserCandidate {
	if runtime.GOOS != "windows" {
		return nil
	}
	pfX86 := os.Getenv("ProgramFiles(x86)")
	if pfX86 == "" {
		pfX86 = `C:\Program Files (x86)`
	}
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	localAppData := os.Getenv("LocalAppData")
	return []browserCandidate{
		{name: "Microsoft Edge", path: filepath.Join(pfX86, "Microsoft", "Edge", "Application", "msedge.exe")},
		{name: "Microsoft Edge", path: filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe")},
		{name: "Google Chrome", path: filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe")},
		{name: "Google Chrome", path: filepath.Join(localAppData, "Google", "Chrome", "Application", "chrome.exe")},
	}
}

// ValidateBrowserExecutablePath verifies a browser executable is absolute, non-UNC,
// reparse/symlink-free along every path component, and points to a regular msedge.exe or chrome.exe file.
func ValidateBrowserExecutablePath(rawPath string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, "//") {
		return "", fmt.Errorf("%w: UNC or empty path", ErrUnsafeBrowserPath)
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) || strings.HasPrefix(clean, `\\`) {
		return "", fmt.Errorf("%w: path must be local absolute", ErrUnsafeBrowserPath)
	}
	base := strings.ToLower(filepath.Base(clean))
	if base != "msedge.exe" && base != "chrome.exe" {
		return "", fmt.Errorf("%w: unexpected browser executable %q", ErrUnsafeBrowserPath, base)
	}

	// Verify no symlinks / reparse points along each ancestor segment.
	vol := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, vol)
	rest = strings.TrimLeft(rest, `/\`)
	parts := strings.Split(rest, string(filepath.Separator))
	cur := vol + string(filepath.Separator)
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("%w: invalid path segment", ErrUnsafeBrowserPath)
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrBrowserUnavailable, err)
		}
		if isReparseOrSymlink(info) {
			return "", fmt.Errorf("%w: reparse point or symlink blocked at %s", ErrUnsafeBrowserPath, cur)
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return "", fmt.Errorf("%w: target is not a regular file", ErrUnsafeBrowserPath)
		}
	}
	return clean, nil
}
