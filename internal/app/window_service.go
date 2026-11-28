package app

// WindowState describes the current window geometry and Always-on-Top state.
type WindowState struct {
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	AlwaysOnTop bool `json:"alwaysOnTop"`
}

// WindowService controls Always-on-Top behavior and exposes window state to the header bar.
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

// GetWindowState returns the persisted/current WindowState.
func (s *WindowService) GetWindowState() (WindowState, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return WindowState{}, err
	}
	return WindowState{
		Width:       cfg.Window.Width,
		Height:      cfg.Window.Height,
		AlwaysOnTop: cfg.Window.AlwaysOnTop,
	}, nil
}
