package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"codementor/internal/search"
	"codementor/internal/secret"
	"codementor/internal/session"
)

// SearchService exposes web search capabilities, Vault v2 slot credentials, live connection testing,
// and active engine / fallback configuration to Wails frontend.
type SearchService struct {
	rt *Runtime
}

// GetSearchCapabilities returns metadata and free-tier summaries for all 5 search engines.
func (s *SearchService) GetSearchCapabilities() ([]search.SearchCapabilities, error) {
	return s.rt.SearchRouter.Capabilities(), nil
}

// GetSearchStatuses returns masked credential status (never plaintext) for all 5 search engines.
func (s *SearchService) GetSearchStatuses() ([]secret.SlotStatus, error) {
	engines := search.AllEngines()
	slots := make([]string, len(engines))
	for i, eng := range engines {
		slots[i] = search.VaultSlot(eng)
	}
	return s.rt.Vault.GetSlotStatuses(slots)
}

// SetSearchAPIKey encrypts rawKey into Vault v2 under `search:<engine>` and wipes temporary buffers.
func (s *SearchService) SetSearchAPIKey(engine search.EngineID, rawKey string) (secret.SlotStatus, error) {
	norm := search.EngineID(strings.ToLower(strings.TrimSpace(string(engine))))
	if !search.IsValidEngine(norm) {
		return secret.SlotStatus{}, fmt.Errorf("지원하지 않는 검색엔진입니다: %s", engine)
	}
	keyBytes := []byte(rawKey)
	return s.rt.Vault.SetSlot(search.VaultSlot(norm), keyBytes)
}

// DeleteSearchAPIKey removes `search:<engine>` from Vault v2 and safely disables ActiveEngine if it matches.
func (s *SearchService) DeleteSearchAPIKey(engine search.EngineID) (secret.SlotStatus, error) {
	norm := search.EngineID(strings.ToLower(strings.TrimSpace(string(engine))))
	if !search.IsValidEngine(norm) {
		return secret.SlotStatus{}, fmt.Errorf("지원하지 않는 검색엔진입니다: %s", engine)
	}
	st, err := s.rt.Vault.DeleteSlot(search.VaultSlot(norm))
	if err != nil {
		return secret.SlotStatus{}, err
	}
	cfg, cfgErr := s.rt.ConfigStore.LoadConfig()
	if cfgErr == nil && strings.EqualFold(cfg.Search.ActiveEngine, string(norm)) {
		cfg.Search.ActiveEngine = ""
		if saveErr := s.rt.ConfigStore.SaveConfig(cfg); saveErr != nil {
			return st, saveErr
		}
	}
	return st, nil
}

// TestSearchEngine executes a minimal 1-result "golang" query against engine.
func (s *SearchService) TestSearchEngine(engine search.EngineID) (search.TestResult, error) {
	norm := search.EngineID(strings.ToLower(strings.TrimSpace(string(engine))))
	if !search.IsValidEngine(norm) {
		return search.TestResult{}, fmt.Errorf("지원하지 않는 검색엔진입니다: %s", engine)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.rt.SearchRouter.TestEngine(ctx, norm), nil
}

// SaveSearchConfig validates and saves SearchConfig (rejecting unconfigured active engines).
func (s *SearchService) SaveSearchConfig(scfg session.SearchConfig) (session.AppConfig, error) {
	norm := session.NormalizeSearchConfig(scfg)
	if scfg.ActiveEngine != "" && norm.ActiveEngine == "" {
		return session.AppConfig{}, fmt.Errorf("지원하지 않는 검색엔진입니다: %s", scfg.ActiveEngine)
	}
	if norm.ActiveEngine != "" {
		eng := search.EngineID(norm.ActiveEngine)
		if !s.rt.SearchRouter.IsConfigured(eng) {
			caps, _ := s.rt.SearchRouter.CapabilityFor(eng)
			name := norm.ActiveEngine
			if caps.DisplayName != "" {
				name = caps.DisplayName
			}
			return session.AppConfig{}, errors.New(name + " API 키를 먼저 등록하세요.")
		}
	}

	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return session.AppConfig{}, err
	}
	cfg.Search = norm
	if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
		return session.AppConfig{}, err
	}
	return s.rt.ConfigStore.LoadConfig()
}
