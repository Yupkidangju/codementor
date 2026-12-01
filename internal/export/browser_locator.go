package export

import (
	"errors"
	"fmt"

	"codementor/internal/browser"
)

var (
	ErrBrowserUnavailable = errors.New("ERR_EXPORT_BROWSER_UNAVAILABLE: 시스템 Edge/Chrome 브라우저를 찾지 못했습니다")
	ErrUnsafeBrowserPath  = errors.New("ERR_EXPORT_UNSAFE_BROWSER_PATH: 허용되지 않는 브라우저 경로입니다")
)

// SystemBrowser describes a validated Chromium-based browser installation.
type SystemBrowser = browser.SystemBrowser

// LocateAllSystemBrowsers locates all installed Chromium-based Windows system browsers
// in priority order via the shared internal/browser locator.
func LocateAllSystemBrowsers() []SystemBrowser {
	return browser.LocateAllSystemBrowsers()
}

// LocateSystemBrowser locates an installed Chromium-based Windows system browser (Edge or Chrome)
// via the shared internal/browser locator while preserving export package semantics.
func LocateSystemBrowser() (name string, exePath string, ok bool) {
	return browser.LocateSystemBrowser()
}

// ResolveBrowserExecutable resolves a validated custom browser path or system Edge/Chrome
// via the shared internal/browser locator, mapping sentinel errors to internal/export sentinels.
func ResolveBrowserExecutable(customPath string) (name string, exePath string, err error) {
	name, exePath, err = browser.ResolveBrowserExecutable(customPath)
	if err != nil {
		return "", "", mapBrowserLocatorErr(err)
	}
	return name, exePath, nil
}

// ValidateBrowserExecutablePath verifies a browser executable via the shared internal/browser
// security validator while preserving export package sentinel errors.
func ValidateBrowserExecutablePath(rawPath string) (string, error) {
	clean, err := browser.ValidateBrowserExecutablePath(rawPath)
	if err != nil {
		return "", mapBrowserLocatorErr(err)
	}
	return clean, nil
}

func mapBrowserLocatorErr(err error) error {
	if errors.Is(err, browser.ErrUnsafeBrowserPath) {
		return fmt.Errorf("%w: %v", ErrUnsafeBrowserPath, err)
	}
	if errors.Is(err, browser.ErrBrowserUnavailable) {
		return fmt.Errorf("%w: %v", ErrBrowserUnavailable, err)
	}
	return err
}
