package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"codementor/internal/browser"
	"codementor/internal/llm/multimodal"
	"codementor/internal/session"
	"codementor/internal/workspace"
)

// PreviewMetaResult wraps planned attachments and context budget evaluation for Wails binding.
type PreviewMetaResult struct {
	Attachments []session.AttachmentInput    `json:"attachments"`
	Budget      multimodal.BudgetCheckResult `json:"budget"`
}

// WorkspaceRestoreResult reports the startup validation and auto-restore outcome.
type WorkspaceRestoreResult struct {
	Connected     bool                        `json:"connected"`
	RestoredFrom  string                      `json:"restoredFrom,omitempty"`
	ClearedReason string                      `json:"clearedReason,omitempty"`
	Summary       *workspace.WorkspaceSummary `json:"summary,omitempty"`
}

// WorkspaceService exposes read-only local folder operations to the Svelte frontend.
type WorkspaceService struct {
	rt *Runtime
}

func isExistingDir(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false
	}
	clean := filepath.Clean(trimmed)
	info, err := os.Stat(clean)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func (s *WorkspaceService) disconnectStaleWorkspace(stalePath string) {
	s.rt.setWorkspace(nil)
	if strings.TrimSpace(stalePath) != "" && s.rt.ConfigStore != nil {
		_, _ = s.rt.ConfigStore.RemoveWorkspacePath(stalePath)
	}
}

// SelectWorkspace opens an OS directory picker dialog and loads the selected folder read-only.
func (s *WorkspaceService) SelectWorkspace() (workspace.WorkspaceSummary, error) {
	if s.rt.hasActiveRuns() {
		return workspace.WorkspaceSummary{}, errors.New("실행 중인 대화가 완료되거나 중지된 후 작업 폴더를 변경할 수 있습니다")
	}
	if s.rt.isWorkspaceTransitioning() {
		return workspace.WorkspaceSummary{}, errors.New("다른 워크스페이스 전환 또는 동기화 작업이 진행 중입니다")
	}
	a := s.rt.app()
	if a == nil {
		return workspace.WorkspaceSummary{}, errors.New("Wails application is not initialized")
	}

	dlg := a.Dialog.OpenFile().
		SetTitle("대상 프로젝트 폴더 선택 (원본 비수정)").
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

// OpenWorkspace validates that path exists on disk, opens it read-only via os.OpenRoot,
// updates recent history and lastWorkspace, and emits workspace:updated.
func (s *WorkspaceService) OpenWorkspace(path string) (workspace.WorkspaceSummary, error) {
	endTrans, err := s.rt.tryBeginWorkspaceTransition(
		"실행 중인 대화가 완료되거나 중지된 후 작업 폴더를 변경할 수 있습니다",
		"다른 워크스페이스 전환 또는 동기화 작업이 진행 중입니다",
	)
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	defer endTrans()
	return s.openWorkspaceUnlocked(path)
}

func (s *WorkspaceService) openWorkspaceUnlocked(path string) (workspace.WorkspaceSummary, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(path))
	if cleanPath == "" || cleanPath == "." {
		return workspace.WorkspaceSummary{}, errors.New("유효한 작업 폴더 경로를 선택하세요")
	}
	if !isExistingDir(cleanPath) {
		_, _ = s.rt.ConfigStore.RemoveWorkspacePath(cleanPath)
		_, _, _ = s.rt.ConfigStore.PruneInvalidWorkspaces(isExistingDir)
		return workspace.WorkspaceSummary{}, errors.New("선택한 작업 폴더가 존재하지 않거나 접근할 수 없습니다: " + cleanPath)
	}

	ws, err := workspace.Open(cleanPath)
	if err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	s.rt.setWorkspace(ws)

	_, _ = s.rt.ConfigStore.AddRecentWorkspace(ws.RootPath())
	_, _, _ = s.rt.ConfigStore.PruneInvalidWorkspaces(isExistingDir)
	sum := ws.Summary()
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: sum})
	return sum, nil
}

// GetCurrentWorkspace validates and returns the currently open workspace summary, or nil if disconnected/stale.
func (s *WorkspaceService) GetCurrentWorkspace() (*workspace.WorkspaceSummary, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return nil, nil
	}
	if err := ws.VerifyRootAccessible(); err != nil {
		s.disconnectStaleWorkspace(ws.RootPath())
		return nil, nil
	}
	sum := ws.Summary()
	return &sum, nil
}

// RestoreLastWorkspace validates persisted workspace paths on startup, prunes missing directories,
// and reconnects LastWorkspace only when its directory still exists on disk.
func (s *WorkspaceService) RestoreLastWorkspace() (WorkspaceRestoreResult, error) {
	if ws := s.rt.currentWorkspace(); ws != nil {
		if err := ws.VerifyRootAccessible(); err == nil {
			_, _, _ = s.rt.ConfigStore.PruneInvalidWorkspaces(isExistingDir)
			sum := ws.Summary()
			return WorkspaceRestoreResult{
				Connected:    true,
				RestoredFrom: ws.RootPath(),
				Summary:      &sum,
			}, nil
		}
		s.disconnectStaleWorkspace(ws.RootPath())
	}

	beforeCfg, err := s.rt.ConfigStore.LoadConfig()
	if err != nil {
		return WorkspaceRestoreResult{}, err
	}
	candidate := strings.TrimSpace(beforeCfg.LastWorkspace)
	cfg, _, pruneErr := s.rt.ConfigStore.PruneInvalidWorkspaces(isExistingDir)
	if pruneErr != nil {
		return WorkspaceRestoreResult{}, pruneErr
	}

	if candidate == "" {
		return WorkspaceRestoreResult{Connected: false}, nil
	}
	if cfg.LastWorkspace == "" {
		return WorkspaceRestoreResult{
			Connected:     false,
			ClearedReason: "기존 작업 폴더가 존재하지 않아 연결을 비웠습니다: " + candidate,
		}, nil
	}

	sum, openErr := s.OpenWorkspace(cfg.LastWorkspace)
	if openErr != nil {
		_, _ = s.rt.ConfigStore.RemoveWorkspacePath(cfg.LastWorkspace)
		return WorkspaceRestoreResult{
			Connected:     false,
			ClearedReason: fmt.Sprintf("기존 작업 폴더를 열 수 없어 연결을 비웠습니다 (%v)", openErr),
		}, nil
	}
	return WorkspaceRestoreResult{
		Connected:    true,
		RestoredFrom: sum.RootPath,
		Summary:      &sum,
	}, nil
}

// CloseWorkspace explicitly disconnects the active workspace and clears LastWorkspace while keeping valid recent history.
func (s *WorkspaceService) CloseWorkspace() error {
	endTrans, err := s.rt.tryBeginWorkspaceTransition(
		"실행 중인 대화가 완료되거나 중지된 후 작업 폴더 연결을 해제할 수 있습니다",
		"다른 워크스페이스 전환 또는 동기화 작업이 진행 중입니다",
	)
	if err != nil {
		return err
	}
	defer endTrans()
	s.rt.setWorkspace(nil)
	if s.rt.BrowserManager != nil && s.rt.BrowserManager.Status().Mode != browser.ModeOff {
		s.rt.BrowserManager.Disconnect()
	}
	_, err = s.rt.ConfigStore.SetLastWorkspace("")
	return err
}

// RescanWorkspace verifies live directory access, rescans with Hard Denylist/.gitignore filters, and emits workspace:updated.
func (s *WorkspaceService) RescanWorkspace() (workspace.WorkspaceSummary, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return workspace.WorkspaceSummary{}, errors.New("열린 작업 폴더가 없습니다")
	}
	if err := ws.VerifyRootAccessible(); err != nil {
		s.disconnectStaleWorkspace(ws.RootPath())
		return workspace.WorkspaceSummary{}, fmt.Errorf("작업 폴더에 접근할 수 없어 연결이 해제되었습니다: %w", err)
	}
	if err := ws.Rescan(); err != nil {
		return workspace.WorkspaceSummary{}, err
	}
	sum := ws.Summary()
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: sum})
	return sum, nil
}

// GetWorkspaceTree verifies live root accessibility, refreshes the disk index, and returns the filtered tree.
func (s *WorkspaceService) GetWorkspaceTree(maxDepth int) ([]workspace.FileEntry, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return []workspace.FileEntry{}, nil
	}
	if err := ws.VerifyRootAccessible(); err != nil {
		s.disconnectStaleWorkspace(ws.RootPath())
		return []workspace.FileEntry{}, err
	}
	if err := ws.Rescan(); err != nil {
		return []workspace.FileEntry{}, err
	}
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
	if err := ws.VerifyRootAccessible(); err != nil {
		s.disconnectStaleWorkspace(ws.RootPath())
		return PreviewMetaResult{}, fmt.Errorf("작업 폴더에 접근할 수 없어 연결이 해제되었습니다: %w", err)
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

	for _, rp := range relPaths {
		if _, found := ws.FindEntry(rp); !found {
			return PreviewMetaResult{}, errors.New("첨부 대상 파일을 찾을 수 없습니다: " + rp)
		}
	}

	prep, err := multimodal.EstimateAttachments(multimodal.PrepareRequest{
		Workspace:  ws,
		Provider:   resolvedProv,
		Model:      spec,
		MediaPrefs: cfg.Media,
		RelPaths:   relPaths,
	})
	if err != nil {
		return PreviewMetaResult{}, err
	}

	budget := multimodal.EvaluateBudget(spec, prep.EstimatedTokens)
	return PreviewMetaResult{
		Attachments: prep.Attachments,
		Budget:      budget,
	}, nil
}
