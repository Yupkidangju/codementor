package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"codementor/internal/llm"
	"codementor/internal/llm/catalog"
	"codementor/internal/secret"
	"codementor/internal/session"
)

// UserPreferences carries non-secret settings updated from SettingsDrawer.
type UserPreferences struct {
	Window                 session.WindowPreferences     `json:"window"`
	Media                  session.MediaPreferences      `json:"media"`
	Endpoints              map[session.ProviderID]string `json:"endpoints"`
	AutoLoadWorkspaceRules bool                          `json:"autoLoadWorkspaceRules"`
}

// ConfigSecretService manages non-secret config, DPAPI keys (write-only from UI), and dynamic model discovery.
type ConfigSecretService struct {
	rt *Runtime
}

// GetConfig loads the persisted AppConfig (containing no API keys).
func (s *ConfigSecretService) GetConfig() (session.AppConfig, error) {
	return s.rt.ConfigStore.LoadConfig()
}

// GetModelCache returns the latest dynamically fetched model catalog per provider.
func (s *ConfigSecretService) GetModelCache() (session.ModelCache, error) {
	return s.rt.ConfigStore.LoadModelCache()
}

// SavePreferences validates endpoints and persists non-secret user preferences.
func (s *ConfigSecretService) SavePreferences(prefs UserPreferences) (session.AppConfig, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return session.AppConfig{}, err
	}

	if prefs.Endpoints != nil {
		for p, rawURL := range prefs.Endpoints {
			if !session.IsValidProvider(p) || strings.TrimSpace(rawURL) == "" {
				continue
			}
			norm, _, err := llm.ValidateEndpointURL(p, rawURL)
			if err != nil {
				return session.AppConfig{}, err
			}
			cfg.Endpoints[p] = norm
		}
	}
	if prefs.Media.MaxUploadMiB > 0 && prefs.Media.MaxUploadMiB <= 2048 {
		cfg.Media.MaxUploadMiB = prefs.Media.MaxUploadMiB
	}
	if prefs.Media.InlineThresholdMiB > 0 && prefs.Media.InlineThresholdMiB <= 100 {
		cfg.Media.InlineThresholdMiB = prefs.Media.InlineThresholdMiB
	}
	cfg.Media.EnableGeminiNativeOffice = prefs.Media.EnableGeminiNativeOffice
	cfg.Media.AutoDeleteRemoteOnSessionClose = prefs.Media.AutoDeleteRemoteOnSessionClose
	cfg.AutoLoadWorkspaceRules = prefs.AutoLoadWorkspaceRules
	cfg.Window.AlwaysOnTop = prefs.Window.AlwaysOnTop
	if prefs.Window.ContentScalePct > 0 {
		cfg.Window.ContentScalePct = session.NormalizeContentScalePct(prefs.Window.ContentScalePct)
	}

	if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
		return session.AppConfig{}, err
	}
	return cfg, nil
}

// SetProviderAPIKey accepts a write-only rawKey from UI, encrypts it via Windows DPAPI,
// wipes the temporary Go byte buffer, and returns only non-secret SecretStatus.
func (s *ConfigSecretService) SetProviderAPIKey(provider session.ProviderID, rawKey string, baseURL string) (secret.SecretStatus, error) {
	if !session.IsValidProvider(provider) {
		return secret.SecretStatus{}, secret.ErrInvalidProvider
	}

	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return secret.SecretStatus{}, err
	}
	targetURL := cfg.Endpoints[provider]
	if strings.TrimSpace(baseURL) != "" {
		targetURL = baseURL
	}
	normURL, _, err := llm.ValidateEndpointURL(provider, targetURL)
	if err != nil {
		return secret.SecretStatus{}, err
	}
	cfg.Endpoints[provider] = normURL
	if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
		return secret.SecretStatus{}, err
	}

	keyBuf := []byte(rawKey)
	return s.rt.Vault.SetKey(provider, keyBuf, normURL)
}

// DeleteProviderAPIKey removes the stored DPAPI entry for provider.
func (s *ConfigSecretService) DeleteProviderAPIKey(provider session.ProviderID) (secret.SecretStatus, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return secret.SecretStatus{}, err
	}
	return s.rt.Vault.DeleteKey(provider, cfg.Endpoints[provider])
}

// GetSecretStatuses returns configuration status and masked hints without exposing raw keys.
func (s *ConfigSecretService) GetSecretStatuses() ([]secret.SecretStatus, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return nil, err
	}
	return s.rt.Vault.GetStatuses(cfg.Endpoints)
}

// ResetCorruptVault backs up an unreadable vault.bin and reinitializes a clean vault.
func (s *ConfigSecretService) ResetCorruptVault() (string, error) {
	return s.rt.Vault.ResetCorruptVault()
}

// FetchModels queries the live provider API for available models and specs without any hardcoding.
func (s *ConfigSecretService) FetchModels(provider session.ProviderID) ([]session.ModelSpec, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	models, err := catalog.Discover(ctx, provider, cfg.Endpoints[provider], s.rt.Vault, s.rt.HTTPClient)
	if err != nil {
		return nil, err
	}

	// Re-attach any user-saved overrides for models already profiled in config.json.
	for i := range models {
		profileKey := string(provider) + ":" + models[i].ID
		if existing, ok := cfg.ModelProfiles[profileKey]; ok && existing.Override != nil {
			models[i].Override = existing.Override
			models[i].SpecsSource = "user_override"
		}
	}

	cache, err := s.rt.ConfigStore.LoadModelCache()
	if err != nil {
		cache = session.ModelCache{}
	}
	cache[provider] = session.ProviderModelCache{
		FetchedAt: time.Now().Format(time.RFC3339),
		Models:    models,
	}
	if err := s.rt.ConfigStore.SaveModelCache(cache); err != nil {
		return nil, err
	}
	return models, nil
}

// SaveActiveModel selects a dynamically fetched model, default reasoning level, and persists ModelUserOverride specs.
func (s *ConfigSecretService) SaveActiveModel(
	provider session.ProviderID,
	modelID string,
	defaultReasoning session.ReasoningLevel,
	override *session.ModelUserOverride,
) (session.AppConfig, error) {
	if !session.IsValidProvider(provider) {
		return session.AppConfig{}, secret.ErrInvalidProvider
	}
	id := strings.TrimSpace(modelID)
	if id == "" {
		return session.AppConfig{}, errors.New("modelID must not be empty")
	}
	if !session.IsValidReasoningLevel(defaultReasoning) {
		defaultReasoning = session.ReasoningDefault
	}

	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return session.AppConfig{}, err
	}
	cache, err := s.rt.ConfigStore.LoadModelCache()
	if err != nil {
		return session.AppConfig{}, err
	}

	var spec session.ModelSpec
	found := false
	if pmc, ok := cache[provider]; ok {
		for _, m := range pmc.Models {
			if m.ID == id {
				spec = m
				found = true
				break
			}
		}
	}
	profileKey := fmt.Sprintf("%s:%s", provider, id)
	if !found {
		if existing, ok := cfg.ModelProfiles[profileKey]; ok {
			spec = existing
			found = true
		}
	} else if existing, ok := cfg.ModelProfiles[profileKey]; ok && existing.ReasoningParamMode != "" {
		spec.ReasoningParamMode = existing.ReasoningParamMode
	}
	if !found {
		spec = session.ModelSpec{
			Provider:    provider,
			ID:          id,
			DisplayName: id,
			SpecsSource: "partial_api",
			FetchedAt:   time.Now().Format(time.RFC3339),
		}
	}

	if override != nil {
		spec.Override = override
		spec.SpecsSource = "user_override"
	}

	cfg.ActiveProvider = provider
	cfg.ActiveModelKey = profileKey
	cfg.ActiveReasoningLevel = defaultReasoning
	cfg.ModelProfiles[profileKey] = spec
	if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
		return session.AppConfig{}, err
	}
	return cfg, nil
}

// ListPromptProfiles returns all saved master prompt profiles (seeding starter defaults if missing).
func (s *ConfigSecretService) ListPromptProfiles() ([]session.PromptProfile, error) {
	return s.rt.PromptStore.List()
}

// SavePromptProfile creates or updates a reusable user master prompt profile.
func (s *ConfigSecretService) SavePromptProfile(profile session.PromptProfile) (session.PromptProfile, error) {
	return s.rt.PromptStore.Save(profile)
}

// DeletePromptProfile deletes a custom prompt profile and resets active selection if it was active.
func (s *ConfigSecretService) DeletePromptProfile(id string) error {
	if err := s.rt.PromptStore.Delete(id); err != nil {
		return err
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return nil
	}
	if cfg.ActivePromptProfileID == id {
		cfg.ActivePromptProfileID = session.DefaultPromptProfileID
		return s.rt.ConfigStore.SaveConfig(cfg)
	}
	return nil
}

// SetActivePromptProfile sets the default master prompt profile applied immediately to new and existing chats.
func (s *ConfigSecretService) SetActivePromptProfile(id string) (session.AppConfig, error) {
	prof, err := s.rt.PromptStore.Get(id)
	if err != nil {
		return session.AppConfig{}, err
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return session.AppConfig{}, err
	}
	cfg.ActivePromptProfileID = prof.ID
	if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
		return session.AppConfig{}, err
	}
	return cfg, nil
}
