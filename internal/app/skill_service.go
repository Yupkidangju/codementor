package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"codementor/internal/llm"
	"codementor/internal/session"
	"codementor/internal/skills"
	"codementor/internal/workspace"
)

// SkillService manages app-dedicated Read-Only agentskills.io SKILL.md modules and AI drafting flows.
type SkillService struct {
	rt *Runtime
}

// ListSkills returns all installed skills under %LOCALAPPDATA%\CodeMentor\skills\ with enabled/valid status.
func (s *SkillService) ListSkills() ([]skills.SkillMeta, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return nil, err
	}
	list, err := s.rt.SkillStore.List(cfg.Skills.EnabledIDs)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []skills.SkillMeta{}
	}
	return list, nil
}

// GetSkillDetail returns parsed metadata, Markdown body, raw SKILL.md, and Read-Only resource metadata.
func (s *SkillService) GetSkillDetail(name string) (skills.SkillDetail, error) {
	norm := strings.ToLower(strings.TrimSpace(name))
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return skills.SkillDetail{}, err
	}
	enabled := slices.Contains(cfg.Skills.EnabledIDs, norm)
	return s.rt.SkillStore.GetDetail(norm, enabled)
}

// SetSkillEnabled toggles a valid skill ON/OFF in config.json (immediately picked up on next turn).
func (s *SkillService) SetSkillEnabled(name string, enabled bool) ([]skills.SkillMeta, error) {
	norm := strings.ToLower(strings.TrimSpace(name))
	if err := skills.ValidateSkillName(norm); err != nil {
		return nil, err
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return nil, err
	}

	if enabled {
		det, derr := s.rt.SkillStore.GetDetail(norm, false)
		if derr != nil {
			return nil, derr
		}
		if !det.Meta.Valid {
			return nil, fmt.Errorf("%w: %s", skills.ErrSkillInvalid, det.Meta.ValidationError)
		}
		if !slices.Contains(cfg.Skills.EnabledIDs, norm) {
			cfg.Skills.EnabledIDs = append(cfg.Skills.EnabledIDs, norm)
		}
	} else {
		filtered := make([]string, 0, len(cfg.Skills.EnabledIDs))
		for _, id := range cfg.Skills.EnabledIDs {
			if id != norm {
				filtered = append(filtered, id)
			}
		}
		cfg.Skills.EnabledIDs = filtered
	}

	cfg.Skills = session.NormalizeSkillsConfig(cfg.Skills)
	if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
		return nil, err
	}
	return s.emitUpdatedAndReturn(cfg)
}

// GenerateSkillDraft uses the active LLM to generate a validated SKILL.md draft without writing anything to disk.
func (s *SkillService) GenerateSkillDraft(prompt string, includeProjectMap bool) (skills.SkillDraft, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return skills.SkillDraft{}, err
	}
	prov, spec, err := s.resolveActiveDraftLLM(cfg)
	if err != nil {
		return skills.SkillDraft{}, err
	}

	var projectMap string
	if includeProjectMap {
		if ws := s.rt.currentWorkspace(); ws != nil {
			if pm, _, pmErr := ws.BuildProjectMap(workspace.DefaultProjectMapDepth, workspace.DefaultProjectMapTokens); pmErr == nil {
				projectMap = pm
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return skills.GenerateDraft(ctx, prov, spec, prompt, projectMap)
}

// RefineSkillDraft asks the active LLM to revise an in-memory draft without writing anything to disk.
func (s *SkillService) RefineSkillDraft(current skills.SkillDraft, instruction string) (skills.SkillDraft, error) {
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return skills.SkillDraft{}, err
	}
	prov, spec, err := s.resolveActiveDraftLLM(cfg)
	if err != nil {
		return skills.SkillDraft{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return skills.RefineDraft(ctx, prov, spec, current, instruction)
}

// DraftSkillFromMessage extracts a reusable SKILL.md draft from an existing assistant chat reply without writing to disk.
func (s *SkillService) DraftSkillFromMessage(sessionID, messageID string) (skills.SkillDraft, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return skills.SkillDraft{}, errors.New("열린 작업 폴더가 없습니다")
	}
	sess, err := s.rt.SessionStore.Load(ws.WorkspaceHash(), sessionID)
	if err != nil {
		return skills.SkillDraft{}, err
	}

	var msgContent string
	found := false
	for _, m := range sess.Messages {
		if m.MessageID == messageID {
			msgContent = m.Content
			found = true
			break
		}
	}
	if !found {
		return skills.SkillDraft{}, errors.New("선택한 메시지를 찾을 수 없습니다")
	}

	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return skills.SkillDraft{}, err
	}
	prov, spec, err := s.resolveActiveDraftLLM(cfg)
	if err != nil {
		return skills.SkillDraft{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return skills.DraftFromMessage(ctx, prov, spec, msgContent)
}

// SaveSkillDraft persists a validated SkillDraft atomically (O_EXCL when overwrite=false) only after explicit user save.
func (s *SkillService) SaveSkillDraft(draft skills.SkillDraft, overwrite bool, enableAfterSave bool) (skills.SkillMeta, error) {
	meta, err := s.rt.SkillStore.SaveDraft(draft, overwrite)
	if err != nil {
		return skills.SkillMeta{}, err
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return skills.SkillMeta{}, err
	}
	if enableAfterSave && !slices.Contains(cfg.Skills.EnabledIDs, meta.Name) {
		cfg.Skills.EnabledIDs = append(cfg.Skills.EnabledIDs, meta.Name)
		cfg.Skills = session.NormalizeSkillsConfig(cfg.Skills)
		if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
			return skills.SkillMeta{}, err
		}
	}
	meta.Enabled = slices.Contains(cfg.Skills.EnabledIDs, meta.Name)
	_, _ = s.emitUpdatedAndReturn(cfg)
	return meta, nil
}

// DeleteSkill deletes a skill from %LOCALAPPDATA%\CodeMentor\skills\ and clears it from enabledIds.
func (s *SkillService) DeleteSkill(name string) error {
	norm := strings.ToLower(strings.TrimSpace(name))
	if err := s.rt.SkillStore.Delete(norm); err != nil {
		return err
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return err
	}
	filtered := make([]string, 0, len(cfg.Skills.EnabledIDs))
	changed := false
	for _, id := range cfg.Skills.EnabledIDs {
		if id == norm {
			changed = true
			continue
		}
		filtered = append(filtered, id)
	}
	if changed {
		cfg.Skills.EnabledIDs = filtered
		if err := s.rt.ConfigStore.SaveConfig(cfg); err != nil {
			return err
		}
	}
	_, _ = s.emitUpdatedAndReturn(cfg)
	return nil
}

// ImportSkillFromDialog opens the OS folder dialog to validate and import an external agentskills.io folder.
func (s *SkillService) ImportSkillFromDialog() (skills.SkillMeta, error) {
	a := s.rt.app()
	if a == nil {
		return skills.SkillMeta{}, errors.New("Wails application is not initialized")
	}
	dlg := a.Dialog.OpenFile().
		SetTitle("가져올 스킬 폴더 선택 (agentskills.io · Read-Only)").
		CanChooseDirectories(true).
		CanChooseFiles(false)
	if win := s.rt.window(); win != nil {
		dlg.AttachToWindow(win)
	}
	selected, err := dlg.PromptForSingleSelection()
	if err != nil {
		return skills.SkillMeta{}, err
	}
	if strings.TrimSpace(selected) == "" {
		return skills.SkillMeta{}, errors.New("스킬 폴더 선택이 취소되었습니다")
	}
	return s.importSkillFromPath(selected, false)
}

func (s *SkillService) importSkillFromPath(srcPath string, overwrite bool) (skills.SkillMeta, error) {
	meta, err := s.rt.SkillStore.ImportFromPath(srcPath, overwrite)
	if err != nil {
		return skills.SkillMeta{}, err
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err == nil {
		meta.Enabled = slices.Contains(cfg.Skills.EnabledIDs, meta.Name)
		_, _ = s.emitUpdatedAndReturn(cfg)
	}
	return meta, nil
}

// OpenSkillFolder opens the verified app-dedicated skills root or a specific skill folder in Windows Explorer.
func (s *SkillService) OpenSkillFolder(name string) error {
	target, err := s.rt.SkillStore.ResolveSafeFolderPath(strings.ToLower(strings.TrimSpace(name)))
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return fmt.Errorf("folder launch supported on Windows only (path: %s)", target)
	}
	return exec.Command("explorer.exe", target).Start()
}

func (s *SkillService) resolveActiveDraftLLM(cfg session.AppConfig) (llm.Provider, session.ModelSpec, error) {
	provID, spec, err := s.rt.resolveModelTarget(cfg, "", "", "", "")
	if err != nil {
		return nil, session.ModelSpec{}, err
	}
	prov, _, _, err := s.rt.buildProviderByID(cfg, provID)
	if err != nil {
		return nil, session.ModelSpec{}, err
	}
	return prov, spec, nil
}

func (s *SkillService) emitUpdatedAndReturn(cfg session.AppConfig) ([]skills.SkillMeta, error) {
	list, err := s.rt.SkillStore.List(cfg.Skills.EnabledIDs)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []skills.SkillMeta{}
	}
	cat, catErr := s.rt.SkillStore.BuildDiscoveryCatalog(cfg.Skills.EnabledIDs)
	if catErr == nil {
		s.rt.emit(EventSkillsUpdated, SkillsUpdatedEvent{
			Skills:             list,
			CatalogBytes:       cat.ByteLength,
			ExceedsRecommended: cat.ExceedsRecommended,
		})
	} else {
		s.rt.emit(EventSkillsUpdated, SkillsUpdatedEvent{
			Skills: list,
		})
	}
	return list, nil
}
