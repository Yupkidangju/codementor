package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
)

var safeIDRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// ErrInvalidSessionID indicates a workspaceHash or sessionID failed path-safety validation.
var ErrInvalidSessionID = errors.New("invalid session or workspace identifier")

// AttachmentInput records a user-attached file included in a chat turn.
type AttachmentInput struct {
	RelPath   string          `json:"relPath"`
	Kind      AttachmentKind  `json:"kind"`
	Transport IngestTransport `json:"transport"`
	MimeType  string          `json:"mimeType"`
	SizeBytes int64           `json:"sizeBytes"`
}

// ToolReadRecord captures a single read-only tool invocation made by the advisor.
type ToolReadRecord struct {
	ToolName   string `json:"toolName"`
	RelPath    string `json:"relPath"`
	LineRange  string `json:"lineRange"`
	BytesRead  int    `json:"bytesRead"`
	DurationMs int64  `json:"durationMs"`
}

// SearchSourceItem records one cited web search/extract source returned by an engine.
type SearchSourceItem struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet,omitempty"`
}

// SearchReadRecord captures a single web_search or web_extract call made during an advisor turn.
type SearchReadRecord struct {
	ToolName      string             `json:"toolName"` // "web_search" | "web_extract"
	EngineID      string             `json:"engineId"`
	FallbackFrom  string             `json:"fallbackFrom,omitempty"`
	QueryOrURL    string             `json:"queryOrUrl"`
	ResultCount   int                `json:"resultCount"`
	Sources       []SearchSourceItem `json:"sources,omitempty"`
	BytesReturned int                `json:"bytesReturned"`
	DurationMs    int64              `json:"durationMs"`
	ErrorCode     string             `json:"errorCode,omitempty"`
}

// SkillReadRecord captures a single read_skill or read_skill_resource call made during an advisor turn.
type SkillReadRecord struct {
	ToolName   string `json:"toolName"` // "read_skill" | "read_skill_resource"
	SkillName  string `json:"skillName"`
	RelPath    string `json:"relPath,omitempty"`
	BytesRead  int    `json:"bytesRead"`
	DurationMs int64  `json:"durationMs"`
	ErrorCode  string `json:"errorCode,omitempty"`
}

// RemoteFileRef tracks a file uploaded via Gemini Files API along with its content digest and local TTL guard.
type RemoteFileRef struct {
	LocalRelPath  string          `json:"localRelPath"`
	RemoteName    string          `json:"remoteName"`
	FileURI       string          `json:"fileUri"`
	MimeType      string          `json:"mimeType"`
	ContentSHA256 string          `json:"contentSha256,omitempty"`
	State         RemoteFileState `json:"state"`
	UploadedAt    string          `json:"uploadedAt"`
	ExpiresAt     string          `json:"expiresAt"`
	DeleteError   string          `json:"deleteError,omitempty"`
}

// TokenUsage stores per-message and session token accounting returned by a provider.
type TokenUsage struct {
	InputTokens      int `json:"inputTokens"`
	OutputTokens     int `json:"outputTokens"`
	ThoughtTokens    int `json:"thoughtTokens"`
	CachedReadTokens int `json:"cachedReadTokens"`
	CacheWriteTokens int `json:"cacheWriteTokens"`
	TotalTokens      int `json:"totalTokens"`
	ContextTokens    int `json:"contextTokens"`
}

// HandoffActionRecord records an automated handoff file write performed during a turn.
type HandoffActionRecord struct {
	Action   string `json:"action"` // "created" | "updated"
	DocID    string `json:"docId"`
	FileName string `json:"fileName"`
	RelPath  string `json:"relPath"`
	Title    string `json:"title"`
}

// SkillDraftRecord persists a proposed SKILL.md draft card attached to an assistant turn (DBG-F018).
type SkillDraftRecord struct {
	Name             string            `json:"name"`
	Description      string            `json:"description"`
	License          string            `json:"license,omitempty"`
	Compatibility    string            `json:"compatibility,omitempty"`
	Metadata         map[string]string `json:"metadata,omitempty"`
	AllowedTools     []string          `json:"allowedTools,omitempty"`
	Body             string            `json:"body"`
	Resources        map[string]string `json:"resources,omitempty"`
	RawMarkdown      string            `json:"rawMarkdown"`
	Valid            bool              `json:"valid"`
	ValidationErrors []string          `json:"validationErrors,omitempty"`
}

// BrowserReadRecord captures metadata for one browser observation or safe UI interaction call.
// Privacy/storage invariant: zero image binary or base64 data is persisted to session JSON.
type BrowserReadRecord struct {
	ToolName    string `json:"toolName"`
	Mode        string `json:"mode"`
	Action      string `json:"action,omitempty"`
	URL         string `json:"url"`
	Viewport    string `json:"viewport,omitempty"`
	StatusCode  int    `json:"statusCode,omitempty"`
	ConsoleErrs int    `json:"consoleErrs,omitempty"`
	NetworkErrs int    `json:"networkErrs,omitempty"`
	BytesRead   int    `json:"bytesRead"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	CaptureID   string `json:"captureId,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
	DurationMs  int64  `json:"durationMs"`
	ErrorCode   string `json:"errorCode,omitempty"`
}

// ChatMessage represents a single user or advisor message in a session.
type ChatMessage struct {
	MessageID         string                `json:"messageId"`
	Role              string                `json:"role"` // "user" | "assistant"
	Mode              AdvisorModeID         `json:"mode"`
	ModelID           string                `json:"modelId,omitempty"`
	ReasoningLevel    ReasoningLevel        `json:"reasoningLevel,omitempty"`
	PromptProfileID   string                `json:"promptProfileId,omitempty"`
	PromptProfileName string                `json:"promptProfileName,omitempty"`
	Status            string                `json:"status,omitempty"` // "" | "complete" | "truncated" | "blocked" | "cancelled" | "error"
	FinishReason      string                `json:"finishReason,omitempty"`
	ErrorMessage      string                `json:"errorMessage,omitempty"`
	Content           string                `json:"content"`
	ThoughtContent    string                `json:"thoughtContent,omitempty"`
	Attachments       []AttachmentInput     `json:"attachments,omitempty"`
	ToolReads         []ToolReadRecord      `json:"toolReads,omitempty"`
	SearchReads       []SearchReadRecord    `json:"searchReads,omitempty"`
	SkillReads        []SkillReadRecord     `json:"skillReads,omitempty"`
	SkillDrafts       []SkillDraftRecord    `json:"skillDrafts,omitempty"`
	BrowserReads      []BrowserReadRecord   `json:"browserReads,omitempty"`
	HandoffActions    []HandoffActionRecord `json:"handoffActions,omitempty"`
	Usage             *TokenUsage           `json:"usage,omitempty"`
	CreatedAt         string                `json:"createdAt"`
}

// ChatSession persists a conversation, pinned prefix map & workspace rules, cumulative telemetry, and remote file refs.
type ChatSession struct {
	SessionID                string          `json:"sessionId"`
	WorkspaceHash            string          `json:"workspaceHash"`
	Title                    string          `json:"title"`
	Mode                     AdvisorModeID   `json:"mode"`
	ProviderID               ProviderID      `json:"providerId,omitempty"`
	ModelID                  string          `json:"modelId,omitempty"`
	ReasoningLevel           ReasoningLevel  `json:"reasoningLevel,omitempty"`
	PromptProfileID          string          `json:"promptProfileId,omitempty"`
	PinnedProjectMap             string          `json:"pinnedProjectMap,omitempty"`
	PinnedProjectMapToks         int             `json:"pinnedProjectMapToks,omitempty"`
	PinnedWorkspaceRules         string          `json:"pinnedWorkspaceRules,omitempty"`
	PinnedWorkspaceRulesToks     int             `json:"pinnedWorkspaceRulesToks,omitempty"`
	PinnedWorkspaceRuleFiles     []string        `json:"pinnedWorkspaceRuleFiles,omitempty"`
	PinnedWorkspaceRulesCaptured bool            `json:"pinnedWorkspaceRulesCaptured,omitempty"`
	SessionUsage                 TokenUsage      `json:"sessionUsage"`
	Messages                 []ChatMessage   `json:"messages"`
	RemoteFiles              []RemoteFileRef `json:"remoteFiles,omitempty"`
	CreatedAt                string          `json:"createdAt"`
	UpdatedAt                string          `json:"updatedAt"`
}

// SessionSummary provides lightweight metadata and usage summary for listing sessions.
type SessionSummary struct {
	SessionID             string         `json:"sessionId"`
	Title                 string         `json:"title"`
	Mode                  AdvisorModeID  `json:"mode"`
	ModelID               string         `json:"modelId,omitempty"`
	ReasoningLevel        ReasoningLevel `json:"reasoningLevel,omitempty"`
	MessageCount          int            `json:"messageCount"`
	TotalInputTokens      int            `json:"totalInputTokens"`
	TotalCachedReadTokens int            `json:"totalCachedReadTokens"`
	TotalOutputTokens     int            `json:"totalOutputTokens"`
	ContextTokens         int            `json:"contextTokens"`
	UpdatedAt             string         `json:"updatedAt"`
}

// SessionStore persists chat sessions under %LOCALAPPDATA%\CodeMentor\sessions\<workspaceHash>\.
type SessionStore struct {
	paths         Paths
	mu            sync.Mutex
	textSanitizer func(string) string
}

// NewSessionStore constructs a SessionStore bound to paths.
func NewSessionStore(paths Paths) *SessionStore {
	return &SessionStore{paths: paths}
}

// SetTextSanitizer configures a secret-redaction filter applied defensively before persisting session records.
func (s *SessionStore) SetTextSanitizer(fn func(string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.textSanitizer = fn
}

// List returns summaries of saved sessions for workspaceHash sorted newest-first.
func (s *SessionStore) List(workspaceHash string) ([]SessionSummary, error) {
	if !safeIDRegex.MatchString(workspaceHash) {
		return nil, ErrInvalidSessionID
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	dir := filepath.Join(s.paths.SessionsDir, workspaceHash)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []SessionSummary{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read sessions dir: %w", err)
	}

	summaries := make([]SessionSummary, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var sess ChatSession
		if err := json.Unmarshal(raw, &sess); err != nil {
			continue
		}
		summaries = append(summaries, SessionSummary{
			SessionID:             sess.SessionID,
			Title:                 sess.Title,
			Mode:                  sess.Mode,
			ModelID:               sess.ModelID,
			ReasoningLevel:        sess.ReasoningLevel,
			MessageCount:          len(sess.Messages),
			TotalInputTokens:      sess.SessionUsage.InputTokens,
			TotalCachedReadTokens: sess.SessionUsage.CachedReadTokens,
			TotalOutputTokens:     sess.SessionUsage.OutputTokens,
			ContextTokens:         sess.SessionUsage.ContextTokens,
			UpdatedAt:             sess.UpdatedAt,
		})
	}

	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].UpdatedAt > summaries[j].UpdatedAt
	})
	return summaries, nil
}

// Load reads a specific session JSON file.
func (s *SessionStore) Load(workspaceHash, sessionID string) (ChatSession, error) {
	path, err := s.sessionFilePath(workspaceHash, sessionID)
	if err != nil {
		return ChatSession{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return loadSessionUnlocked(path)
}

func loadSessionUnlocked(path string) (ChatSession, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ChatSession{}, fmt.Errorf("read session: %w", err)
	}
	var sess ChatSession
	if err := json.Unmarshal(raw, &sess); err != nil {
		return ChatSession{}, fmt.Errorf("parse session: %w", err)
	}
	return sess, nil
}

func saveSessionUnlocked(path string, sess ChatSession, sanitizer func(string) string) error {
	if sanitizer != nil && len(sess.Messages) > 0 {
		cleanMsgs := make([]ChatMessage, len(sess.Messages))
		copy(cleanMsgs, sess.Messages)
		for i := range cleanMsgs {
			if len(cleanMsgs[i].BrowserReads) > 0 {
				readsCopy := make([]BrowserReadRecord, len(cleanMsgs[i].BrowserReads))
				copy(readsCopy, cleanMsgs[i].BrowserReads)
				for j := range readsCopy {
					readsCopy[j].URL = sanitizer(readsCopy[j].URL)
				}
				cleanMsgs[i].BrowserReads = readsCopy
			}
		}
		sess.Messages = cleanMsgs
	}

	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal session: %w", err)
	}
	return AtomicWriteFile(path, data, 0o600)
}

// Save atomically persists sess to disk.
func (s *SessionStore) Save(sess ChatSession) error {
	path, err := s.sessionFilePath(sess.WorkspaceHash, sess.SessionID)
	if err != nil {
		return err
	}

	s.mu.Lock()
	sanitizer := s.textSanitizer
	defer s.mu.Unlock()

	return saveSessionUnlocked(path, sess, sanitizer)
}

// Update atomically loads an existing session under SessionStore's lock, applies mutate,
// and writes the updated session back without recreating a deleted file (FIN-F001).
func (s *SessionStore) Update(workspaceHash, sessionID string, mutate func(*ChatSession) error) (ChatSession, error) {
	path, err := s.sessionFilePath(workspaceHash, sessionID)
	if err != nil {
		return ChatSession{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	sess, err := loadSessionUnlocked(path)
	if err != nil {
		return ChatSession{}, err
	}
	if mutate != nil {
		if err := mutate(&sess); err != nil {
			return ChatSession{}, err
		}
	}
	if err := saveSessionUnlocked(path, sess, s.textSanitizer); err != nil {
		return ChatSession{}, err
	}
	return sess, nil
}

// Delete removes the session JSON file from disk if present.
func (s *SessionStore) Delete(workspaceHash, sessionID string) error {
	path, err := s.sessionFilePath(workspaceHash, sessionID)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s *SessionStore) sessionFilePath(workspaceHash, sessionID string) (string, error) {
	if !safeIDRegex.MatchString(workspaceHash) || !safeIDRegex.MatchString(sessionID) {
		return "", ErrInvalidSessionID
	}
	return filepath.Join(s.paths.SessionsDir, workspaceHash, sessionID+".json"), nil
}

// Count returns the number of valid persisted chat sessions for workspaceHash.
func (s *SessionStore) Count(workspaceHash string) int {
	if !safeIDRegex.MatchString(workspaceHash) {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	dir := filepath.Join(s.paths.SessionsDir, workspaceHash)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if rerr != nil {
			continue
		}
		var sess ChatSession
		if json.Unmarshal(raw, &sess) != nil {
			continue
		}
		count++
	}
	return count
}

// ListWorkspaceHashes returns all valid session directory hashes currently stored under SessionsDir.
func (s *SessionStore) ListWorkspaceHashes() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.paths.SessionsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read sessions root: %w", err)
	}
	var out []string
	for _, entry := range entries {
		if !entry.IsDir() || !safeIDRegex.MatchString(entry.Name()) {
			continue
		}
		out = append(out, entry.Name())
	}
	return out, nil
}

// MigrateWorkspace safely moves sessions from oldHash to newHash without duplicating or overwriting existing files (IMP-F016).
func (s *SessionStore) MigrateWorkspace(oldHash, newHash string) (int, error) {
	if !safeIDRegex.MatchString(oldHash) || !safeIDRegex.MatchString(newHash) {
		return 0, ErrInvalidSessionID
	}
	if oldHash == newHash {
		return 0, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	oldDir := filepath.Join(s.paths.SessionsDir, oldHash)
	entries, err := os.ReadDir(oldDir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read legacy sessions dir: %w", err)
	}

	newDir := filepath.Join(s.paths.SessionsDir, newHash)
	moved := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".json" {
			continue
		}
		oldPath := filepath.Join(oldDir, name)
		newPath := filepath.Join(newDir, name)
		// Never overwrite or duplicate an existing session in newDir.
		if _, serr := os.Stat(newPath); serr == nil {
			continue
		}
		raw, rerr := os.ReadFile(oldPath)
		if rerr != nil {
			return moved, fmt.Errorf("read legacy session %s: %w", name, rerr)
		}
		var sess ChatSession
		if jerr := json.Unmarshal(raw, &sess); jerr != nil {
			// Leave corrupt/unknown JSON untouched instead of deleting user files.
			continue
		}
		sess.WorkspaceHash = newHash
		data, merr := json.MarshalIndent(sess, "", "  ")
		if merr != nil {
			return moved, fmt.Errorf("marshal migrated session %s: %w", name, merr)
		}
		if werr := AtomicWriteFile(newPath, data, 0o600); werr != nil {
			return moved, fmt.Errorf("write migrated session %s: %w", name, werr)
		}
		if rerr := os.Remove(oldPath); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			_ = os.Remove(newPath)
			return moved, fmt.Errorf("remove migrated legacy session %s: %w", name, rerr)
		}
		moved++
	}
	_ = os.Remove(oldDir) // Succeeds only when oldDir is completely empty.
	return moved, nil
}
