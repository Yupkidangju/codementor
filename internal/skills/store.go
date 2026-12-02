package skills

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Store manages app-dedicated agentskills.io SKILL.md folders strictly under %LOCALAPPDATA%\CodeMentor\skills\
// using os.OpenRoot and segment-wise Lstat/ReparsePoint checks (Capabilities by Absence: never executes scripts/).
type Store struct {
	dir string
	mu  sync.RWMutex
}

// NewStore creates a Store rooted at skillsDir.
func NewStore(skillsDir string) *Store {
	return &Store{dir: filepath.Clean(skillsDir)}
}

// Dir returns the cleaned skills root directory path.
func (s *Store) Dir() string {
	return s.dir
}

func (s *Store) openRoot() (*os.Root, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, fmt.Errorf("ensure skills dir: %w", err)
	}
	if info, lerr := os.Lstat(s.dir); lerr == nil && (isReparseOrSymlink(info) || !info.IsDir()) {
		return nil, fmt.Errorf("%w: skills root cannot be a reparse point or non-directory", ErrPathEscape)
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, fmt.Errorf("open skills root: %w", err)
	}
	return root, nil
}

func readSafeRegularFromRoot(root *os.Root, rootAbs, relSlash string, maxBytes int64) ([]byte, os.FileInfo, error) {
	norm, err := normalizeCleanRelPath(relSlash)
	if err != nil {
		return nil, nil, err
	}
	segs := strings.Split(norm, "/")
	var lastInfo os.FileInfo
	for i := range segs {
		prefix := strings.Join(segs[:i+1], "/")
		isDirSeg := i < len(segs)-1
		info, lerr := root.Lstat(prefix)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) {
				return nil, nil, lerr
			}
			return nil, nil, fmt.Errorf("lstat %s: %w", prefix, lerr)
		}
		if isReparseOrSymlink(info) {
			return nil, nil, fmt.Errorf("%w: reparse point or symlink blocked (%s)", ErrPathEscape, prefix)
		}
		if isDirSeg && !info.IsDir() {
			return nil, nil, fmt.Errorf("%w: expected directory at %s", ErrPathEscape, prefix)
		}
		if !isDirSeg && !info.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("%w: expected regular file at %s", ErrPathEscape, prefix)
		}
		lastInfo = info
	}

	canonRoot, rerr := filepath.EvalSymlinks(rootAbs)
	if rerr != nil {
		return nil, nil, fmt.Errorf("resolve skills root: %w", rerr)
	}
	canonTarget, terr := filepath.EvalSymlinks(filepath.Join(rootAbs, filepath.FromSlash(norm)))
	if terr != nil {
		return nil, nil, fmt.Errorf("resolve skill target %s: %w", norm, terr)
	}
	relCanon, cerr := filepath.Rel(canonRoot, canonTarget)
	if cerr != nil || relCanon == "." || strings.HasPrefix(relCanon, "..") || filepath.IsAbs(relCanon) {
		return nil, nil, fmt.Errorf("%w: canonical escape for %s", ErrPathEscape, norm)
	}

	f, err := root.Open(norm)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", norm, err)
	}
	defer f.Close()

	fdInfo, serr := f.Stat()
	if serr != nil || isReparseOrSymlink(fdInfo) || !fdInfo.Mode().IsRegular() || !os.SameFile(lastInfo, fdInfo) {
		return nil, nil, fmt.Errorf("%w: file identity mismatch for %s", ErrPathEscape, norm)
	}
	if maxBytes > 0 && fdInfo.Size() > maxBytes {
		return nil, nil, fmt.Errorf("%w: %s exceeds %d byte cap (%d bytes)", ErrSkillInvalid, norm, maxBytes, fdInfo.Size())
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", norm, err)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, nil, fmt.Errorf("%w: %s exceeds %d byte cap", ErrSkillInvalid, norm, maxBytes)
	}
	return data, fdInfo, nil
}

func checkSafeDirInRoot(root *os.Root, relSlash string) (os.FileInfo, bool, error) {
	norm, err := normalizeCleanRelPath(relSlash)
	if err != nil {
		return nil, false, err
	}
	segs := strings.Split(norm, "/")
	var lastInfo os.FileInfo
	for i := range segs {
		prefix := strings.Join(segs[:i+1], "/")
		info, lerr := root.Lstat(prefix)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) {
				return nil, false, nil
			}
			return nil, false, fmt.Errorf("lstat %s: %w", prefix, lerr)
		}
		if isReparseOrSymlink(info) {
			return nil, false, fmt.Errorf("%w: reparse point or symlink blocked (%s)", ErrPathEscape, prefix)
		}
		if !info.IsDir() {
			return nil, false, fmt.Errorf("%w: expected directory at %s", ErrPathEscape, prefix)
		}
		lastInfo = info
	}
	return lastInfo, true, nil
}

const (
	maxResourceWalkDepth   = 6
	maxResourceWalkEntries = 200
)

func listSkillResourcesSafe(root *os.Root, rootAbs, skillName string) ([]SkillResourceMeta, bool, error) {
	var resources []SkillResourceMeta
	hasScripts := false

	type subSpec struct {
		dir  string
		kind string
	}
	for _, sub := range []subSpec{
		{dir: "references", kind: "reference"},
		{dir: "assets", kind: "asset"},
		{dir: "scripts", kind: "script_readonly"},
	} {
		relSub := skillName + "/" + sub.dir
		_, exists, err := checkSafeDirInRoot(root, relSub)
		if err != nil {
			return resources, hasScripts, err
		}
		if !exists {
			continue
		}
		if sub.dir == "scripts" {
			hasScripts = true
		}

		walkCount := 0
		var walkSub func(subRel string, depth int)
		walkSub = func(subRel string, depth int) {
			if depth > maxResourceWalkDepth || walkCount >= maxResourceWalkEntries {
				return
			}
			dirDisk := filepath.Join(rootAbs, skillName, sub.dir)
			if subRel != "" {
				dirDisk = filepath.Join(dirDisk, filepath.FromSlash(subRel))
			}
			entries, rerr := os.ReadDir(dirDisk)
			if rerr != nil {
				return
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
			for _, entry := range entries {
				if walkCount >= maxResourceWalkEntries {
					return
				}
				childRel := entry.Name()
				if subRel != "" {
					childRel = subRel + "/" + entry.Name()
				}
				rootRel := skillName + "/" + sub.dir + "/" + childRel
				info, lerr := root.Lstat(rootRel)
				if lerr != nil || isReparseOrSymlink(info) {
					continue
				}
				if info.IsDir() {
					walkSub(childRel, depth+1)
					continue
				}
				if !info.Mode().IsRegular() {
					continue
				}
				walkCount++
				resources = append(resources, SkillResourceMeta{
					RelPath:   sub.dir + "/" + childRel,
					Kind:      sub.kind,
					SizeBytes: info.Size(),
				})
			}
		}
		walkSub("", 1)
	}
	return resources, hasScripts, nil
}

// List enumerates all skills stored in SkillsDir with validation and enabled flags.
func (s *Store) List(enabledIDs []string) ([]SkillMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	root, err := s.openRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()

	enabledSet := make(map[string]bool, len(enabledIDs))
	for _, id := range enabledIDs {
		norm := strings.ToLower(strings.TrimSpace(id))
		if norm != "" {
			enabledSet[norm] = true
		}
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read skills dir: %w", err)
	}

	out := make([]SkillMeta, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		info, lerr := root.Lstat(name)
		if lerr != nil {
			continue
		}
		if isReparseOrSymlink(info) {
			out = append(out, SkillMeta{
				Name:            name,
				Valid:           false,
				ValidationError: fmt.Sprintf("%s: reparse point or symlink blocked", ErrPathEscape),
			})
			continue
		}
		if !info.IsDir() {
			continue
		}

		meta := s.inspectSkillUnlocked(root, name, enabledSet[name])
		out = append(out, meta)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (s *Store) inspectSkillUnlocked(root *os.Root, dirName string, enabled bool) SkillMeta {
	raw, fileInfo, err := readSafeRegularFromRoot(root, s.dir, dirName+"/"+SkillFileName, MaxSkillFileBytes)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, os.ErrNotExist) {
			msg = fmt.Sprintf("%s: missing %s", ErrSkillInvalid, SkillFileName)
		}
		return SkillMeta{
			Name:            dirName,
			Valid:           false,
			Enabled:         false,
			ValidationError: msg,
		}
	}

	meta, _, perr := ParseSkillMarkdown(raw, dirName)
	if perr != nil {
		return SkillMeta{
			Name:            dirName,
			Valid:           false,
			Enabled:         false,
			ValidationError: perr.Error(),
			UpdatedAt:       fileInfo.ModTime().UTC().Format(time.RFC3339),
		}
	}

	resources, hasScripts, rerr := listSkillResourcesSafe(root, s.dir, dirName)
	if rerr != nil {
		return SkillMeta{
			Name:            dirName,
			Valid:           false,
			Enabled:         false,
			ValidationError: rerr.Error(),
			UpdatedAt:       fileInfo.ModTime().UTC().Format(time.RFC3339),
		}
	}

	resCount := 0
	for _, r := range resources {
		if r.Kind == "reference" || r.Kind == "asset" {
			resCount++
		}
	}

	meta.Enabled = enabled
	meta.HasScripts = hasScripts
	meta.ResourceCount = resCount
	meta.UpdatedAt = fileInfo.ModTime().UTC().Format(time.RFC3339)
	return meta
}

// GetDetail returns full metadata, parsed body, raw SKILL.md, and read-only resource metadata for name.
func (s *Store) GetDetail(name string, enabled bool) (SkillDetail, error) {
	if err := ValidateSkillName(name); err != nil {
		return SkillDetail{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	root, err := s.openRoot()
	if err != nil {
		return SkillDetail{}, err
	}
	defer root.Close()

	if _, exists, derr := checkSafeDirInRoot(root, name); derr != nil {
		return SkillDetail{}, derr
	} else if !exists {
		return SkillDetail{}, fmt.Errorf("%w: %s", ErrSkillNotFound, name)
	}

	raw, fileInfo, err := readSafeRegularFromRoot(root, s.dir, name+"/"+SkillFileName, MaxSkillFileBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SkillDetail{}, fmt.Errorf("%w: missing %s in %s", ErrSkillInvalid, SkillFileName, name)
		}
		return SkillDetail{}, err
	}

	meta, body, perr := ParseSkillMarkdown(raw, name)
	if perr != nil {
		return SkillDetail{}, perr
	}
	resources, hasScripts, rerr := listSkillResourcesSafe(root, s.dir, name)
	if rerr != nil {
		return SkillDetail{}, rerr
	}

	resCount := 0
	for _, r := range resources {
		if r.Kind == "reference" || r.Kind == "asset" {
			resCount++
		}
	}

	meta.Enabled = enabled
	meta.HasScripts = hasScripts
	meta.ResourceCount = resCount
	meta.UpdatedAt = fileInfo.ModTime().UTC().Format(time.RFC3339)

	return SkillDetail{
		Meta:        meta,
		Body:        body,
		RawMarkdown: string(raw),
		Resources:   resources,
	}, nil
}

// ReadSkillBody loads an enabled skill's body (capped at MaxSkillReadBytes = 32 KiB) + allowedTools + readable resources.
func (s *Store) ReadSkillBody(name string, enabledSet map[string]bool) (SkillDetail, int, bool, error) {
	if err := ValidateSkillName(name); err != nil {
		return SkillDetail{}, 0, false, err
	}
	if !enabledSet[name] {
		return SkillDetail{}, 0, false, fmt.Errorf("%w: skill %q is not enabled", ErrSkillNotFound, name)
	}

	detail, err := s.GetDetail(name, true)
	if err != nil {
		return SkillDetail{}, 0, false, err
	}
	cut, truncated := TruncateUTF8Bytes(detail.Body, MaxSkillReadBytes)
	detail.Body = cut
	return detail, len(cut), truncated, nil
}

// ReadSkillResource loads one UTF-8 resource file under references/ or assets/ for an enabled skill (capped at 32 KiB).
func (s *Store) ReadSkillResource(name, relPath string, enabledSet map[string]bool) (string, int, bool, error) {
	if err := ValidateSkillName(name); err != nil {
		return "", 0, false, err
	}
	if !enabledSet[name] {
		return "", 0, false, fmt.Errorf("%w: skill %q is not enabled", ErrSkillNotFound, name)
	}
	normRes, _, err := NormalizeResourceRelPath(relPath)
	if err != nil {
		return "", 0, false, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	root, err := s.openRoot()
	if err != nil {
		return "", 0, false, err
	}
	defer root.Close()

	raw, _, err := readSafeRegularFromRoot(root, s.dir, name+"/"+normRes, MaxSkillFileBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", 0, false, fmt.Errorf("%w: resource %s not found in %s", ErrSkillNotFound, normRes, name)
		}
		return "", 0, false, err
	}
	if err := ValidateUTF8Text(raw, normRes); err != nil {
		return "", 0, false, err
	}
	cut, truncated := TruncateUTF8Bytes(string(raw), MaxSkillReadBytes)
	return cut, len(cut), truncated, nil
}

// BuildDiscoveryCatalog builds the Stage 1 Layer 6 catalog (name + description only, capped at MaxCatalogBytes = 8 KiB).
func (s *Store) BuildDiscoveryCatalog(enabledIDs []string) (SkillCatalogResult, error) {
	all, err := s.List(enabledIDs)
	if err != nil {
		return SkillCatalogResult{}, err
	}
	var enabled []SkillMeta
	for _, sk := range all {
		if sk.Enabled && sk.Valid {
			enabled = append(enabled, sk)
		}
	}
	if len(enabled) == 0 {
		return SkillCatalogResult{}, nil
	}

	var b strings.Builder
	b.WriteString("필요 시 read_skill(name)으로 지침을 읽고, 참조 파일은 read_skill_resource(name, rel_path)로 조회하라(scripts/ 실행 불가):\n")
	included := 0
	truncated := false
	for _, sk := range enabled {
		singleDesc := strings.Join(strings.Fields(sk.Description), " ")
		line := fmt.Sprintf("- %s: %s\n", sk.Name, singleDesc)
		if b.Len()+len(line) > MaxCatalogBytes {
			truncated = true
			break
		}
		b.WriteString(line)
		included++
	}
	text := strings.TrimRight(b.String(), "\n")
	if len(text) > MaxCatalogBytes {
		text, _ = TruncateUTF8Bytes(text, MaxCatalogBytes)
		truncated = true
	}

	return SkillCatalogResult{
		Text:               text,
		IncludedCount:      included,
		TotalEnabled:       len(enabled),
		ByteLength:         len(text),
		Truncated:          truncated,
		ExceedsRecommended: len(enabled) > RecommendedMaxEnabledSkills,
	}, nil
}

func removeSafeSubdir(rootAbs, subName string) {
	if subName == "" || strings.ContainsAny(subName, "/\\") {
		return
	}
	canonRoot, rerr := filepath.EvalSymlinks(rootAbs)
	if rerr != nil {
		return
	}
	targetAbs := filepath.Join(rootAbs, subName)
	canonTarget, terr := filepath.EvalSymlinks(targetAbs)
	if terr != nil {
		return
	}
	if relCanon, cerr := filepath.Rel(canonRoot, canonTarget); cerr == nil && relCanon == subName {
		_ = os.RemoveAll(targetAbs)
	}
}

func randomHex4() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// SaveDraft validates draft and writes SKILL.md (+ valid references/ and assets/) into SkillsDir.
// All files are staged and verified inside a hidden temporary folder before atomically swapping into place
// so an overwrite failure never leaves a mixed/half-updated live skill on disk (FIN-F003).
type stagedSkillResource struct {
	normPath string
	data     []byte
}

func collectPreservedSkillResources(root *os.Root, rootAbs, skillName string, overrideLower, deleteLower map[string]struct{}) ([]stagedSkillResource, bool, error) {
	var preserved []stagedSkillResource
	keepEmptyScriptsDir := false
	for _, sub := range []string{"references", "assets", "scripts"} {
		dirInfo, exists, err := checkSafeDirInRoot(root, skillName+"/"+sub)
		if err != nil {
			return nil, false, err
		}
		if !exists {
			continue
		}

		fileCount := 0
		sawAnyFileInSub := false
		var walkDir func(relInSkill string, expectedInfo os.FileInfo, depth int) error
		walkDir = func(relInSkill string, expectedInfo os.FileInfo, depth int) error {
			if depth > maxResourceWalkDepth {
				return fmt.Errorf("%w: %s directory nesting exceeds depth %d", ErrSkillInvalid, sub, maxResourceWalkDepth)
			}
			dirInRoot := skillName + "/" + relInSkill
			df, err := root.Open(dirInRoot)
			if err != nil {
				return fmt.Errorf("open %s: %w", dirInRoot, err)
			}
			fdInfo, serr := df.Stat()
			if serr != nil || isReparseOrSymlink(fdInfo) || !fdInfo.IsDir() || !os.SameFile(expectedInfo, fdInfo) {
				_ = df.Close()
				return fmt.Errorf("%w: directory identity mismatch for %s", ErrPathEscape, dirInRoot)
			}
			entries, rerr := df.ReadDir(-1)
			_ = df.Close()
			if rerr != nil {
				return fmt.Errorf("read %s dir: %w", dirInRoot, rerr)
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
			for _, entry := range entries {
				resRel := relInSkill + "/" + entry.Name()
				itemInRoot := skillName + "/" + resRel
				eInfo, lerr := root.Lstat(itemInRoot)
				if lerr != nil {
					return fmt.Errorf("lstat %s: %w", itemInRoot, lerr)
				}
				if isReparseOrSymlink(eInfo) {
					return fmt.Errorf("%w: symlinked entry %s rejected", ErrPathEscape, resRel)
				}
				if eInfo.IsDir() {
					if err := walkDir(resRel, eInfo, depth+1); err != nil {
						return err
					}
					continue
				}
				if !eInfo.Mode().IsRegular() {
					continue
				}
				sawAnyFileInSub = true
				fileCount++
				if fileCount > maxResourceWalkEntries {
					return fmt.Errorf("%w: %s exceeds %d file limit", ErrSkillInvalid, sub, maxResourceWalkEntries)
				}
				lower := strings.ToLower(resRel)
				if _, deleted := deleteLower[lower]; deleted {
					continue
				}
				if _, overridden := overrideLower[lower]; overridden {
					continue
				}
				data, _, readErr := readSafeRegularFromRoot(root, rootAbs, itemInRoot, MaxSkillFileBytes)
				if readErr != nil {
					return readErr
				}
				preserved = append(preserved, stagedSkillResource{
					normPath: resRel,
					data:     data,
				})
			}
			return nil
		}
		if err := walkDir(sub, dirInfo, 1); err != nil {
			return nil, false, err
		}
		if sub == "scripts" && !sawAnyFileInSub {
			keepEmptyScriptsDir = true
		}
	}
	return preserved, keepEmptyScriptsDir, nil
}

// SaveDraft validates and writes a draft skill folder atomically into %LOCALAPPDATA%\CodeMentor\skills\.
func (s *Store) SaveDraft(draft SkillDraft, overwrite bool) (SkillMeta, error) {
	validated := ValidateSkillDraft(draft)
	if !validated.Valid {
		return SkillMeta{}, fmt.Errorf("%w: %s", ErrSkillInvalid, strings.Join(validated.ValidationErrors, "; "))
	}

	stagedResources := make([]stagedSkillResource, 0, len(validated.Resources))
	overrideLower := make(map[string]struct{}, len(validated.Resources))
	if len(validated.Resources) > 0 {
		keys := make([]string, 0, len(validated.Resources))
		for relPath := range validated.Resources {
			keys = append(keys, relPath)
		}
		sort.Strings(keys)
		for _, relPath := range keys {
			normPath, _, perr := NormalizeResourceRelPath(relPath)
			if perr != nil {
				return SkillMeta{}, perr
			}
			normLower := strings.ToLower(normPath)
			// Reject intra-draft file-vs-directory prefix collisions (case-insensitive for Windows NTFS).
			for prev := range overrideLower {
				if prev == normLower || strings.HasPrefix(prev, normLower+"/") || strings.HasPrefix(normLower, prev+"/") {
					return SkillMeta{}, fmt.Errorf("%w: resource path conflict between %q and %q", ErrSkillInvalid, prev, normPath)
				}
			}
			overrideLower[normLower] = struct{}{}
			stagedResources = append(stagedResources, stagedSkillResource{
				normPath: normPath,
				data:     []byte(validated.Resources[relPath]),
			})
		}
	}
	deleteLower := make(map[string]struct{}, len(validated.DeleteResources))
	for _, relPath := range validated.DeleteResources {
		deleteLower[strings.ToLower(relPath)] = struct{}{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := s.openRoot()
	if err != nil {
		return SkillMeta{}, err
	}
	defer root.Close()

	name := validated.Name
	info, lerr := root.Lstat(name)
	targetExists := false
	if lerr == nil {
		if isReparseOrSymlink(info) || !info.IsDir() {
			return SkillMeta{}, fmt.Errorf("%w: unsafe existing entry for %s", ErrPathEscape, name)
		}
		if !overwrite {
			return SkillMeta{}, fmt.Errorf("%w: skill %q already exists", ErrSkillExists, name)
		}
		targetExists = true
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return SkillMeta{}, fmt.Errorf("stat skill dir: %w", lerr)
	}

	keepEmptyScriptsDir := false
	if targetExists && !validated.ReplaceAllResources {
		preserved, emptyScripts, perr := collectPreservedSkillResources(root, s.dir, name, overrideLower, deleteLower)
		if perr != nil {
			return SkillMeta{}, perr
		}
		keepEmptyScriptsDir = emptyScripts
		if len(preserved) > 0 {
			usedPaths := make(map[string]struct{}, len(overrideLower)+len(preserved))
			for k := range overrideLower {
				usedPaths[k] = struct{}{}
			}
			for _, res := range preserved {
				normLower := strings.ToLower(res.normPath)
				for prev := range usedPaths {
					if prev == normLower || strings.HasPrefix(prev, normLower+"/") || strings.HasPrefix(normLower, prev+"/") {
						return SkillMeta{}, fmt.Errorf("%w: resource path conflict between %q and %q", ErrSkillInvalid, prev, res.normPath)
					}
				}
				usedPaths[normLower] = struct{}{}
			}
			stagedResources = append(stagedResources, preserved...)
			sort.Slice(stagedResources, func(i, j int) bool {
				return stagedResources[i].normPath < stagedResources[j].normPath
			})
		}
	}

	stageDir := fmt.Sprintf(".stage-%s-%s", name, randomHex4())
	if merr := root.Mkdir(stageDir, 0o700); merr != nil {
		return SkillMeta{}, fmt.Errorf("create stage dir: %w", merr)
	}
	stageCleaned := false
	cleanupStage := func() {
		if !stageCleaned {
			removeSafeSubdir(s.dir, stageDir)
			stageCleaned = true
		}
	}
	defer cleanupStage()

	if err := writeSkillFileInRoot(root, s.dir, stageDir+"/"+SkillFileName, []byte(validated.RawMarkdown), false); err != nil {
		return SkillMeta{}, err
	}
	if keepEmptyScriptsDir {
		if err := ensureSubdirInRoot(root, stageDir+"/scripts"); err != nil {
			return SkillMeta{}, err
		}
	}
	for _, res := range stagedResources {
		parentDir := path.Dir(res.normPath)
		if err := ensureSubdirInRoot(root, stageDir+"/"+parentDir); err != nil {
			return SkillMeta{}, err
		}
		if err := writeSkillFileInRoot(root, s.dir, stageDir+"/"+res.normPath, res.data, false); err != nil {
			return SkillMeta{}, err
		}
	}

	if !targetExists {
		if rerr := root.Rename(stageDir, name); rerr != nil {
			if _, serr := root.Lstat(name); serr == nil && !overwrite {
				return SkillMeta{}, fmt.Errorf("%w: skill %q already exists", ErrSkillExists, name)
			}
			return SkillMeta{}, fmt.Errorf("commit staged skill: %w", rerr)
		}
		stageCleaned = true
		return s.inspectSkillUnlocked(root, name, false), nil
	}

	backupDir := fmt.Sprintf(".backup-%s-%s", name, randomHex4())
	if rerr := root.Rename(name, backupDir); rerr != nil {
		return SkillMeta{}, fmt.Errorf("backup existing skill: %w", rerr)
	}
	if rerr := root.Rename(stageDir, name); rerr != nil {
		_ = root.Rename(backupDir, name)
		return SkillMeta{}, fmt.Errorf("swap staged skill: %w", rerr)
	}
	stageCleaned = true
	removeSafeSubdir(s.dir, backupDir)
	return s.inspectSkillUnlocked(root, name, false), nil
}

func ensureSubdirInRoot(root *os.Root, relDir string) error {
	segs := strings.Split(relDir, "/")
	for i := range segs {
		prefix := strings.Join(segs[:i+1], "/")
		info, err := root.Lstat(prefix)
		if err == nil {
			if isReparseOrSymlink(info) || !info.IsDir() {
				return fmt.Errorf("%w: unsafe directory segment %s", ErrPathEscape, prefix)
			}
			continue
		}
		if errors.Is(err, os.ErrNotExist) {
			if merr := root.Mkdir(prefix, 0o700); merr != nil && !errors.Is(merr, os.ErrExist) {
				return fmt.Errorf("create subdir %s: %w", prefix, merr)
			}
			continue
		}
		return fmt.Errorf("lstat %s: %w", prefix, err)
	}
	return nil
}

func writeSkillFileInRoot(root *os.Root, rootAbs, relSlash string, data []byte, overwrite bool) error {
	norm, err := normalizeCleanRelPath(relSlash)
	if err != nil {
		return err
	}
	info, lerr := root.Lstat(norm)
	if lerr == nil {
		if isReparseOrSymlink(info) || !info.Mode().IsRegular() {
			return fmt.Errorf("%w: unsafe target file %s", ErrPathEscape, norm)
		}
		if !overwrite {
			return fmt.Errorf("%w: %s already exists", ErrSkillExists, norm)
		}
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return fmt.Errorf("lstat target %s: %w", norm, lerr)
	}

	// Verify parent dir is safe inside rootAbs before writing.
	parentRel := filepath.ToSlash(filepath.Dir(filepath.FromSlash(norm)))
	canonRoot, rerr := filepath.EvalSymlinks(rootAbs)
	if rerr != nil {
		return fmt.Errorf("resolve skills root: %w", rerr)
	}
	canonParent, perr := filepath.EvalSymlinks(filepath.Join(rootAbs, filepath.FromSlash(parentRel)))
	if perr != nil {
		return fmt.Errorf("resolve skill parent %s: %w", parentRel, perr)
	}
	relParent, cerr := filepath.Rel(canonRoot, canonParent)
	if cerr != nil || relParent == "." || strings.HasPrefix(relParent, "..") || filepath.IsAbs(relParent) {
		return fmt.Errorf("%w: canonical parent escape for %s", ErrPathEscape, norm)
	}

	if !overwrite {
		f, err := root.OpenFile(norm, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				return fmt.Errorf("%w: %s already exists", ErrSkillExists, norm)
			}
			return fmt.Errorf("create %s: %w", norm, err)
		}
		_, werr := f.Write(data)
		serr := f.Sync()
		cerr := f.Close()
		if werr != nil {
			return fmt.Errorf("write %s: %w", norm, werr)
		}
		if serr != nil {
			return fmt.Errorf("sync %s: %w", norm, serr)
		}
		return cerr
	}

	// Atomic overwrite using a sibling temp file + Rename inside root.
	tmpRel := parentRel + "/.tmp-" + filepath.Base(norm) + "-" + fmt.Sprintf("%d", time.Now().UnixNano())
	tf, err := root.OpenFile(tmpRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create temp %s: %w", norm, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = root.Remove(tmpRel)
		}
	}()
	if _, err := tf.Write(data); err != nil {
		_ = tf.Close()
		return fmt.Errorf("write temp %s: %w", norm, err)
	}
	if err := tf.Sync(); err != nil {
		_ = tf.Close()
		return fmt.Errorf("sync temp %s: %w", norm, err)
	}
	if err := tf.Close(); err != nil {
		return fmt.Errorf("close temp %s: %w", norm, err)
	}
	if err := root.Rename(tmpRel, norm); err != nil {
		return fmt.Errorf("rename temp %s: %w", norm, err)
	}
	cleanup = false
	return nil
}

// Delete removes skill name safely after verifying it is not a symlink/reparse escape outside SkillsDir.
func (s *Store) Delete(name string) error {
	if err := ValidateSkillName(name); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := s.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()

	info, lerr := root.Lstat(name)
	if lerr != nil {
		if errors.Is(lerr, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrSkillNotFound, name)
		}
		return fmt.Errorf("lstat skill %s: %w", name, lerr)
	}
	// If someone placed a symlink/reparse entry directly in skillsDir, unlink only the link itself without traversing.
	if isReparseOrSymlink(info) {
		return os.Remove(filepath.Join(s.dir, name))
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a skill directory", ErrSkillInvalid, name)
	}

	canonRoot, err := filepath.EvalSymlinks(s.dir)
	if err != nil {
		return err
	}
	targetAbs := filepath.Join(s.dir, name)
	canonTarget, err := filepath.EvalSymlinks(targetAbs)
	if err != nil {
		return err
	}
	relCanon, err := filepath.Rel(canonRoot, canonTarget)
	if err != nil || relCanon != name {
		return fmt.Errorf("%w: refusing to delete out-of-root target", ErrPathEscape)
	}
	return os.RemoveAll(targetAbs)
}

func readBoundedRegularFile(filePath, label string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(filePath)
	if err != nil {
		return nil, err
	}
	if isReparseOrSymlink(info) || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: symlinked or non-regular %s rejected", ErrPathEscape, label)
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d byte cap (%d bytes)", ErrSkillInvalid, label, maxBytes, info.Size())
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", label, err)
	}
	defer f.Close()

	fdInfo, serr := f.Stat()
	if serr != nil || isReparseOrSymlink(fdInfo) || !fdInfo.Mode().IsRegular() || !os.SameFile(info, fdInfo) {
		return nil, fmt.Errorf("%w: file identity mismatch for %s", ErrPathEscape, label)
	}
	if maxBytes > 0 && fdInfo.Size() > maxBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d byte cap (%d bytes)", ErrSkillInvalid, label, maxBytes, fdInfo.Size())
	}
	limit := int64(MaxSkillFileBytes) + 1
	if maxBytes > 0 {
		limit = maxBytes + 1
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", label, err)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d byte cap", ErrSkillInvalid, label, maxBytes)
	}
	return data, nil
}

// ImportFromPath validates and imports either a skill directory or standalone SKILL.md into SkillsDir.
// Existing scripts/ files are copied read-only (0o600) strictly for UI inspection & HasScripts badge without execution.
func (s *Store) ImportFromPath(srcPath string, overwrite bool) (SkillMeta, error) {
	cleanSrc := filepath.Clean(strings.TrimSpace(srcPath))
	if cleanSrc == "" || cleanSrc == "." {
		return SkillMeta{}, fmt.Errorf("%w: empty import path", ErrSkillInvalid)
	}
	srcInfo, err := os.Lstat(cleanSrc)
	if err != nil {
		return SkillMeta{}, fmt.Errorf("stat import path: %w", err)
	}
	if isReparseOrSymlink(srcInfo) {
		return SkillMeta{}, fmt.Errorf("%w: symlinked import source rejected", ErrPathEscape)
	}

	var skillMDPath string
	var expectedDir string
	isDirSrc := srcInfo.IsDir()
	if isDirSrc {
		skillMDPath = filepath.Join(cleanSrc, SkillFileName)
		expectedDir = filepath.Base(cleanSrc)
	} else {
		if !srcInfo.Mode().IsRegular() || filepath.Base(cleanSrc) != SkillFileName {
			return SkillMeta{}, fmt.Errorf("%w: select a skill directory or %s file", ErrSkillInvalid, SkillFileName)
		}
		skillMDPath = cleanSrc
	}

	rawMD, err := readBoundedRegularFile(skillMDPath, SkillFileName, MaxSkillFileBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SkillMeta{}, fmt.Errorf("%w: missing %s (%v)", ErrSkillInvalid, SkillFileName, err)
		}
		return SkillMeta{}, err
	}
	meta, body, err := ParseSkillMarkdown(rawMD, expectedDir)
	if err != nil {
		return SkillMeta{}, err
	}

	resources := map[string]string{}
	scriptFiles := map[string][]byte{}
	if isDirSrc {
		for _, sub := range []string{"references", "assets", "scripts"} {
			subPath := filepath.Join(cleanSrc, sub)
			subInfo, serr := os.Lstat(subPath)
			if serr != nil {
				if errors.Is(serr, os.ErrNotExist) {
					continue
				}
				return SkillMeta{}, fmt.Errorf("lstat %s: %w", sub, serr)
			}
			if isReparseOrSymlink(subInfo) {
				return SkillMeta{}, fmt.Errorf("%w: symlinked %s directory rejected", ErrPathEscape, sub)
			}
			if !subInfo.IsDir() {
				continue
			}

			fileCount := 0
			var walkImport func(diskDir, relPrefix string, depth int) error
			walkImport = func(diskDir, relPrefix string, depth int) error {
				if depth > maxResourceWalkDepth {
					return fmt.Errorf("%w: %s directory nesting exceeds depth %d", ErrSkillInvalid, sub, maxResourceWalkDepth)
				}
				entries, rerr := os.ReadDir(diskDir)
				if rerr != nil {
					return fmt.Errorf("read %s dir: %w", sub, rerr)
				}
				sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
				for _, entry := range entries {
					relItem := entry.Name()
					if relPrefix != "" {
						relItem = relPrefix + "/" + entry.Name()
					}
					ep := filepath.Join(diskDir, entry.Name())
					eInfo, elerr := os.Lstat(ep)
					if elerr != nil {
						return elerr
					}
					if isReparseOrSymlink(eInfo) {
						return fmt.Errorf("%w: symlinked entry %s/%s rejected", ErrPathEscape, sub, relItem)
					}
					if eInfo.IsDir() {
						if err := walkImport(ep, relItem, depth+1); err != nil {
							return err
						}
						continue
					}
					if !eInfo.Mode().IsRegular() {
						continue
					}
					fileCount++
					if fileCount > maxResourceWalkEntries {
						return fmt.Errorf("%w: %s exceeds %d file limit", ErrSkillInvalid, sub, maxResourceWalkEntries)
					}
					data, derr := readBoundedRegularFile(ep, sub+"/"+relItem, MaxSkillFileBytes)
					if derr != nil {
						return derr
					}
					if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
						if sub == "scripts" {
							// Preserve scripts/ directory presence non-executably without crashing on binary helper scripts.
							scriptFiles[relItem] = nil
							continue
						}
						return fmt.Errorf("%w: %s/%s must be UTF-8 text", ErrSkillInvalid, sub, relItem)
					}
					if sub == "scripts" {
						scriptFiles[relItem] = data
					} else {
						resources[sub+"/"+relItem] = string(data)
					}
				}
				return nil
			}
			if err := walkImport(subPath, "", 1); err != nil {
				return SkillMeta{}, err
			}
			if sub == "scripts" && len(scriptFiles) == 0 {
				scriptFiles[".gitkeep"] = []byte{}
			}
		}
	}

	draft := SkillDraft{
		Name:                meta.Name,
		Description:         meta.Description,
		License:             meta.License,
		Compatibility:       meta.Compatibility,
		Metadata:            meta.Metadata,
		AllowedTools:        meta.AllowedTools,
		Body:                body,
		Resources:           resources,
		ReplaceAllResources: true,
		RawMarkdown:         string(rawMD),
	}
	saved, err := s.SaveDraft(draft, overwrite)
	if err != nil {
		return SkillMeta{}, err
	}

	// Mirror read-only scripts/ metadata (never executed) if source contained scripts/.
	if len(scriptFiles) > 0 {
		s.mu.Lock()
		root, rerr := s.openRoot()
		if rerr != nil {
			s.mu.Unlock()
			return SkillMeta{}, rerr
		}
		if err := ensureSubdirInRoot(root, meta.Name+"/scripts"); err != nil {
			_ = root.Close()
			s.mu.Unlock()
			return SkillMeta{}, err
		}
		scriptKeys := make([]string, 0, len(scriptFiles))
		for fname := range scriptFiles {
			scriptKeys = append(scriptKeys, fname)
		}
		sort.Strings(scriptKeys)
		for _, fname := range scriptKeys {
			content := scriptFiles[fname]
			if len(content) == 0 && fname != ".gitkeep" {
				continue
			}
			normRel, perr := normalizeCleanRelPath(fname)
			if perr != nil {
				_ = root.Close()
				s.mu.Unlock()
				return SkillMeta{}, perr
			}
			if parentSub := path.Dir(normRel); parentSub != "." && parentSub != "" {
				if err := ensureSubdirInRoot(root, meta.Name+"/scripts/"+parentSub); err != nil {
					_ = root.Close()
					s.mu.Unlock()
					return SkillMeta{}, err
				}
			}
			if werr := writeSkillFileInRoot(root, s.dir, meta.Name+"/scripts/"+normRel, content, overwrite); werr != nil {
				_ = root.Close()
				s.mu.Unlock()
				return SkillMeta{}, werr
			}
		}
		saved = s.inspectSkillUnlocked(root, meta.Name, false)
		_ = root.Close()
		s.mu.Unlock()
	}

	return saved, nil
}

// ResolveSafeFolderPath verifies and returns an absolute directory inside SkillsDir for Explorer opening.
func (s *Store) ResolveSafeFolderPath(name string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return s.dir, nil
	}
	if err := ValidateSkillName(trimmed); err != nil {
		return "", err
	}
	root, err := s.openRoot()
	if err != nil {
		return "", err
	}
	defer root.Close()
	_, exists, err := checkSafeDirInRoot(root, trimmed)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", fmt.Errorf("%w: %s", ErrSkillNotFound, trimmed)
	}
	return filepath.Join(s.dir, trimmed), nil
}
