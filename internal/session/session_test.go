package session

import (
	"errors"
	"fmt"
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
	if cfg.Window.Width != DefaultWindowWidth || cfg.Window.Height != DefaultWindowHeight ||
		cfg.Window.LayoutVersion != CurrentWindowLayoutVersion ||
		cfg.Window.RightPanelWidth != DefaultRightPanelWidth || cfg.Window.RightPanelCollapsed {
		t.Fatalf("unexpected default window preferences: %+v", cfg.Window)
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

func TestLastWorkspacePersistenceAndLegacyMigration(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	store := NewConfigStore(paths)

	ws1 := filepath.Join(t.TempDir(), "proj-one")
	ws2 := filepath.Join(t.TempDir(), "proj-two")

	// 1. AddRecentWorkspace sets LastWorkspace and RecentWorkspaces.
	cfg, err := store.AddRecentWorkspace(ws1)
	if err != nil {
		t.Fatalf("AddRecentWorkspace: %v", err)
	}
	if cfg.LastWorkspace != filepath.Clean(ws1) || len(cfg.RecentWorkspaces) != 1 {
		t.Fatalf("unexpected config after AddRecentWorkspace: %+v", cfg)
	}

	// 2. Explicit SetLastWorkspace("") keeps empty lastWorkspace even on reload (no legacy re-migration).
	if _, err := store.SetLastWorkspace(""); err != nil {
		t.Fatalf("SetLastWorkspace empty: %v", err)
	}
	raw, err := os.ReadFile(paths.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"lastWorkspace": ""`) {
		t.Fatalf("expected explicit empty lastWorkspace in JSON, got:\n%s", string(raw))
	}
	reloaded, err := store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.LastWorkspace != "" || len(reloaded.RecentWorkspaces) != 1 {
		t.Fatalf("expected explicit close state preserved without re-migration, got %+v", reloaded)
	}

	// 3. RemoveWorkspacePath & PruneInvalidWorkspaces clean dead entries cleanly.
	_, _ = store.AddRecentWorkspace(ws2)
	_, err = store.RemoveWorkspacePath(ws2)
	if err != nil {
		t.Fatalf("RemoveWorkspacePath: %v", err)
	}
	afterRemove, _ := store.LoadConfig()
	if afterRemove.LastWorkspace != "" || len(afterRemove.RecentWorkspaces) != 1 || afterRemove.RecentWorkspaces[0] != filepath.Clean(ws1) {
		t.Fatalf("unexpected state after RemoveWorkspacePath: %+v", afterRemove)
	}
	_, _ = store.AddRecentWorkspace(ws2)
	pruned, changed, err := store.PruneInvalidWorkspaces(func(p string) bool { return p == filepath.Clean(ws1) })
	if err != nil || !changed {
		t.Fatalf("PruneInvalidWorkspaces: changed=%v err=%v", changed, err)
	}
	if pruned.LastWorkspace != "" || len(pruned.RecentWorkspaces) != 1 || pruned.RecentWorkspaces[0] != filepath.Clean(ws1) {
		t.Fatalf("unexpected pruned config: %+v", pruned)
	}

	// 4. Legacy JSON missing "lastWorkspace" key migrates once from recentWorkspaces[0].
	legacyPaths := NewPaths(t.TempDir())
	_ = legacyPaths.EnsureDirs()
	legacyJSON := `{"schemaVersion":1,"recentWorkspaces":["` + strings.ReplaceAll(ws1, `\`, `\\`) + `"]}`
	if err := os.WriteFile(legacyPaths.ConfigFile, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	legacyStore := NewConfigStore(legacyPaths)
	migrated, err := legacyStore.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if migrated.LastWorkspace != filepath.Clean(ws1) {
		t.Fatalf("expected 1-time legacy migration of LastWorkspace=%q, got %q", filepath.Clean(ws1), migrated.LastWorkspace)
	}
}

func TestPhase1PathsSearchConfigAndSearchReads(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	for _, dir := range []string{paths.SkillsDir, paths.ReposDir, paths.RemoteHandoffsDir} {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("expected dir %s created: err=%v", dir, err)
		}
	}
	if !strings.HasSuffix(paths.KnownHostsFile, "known_hosts") {
		t.Fatalf("unexpected KnownHostsFile: %q", paths.KnownHostsFile)
	}

	// Legacy config missing search field gets safe defaults.
	if err := os.WriteFile(paths.ConfigFile, []byte(`{"schemaVersion":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgStore := NewConfigStore(paths)
	cfg, err := cfgStore.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Search.ActiveEngine != "" || cfg.Search.AutoFallback || cfg.Search.MaxResults != 5 || len(cfg.Search.FallbackOrder) != 5 {
		t.Fatalf("unexpected default SearchConfig: %+v", cfg.Search)
	}

	// Normalization clamps MaxResults and rejects unknown engine IDs.
	norm := NormalizeSearchConfig(SearchConfig{
		ActiveEngine:  "unknown",
		AutoFallback:  true,
		FallbackOrder: []string{"tavily", "bad", "tavily"},
		MaxResults:    99,
	})
	if norm.ActiveEngine != "" || !norm.AutoFallback || norm.MaxResults != 8 || len(norm.FallbackOrder) != 5 || norm.FallbackOrder[0] != "tavily" {
		t.Fatalf("unexpected normalized SearchConfig: %+v", norm)
	}

	// Session SearchReads round-trip.
	ss := NewSessionStore(paths)
	if err := ss.Save(ChatSession{
		SessionID:     "sess_search_1",
		WorkspaceHash: "ws_1234",
		Title:         "Search Test",
		Mode:          ModeReview,
		Messages: []ChatMessage{
			{
				MessageID: "m_a",
				Role:      "assistant",
				Mode:      ModeReview,
				Content:   "Found doc",
				SearchReads: []SearchReadRecord{
					{
						ToolName:      "web_search",
						EngineID:      "tavily",
						FallbackFrom:  "exa",
						QueryOrURL:    "wails v3 events",
						ResultCount:   1,
						BytesReturned: 512,
						DurationMs:    42,
						Sources: []SearchSourceItem{
							{Title: "Wails v3", URL: "https://v3.wails.io", Snippet: "Events docs"},
						},
					},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	loaded, err := ss.Load("ws_1234", "sess_search_1")
	if err != nil || len(loaded.Messages) != 1 || len(loaded.Messages[0].SearchReads) != 1 {
		t.Fatalf("unexpected reloaded session SearchReads: %+v err=%v", loaded, err)
	}
	if loaded.Messages[0].SearchReads[0].FallbackFrom != "exa" || loaded.Messages[0].SearchReads[0].Sources[0].URL != "https://v3.wails.io" {
		t.Fatalf("unexpected SearchReadRecord fields: %+v", loaded.Messages[0].SearchReads[0])
	}
}

func TestPhase2SkillsConfigAndSkillReads(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	if err := os.WriteFile(paths.ConfigFile, []byte(`{"schemaVersion":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgStore := NewConfigStore(paths)
	cfg, err := cfgStore.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Skills.EnabledIDs == nil || len(cfg.Skills.EnabledIDs) != 0 {
		t.Fatalf("expected non-nil empty Skills.EnabledIDs, got %+v", cfg.Skills)
	}

	norm := NormalizeSkillsConfig(SkillsConfig{
		EnabledIDs: []string{"Go-Review", "../escape", "bad--slug", "go-review", "api-audit", "-leading", "trailing-", ""},
	})
	if len(norm.EnabledIDs) != 2 || norm.EnabledIDs[0] != "api-audit" || norm.EnabledIDs[1] != "go-review" {
		t.Fatalf("unexpected NormalizeSkillsConfig: %+v", norm)
	}

	cfg.Skills = norm
	if err := cfgStore.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	reloadedCfg, err := cfgStore.LoadConfig()
	if err != nil || len(reloadedCfg.Skills.EnabledIDs) != 2 || reloadedCfg.Skills.EnabledIDs[1] != "go-review" {
		t.Fatalf("unexpected reloaded Skills config: %+v err=%v", reloadedCfg.Skills, err)
	}

	ss := NewSessionStore(paths)
	if err := ss.Save(ChatSession{
		SessionID:     "sess_skill_1",
		WorkspaceHash: "ws_skill_1",
		Title:         "Skill Test",
		Mode:          ModeReview,
		Messages: []ChatMessage{
			{
				MessageID: "m_sk",
				Role:      "assistant",
				Mode:      ModeReview,
				Content:   "Applied skill",
				SkillReads: []SkillReadRecord{
					{
						ToolName:   "read_skill_resource",
						SkillName:  "go-review",
						RelPath:    "references/checklist.md",
						BytesRead:  1024,
						DurationMs: 2,
					},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	loadedSess, err := ss.Load("ws_skill_1", "sess_skill_1")
	if err != nil || len(loadedSess.Messages) != 1 || len(loadedSess.Messages[0].SkillReads) != 1 {
		t.Fatalf("unexpected reloaded SkillReads: %+v err=%v", loadedSess, err)
	}
	if loadedSess.Messages[0].SkillReads[0].RelPath != "references/checklist.md" {
		t.Fatalf("unexpected SkillReadRecord: %+v", loadedSess.Messages[0].SkillReads[0])
	}
}

func TestPhase3GitConfigAndRecentRemoteRepos(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.ConfigFile, []byte(`{"schemaVersion":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewConfigStore(paths)
	cfg, err := store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Git.MaxRepoSizeMiB != 500 || len(cfg.Git.Hosts) != 2 || cfg.Git.Hosts[0].Host != "github.com" || cfg.Git.Hosts[1].Host != "gitlab.com" {
		t.Fatalf("unexpected default GitConfig: %+v", cfg.Git)
	}
	if cfg.RecentRemoteRepos == nil || len(cfg.RecentRemoteRepos) != 0 {
		t.Fatalf("expected non-nil empty RecentRemoteRepos, got %+v", cfg.RecentRemoteRepos)
	}

	norm := NormalizeGitConfig(GitConfig{
		CustomGitPath:  `C:\Git\cmd\git.exe`,
		MaxRepoSizeMiB: 9999,
		Hosts: []GitHostConfig{
			{Host: "GITLAB.INTERNAL.CORP", Platform: "gitlab", AuthMode: "vault_pat"},
			{Host: "../bad", Platform: "gitlab", AuthMode: "cli"},
			{Host: "gitlab.internal.corp", Platform: "custom", AuthMode: "invalid"},
		},
	})
	if norm.MaxRepoSizeMiB != 2048 || len(norm.Hosts) != 3 || norm.Hosts[0].Host != "gitlab.internal.corp" || norm.Hosts[0].AuthMode != "vault_pat" {
		t.Fatalf("unexpected normalized GitConfig: %+v", norm)
	}

	cfg.Git = norm
	if err := store.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	reloaded, err := store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Git.MaxRepoSizeMiB != 2048 || len(reloaded.Git.Hosts) != 3 {
		t.Fatalf("unexpected reloaded GitConfig: %+v", reloaded.Git)
	}

	for i := 0; i < 6; i++ {
		_, err = store.AddRecentRemoteRepo(RecentRemoteEntry{
			URL:          fmt.Sprintf("https://github.com/org/repo-%d.git", i),
			Host:         "github.com",
			RepoSlug:     fmt.Sprintf("org/repo-%d", i),
			Branch:       "main",
			Platform:     "github",
			LastOpenedAt: "2026-11-29T17:00:00+09:00",
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	afterRecents, _ := store.LoadConfig()
	if len(afterRecents.RecentRemoteRepos) != 5 || afterRecents.RecentRemoteRepos[0].RepoSlug != "org/repo-5" {
		t.Fatalf("expected capped 5 recent remotes newest first, got %+v", afterRecents.RecentRemoteRepos)
	}

	// IMP-F015: Keep separate port entries (:8443 vs :9443) in recent remotes while deduping trailing .git variance.
	portPaths := NewPaths(t.TempDir())
	if err := portPaths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	portStore := NewConfigStore(portPaths)
	if _, err := portStore.AddRecentRemoteRepo(RecentRemoteEntry{
		URL: "https://corp.local:8443/org/repo.git", Host: "corp.local", RepoSlug: "org/repo", Branch: "main", Platform: "gitlab", LastOpenedAt: "2026-11-29T18:00:00+09:00",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := portStore.AddRecentRemoteRepo(RecentRemoteEntry{
		URL: "https://corp.local:9443/org/repo.git", Host: "corp.local", RepoSlug: "org/repo", Branch: "main", Platform: "gitlab", LastOpenedAt: "2026-11-29T18:01:00+09:00",
	}); err != nil {
		t.Fatal(err)
	}
	updatedCfg, err := portStore.AddRecentRemoteRepo(RecentRemoteEntry{
		URL: "https://corp.local:8443/org/repo", Host: "corp.local", RepoSlug: "org/repo", Branch: "main", Platform: "gitlab", LastOpenedAt: "2026-11-29T18:02:00+09:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	list := updatedCfg.RecentRemoteRepos
	if len(list) != 2 || list[0].URL != "https://corp.local:8443/org/repo" || list[1].URL != "https://corp.local:9443/org/repo.git" {
		t.Fatalf("IMP-F015: expected :8443 and :9443 recent entries isolated & normalized dedupe, got %+v", list)
	}
}

func TestV071BrowserConfigRecentPreviewsAndSessionReads(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(paths.BrowserTmpDir, "browser_tmp") {
		t.Fatalf("expected BrowserTmpDir ending in browser_tmp, got %q", paths.BrowserTmpDir)
	}
	// EnsureDirs should NOT eagerly create browser_tmp until browser manager runs on demand.
	if _, err := os.Stat(paths.BrowserTmpDir); !os.IsNotExist(err) {
		t.Fatalf("expected browser_tmp not created eagerly by EnsureDirs, got err=%v", err)
	}

	// Legacy config missing browser section gets safe defaults.
	if err := os.WriteFile(paths.ConfigFile, []byte(`{"schemaVersion":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewConfigStore(paths)
	cfg, err := store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Browser.DefaultViewport != "desktop" || cfg.Browser.IdleTimeoutMinutes != 10 || cfg.Browser.AllowArbitraryPublicHttps {
		t.Fatalf("unexpected default BrowserConfig: %+v", cfg.Browser)
	}

	// Normalization clamps idle timeout 3..30 and falls back invalid viewports to desktop.
	norm := NormalizeBrowserConfig(BrowserConfig{
		CustomBrowserPath:         `  C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe  `,
		DefaultViewport:           "ultrawide",
		IdleTimeoutMinutes:        999,
		AllowArbitraryPublicHttps: true,
	})
	if norm.DefaultViewport != "desktop" || norm.IdleTimeoutMinutes != 30 || !norm.AllowArbitraryPublicHttps {
		t.Fatalf("unexpected normalized BrowserConfig: %+v", norm)
	}
	if low := NormalizeBrowserConfig(BrowserConfig{IdleTimeoutMinutes: 1, DefaultViewport: "MOBILE"}); low.IdleTimeoutMinutes != 3 || low.DefaultViewport != "mobile" {
		t.Fatalf("unexpected lower-bound normalized BrowserConfig: %+v", low)
	}

	// AddRecentLocalPreview validates strict loopback origins, dedupes, and caps at 5.
	if _, err := store.AddRecentLocalPreview("https://localhost:5173"); err == nil {
		t.Fatal("expected rejection of https local preview origin")
	}
	if _, err := store.AddRecentLocalPreview("http://192.168.0.10:5173"); err == nil {
		t.Fatal("expected rejection of non-loopback RFC1918 preview origin")
	}
	if _, err := store.AddRecentLocalPreview("http://localhost:5173/admin"); err == nil {
		t.Fatal("expected rejection of preview origin containing path")
	}
	for i := 0; i < 6; i++ {
		if _, err := store.AddRecentLocalPreview(fmt.Sprintf("http://localhost:%d/", 5170+i)); err != nil {
			t.Fatalf("AddRecentLocalPreview %d: %v", i, err)
		}
	}
	if _, err := store.AddRecentLocalPreview("HTTP://LOCALHOST:5171"); err != nil {
		t.Fatalf("AddRecentLocalPreview dedupe move-to-front: %v", err)
	}
	reloaded, err := store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.RecentLocalPreviews) != 5 || reloaded.RecentLocalPreviews[0] != "http://localhost:5171" {
		t.Fatalf("unexpected RecentLocalPreviews: %+v", reloaded.RecentLocalPreviews)
	}

	// Session BrowserReads metadata round-trip (zero binary persisted).
	ss := NewSessionStore(paths)
	if err := ss.Save(ChatSession{
		SessionID:     "sess_browser_1",
		WorkspaceHash: "ws_browser_1",
		Title:         "Browser Test",
		Mode:          ModeReview,
		Messages: []ChatMessage{
			{
				MessageID: "m_br",
				Role:      "assistant",
				Mode:      ModeReview,
				Content:   "Inspected preview",
				BrowserReads: []BrowserReadRecord{
					{
						ToolName:    "browser_screenshot",
						Mode:        "local_preview",
						Action:      "screenshot",
						URL:         "http://localhost:5173/",
						Viewport:    "desktop",
						StatusCode:  200,
						ConsoleErrs: 1,
						NetworkErrs: 1,
						BytesRead:   4096,
						Width:       1280,
						Height:      800,
						CaptureID:   "cap_1",
						MimeType:    "image/png",
						DurationMs:  120,
					},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	loadedSess, err := ss.Load("ws_browser_1", "sess_browser_1")
	if err != nil || len(loadedSess.Messages) != 1 || len(loadedSess.Messages[0].BrowserReads) != 1 {
		t.Fatalf("unexpected reloaded BrowserReads: %+v err=%v", loadedSess, err)
	}
	rec := loadedSess.Messages[0].BrowserReads[0]
	if rec.CaptureID != "cap_1" || rec.Width != 1280 || rec.ConsoleErrs != 1 || rec.Mode != "local_preview" {
		t.Fatalf("unexpected BrowserReadRecord fields: %+v", rec)
	}
}

func TestSessionStoreSaveSanitizesBrowserReadURLs(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	ss := NewSessionStore(paths)
	ss.SetTextSanitizer(func(s string) string {
		r := strings.NewReplacer(
			"SYNTHETIC_DEMO_KEY", "[REDACTED]",
			"sk-synthetic000123456", "[REDACTED]",
		)
		return r.Replace(s)
	})

	rawURL := "http://localhost:5173/preview?key=SYNTHETIC_DEMO_KEY&tab=layout&sk=sk-synthetic000123456"
	sess := ChatSession{
		SessionID:     "sess_sec_f016",
		WorkspaceHash: "ws_sec_f016",
		Title:         "Sanitize Check",
		Mode:          ModeReview,
		Messages: []ChatMessage{
			{
				MessageID: "m1",
				Role:      "assistant",
				Mode:      ModeReview,
				Content:   "ok",
				BrowserReads: []BrowserReadRecord{
					{
						ToolName:  "browser_screenshot",
						Mode:      "local_preview",
						Action:    "screenshot",
						URL:       rawURL,
						Viewport:  "desktop",
						CaptureID: "cap_sec_1",
						MimeType:  "image/png",
						Width:     1280,
						Height:    800,
						BytesRead: 1024,
					},
				},
			},
		},
	}

	if err := ss.Save(sess); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if sess.Messages[0].BrowserReads[0].URL != rawURL {
		t.Fatalf("expected Save not to mutate caller BrowserReads slice")
	}

	diskBytes, err := os.ReadFile(filepath.Join(paths.SessionsDir, "ws_sec_f016", "sess_sec_f016.json"))
	if err != nil {
		t.Fatal(err)
	}
	diskStr := string(diskBytes)
	for _, secretVal := range []string{"SYNTHETIC_DEMO_KEY", "sk-synthetic000123456"} {
		if strings.Contains(diskStr, secretVal) {
			t.Fatalf("SEC-F016 breach: secret value %q persisted in session JSON:\n%s", secretVal, diskStr)
		}
	}
	if !strings.Contains(diskStr, "http://localhost:5173/preview") || !strings.Contains(diskStr, "tab=layout") || !strings.Contains(diskStr, "[REDACTED]") {
		t.Fatalf("expected redacted URL with preserved origin and safe params, got:\n%s", diskStr)
	}
}

func TestWindowPreferencesLegacyMigrationAndPreservation(t *testing.T) {
	paths := NewPaths(t.TempDir())
	if err := paths.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	store := NewConfigStore(paths)

	// 1. Legacy v0.8.2 config omitting layoutVersion upgrades once to 1920x1080 + default panel state
	// while preserving alwaysOnTop and contentScalePct.
	legacyJSON := `{
  "schemaVersion": 1,
  "window": {
    "width": 420,
    "height": 680,
    "alwaysOnTop": true,
    "contentScalePct": 120
  }
}`
	if err := os.WriteFile(paths.ConfigFile, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, migrated, err := store.LoadConfigWithMigrationState()
	if err != nil {
		t.Fatalf("LoadConfigWithMigrationState legacy: %v", err)
	}
	if !migrated {
		t.Fatalf("expected migrated=true for legacy config without layoutVersion")
	}
	if cfg.Window.Width != DefaultWindowWidth || cfg.Window.Height != DefaultWindowHeight {
		t.Fatalf("expected promoted 1920x1080, got %+v", cfg.Window)
	}
	if cfg.Window.LayoutVersion != CurrentWindowLayoutVersion || cfg.Window.RightPanelWidth != DefaultRightPanelWidth || cfg.Window.RightPanelCollapsed {
		t.Fatalf("unexpected promoted layout fields: %+v", cfg.Window)
	}
	if !cfg.Window.AlwaysOnTop || cfg.Window.ContentScalePct != 120 {
		t.Fatalf("expected AlwaysOnTop=true and ContentScalePct=120 preserved, got %+v", cfg.Window)
	}

	// 2. LayoutVersion == 2 custom geometry & collapsed panel state are preserved across save/reload.
	cfg.Window.Width = 1440
	cfg.Window.Height = 900
	cfg.Window.RightPanelWidth = 560
	cfg.Window.RightPanelCollapsed = true
	if err := store.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig custom: %v", err)
	}

	reloaded, migrated2, err := store.LoadConfigWithMigrationState()
	if err != nil {
		t.Fatalf("LoadConfigWithMigrationState v2: %v", err)
	}
	if migrated2 {
		t.Fatalf("expected migrated=false on LayoutVersion=2 config")
	}
	if reloaded.Window.Width != 1440 || reloaded.Window.Height != 900 ||
		reloaded.Window.RightPanelWidth != 560 || !reloaded.Window.RightPanelCollapsed ||
		!reloaded.Window.AlwaysOnTop || reloaded.Window.ContentScalePct != 120 {
		t.Fatalf("unexpected reloaded custom WindowPreferences: %+v", reloaded.Window)
	}

	// 3. Out-of-range LayoutVersion == 2 values normalize safely.
	normSmall := NormalizeWindowPreferences(WindowPreferences{
		LayoutVersion:   CurrentWindowLayoutVersion,
		Width:           200,
		Height:          300,
		RightPanelWidth: 900,
	})
	if normSmall.Width != MinWindowWidth || normSmall.Height != MinWindowHeight || normSmall.RightPanelWidth != MaxRightPanelWidth {
		t.Fatalf("unexpected small/max normalization: %+v", normSmall)
	}
	normZero := NormalizeWindowPreferences(WindowPreferences{
		LayoutVersion: CurrentWindowLayoutVersion,
	})
	if normZero.Width != DefaultWindowWidth || normZero.Height != DefaultWindowHeight || normZero.RightPanelWidth != DefaultRightPanelWidth {
		t.Fatalf("unexpected zero normalization: %+v", normZero)
	}
}
