package app

import "codementor/internal/session"

// WindowState describes the current window geometry, Always-on-Top state,
// content scale, and v0.8.3 right docked panel layout.
type WindowState struct {
	Width               int  `json:"width"`
	Height              int  `json:"height"`
	AlwaysOnTop         bool `json:"alwaysOnTop"`
	ContentScalePct     int  `json:"contentScalePct"`
	RightPanelWidth     int  `json:"rightPanelWidth"`
	RightPanelCollapsed bool `json:"rightPanelCollapsed"`
}

func windowStateFromPrefs(wp session.WindowPreferences) WindowState {
	norm := session.NormalizeWindowPreferences(wp)
	return WindowState{
		Width:               norm.Width,
		Height:              norm.Height,
		AlwaysOnTop:         norm.AlwaysOnTop,
		ContentScalePct:     norm.ContentScalePct,
		RightPanelWidth:     norm.RightPanelWidth,
		RightPanelCollapsed: norm.RightPanelCollapsed,
	}
}

// WindowService controls Always-on-Top behavior, content text scale, panel layout, and window state.
type WindowService struct {
	rt *Runtime
}

// SetAlwaysOnTop toggles the Always-on-Top window flag and persists it to config.json.
func (s *WindowService) SetAlwaysOnTop(enabled bool) error {
	if win := s.rt.window(); win != nil {
		win.SetAlwaysOnTop(enabled)
	}
	_, err := s.rt.ConfigStore.UpdateWindowPreferences(func(wp *session.WindowPreferences) bool {
		if wp.AlwaysOnTop == enabled {
			return false
		}
		wp.AlwaysOnTop = enabled
		return true
	})
	return err
}

// SetContentScale normalizes pct to [50, 200] in 10% increments, persists it to config.json,
// and returns the normalized scale percentage.
func (s *WindowService) SetContentScale(pct int) (int, error) {
	normalized := session.NormalizeContentScalePct(pct)
	wp, err := s.rt.ConfigStore.UpdateWindowPreferences(func(wp *session.WindowPreferences) bool {
		if wp.ContentScalePct == normalized {
			return false
		}
		wp.ContentScalePct = normalized
		return true
	})
	if err != nil {
		return 0, err
	}
	return wp.ContentScalePct, nil
}

// SavePanelLayout persists the right docked panel width ([400, 680] px; <= 0 keeps current width)
// and collapsed state to config.json, returning the updated WindowState.
func (s *WindowService) SavePanelLayout(rightPanelWidth int, collapsed bool) (WindowState, error) {
	wp, err := s.rt.ConfigStore.UpdateWindowPreferences(func(wp *session.WindowPreferences) bool {
		nextW := wp.RightPanelWidth
		if rightPanelWidth > 0 {
			nextW = session.NormalizeRightPanelWidth(rightPanelWidth)
		} else {
			nextW = session.NormalizeRightPanelWidth(wp.RightPanelWidth)
		}
		changed := wp.RightPanelWidth != nextW ||
			wp.RightPanelCollapsed != collapsed ||
			wp.LayoutVersion < session.CurrentWindowLayoutVersion
		wp.RightPanelWidth = nextW
		wp.RightPanelCollapsed = collapsed
		if wp.LayoutVersion < session.CurrentWindowLayoutVersion {
			wp.LayoutVersion = session.CurrentWindowLayoutVersion
		}
		return changed
	})
	if err != nil {
		return WindowState{}, err
	}
	return windowStateFromPrefs(wp), nil
}

// persistWindowGeometry saves user-resized main window dimensions under LayoutVersion >= 2.
func (s *WindowService) persistWindowGeometry(width, height int) error {
	if width < session.MinWindowWidth || height < session.MinWindowHeight {
		return nil
	}
	_, err := s.rt.ConfigStore.UpdateWindowPreferences(func(wp *session.WindowPreferences) bool {
		changed := wp.Width != width ||
			wp.Height != height ||
			wp.LayoutVersion < session.CurrentWindowLayoutVersion
		wp.Width = width
		wp.Height = height
		if wp.LayoutVersion < session.CurrentWindowLayoutVersion {
			wp.LayoutVersion = session.CurrentWindowLayoutVersion
		}
		return changed
	})
	return err
}

// GetWindowState returns the persisted/current WindowState.
func (s *WindowService) GetWindowState() (WindowState, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return WindowState{}, err
	}
	return windowStateFromPrefs(cfg.Window), nil
}
