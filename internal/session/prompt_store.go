package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultPromptProfileID identifies the non-deletable baseline master prompt profile.
	DefaultPromptProfileID = "builtin_default"
	// MaxPromptProfileBytes caps a single master prompt profile's content at 32 KiB.
	MaxPromptProfileBytes = 32 * 1024
)

var (
	ErrPromptProfileNotFound = errors.New("prompt profile not found")
	ErrBuiltinProfileLocked  = errors.New("default builtin prompt profile cannot be deleted")
	safeProfileIDRegex       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{1,63}$`)
)

// PromptProfile defines a reusable user master prompt / persona / analysis ruleset.
// Stored in %LOCALAPPDATA%\CodeMentor\prompt_profiles.json.
type PromptProfile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
	IsBuiltin   bool   `json:"isBuiltin"`
	UpdatedAt   string `json:"updatedAt"`
}

type promptProfilesFile struct {
	SchemaVersion int             `json:"schemaVersion"`
	Profiles      []PromptProfile `json:"profiles"`
}

// DefaultPromptProfiles returns the initial starter profiles seeded on first launch.
func DefaultPromptProfiles() []PromptProfile {
	now := "2026-11-29T00:00:00Z"
	return []PromptProfile{
		{
			ID:          DefaultPromptProfileID,
			Name:        "기본 제3자 조언자",
			Description: "코드 리뷰·설계 검토·산출물 평가를 균형 있게 수행하는 기본 조언자",
			Content:     "독립된 제3자 시니어 엔지니어 관점에서 리스크, 트레이드오프, 예외 처리, 유지보수성을 객관적으로 검토하라. 관찰된 사실(파일:라인)을 먼저 짚고 근거 있는 개선안을 제시하라.",
			IsBuiltin:   true,
			UpdatedAt:   now,
		},
		{
			ID:          "preset_security_reviewer",
			Name:        "보안·방어적 코드 리뷰어",
			Description: "인증/인가, 경로 탈출, 입력 검증, 동시성 경합, 비밀 유출 중심으로 엄격 검토",
			Content:     "보안 및 신뢰 경계 검증 관점에서 분석하라. 입력 검증 누락, 권한 우회, TLS/오리진 경계, 레이스 컨디션, 에러 은폐, 민감정보 노출 가능성을 우선순위([P0]/[P1]/[P2])로 지적하고 재현 조건과 최소 수정안을 제시하라.",
			IsBuiltin:   false,
			UpdatedAt:   now,
		},
		{
			ID:          "preset_architect",
			Name:        "아키텍트·구조 단순화 검토자",
			Description: "모듈 경계, 의존 방향, API 계약 일관성, 복잡도 축소에 집중",
			Content:     "아키텍처와 장기 유지보수 관점에서 평가하라. 과도한 추상화, 모호한 의존 방향, 계약 불일치, 상태 관리 복잡도를 짚고 선택지별 장단점을 표 또는 Mermaid 다이어그램으로 비교 제시하라.",
			IsBuiltin:   false,
			UpdatedAt:   now,
		},
	}
}

// PromptProfileStore manages CRUD persistence for user master prompt profiles.
type PromptProfileStore struct {
	paths Paths
	mu    sync.Mutex
}

// NewPromptProfileStore constructs a PromptProfileStore bound to paths.
func NewPromptProfileStore(paths Paths) *PromptProfileStore {
	return &PromptProfileStore{paths: paths}
}

// List returns all saved master prompt profiles, seeding starter presets on first run.
func (s *PromptProfileStore) List() ([]PromptProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	out := make([]PromptProfile, len(file.Profiles))
	copy(out, file.Profiles)
	return out, nil
}

// Get retrieves a prompt profile by id, falling back to DefaultPromptProfileID if id is empty.
func (s *PromptProfileStore) Get(id string) (PromptProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.loadLocked()
	if err != nil {
		return PromptProfile{}, err
	}
	target := strings.TrimSpace(id)
	if target == "" {
		target = DefaultPromptProfileID
	}
	for _, p := range file.Profiles {
		if p.ID == target {
			return p, nil
		}
	}
	return PromptProfile{}, fmt.Errorf("%w: %s", ErrPromptProfileNotFound, target)
}

// Save creates or updates a master prompt profile atomically.
func (s *PromptProfileStore) Save(prof PromptProfile) (PromptProfile, error) {
	name := strings.TrimSpace(prof.Name)
	if name == "" {
		return PromptProfile{}, errors.New("프로파일 이름은 비워둘 수 없습니다")
	}
	if len([]rune(name)) > 80 {
		return PromptProfile{}, errors.New("프로파일 이름은 80자 이하여야 합니다")
	}
	content := strings.TrimSpace(prof.Content)
	if content == "" {
		return PromptProfile{}, errors.New("마스터 프롬프트 본문은 비워둘 수 없습니다")
	}
	if len(content) > MaxPromptProfileBytes {
		return PromptProfile{}, fmt.Errorf("마스터 프롬프트 본문은 %d KiB를 초과할 수 없습니다", MaxPromptProfileBytes/1024)
	}

	id := strings.TrimSpace(prof.ID)
	if id == "" {
		gen, err := newProfileID()
		if err != nil {
			return PromptProfile{}, err
		}
		id = gen
	} else if !safeProfileIDRegex.MatchString(id) {
		return PromptProfile{}, errors.New("유효하지 않은 프로파일 ID 형식입니다")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.loadLocked()
	if err != nil {
		return PromptProfile{}, err
	}

	saved := PromptProfile{
		ID:          id,
		Name:        name,
		Description: strings.TrimSpace(prof.Description),
		Content:     content,
		IsBuiltin:   id == DefaultPromptProfileID,
		UpdatedAt:   time.Now().Format(time.RFC3339),
	}

	updatedIdx := -1
	for i, existing := range file.Profiles {
		if existing.ID == id {
			updatedIdx = i
			break
		}
	}
	if updatedIdx >= 0 {
		file.Profiles[updatedIdx] = saved
	} else {
		file.Profiles = append(file.Profiles, saved)
	}

	if err := s.saveLocked(file); err != nil {
		return PromptProfile{}, err
	}
	return saved, nil
}

// Delete removes a custom prompt profile while protecting builtin_default.
func (s *PromptProfileStore) Delete(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return ErrPromptProfileNotFound
	}
	if target == DefaultPromptProfileID {
		return ErrBuiltinProfileLocked
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := s.loadLocked()
	if err != nil {
		return err
	}

	next := make([]PromptProfile, 0, len(file.Profiles))
	found := false
	for _, p := range file.Profiles {
		if p.ID == target {
			found = true
			continue
		}
		next = append(next, p)
	}
	if !found {
		return fmt.Errorf("%w: %s", ErrPromptProfileNotFound, target)
	}
	file.Profiles = next
	return s.saveLocked(file)
}

func (s *PromptProfileStore) loadLocked() (promptProfilesFile, error) {
	raw, err := os.ReadFile(s.paths.PromptProfilesFile)
	if errors.Is(err, os.ErrNotExist) {
		seeded := promptProfilesFile{
			SchemaVersion: 1,
			Profiles:      DefaultPromptProfiles(),
		}
		_ = s.saveLocked(seeded)
		return seeded, nil
	}
	if err != nil {
		return promptProfilesFile{}, fmt.Errorf("read prompt_profiles.json: %w", err)
	}

	var file promptProfilesFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return promptProfilesFile{}, fmt.Errorf("parse prompt_profiles.json: %w", err)
	}
	if file.SchemaVersion == 0 {
		file.SchemaVersion = 1
	}
	hasBuiltin := false
	for i := range file.Profiles {
		if file.Profiles[i].ID == DefaultPromptProfileID {
			file.Profiles[i].IsBuiltin = true
			hasBuiltin = true
		}
	}
	if !hasBuiltin {
		def := DefaultPromptProfiles()[0]
		file.Profiles = append([]PromptProfile{def}, file.Profiles...)
	}
	return file, nil
}

func (s *PromptProfileStore) saveLocked(file promptProfilesFile) error {
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal prompt_profiles.json: %w", err)
	}
	return AtomicWriteFile(s.paths.PromptProfilesFile, data, 0o600)
}

func newProfileID() (string, error) {
	buf := make([]byte, 5)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate profile id: %w", err)
	}
	return "prof_" + hex.EncodeToString(buf), nil
}
