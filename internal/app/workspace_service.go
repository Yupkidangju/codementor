package app

import (
	"errors"

	"codementor/internal/llm/multimodal"
	"codementor/internal/session"
	"codementor/internal/workspace"
)

// PreviewMetaResult wraps planned attachments and context budget evaluation for Wails binding.
type PreviewMetaResult struct {
	Attachments []session.AttachmentInput    `json:"attachments"`
	Budget      multimodal.BudgetCheckResult `json:"budget"`
}

// WorkspaceService exposes read-only local folder operations to the Svelte frontend.
type WorkspaceService struct {
	rt *Runtime
}

// SelectWorkspace opens an OS directory picker dialog and loads the selected folder read-only.
func (s *WorkspaceService) SelectWorkspace() (workspace.WorkspaceSummary, error) {
	a := s.rt.app()
	if a == nil {
		return workspace.WorkspaceSummary{}, errors.New("Wails application is not initialized")
	}

	dlg := a.Dialog.OpenFile().
		SetTitle("대상 프로젝트 폴더 선택 (Read-Only)").
		CanChooseDirectories(true).
		CanChooseFiles(false)
	if win := s.rt.window(); win != nil {
		dlg.AttachToWindow(win)
	}

	selected, err := dlg.PromptForSingleSelection()
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	if selected == "" {
		return workspace.WorkspaceSummary{}, errors.New("폴더 선택이 취소되었습니다")
	}
	return s.OpenWorkspace(selected)
}

// OpenWorkspace opens path read-only via os.OpenRoot, updates recent history, and emits workspace:updated.
func (s *WorkspaceService) OpenWorkspace(path string) (workspace.WorkspaceSummary, error) {
	ws, err := workspace.Open(path)
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	s.rt.setWorkspace(ws)

	_, _ = s.rt.ConfigStore.AddRecentWorkspace(ws.RootPath())
	sum := ws.Summary()
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: sum})
	return sum, nil
}

// RescanWorkspace rescans the open workspace with Hard Denylist and .gitignore filters and emits workspace:updated.
func (s *WorkspaceService) RescanWorkspace() (workspace.WorkspaceSummary, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return workspace.WorkspaceSummary{}, errors.New("열린 작업 폴더가 없습니다")
	}
	if err := ws.Rescan(); err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	sum := ws.Summary()
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: sum})
	return sum, nil
}

// GetWorkspaceTree refreshes the index against disk and returns the filtered read-only file tree capped at maxDepth.
func (s *WorkspaceService) GetWorkspaceTree(maxDepth int) ([]workspace.FileEntry, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return []workspace.FileEntry{}, nil
	}
	_ = ws.Rescan()
	return ws.GetTree(maxDepth), nil
}

// SearchFiles searches indexed relative paths for '@file' autocomplete (max 30 results).
func (s *WorkspaceService) SearchFiles(query string) ([]workspace.FileEntry, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return []workspace.FileEntry{}, nil
	}
	return ws.SearchFiles(query, 30), nil
}

// PreviewFileMeta computes transport modes and estimated context budget using the saved active model.
func (s *WorkspaceService) PreviewFileMeta(relPaths []string) (PreviewMetaResult, error) {
	return s.PreviewFileMetaForModel("", "", relPaths)
}

// PreviewFileMetaForModel computes transport modes and estimated budget using the caller's selected
// provider/model override (falling back to active config when empty) for IMP-F002 parity with SendMessage.
func (s *WorkspaceService) PreviewFileMetaForModel(
	provider session.ProviderID,
	modelID string,
	relPaths []string,
) (PreviewMetaResult, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return PreviewMetaResult{}, errors.New("열린 작업 폴더가 없습니다")
	}
	cfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return PreviewMetaResult{}, err
	}

	resolvedProv, spec, resolveErr := s.rt.resolveModelTarget(cfg, "", "", provider, modelID)
	if resolveErr != nil {
		if !session.IsValidProvider(resolvedProv) {
			resolvedProv = cfg.ActiveProvider
		}
		if !session.IsValidProvider(resolvedProv) {
			resolvedProv = session.ProviderGemini
		}
		spec = session.ModelSpec{Provider: resolvedProv, ID: modelID}
	}

	atts := make([]session.AttachmentInput, 0, len(relPaths))
	totalToks := 0
	for _, rp := range relPaths {
		entry, found := ws.FindEntry(rp)
		if !found {
			return PreviewMetaResult{}, errors.New("첨부 대상 파일을 찾을 수 없습니다: " + rp)
		}
		att, err := multimodal.PlanAttachment(resolvedProv, spec, cfg.Media, entry, false)
		if err != nil {
			return PreviewMetaResult{}, err
		}
		atts = append(atts, att)
		totalToks += entry.EstimatedToks
	}

	budget := multimodal.EvaluateBudget(spec, totalToks)
	return PreviewMetaResult{
		Attachments: atts,
		Budget:      budget,
	}, nil
}
