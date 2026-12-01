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
	IsRemote      bool
	Slug          string
	Title         string
	Content       string
	Now           time.Time
}

// UpdateRequest requests updating an existing CodeMentor-owned handoff document.
type UpdateRequest struct {
	WorkspaceRoot      string
	WorkspaceHash      string
	IsRemote           bool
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
	IsRemote           bool
	DocID              string
	ExpectedSHA256     string
	ForceAfterConflict bool
}

// Store implements controlled creation and ownership-verified updates/deletes confined to
// os.OpenRoot(<workspaceRoot>/_codementor_handoff/) for local workspaces, or
// os.OpenRoot(<remoteBaseDir>/<workspaceHash>/) for passive remote Git mirrors.
// Spec: §9.2, §10.7, §11.2, SEC-F003.
type Store struct {
	registry      *RegistryStore
	remoteBaseDir string
}

// NewStore creates a Store backed by registryPath (%LOCALAPPDATA%\CodeMentor\handoff_registry.json).
func NewStore(registryPath string) *Store {
	return &Store{
		registry: NewRegistryStore(registryPath),
	}
}

// NewStoreWithRemoteDir creates a Store supporting isolated %LOCALAPPDATA%\CodeMentor\remote_handoffs\ storage
// when workspaces are passive remote Git mirrors.
func NewStoreWithRemoteDir(registryPath, remoteBaseDir string) *Store {
	cleanRemote := ""
	if strings.TrimSpace(remoteBaseDir) != "" {
		cleanRemote = filepath.Clean(strings.TrimSpace(remoteBaseDir))
	}
	return &Store{
		registry:      NewRegistryStore(registryPath),
		remoteBaseDir: cleanRemote,
	}
}

func (s *Store) openTargetDirRoot(workspaceRoot, workspaceHash string, isRemote, createIfMissing bool) (parentRoot *os.Root, hoRoot *os.Root, err error) {
	if !isRemote {
		return openHandoffDirRoot(workspaceRoot, createIfMissing)
	}
	if strings.TrimSpace(s.remoteBaseDir) == "" {
		return nil, nil, errors.New("remote handoffs base directory is not configured")
	}
	if err := ValidateWorkspaceHash(workspaceHash); err != nil {
		return nil, nil, err
	}

	absBase, err := filepath.Abs(s.remoteBaseDir)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve remote handoffs dir: %w", err)
	}
	absBase = filepath.Clean(absBase)

	if createIfMissing {
		if mkErr := os.MkdirAll(absBase, 0o700); mkErr != nil {
			return nil, nil, fmt.Errorf("create remote handoffs base dir: %w", mkErr)
		}
	}

	baseInfo, lerr := os.Lstat(absBase)
	if lerr != nil {
		return nil, nil, lerr
	}
	if isReparseOrSymlink(baseInfo) || !baseInfo.IsDir() {
		return nil, nil, ErrSymlinkRejected
	}

	parentRoot, err = os.OpenRoot(absBase)
	if err != nil {
		return nil, nil, fmt.Errorf("open remote handoffs base root: %w", err)
	}

	if createIfMissing {
		if mkErr := parentRoot.Mkdir(workspaceHash, 0o700); mkErr != nil && !errors.Is(mkErr, os.ErrExist) {
			_ = parentRoot.Close()
			return nil, nil, fmt.Errorf("create remote handoff directory: %w", mkErr)
		}
	}

	dirInfo, lerr := parentRoot.Lstat(workspaceHash)
	if lerr != nil {
		_ = parentRoot.Close()
		return nil, nil, lerr
	}
	if isReparseOrSymlink(dirInfo) || !dirInfo.IsDir() {
		_ = parentRoot.Close()
		return nil, nil, ErrSymlinkRejected
	}

	hoRoot, err = parentRoot.OpenRoot(workspaceHash)
	if err != nil {
		_ = parentRoot.Close()
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
		return nil, nil, ErrSymlinkRejected
	}
	return parentRoot, hoRoot, nil
}

// ResolveSafeFolderPath verifies and returns the canonical on-disk directory path for opening in Explorer.
func (s *Store) ResolveSafeFolderPath(workspaceRoot, workspaceHash string, isRemote, createIfMissing bool) (string, error) {
	parentRoot, hoRoot, err := s.openTargetDirRoot(workspaceRoot, workspaceHash, isRemote, createIfMissing)
	if err != nil {
		return "", err
	}
	_ = hoRoot.Close()
	_ = parentRoot.Close()

	if isRemote {
		absBase, err := filepath.Abs(s.remoteBaseDir)
		if err != nil {
			return "", err
		}
		return filepath.Join(filepath.Clean(absBase), workspaceHash), nil
	}
	absRoot, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Clean(absRoot), HandoffDirName), nil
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

// Create lazily creates <workspaceRoot>/_codementor_handoff/ (or remote_handoffs/<wsHash>/ when IsRemote)
// and writes a new file with O_CREATE|O_EXCL via os.Root.
func (s *Store) Create(req CreateRequest) (HandoffDocDetail, error) {
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}

	fileName, err := BuildFileName(now, req.Slug)
	if err != nil {
		return HandoffDocDetail{}, err
	}
	var canonicalPath, relPath string
	if req.IsRemote {
		canonicalPath, relPath, err = EnsureSafeRemotePath(s.remoteBaseDir, req.WorkspaceHash, fileName)
	} else {
		canonicalPath, relPath, err = EnsureSafePath(req.WorkspaceRoot, fileName)
	}
	if err != nil {
		return HandoffDocDetail{}, err
	}

	wsRoot, hoRoot, err := s.openTargetDirRoot(req.WorkspaceRoot, req.WorkspaceHash, req.IsRemote, true)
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
		_ = hoRoot.Remove(fileName)
		return HandoffDocDetail{}, err
	}
	reg.Documents = append(reg.Documents, rec)
	if err := s.registry.saveLocked(reg); err != nil {
		_ = hoRoot.Remove(fileName)
		return HandoffDocDetail{}, err
	}

	return HandoffDocDetail{
		HandoffDocMeta: metaFromRecord(rec, false),
		Content:        req.Content,
	}, nil
}

// List returns owned handoff documents for a local workspaceHash along with live ExternalDrift status.
func (s *Store) List(workspaceRoot, workspaceHash string) ([]HandoffDocMeta, error) {
	return s.ListForTarget(workspaceRoot, workspaceHash, false)
}

// ListForTarget returns owned handoff documents for local or isolated remote storage.
func (s *Store) ListForTarget(workspaceRoot, workspaceHash string, isRemote bool) ([]HandoffDocMeta, error) {
	s.registry.mu.Lock()
	reg, err := s.registry.loadLocked()
	s.registry.mu.Unlock()
	if err != nil {
		return nil, err
	}

	wsRoot, hoRoot, openErr := s.openTargetDirRoot(workspaceRoot, workspaceHash, isRemote, false)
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

// Read returns a local owned handoff document's content and verifies ownership, path safety, and drift.
func (s *Store) Read(workspaceRoot, workspaceHash, docID string) (HandoffDocDetail, error) {
	return s.ReadForTarget(workspaceRoot, workspaceHash, docID, false)
}

// ReadForTarget returns an owned handoff document's content for local or remote isolated storage.
func (s *Store) ReadForTarget(workspaceRoot, workspaceHash, docID string, isRemote bool) (HandoffDocDetail, error) {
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

	wsRoot, hoRoot, err := s.openTargetDirRoot(workspaceRoot, workspaceHash, isRemote, false)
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
	wsRoot, hoRoot, err := s.openTargetDirRoot(req.WorkspaceRoot, req.WorkspaceHash, req.IsRemote, false)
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
		if rbErr := atomicWriteInRoot(hoRoot, rec.FileName, diskBytes); rbErr != nil {
			return HandoffDocDetail{}, fmt.Errorf("%w (문서 원복 실패: %v)", err, rbErr)
		}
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

	wsRoot, hoRoot, openErr := s.openTargetDirRoot(req.WorkspaceRoot, req.WorkspaceHash, req.IsRemote, false)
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

	trashName := fmt.Sprintf(".%s.del-%d", rec.FileName, time.Now().UnixNano())
	if err := hoRoot.Rename(rec.FileName, trashName); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			reg.Documents = append(reg.Documents[:idx], reg.Documents[idx+1:]...)
			return s.registry.saveLocked(reg)
		}
		return fmt.Errorf("delete handoff doc: %w", err)
	}

	reg.Documents = append(reg.Documents[:idx], reg.Documents[idx+1:]...)
	if err := s.registry.saveLocked(reg); err != nil {
		if rbErr := hoRoot.Rename(trashName, rec.FileName); rbErr != nil {
			if wbErr := atomicWriteInRoot(hoRoot, rec.FileName, diskBytes); wbErr != nil {
				return fmt.Errorf("%w (삭제 원복 실패: %v)", err, errors.Join(rbErr, wbErr))
			}
			_ = hoRoot.Remove(trashName)
		}
		return err
	}
	_ = hoRoot.Remove(trashName)
	return nil
}

// SuggestUniqueSlug returns baseSlug or "<baseSlug>-2", "<baseSlug>-3", ... if today's dated file
// already exists in the registry or on disk under the scoped handoff root (FIN-F018).
func (s *Store) SuggestUniqueSlug(rootPath, wsHash string, isRemote bool, baseSlug string, now time.Time) string {
	cleanBase := strings.TrimSpace(strings.ToLower(baseSlug))
	if ValidateSlug(cleanBase) != nil {
		cleanBase = "session-handoff"
	}
	if now.IsZero() {
		now = time.Now()
	}

	s.registry.mu.Lock()
	defer s.registry.mu.Unlock()

	used := map[string]struct{}{}
	if reg, err := s.registry.loadLocked(); err == nil {
		for _, rec := range reg.Documents {
			if rec.WorkspaceHash == wsHash && rec.FileName != "" {
				used[rec.FileName] = struct{}{}
			}
		}
	}

	wsRoot, hoRoot, err := s.openTargetDirRoot(rootPath, wsHash, isRemote, false)
	if err == nil && hoRoot != nil {
		defer func() {
			_ = hoRoot.Close()
			if wsRoot != nil {
				_ = wsRoot.Close()
			}
		}()
	} else if wsRoot != nil {
		_ = wsRoot.Close()
	}

	for n := 1; n < 1000; n++ {
		candSlug := cleanBase
		if n > 1 {
			candSlug = fmt.Sprintf("%s-%d", cleanBase, n)
		}
		fileName, ferr := BuildFileName(now, candSlug)
		if ferr != nil {
			continue
		}
		if _, dup := used[fileName]; dup {
			continue
		}
		if hoRoot != nil {
			if _, statErr := hoRoot.Stat(fileName); statErr == nil || !errors.Is(statErr, os.ErrNotExist) {
				continue
			}
		}
		return candSlug
	}
	return fmt.Sprintf("%s-%d", cleanBase, now.Unix())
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

// RemoteRegistryHashCounts returns the count of verifiable on-disk remote handoff documents keyed by WorkspaceHash.
func (s *Store) RemoteRegistryHashCounts() (map[string]int, error) {
	if strings.TrimSpace(s.remoteBaseDir) == "" {
		return map[string]int{}, nil
	}
	s.registry.mu.Lock()
	reg, err := s.registry.loadLocked()
	s.registry.mu.Unlock()
	if err != nil {
		return nil, err
	}

	byHash := make(map[string][]RegistryRecord)
	for _, rec := range reg.Documents {
		if ValidateWorkspaceHash(rec.WorkspaceHash) != nil {
			continue
		}
		if !strings.HasPrefix(rec.RelPath, RemoteHandoffDirName+"/") {
			continue
		}
		byHash[rec.WorkspaceHash] = append(byHash[rec.WorkspaceHash], rec)
	}

	out := make(map[string]int, len(byHash))
	for wsHash, recs := range byHash {
		wsRoot, hoRoot, openErr := s.openTargetDirRoot("", wsHash, true, false)
		if openErr != nil {
			continue
		}
		count := 0
		for _, rec := range recs {
			if _, rerr := readVerifiedRegularFile(hoRoot, rec.FileName); rerr == nil {
				count++
			}
		}
		_ = hoRoot.Close()
		_ = wsRoot.Close()
		if count > 0 {
			out[wsHash] = count
		}
	}
	return out, nil
}

func pickNonCollidingRemoteHandoffName(newRoot *os.Root, origName, docID string) (string, error) {
	if _, lerr := newRoot.Lstat(origName); errors.Is(lerr, os.ErrNotExist) {
		return origName, nil
	}
	if len(origName) <= 15 || !strings.HasSuffix(origName, ".md") {
		return "", ErrInvalidHandoffName
	}
	datePrefix := origName[:11]
	baseStem := strings.TrimSuffix(origName[11:], ".md")
	tag := strings.TrimPrefix(strings.ToLower(docID), "ho_")
	if len(tag) > 6 {
		tag = tag[:6]
	}
	if tag == "" {
		tag = "legacy"
	}

	for attempt := 0; attempt < 20; attempt++ {
		suffix := "_" + tag
		if attempt > 0 {
			suffix = fmt.Sprintf("_%s_%d", tag, attempt)
		}
		maxStem := 49 - len(suffix)
		if maxStem < 1 {
			break
		}
		stem := baseStem
		if len(stem) > maxStem {
			stem = strings.TrimRight(stem[:maxStem], "-_")
			if stem == "" {
				stem = "doc"
			}
		}
		cand := datePrefix + stem + suffix + ".md"
		if ValidateFileName(cand) != nil {
			continue
		}
		if _, lerr := newRoot.Lstat(cand); errors.Is(lerr, os.ErrNotExist) {
			return cand, nil
		}
	}
	return "", fmt.Errorf("%w: could not allocate unique filename for %s", ErrHandoffExists, origName)
}

// MigrateRemoteWorkspace safely transfers remote handoff documents and registry entries from oldHash to newHash
// without overwriting existing files or duplicating already-migrated DocIDs (IMP-F016).
func (s *Store) MigrateRemoteWorkspace(oldHash, newHash string) (int, error) {
	if strings.TrimSpace(s.remoteBaseDir) == "" {
		return 0, nil
	}
	if err := ValidateWorkspaceHash(oldHash); err != nil {
		return 0, err
	}
	if err := ValidateWorkspaceHash(newHash); err != nil {
		return 0, err
	}
	if oldHash == newHash {
		return 0, nil
	}

	s.registry.mu.Lock()
	defer s.registry.mu.Unlock()

	reg, err := s.registry.loadLocked()
	if err != nil {
		return 0, err
	}

	existingDocIDs := make(map[string]bool)
	var matchIdxs []int
	for i, d := range reg.Documents {
		if d.WorkspaceHash == newHash {
			existingDocIDs[d.DocID] = true
		} else if d.WorkspaceHash == oldHash {
			matchIdxs = append(matchIdxs, i)
		}
	}
	if len(matchIdxs) == 0 {
		return 0, nil
	}

	oldParent, oldRoot, err := s.openTargetDirRoot("", oldHash, true, false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	defer func() {
		_ = oldRoot.Close()
		_ = oldParent.Close()
	}()

	newParent, newRoot, err := s.openTargetDirRoot("", newHash, true, true)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = newRoot.Close()
		_ = newParent.Close()
	}()

	type movedDoc struct {
		oldFile string
		newFile string
	}
	var moved []movedDoc
	var firstReadErr error
	rollbackNewFiles := func() {
		for _, m := range moved {
			_ = newRoot.Remove(m.newFile)
		}
	}

	for _, idx := range matchIdxs {
		rec := reg.Documents[idx]
		if existingDocIDs[rec.DocID] {
			continue
		}
		diskBytes, rerr := readVerifiedRegularFile(oldRoot, rec.FileName)
		if rerr != nil {
			if !errors.Is(rerr, os.ErrNotExist) && firstReadErr == nil {
				firstReadErr = fmt.Errorf("read legacy remote handoff %s: %w", rec.FileName, rerr)
			}
			continue
		}
		destName, nerr := pickNonCollidingRemoteHandoffName(newRoot, rec.FileName, rec.DocID)
		if nerr != nil {
			rollbackNewFiles()
			return 0, nerr
		}
		canonPath, relPath, perr := EnsureSafeRemotePath(s.remoteBaseDir, newHash, destName)
		if perr != nil {
			rollbackNewFiles()
			return 0, perr
		}

		f, oerr := newRoot.OpenFile(destName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if oerr != nil {
			rollbackNewFiles()
			return 0, fmt.Errorf("create migrated remote handoff %s: %w", destName, oerr)
		}
		_, writeErr := f.Write(diskBytes)
		syncErr := f.Sync()
		closeErr := f.Close()
		if writeErr != nil || syncErr != nil || closeErr != nil {
			_ = newRoot.Remove(destName)
			rollbackNewFiles()
			return 0, fmt.Errorf("write migrated remote handoff %s: %w", destName, errors.Join(writeErr, syncErr, closeErr))
		}

		reg.Documents[idx].WorkspaceHash = newHash
		reg.Documents[idx].FileName = destName
		reg.Documents[idx].RelPath = relPath
		reg.Documents[idx].CanonicalPath = canonPath
		existingDocIDs[rec.DocID] = true
		moved = append(moved, movedDoc{oldFile: rec.FileName, newFile: destName})
	}

	if len(moved) == 0 {
		return 0, firstReadErr
	}
	if err := s.registry.saveLocked(reg); err != nil {
		rollbackNewFiles()
		return 0, err
	}

	for _, m := range moved {
		_ = oldRoot.Remove(m.oldFile)
	}
	// Remove legacy remote_handoffs/<oldHash> directory only if empty.
	if absBase, aerr := filepath.Abs(s.remoteBaseDir); aerr == nil {
		_ = os.Remove(filepath.Join(filepath.Clean(absBase), oldHash))
	}
	return len(moved), firstReadErr
}
