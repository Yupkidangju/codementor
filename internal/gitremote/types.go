package gitremote

import (
	"encoding/json"
	"errors"
	"fmt"

	"codementor/internal/workspace"
)

const (
	ErrCodeGitNotInstalled        = "ERR_GIT_NOT_INSTALLED"
	ErrCodeSSHHostKeyUnknown      = "ERR_SSH_HOST_KEY_UNKNOWN"
	ErrCodeGitRepoTooLarge        = "ERR_GIT_REPO_TOO_LARGE"
	ErrCodeGitInvalidURL          = "ERR_GIT_INVALID_URL"
	ErrCodeGitCacheRollbackFailed = "ERR_GIT_CACHE_ROLLBACK_FAILED"

	ProgressStageDiagnosing = "diagnosing"
	ProgressStageCloning    = "cloning"
	ProgressStageSyncing    = "syncing"
	ProgressStageScanning   = "scanning"
)

// ErrCacheRollbackFailed signals that replacing a mirror cache/metadata pair failed and could not
// cleanly restore the previous version on disk.
var ErrCacheRollbackFailed = errors.New(ErrCodeGitCacheRollbackFailed)

// GitToolStatus reports git.exe detection and version information.
type GitToolStatus struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
	Path      string `json:"path"`
}

// CLIToolStatus reports gh / glab CLI presence and non-secret authentication state.
type CLIToolStatus struct {
	Installed     bool   `json:"installed"`
	Authenticated bool   `json:"authenticated"`
	Account       string `json:"account"`
	Host          string `json:"host"`
	Path          string `json:"path"`
}

// SSHAgentStatus summarizes SSH agent keys and standard ~/.ssh/ key files without reading key material.
type SSHAgentStatus struct {
	Available   bool     `json:"available"`
	KeyCount    int      `json:"keyCount"`
	DefaultKeys []string `json:"defaultKeys,omitempty"`
}

// HostDiagStatus summarizes effective authentication readiness for one configured Git host.
type HostDiagStatus struct {
	Host                    string `json:"host"`
	Platform                string `json:"platform"`
	AuthMode                string `json:"authMode"`
	EffectiveAuth           string `json:"effectiveAuth"` // "cli" | "vault_pat" | "ssh_key" | "system" | "anonymous"
	Ready                   bool   `json:"ready"`
	PATConfigured           bool   `json:"patConfigured"`
	SSHPassphraseConfigured bool   `json:"sshPassphraseConfigured"`
	CLIAccount              string `json:"cliAccount,omitempty"`
}

// EnvDiagnosis is the 3-tier read-only Git environment diagnostic summary returned to the UI.
type EnvDiagnosis struct {
	Git      GitToolStatus    `json:"git"`
	GH       CLIToolStatus    `json:"gh"`
	GLab     CLIToolStatus    `json:"glab"`
	SSHAgent SSHAgentStatus   `json:"sshAgent"`
	Hosts    []HostDiagStatus `json:"hosts"`
}

// ParsedRepoURL represents a validated, normalized remote repository URL free of embedded credentials.
type ParsedRepoURL struct {
	RawURL        string                  `json:"rawUrl"`
	CleanURL      string                  `json:"cleanUrl"`
	Scheme        string                  `json:"scheme"` // "https" | "ssh"
	Host          string                  `json:"host"`   // lowercase host without port
	Port          int                     `json:"port"`   // optional port (e.g., 22, 2222, 443)
	RepoSlug      string                  `json:"repoSlug"`
	Branch        string                  `json:"branch"`
	Platform      string                  `json:"platform"` // "github" | "gitlab" | "custom"
	GroundingKind workspace.GroundingKind `json:"groundingKind"`
}

// TestResult reports live git ls-remote verification outcome for a configured host.
type TestResult struct {
	OK            bool   `json:"ok"`
	Host          string `json:"host"`
	EffectiveAuth string `json:"effectiveAuth"`
	Message       string `json:"message"`
	LatencyMs     int64  `json:"latencyMs"`
}

// CachedRepoMeta stores metadata for a local shallow mirror under %LOCALAPPDATA%\CodeMentor\repos\.
type CachedRepoMeta struct {
	RepoKey       string                  `json:"repoKey"`
	Host          string                  `json:"host"`
	RepoSlug      string                  `json:"repoSlug"`
	Branch        string                  `json:"branch"`
	CleanURL      string                  `json:"cleanUrl"`
	Platform      string                  `json:"platform"`
	GroundingKind workspace.GroundingKind `json:"groundingKind"`
	CommitSHA     string                  `json:"commitSha"`
	SyncedAt      string                  `json:"syncedAt"`
	CachePath     string                  `json:"cachePath"`
	SizeBytes     int64                   `json:"sizeBytes"`
}

// ProgressUpdate describes an incremental progress stage for UI feedback.
type ProgressUpdate struct {
	Stage   string `json:"stage"`
	Message string `json:"message"`
	Percent int    `json:"percent"`
}

// SSHHostKeyPrompt carries unverified SSH host fingerprint details for user TOFU confirmation.
type SSHHostKeyPrompt struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint"`
	KeyType     string `json:"keyType"`
}

// SSHHostKeyError signals that an SSH host is missing from CodeMentor's known_hosts file.
type SSHHostKeyError struct {
	Prompt SSHHostKeyPrompt
}

func (e *SSHHostKeyError) Error() string {
	b, _ := json.Marshal(e.Prompt)
	return fmt.Sprintf("%s|%s", ErrCodeSSHHostKeyUnknown, string(b))
}

// DisplayLabelForKind maps a GroundingKind to the uppercase WorkspaceStrip pill text.
func DisplayLabelForKind(kind workspace.GroundingKind) string {
	switch kind {
	case workspace.GroundingGitHub:
		return "GITHUB"
	case workspace.GroundingGitLab:
		return "GITLAB"
	case workspace.GroundingGitCustom:
		return "GIT"
	default:
		return "LOCAL"
	}
}
