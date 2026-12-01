package export

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	ErrBrowserUnavailable = errors.New("ERR_EXPORT_BROWSER_UNAVAILABLE: 시스템 Edge/Chrome 브라우저를 찾지 못했습니다")
	ErrUnsafeBrowserPath  = errors.New("ERR_EXPORT_UNSAFE_BROWSER_PATH: 허용되지 않는 브라우저 경로입니다")
)

type browserCandidate struct {
	name string
	path string
}

// LocateSystemBrowser locates an installed Chromium-based Windows system browser (Edge or Chrome)
// using standard installation paths while rejecting UNC paths, symlinks, and NTFS reparse points.
func LocateSystemBrowser() (name string, exePath string, ok bool) {
	for _, cand := range systemBrowserCandidates() {
		if strings.TrimSpace(cand.path) == "" {
			continue
		}
		validPath, err := ValidateBrowserExecutablePath(cand.path)
		if err == nil {
			return cand.name, validPath, true
		}
	}
	return "", "", false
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

// ValidateBrowserExecutablePath verifies a system browser executable is absolute, non-UNC,
// reparse/symlink-free along every path component, and points to a regular msedge.exe/chrome.exe file.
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
