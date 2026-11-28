package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultConfigZeroHardcoding(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.ActiveProvider != "" {
		t.Fatalf("expected empty ActiveProvider, got %q", cfg.ActiveProvider)
	}
	if cfg.ActiveModelKey != "" {
		t.Fatalf("expected empty ActiveModelKey, got %q", cfg.ActiveModelKey)
	}
	if len(cfg.ModelProfiles) != 0 {
		t.Fatalf("expected zero hardcoded ModelProfiles, got %d", len(cfg.ModelProfiles))
	}
	if cfg.Window.Width != 420 || cfg.Window.Height != 680 {
		t.Fatalf("unexpected default window size: %+v", cfg.Window)
	}
	if cfg.Media.MaxUploadMiB != 200 || cfg.Media.InlineThresholdMiB != 15 {
		t.Fatalf("unexpected media defaults: %+v", cfg.Media)
	}
}

func TestConfigAndModelCachePersistence(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	store := NewConfigStore(paths)

	cfg, err := store.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig initial: %v", err)
	}
	cfg.ActiveProvider = ProviderGemini
	cfg.ActiveModelKey = "gemini:fetched-sample"
	limit := 64000
	cfg.ModelProfiles[cfg.ActiveModelKey] = ModelSpec{
		Provider:        ProviderGemini,
		ID:              "fetched-sample",
		DisplayName:     "Fetched Sample",
		InputTokenLimit: 100000,
		SpecsSource:     "api",
		Override:        &ModelUserOverride{InputTokenLimit: &limit},
	}

	if err := store.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	reloaded, err := store.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig reload: %v", err)
	}
	if reloaded.ActiveModelKey != "gemini:fetched-sample" {
		t.Fatalf("expected ActiveModelKey to persist, got %q", reloaded.ActiveModelKey)
	}
	prof := reloaded.ModelProfiles["gemini:fetched-sample"]
	if prof.Override == nil || *prof.Override.InputTokenLimit != 64000 {
		t.Fatalf("expected override to persist, got %+v", prof.Override)
	}

	// Verify RecentWorkspaces caps at 5 and deduplicates case-insensitively.
	for i := 0; i < 7; i++ {
		ws := filepath.Join(t.TempDir(), "ws")
		if _, err := store.AddRecentWorkspace(ws); err != nil {
			t.Fatalf("AddRecentWorkspace %d: %v", i, err)
		}
	}
	cfgAfterRecent, err := store.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig after recent: %v", err)
	}
	if len(cfgAfterRecent.RecentWorkspaces) != 5 {
		t.Fatalf("expected 5 recent workspaces, got %d", len(cfgAfterRecent.RecentWorkspaces))
	}

	cache := ModelCache{
		ProviderGemini: {
			FetchedAt: "2026-11-28T21:10:00+09:00",
			Models: []ModelSpec{
				{Provider: ProviderGemini, ID: "dynamic-model-1", SpecsSource: "api"},
			},
		},
	}
	if err := store.SaveModelCache(cache); err != nil {
		t.Fatalf("SaveModelCache: %v", err)
	}
	gotCache, err := store.LoadModelCache()
	if err != nil {
		t.Fatalf("LoadModelCache: %v", err)
	}
	if len(gotCache[ProviderGemini].Models) != 1 || gotCache[ProviderGemini].Models[0].ID != "dynamic-model-1" {
		t.Fatalf("unexpected cached models: %+v", gotCache)
	}
}

func TestSessionStoreCRUDAndValidation(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	store := NewSessionStore(paths)

	// Path traversal attempts must fail validation.
	if _, err := store.Load("../evil", "sess_1"); !errors.Is(err, ErrInvalidSessionID) {
		t.Fatalf("expected ErrInvalidSessionID for workspaceHash traversal, got %v", err)
	}
	if _, err := store.Load("ws_123", "..\\bad"); !errors.Is(err, ErrInvalidSessionID) {
		t.Fatalf("expected ErrInvalidSessionID for sessionID traversal, got %v", err)
	}

	s1 := ChatSession{
		SessionID:     "sess_01",
		WorkspaceHash: "ws_abc123",
		Title:         "First Review",
		Mode:          ModeReview,
		Messages: []ChatMessage{
			{MessageID: "m1", Role: "user", Mode: ModeReview, Content: "Check auth", CreatedAt: "2026-11-28T21:00:00+09:00"},
		},
		CreatedAt: "2026-11-28T21:00:00+09:00",
		UpdatedAt: "2026-11-28T21:01:00+09:00",
	}
	s2 := ChatSession{
		SessionID:     "sess_02",
		WorkspaceHash: "ws_abc123",
		Title:         "Second Design",
		Mode:          ModeDesign,
		CreatedAt:     "2026-11-28T21:05:00+09:00",
		UpdatedAt:     "2026-11-28T21:06:00+09:00",
	}
	if err := store.Save(s1); err != nil {
		t.Fatalf("Save s1: %v", err)
	}
	if err := store.Save(s2); err != nil {
		t.Fatalf("Save s2: %v", err)
	}

	list, err := store.List("ws_abc123")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 || list[0].SessionID != "sess_02" {
		t.Fatalf("expected newest-first list [sess_02, sess_01], got %+v", list)
	}

	loaded, err := store.Load("ws_abc123", "sess_01")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(loaded.Messages) != 1 || loaded.Messages[0].Content != "Check auth" {
		t.Fatalf("unexpected loaded messages: %+v", loaded.Messages)
	}

	if err := store.Delete("ws_abc123", "sess_01"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	listAfter, err := store.List("ws_abc123")
	if err != nil {
		t.Fatalf("List after delete: %v", err)
	}
	if len(listAfter) != 1 || listAfter[0].SessionID != "sess_02" {
		t.Fatalf("unexpected list after delete: %+v", listAfter)
	}
}

func TestPromptProfileStoreCRUDAndBuiltinLock(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	store := NewPromptProfileStore(paths)

	list, err := store.List()
	if err != nil {
		t.Fatalf("initial List: %v", err)
	}
	if len(list) < 3 || list[0].ID != DefaultPromptProfileID || !list[0].IsBuiltin {
		t.Fatalf("expected >=3 seeded profiles starting with builtin_default, got %+v", list)
	}

	if err := store.Delete(DefaultPromptProfileID); !errors.Is(err, ErrBuiltinProfileLocked) {
		t.Fatalf("expected ErrBuiltinProfileLocked deleting builtin_default, got %v", err)
	}

	if _, err := store.Save(PromptProfile{Name: "Empty", Content: "   "}); err == nil {
		t.Fatal("expected error saving empty content")
	}
	oversize := strings.Repeat("a", MaxPromptProfileBytes+1)
	if _, err := store.Save(PromptProfile{Name: "Huge", Content: oversize}); err == nil {
		t.Fatal("expected error saving oversize prompt profile")
	}

	created, err := store.Save(PromptProfile{
		Name:        "성능 리뷰어",
		Description: "할당·락 경합 분석",
		Content:     "메모리 할당과 뮤텍스 경합 위주로 검토하라.",
	})
	if err != nil {
		t.Fatalf("Save create: %v", err)
	}
	if created.ID == "" || created.IsBuiltin {
		t.Fatalf("unexpected created profile: %+v", created)
	}

	created.Content = "수정된 마스터 프롬프트"
	updated, err := store.Save(created)
	if err != nil {
		t.Fatalf("Save update: %v", err)
	}
	if updated.ID != created.ID || updated.Content != "수정된 마스터 프롬프트" {
		t.Fatalf("unexpected updated profile: %+v", updated)
	}

	got, err := store.Get(created.ID)
	if err != nil || got.Content != "수정된 마스터 프롬프트" {
		t.Fatalf("Get: got=%+v err=%v", got, err)
	}

	if err := store.Delete(created.ID); err != nil {
		t.Fatalf("Delete custom profile: %v", err)
	}
	if _, err := store.Get(created.ID); !errors.Is(err, ErrPromptProfileNotFound) {
		t.Fatalf("expected ErrPromptProfileNotFound after delete, got %v", err)
	}
}

func TestLegacyConfigAutoLoadWorkspaceRulesDefault(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	legacyJSON := `{
  "schemaVersion": 1,
  "activeProvider": "gemini",
  "activeModelKey": "gemini:m1",
  "activeReasoningLevel": "high"
}`
	if err := os.WriteFile(paths.ConfigFile, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewConfigStore(paths)
	cfg, err := store.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !cfg.AutoLoadWorkspaceRules {
		t.Fatal("expected legacy config without autoLoadWorkspaceRules to default true")
	}
	if cfg.ActivePromptProfileID != DefaultPromptProfileID {
		t.Fatalf("expected legacy config ActivePromptProfileID=%q, got %q", DefaultPromptProfileID, cfg.ActivePromptProfileID)
	}
}
