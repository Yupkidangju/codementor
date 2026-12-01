package app

import "codementor/internal/session"

// WindowState describes the current window geometry, Always-on-Top state, and content scale.
type WindowState struct {
	Width           int  `json:"width"`
	Height          int  `json:"height"`
	AlwaysOnTop     bool `json:"alwaysOnTop"`
	ContentScalePct int  `json:"contentScalePct"`
}

// WindowService controls Always-on-Top behavior, content text scale, and window state.
type WindowService struct {
	rt *Runtime
}

// SetAlwaysOnTop toggles the Always-on-Top window flag and persists it to config.json.
func (s *WindowService) SetAlwaysOnTop(enabled bool) error {
	if win := s.rt.window(); win != nil {
		win.SetAlwaysOnTop(enabled)
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return err
	}
	cfg.Window.AlwaysOnTop = enabled
	return s.rt.ConfigStore.SaveConfig(cfg)
}

// SetContentScale normalizes pct to [50, 200] in 10% increments, persists it to config.json,
// and returns the normalized scale percentage.
func (s *WindowService) SetContentScale(pct int) (int, error) {
	normalized := session.NormalizeContentScalePct(pct)
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return 0, err
	}
	cfg.Window.ContentScalePct = normalized
	if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
		return 0, err
	}
	return normalized, nil
}

// GetWindowState returns the persisted/current WindowState.
func (s *WindowService) GetWindowState() (WindowState, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return WindowState{}, err
	}
	return WindowState{
		Width:           cfg.Window.Width,
		Height:          cfg.Window.Height,
		AlwaysOnTop:     cfg.Window.AlwaysOnTop,
		ContentScalePct: session.NormalizeContentScalePct(cfg.Window.ContentScalePct),
	}, nil
}
