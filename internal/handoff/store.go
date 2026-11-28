package handoff

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrHandoffExists   = errors.New("handoff file already exists (O_EXCL protected)")
	ErrHandoffNotOwned = errors.New("handoff document is not owned by CodeMentor")
	ErrHandoffConflict = errors.New("handoff document was modified externally")
)

// ConflictError provides the latest on-disk SHA-256 when an owned handoff file drifted externally.
type ConflictError struct {
	DocID             string
	ExpectedSHA256    string
	CurrentDiskSHA256 string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s: docId=%s expected=%s actual=%s",
		ErrHandoffConflict.Error(), e.DocID, e.ExpectedSHA256, e.CurrentDiskSHA256)
}

func (e *ConflictError) Unwrap() error {
	return ErrHandoffConflict
}

// HandoffDocMeta describes an owned handoff document for UI listing.
type HandoffDocMeta struct {
	DocID         string `json:"docId"`
	WorkspaceHash string `json:"workspaceHash"`
	FileName      string `json:"fileName"`
	RelPath       string `json:"relPath"`
	Title         string `json:"title"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"sizeBytes"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
	ExternalDrift bool   `json:"externalDrift"`
}

// HandoffDocDetail extends HandoffDocMeta with UTF-8 Markdown content.
type HandoffDocDetail struct {
	HandoffDocMeta
	Content string `json:"content"`
}

// CreateRequest requests creation of a brand-new handoff document via O_CREATE|O_EXCL.
type CreateRequest struct {
	WorkspaceRoot string
	WorkspaceHash string
	Slug          string
	Title         string
	Content       string
	Now           time.Time
}

// UpdateRequest requests updating an existing CodeMentor-owned handoff document.
type UpdateRequest struct {
	WorkspaceRoot      string
	WorkspaceHash      string
	DocID              string
	Title              string
	Content            string
	ExpectedSHA256     string
	ForceAfterConflict bool
	Now                time.Time
}

// DeleteRequest requests removing a CodeMentor-owned handoff document with SHA-256 identity check.
type DeleteRequest struct {
	WorkspaceRoot      string
	WorkspaceHash      string
	DocID              string
	ExpectedSHA256     string
	ForceAfterConflict bool
}

// Store implements controlled creation and ownership-verified updates/deletes confined to
// os.OpenRoot(<workspaceRoot>/_codementor_handoff/).
// Spec: §9.2, §11.2, SEC-F003.
type Store struct {
	registry *RegistryStore
}

// NewStore creates a Store backed by registryPath (%LOCALAPPDATA%\CodeMentor\handoff_registry.json).
func NewStore(registryPath string) *Store {
	return &Store{
		registry: NewRegistryStore(registryPath),
	}
}

func openHandoffDirRoot(workspaceRoot string, createIfMissing bool) (wsRoot *os.Root, hoRoot *os.Root, err error) {
	absRoot, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve workspace root: %w", err)
	}
	absRoot = filepath.Clean(absRoot)

	if rootInfo, lerr := os.Lstat(absRoot); lerr != nil {
		return nil, nil, lerr
	} else if isReparseOrSymlink(rootInfo) || !rootInfo.IsDir() {
		return nil, nil, ErrSymlinkRejected
	}

	wsRoot, err = os.OpenRoot(absRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("open workspace root: %w", err)
	}

	if createIfMissing {
		if mkErr := wsRoot.Mkdir(HandoffDirName, 0o755); mkErr != nil && !errors.Is(mkErr, os.ErrExist) {
			_ = wsRoot.Close()
			return nil, nil, fmt.Errorf("create handoff directory: %w", mkErr)
		}
	}

	dirInfo, lerr := wsRoot.Lstat(HandoffDirName)
	if lerr != nil {
		_ = wsRoot.Close()
		return nil, nil, lerr
	}
	if isReparseOrSymlink(dirInfo) || !dirInfo.IsDir() {
		_ = wsRoot.Close()
		return nil, nil, ErrSymlinkRejected
	}

	hoRoot, err = wsRoot.OpenRoot(HandoffDirName)
	if err != nil {
		_ = wsRoot.Close()
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
		return nil, nil, ErrSymlinkRejected
	}
	return wsRoot, hoRoot, nil
}

func readVerifiedRegularFile(hoRoot *os.Root, fileName string) ([]byte, error) {
	if err := ValidateFileName(fileName); err != nil {
		return nil, err
	}
	info, err := hoRoot.Lstat(fileName)
	if err != nil {
		return nil, err
	}
	if isReparseOrSymlink(info) || !info.Mode().IsRegular() {
		return nil, ErrSymlinkRejected
	}
	return hoRoot.ReadFile(fileName)
}

// Create lazily creates <workspaceRoot>/_codementor_handoff/ and writes a new file with O_CREATE|O_EXCL via os.Root.
func (s *Store) Create(req CreateRequest) (HandoffDocDetail, error) {
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}

	fileName, err := BuildFileName(now, req.Slug)
	if err != nil {
		return HandoffDocDetail{}, err
	}
	canonicalPath, relPath, err := EnsureSafePath(req.WorkspaceRoot, fileName)
	if err != nil {
		return HandoffDocDetail{}, err
	}

	wsRoot, hoRoot, err := openHandoffDirRoot(req.WorkspaceRoot, true)
	if err != nil {
		return HandoffDocDetail{}, err
	}
	defer func() {
		_ = hoRoot.Close()
		_ = wsRoot.Close()
	}()

	if _, lerr := hoRoot.Lstat(fileName); lerr == nil {
		return HandoffDocDetail{}, fmt.Errorf("%w: %s", ErrHandoffExists, relPath)
	}

	f, err := hoRoot.OpenFile(fileName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return HandoffDocDetail{}, fmt.Errorf("%w: %s", ErrHandoffExists, relPath)
		}
		return HandoffDocDetail{}, fmt.Errorf("create handoff file: %w", err)
	}

	data := []byte(req.Content)
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = hoRoot.Remove(fileName)
		return HandoffDocDetail{}, fmt.Errorf("write handoff file: %w", errors.Join(writeErr, syncErr, closeErr))
	}

	docID, err := newDocID()
	if err != nil {
		_ = hoRoot.Remove(fileName)
		return HandoffDocDetail{}, err
	}
	sumHex := sha256Hex(data)
	ts := now.Format(time.RFC3339)
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = req.Slug
	}

	rec := RegistryRecord{
		DocID:         docID,
		WorkspaceHash: req.WorkspaceHash,
		FileName:      fileName,
		RelPath:       relPath,
		CanonicalPath: canonicalPath,
		Title:         title,
		SHA256:        sumHex,
		SizeBytes:     int64(len(data)),
		CreatedAt:     ts,
		UpdatedAt:     ts,
	}

	s.registry.mu.Lock()
	defer s.registry.mu.Unlock()
	reg, err := s.registry.loadLocked()
	if err != nil {
		return HandoffDocDetail{}, err
	}
	reg.Documents = append(reg.Documents, rec)
	if err := s.registry.saveLocked(reg); err != nil {
		return HandoffDocDetail{}, err
	}

	return HandoffDocDetail{
		HandoffDocMeta: metaFromRecord(rec, false),
		Content:        req.Content,
	}, nil
}

// List returns owned handoff documents for workspaceHash along with live ExternalDrift status.
func (s *Store) List(workspaceRoot, workspaceHash string) ([]HandoffDocMeta, error) {
	s.registry.mu.Lock()
	reg, err := s.registry.loadLocked()
	s.registry.mu.Unlock()
	if err != nil {
		return nil, err
	}

	wsRoot, hoRoot, openErr := openHandoffDirRoot(workspaceRoot, false)
	if openErr != nil {
		if errors.Is(openErr, os.ErrNotExist) {
			return []HandoffDocMeta{}, nil
		}
		if errors.Is(openErr, ErrSymlinkRejected) {
			return nil, openErr
		}
		return []HandoffDocMeta{}, nil
	}
	defer func() {
		_ = hoRoot.Close()
		_ = wsRoot.Close()
	}()

	out := make([]HandoffDocMeta, 0)
	for _, rec := range reg.Documents {
		if rec.WorkspaceHash != workspaceHash {
			continue
		}
		diskBytes, rerr := readVerifiedRegularFile(hoRoot, rec.FileName)
		if rerr != nil {
			continue
		}
		drift := sha256Hex(diskBytes) != rec.SHA256
		out = append(out, metaFromRecord(rec, drift))
	}
	return out, nil
}

// Read returns an owned handoff document's content and verifies ownership, path safety, and drift.
func (s *Store) Read(workspaceRoot, workspaceHash, docID string) (HandoffDocDetail, error) {
	s.registry.mu.Lock()
	reg, err := s.registry.loadLocked()
	s.registry.mu.Unlock()
	if err != nil {
		return HandoffDocDetail{}, err
	}

	rec, found := findRecord(reg, docID, workspaceHash)
	if !found {
		return HandoffDocDetail{}, ErrHandoffNotOwned
	}

	wsRoot, hoRoot, err := openHandoffDirRoot(workspaceRoot, false)
	if err != nil {
		return HandoffDocDetail{}, err
	}
	defer func() {
		_ = hoRoot.Close()
		_ = wsRoot.Close()
	}()

	diskBytes, err := readVerifiedRegularFile(hoRoot, rec.FileName)
	if err != nil {
		if errors.Is(err, ErrSymlinkRejected) || errors.Is(err, ErrInvalidHandoffName) {
			return HandoffDocDetail{}, err
		}
		return HandoffDocDetail{}, fmt.Errorf("read handoff doc: %w", err)
	}
	drift := sha256Hex(diskBytes) != rec.SHA256

	return HandoffDocDetail{
		HandoffDocMeta: metaFromRecord(rec, drift),
		Content:        string(diskBytes),
	}, nil
}

// Update overwrites an owned handoff document inside os.Root only after verifying registry ownership,
// non-reparse identity, and SHA-256 conflict status.
func (s *Store) Update(req UpdateRequest) (HandoffDocDetail, error) {
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}

	s.registry.mu.Lock()
	defer s.registry.mu.Unlock()

	reg, err := s.registry.loadLocked()
	if err != nil {
		return HandoffDocDetail{}, err
	}

	idx := -1
	for i, d := range reg.Documents {
		if d.DocID == req.DocID && d.WorkspaceHash == req.WorkspaceHash {
			idx = i
			break
		}
	}
	if idx < 0 {
		return HandoffDocDetail{}, ErrHandoffNotOwned
	}

	rec := reg.Documents[idx]
	wsRoot, hoRoot, err := openHandoffDirRoot(req.WorkspaceRoot, false)
	if err != nil {
		return HandoffDocDetail{}, err
	}
	defer func() {
		_ = hoRoot.Close()
		_ = wsRoot.Close()
	}()

	diskBytes, err := readVerifiedRegularFile(hoRoot, rec.FileName)
	if err != nil {
		if errors.Is(err, ErrSymlinkRejected) || errors.Is(err, ErrInvalidHandoffName) {
			return HandoffDocDetail{}, err
		}
		return HandoffDocDetail{}, fmt.Errorf("read existing handoff doc: %w", err)
	}
	diskSHA := sha256Hex(diskBytes)

	expected := req.ExpectedSHA256
	if expected == "" {
		expected = rec.SHA256
	}
	if !req.ForceAfterConflict && (diskSHA != rec.SHA256 || diskSHA != expected) {
		return HandoffDocDetail{}, &ConflictError{
			DocID:             rec.DocID,
			ExpectedSHA256:    expected,
			CurrentDiskSHA256: diskSHA,
		}
	}

	newData := []byte(req.Content)
	if err := atomicWriteInRoot(hoRoot, rec.FileName, newData); err != nil {
		return HandoffDocDetail{}, err
	}

	rec.SHA256 = sha256Hex(newData)
	rec.SizeBytes = int64(len(newData))
	rec.UpdatedAt = now.Format(time.RFC3339)
	if t := strings.TrimSpace(req.Title); t != "" {
		rec.Title = t
	}
	reg.Documents[idx] = rec
	if err := s.registry.saveLocked(reg); err != nil {
		return HandoffDocDetail{}, err
	}

	return HandoffDocDetail{
		HandoffDocMeta: metaFromRecord(rec, false),
		Content:        req.Content,
	}, nil
}

// Delete removes a CodeMentor-owned handoff document after enforcing SHA-256 identity match.
func (s *Store) Delete(workspaceRoot, workspaceHash, docID string) error {
	return s.DeleteWithOptions(DeleteRequest{
		WorkspaceRoot: workspaceRoot,
		WorkspaceHash: workspaceHash,
		DocID:         docID,
	})
}

// DeleteWithOptions removes an owned handoff document inside os.Root after checking ownership,
// non-reparse regular file identity, and SHA-256 match (unless ForceAfterConflict is true).
func (s *Store) DeleteWithOptions(req DeleteRequest) error {
	s.registry.mu.Lock()
	defer s.registry.mu.Unlock()

	reg, err := s.registry.loadLocked()
	if err != nil {
		return err
	}

	idx := -1
	for i, d := range reg.Documents {
		if d.DocID == req.DocID && d.WorkspaceHash == req.WorkspaceHash {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrHandoffNotOwned
	}

	rec := reg.Documents[idx]
	if err := ValidateFileName(rec.FileName); err != nil {
		return err
	}

	wsRoot, hoRoot, openErr := openHandoffDirRoot(req.WorkspaceRoot, false)
	if openErr != nil {
		if errors.Is(openErr, os.ErrNotExist) {
			reg.Documents = append(reg.Documents[:idx], reg.Documents[idx+1:]...)
			return s.registry.saveLocked(reg)
		}
		return openErr
	}
	defer func() {
		_ = hoRoot.Close()
		_ = wsRoot.Close()
	}()

	diskBytes, rerr := readVerifiedRegularFile(hoRoot, rec.FileName)
	if rerr != nil {
		if errors.Is(rerr, os.ErrNotExist) {
			reg.Documents = append(reg.Documents[:idx], reg.Documents[idx+1:]...)
			return s.registry.saveLocked(reg)
		}
		return rerr
	}

	diskSHA := sha256Hex(diskBytes)
	expected := req.ExpectedSHA256
	if expected == "" {
		expected = rec.SHA256
	}
	if !req.ForceAfterConflict && (diskSHA != rec.SHA256 || diskSHA != expected) {
		return &ConflictError{
			DocID:             rec.DocID,
			ExpectedSHA256:    expected,
			CurrentDiskSHA256: diskSHA,
		}
	}

	if err := hoRoot.Remove(rec.FileName); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete handoff doc: %w", err)
	}

	reg.Documents = append(reg.Documents[:idx], reg.Documents[idx+1:]...)
	return s.registry.saveLocked(reg)
}

func atomicWriteInRoot(hoRoot *os.Root, fileName string, data []byte) error {
	tmpName := fmt.Sprintf(".%s.tmp-%d", fileName, time.Now().UnixNano())
	f, err := hoRoot.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("create temp handoff file: %w", err)
	}
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = hoRoot.Remove(tmpName)
		return fmt.Errorf("write temp handoff file: %w", errors.Join(writeErr, syncErr, closeErr))
	}
	if err := hoRoot.Rename(tmpName, fileName); err != nil {
		_ = hoRoot.Remove(tmpName)
		return fmt.Errorf("replace handoff file: %w", err)
	}
	return nil
}

// DraftFromSession formats a structured Markdown handoff draft with YAML frontmatter matching spec.md §14.4.
func DraftFromSession(workspaceName, docID, title string, sourceFiles []string, body string, now time.Time) string {
	if now.IsZero() {
		now = time.Now()
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("generated_by: CodeMentor\n")
	if docID != "" {
		fmt.Fprintf(&b, "doc_id: %s\n", docID)
	}
	b.WriteString("mode: handoff\n")
	fmt.Fprintf(&b, "workspace: %s\n", workspaceName)
	fmt.Fprintf(&b, "created_at: %s\n", now.Format(time.RFC3339))
	if len(sourceFiles) > 0 {
		b.WriteString("source_files:\n")
		for _, sf := range sourceFiles {
			fmt.Fprintf(&b, "  - %s\n", sf)
		}
	}
	b.WriteString("---\n\n")
	if strings.TrimSpace(title) != "" {
		fmt.Fprintf(&b, "# %s\n\n", strings.TrimSpace(title))
	}
	b.WriteString(strings.TrimSpace(body))
	b.WriteByte('\n')
	return b.String()
}

func findRecord(reg RegistryFile, docID, workspaceHash string) (RegistryRecord, bool) {
	for _, d := range reg.Documents {
		if d.DocID == docID && d.WorkspaceHash == workspaceHash {
			return d, true
		}
	}
	return RegistryRecord{}, false
}

func metaFromRecord(rec RegistryRecord, drift bool) HandoffDocMeta {
	return HandoffDocMeta{
		DocID:         rec.DocID,
		WorkspaceHash: rec.WorkspaceHash,
		FileName:      rec.FileName,
		RelPath:       rec.RelPath,
		Title:         rec.Title,
		SHA256:        rec.SHA256,
		SizeBytes:     rec.SizeBytes,
		CreatedAt:     rec.CreatedAt,
		UpdatedAt:     rec.UpdatedAt,
		ExternalDrift: drift,
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func newDocID() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate docId: %w", err)
	}
	return "ho_" + hex.EncodeToString(buf), nil
}
