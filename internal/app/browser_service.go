package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"codementor/internal/browser"
	"codementor/internal/session"
)

// BrowserService exposes UI-only headless Edge/Chrome controls, diagnostics,
// local loopback preview probing, and memory-only capture previews.
// Security invariant: BrowserService methods MUST NEVER be registered as LLM tools.
type BrowserService struct {
	rt *Runtime
}

func browserStatusToEvent(st browser.Status) BrowserStatusEvent {
	return BrowserStatusEvent{
		Mode:           st.Mode,
		Connected:      st.Connected,
		Running:        st.Running,
		ApprovedOrigin: st.ApprovedOrigin,
		CurrentURL:     st.CurrentURL,
		PageTitle:      st.PageTitle,
		Viewport:       st.Viewport,
		CaptureEpoch:   st.CaptureEpoch,
		BrowserName:    st.BrowserName,
		BrowserPath:    st.BrowserPath,
		Diagnostics:    st.Diagnostics,
		Error:          st.Error,
	}
}

// GetStatus returns current runtime browser mode, connection state, and system Edge/Chrome diagnostics.
func (s *BrowserService) GetStatus() (browser.Status, error) {
	if s.rt.BrowserManager == nil {
		return browser.Status{Mode: browser.ModeOff, Viewport: browser.ViewportDesktop}, nil
	}
	return s.rt.BrowserManager.Status(), nil
}

// SetMode switches mutually exclusive runtime browser grounding mode (off | external_web | local_preview),
// tearing down any running browser instance, temp profile, and memory captures before activating the next mode.
func (s *BrowserService) SetMode(mode browser.BrowserMode, approvedLocalOrigin string) (browser.Status, error) {
	if s.rt.BrowserManager == nil {
		return browser.Status{Mode: browser.ModeOff, Viewport: browser.ViewportDesktop}, errors.New("브라우저 관리자가 초기화되지 않았습니다")
	}
	if mode != browser.ModeOff && s.rt.isWorkspaceTransitioning() {
		return s.rt.BrowserManager.Status(), errors.New("워크스페이스 전환 또는 원격 동기화가 진행 중입니다")
	}
	return s.rt.BrowserManager.SetMode(mode, approvedLocalOrigin)
}

// Disconnect immediately terminates the active headless browser process, deletes temporary profile directories,
// clears in-memory captures, and resets runtime mode to ModeOff (always permitted as an emergency stop).
func (s *BrowserService) Disconnect() (browser.Status, error) {
	if s.rt.BrowserManager == nil {
		return browser.Status{Mode: browser.ModeOff, Viewport: browser.ViewportDesktop}, nil
	}
	return s.rt.BrowserManager.Disconnect(), nil
}

// TestLocalPreview executes a single user-initiated loopback HTTP GET check for an exact http://localhost|127.0.0.1:<port> origin.
func (s *BrowserService) TestLocalPreview(rawOrigin string) (browser.LocalProbeResult, error) {
	if s.rt.BrowserManager == nil {
		return browser.LocalProbeResult{}, errors.New("브라우저 관리자가 초기화되지 않았습니다")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	return s.rt.BrowserManager.TestLocalPreview(ctx, rawOrigin)
}

// GetCapturePreview retrieves an in-memory screenshot thumbnail/zoom payload for captureID
// (or marks Expired=true after eviction, disconnect, or app restart).
func (s *BrowserService) GetCapturePreview(captureID string) (browser.CapturePreview, error) {
	cleanID := strings.TrimSpace(captureID)
	if s.rt.BrowserManager == nil || cleanID == "" {
		return browser.CapturePreview{
			CaptureID: cleanID,
			Expired:   true,
		}, nil
	}
	return s.rt.BrowserManager.GetCapturePreview(cleanID), nil
}

// SaveBrowserConfig validates optional CustomBrowserPath (UNC/reparse/filename safety), normalizes defaults,
// persists BrowserConfig to config.json, and emits a refreshed BrowserStatusEvent.
func (s *BrowserService) SaveBrowserConfig(cfg session.BrowserConfig) (session.BrowserConfig, error) {
	cfg.CustomBrowserPath = strings.TrimSpace(cfg.CustomBrowserPath)
	if cfg.CustomBrowserPath != "" {
		cleanPath, err := browser.ValidateBrowserExecutablePath(cfg.CustomBrowserPath)
		if err != nil {
			return session.BrowserConfig{}, err
		}
		cfg.CustomBrowserPath = cleanPath
	}

	norm := session.NormalizeBrowserConfig(cfg)
	appCfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return session.BrowserConfig{}, err
	}
	appCfg.Browser = norm
	if err := s.rt.ConfigStore.SaveConfig(appCfg); err != nil {
		return session.BrowserConfig{}, err
	}

	if s.rt.BrowserManager != nil {
		s.rt.emit(EventBrowserStatus, browserStatusToEvent(s.rt.BrowserManager.Status()))
	}
	return norm, nil
}
