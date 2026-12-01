package session

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const appDirName = "CodeMentor"

// Paths holds all application-owned local storage paths under %LOCALAPPDATA%\CodeMentor\.
// Decision: ADR-003 keeps all app state outside analyzed user folders.
type Paths struct {
	BaseDir             string
	VaultFile           string
	ConfigFile          string
	ModelCacheFile      string
	PromptProfilesFile  string
	HandoffRegistryFile string
	SessionsDir         string
	LogsDir             string
	SkillsDir           string
	ReposDir            string
	RemoteHandoffsDir   string
	KnownHostsFile      string
	BrowserTmpDir       string
}

// DefaultPaths resolves the per-user AppData directory for CodeMentor.
func DefaultPaths() (Paths, error) {
	var root string
	if runtime.GOOS == "windows" {
		root = os.Getenv("LOCALAPPDATA")
	}
	if root == "" {
		cfgDir, err := os.UserConfigDir()
		if err != nil {
			return Paths{}, fmt.Errorf("resolve app data dir: %w", err)
		}
		root = cfgDir
	}
	return NewPaths(filepath.Join(root, appDirName)), nil
}

// NewPaths builds deterministic Paths rooted at baseDir (used in runtime and tests).
func NewPaths(baseDir string) Paths {
	clean := filepath.Clean(baseDir)
	return Paths{
		BaseDir:             clean,
		VaultFile:           filepath.Join(clean, "vault.bin"),
		ConfigFile:          filepath.Join(clean, "config.json"),
		ModelCacheFile:      filepath.Join(clean, "model_cache.json"),
		PromptProfilesFile:  filepath.Join(clean, "prompt_profiles.json"),
		HandoffRegistryFile: filepath.Join(clean, "handoff_registry.json"),
		SessionsDir:         filepath.Join(clean, "sessions"),
		LogsDir:             filepath.Join(clean, "logs"),
		SkillsDir:           filepath.Join(clean, "skills"),
		ReposDir:            filepath.Join(clean, "repos"),
		RemoteHandoffsDir:   filepath.Join(clean, "remote_handoffs"),
		KnownHostsFile:      filepath.Join(clean, "known_hosts"),
		BrowserTmpDir:       filepath.Join(clean, "browser_tmp"),
	}
}

// EnsureDirs creates all application-owned state directories if absent.
func (p Paths) EnsureDirs() error {
	for _, dir := range []string{p.BaseDir, p.SessionsDir, p.LogsDir, p.SkillsDir, p.ReposDir, p.RemoteHandoffsDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create dir %s: %w", dir, err)
		}
	}
	return nil
}

// AtomicWriteFile writes data to a temporary sibling file, syncs it, and atomically replaces path.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("ensure parent dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	cleanup = false
	return nil
}
