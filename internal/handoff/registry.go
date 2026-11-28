package handoff

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"codementor/internal/session"
)

// RegistryRecord stores ownership metadata for one CodeMentor-created handoff document.
// Spec: §14.3.
type RegistryRecord struct {
	DocID         string `json:"docId"`
	WorkspaceHash string `json:"workspaceHash"`
	FileName      string `json:"fileName"`
	RelPath       string `json:"relPath"`
	CanonicalPath string `json:"canonicalPath"`
	Title         string `json:"title"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"sizeBytes"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// RegistryFile is persisted at %LOCALAPPDATA%\CodeMentor\handoff_registry.json.
type RegistryFile struct {
	SchemaVersion int              `json:"schemaVersion"`
	Documents     []RegistryRecord `json:"documents"`
}

// RegistryStore manages atomic persistence of handoff_registry.json.
type RegistryStore struct {
	path string
	mu   sync.Mutex
}

// NewRegistryStore constructs a RegistryStore backed by path.
func NewRegistryStore(path string) *RegistryStore {
	return &RegistryStore{path: path}
}

func (r *RegistryStore) loadLocked() (RegistryFile, error) {
	raw, err := os.ReadFile(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return RegistryFile{SchemaVersion: 1, Documents: []RegistryRecord{}}, nil
	}
	if err != nil {
		return RegistryFile{}, fmt.Errorf("read handoff_registry.json: %w", err)
	}
	var reg RegistryFile
	if err := json.Unmarshal(raw, &reg); err != nil {
		return RegistryFile{}, fmt.Errorf("parse handoff_registry.json: %w", err)
	}
	if reg.SchemaVersion == 0 {
		reg.SchemaVersion = 1
	}
	if reg.Documents == nil {
		reg.Documents = []RegistryRecord{}
	}
	return reg, nil
}

func (r *RegistryStore) saveLocked(reg RegistryFile) error {
	if reg.SchemaVersion == 0 {
		reg.SchemaVersion = 1
	}
	data, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal handoff_registry.json: %w", err)
	}
	return session.AtomicWriteFile(r.path, data, 0o600)
}
