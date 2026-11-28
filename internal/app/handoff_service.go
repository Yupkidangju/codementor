package app

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"codementor/internal/handoff"
)

// CreateHandoffRequest creates a new document strictly inside <workspace>/_codementor_handoff/ via O_EXCL.
type CreateHandoffRequest struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// UpdateHandoffRequest updates an existing CodeMentor-owned handoff document.
type UpdateHandoffRequest struct {
	DocID              string `json:"docId"`
	Title              string `json:"title"`
	Content            string `json:"content"`
	ExpectedSHA256     string `json:"expectedSha256"`
	ForceAfterConflict bool   `json:"forceAfterConflict"`
}

// HandoffDraft is prefilled into HandoffDrawer when clicking "Hand-off 초안 ↗" on a chat reply.
type HandoffDraft struct {
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Content     string   `json:"content"`
	SourceFiles []string `json:"sourceFiles"`
}

// HandoffService exposes controlled creation and ownership-verified updates of handoff documents.
type HandoffService struct {
	rt *Runtime
}

// ListHandoffDocs returns owned handoff documents for the open workspace.
func (s *HandoffService) ListHandoffDocs(workspaceHash string) ([]handoff.HandoffDocMeta, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return []handoff.HandoffDocMeta{}, nil
	}
	wh := workspaceHash
	if wh == "" {
		wh = ws.WorkspaceHash()
	}
	return s.rt.HandoffStore.List(ws.RootPath(), wh)
}

// ReadHandoffDoc returns the Markdown body and conflict status of an owned handoff document.
func (s *HandoffService) ReadHandoffDoc(docID string) (handoff.HandoffDocDetail, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return handoff.HandoffDocDetail{}, errors.New("열린 작업 폴더가 없습니다")
	}
	return s.rt.HandoffStore.Read(ws.RootPath(), ws.WorkspaceHash(), docID)
}

// CreateHandoffDoc creates a new YYYY-MM-DD_<slug>.md file in _codementor_handoff/ with O_CREATE|O_EXCL.
func (s *HandoffService) CreateHandoffDoc(req CreateHandoffRequest) (handoff.HandoffDocDetail, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return handoff.HandoffDocDetail{}, errors.New("열린 작업 폴더가 없습니다")
	}
	detail, err := s.rt.HandoffStore.Create(handoff.CreateRequest{
		WorkspaceRoot: ws.RootPath(),
		WorkspaceHash: ws.WorkspaceHash(),
		Slug:          req.Slug,
		Title:         req.Title,
		Content:       req.Content,
	})
	if err != nil {
		return handoff.HandoffDocDetail{}, err
	}

	_ = ws.Rescan()
	s.emitUpdated(ws.RootPath(), ws.WorkspaceHash())
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: ws.Summary()})
	return detail, nil
}

// UpdateHandoffDoc updates an existing CodeMentor-owned handoff document after SHA-256 verification.
func (s *HandoffService) UpdateHandoffDoc(req UpdateHandoffRequest) (handoff.HandoffDocDetail, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return handoff.HandoffDocDetail{}, errors.New("열린 작업 폴더가 없습니다")
	}
	detail, err := s.rt.HandoffStore.Update(handoff.UpdateRequest{
		WorkspaceRoot:      ws.RootPath(),
		WorkspaceHash:      ws.WorkspaceHash(),
		DocID:              req.DocID,
		Title:              req.Title,
		Content:            req.Content,
		ExpectedSHA256:     req.ExpectedSHA256,
		ForceAfterConflict: req.ForceAfterConflict,
	})
	if err != nil {
		return handoff.HandoffDocDetail{}, err
	}

	_ = ws.Rescan()
	s.emitUpdated(ws.RootPath(), ws.WorkspaceHash())
	return detail, nil
}

// DeleteHandoffDoc removes a CodeMentor-owned handoff document after verifying ownership and disk SHA-256 match.
func (s *HandoffService) DeleteHandoffDoc(docID string) error {
	return s.deleteDoc(docID, false)
}

// ForceDeleteHandoffDoc removes an owned handoff document after explicit user confirmation of external modification.
func (s *HandoffService) ForceDeleteHandoffDoc(docID string) error {
	return s.deleteDoc(docID, true)
}

func (s *HandoffService) deleteDoc(docID string, force bool) error {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return errors.New("열린 작업 폴더가 없습니다")
	}
	if err := s.rt.HandoffStore.DeleteWithOptions(handoff.DeleteRequest{
		WorkspaceRoot:      ws.RootPath(),
		WorkspaceHash:      ws.WorkspaceHash(),
		DocID:              docID,
		ForceAfterConflict: force,
	}); err != nil {
		return err
	}
	_ = ws.Rescan()
	s.emitUpdated(ws.RootPath(), ws.WorkspaceHash())
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: ws.Summary()})
	return nil
}

// DraftHandoffFromSession formats a chat assistant message and its read file paths into a handoff draft.
func (s *HandoffService) DraftHandoffFromSession(sessionID, messageID string) (HandoffDraft, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return HandoffDraft{}, errors.New("열린 작업 폴더가 없습니다")
	}
	sess, err := s.rt.SessionStore.Load(ws.WorkspaceHash(), sessionID)
	if err != nil {
		return HandoffDraft{}, err
	}

	var targetMsgContent string
	seenFiles := map[string]struct{}{}
	var sourceFiles []string
	found := false

	for _, m := range sess.Messages {
		if m.MessageID == messageID {
			found = true
			targetMsgContent = m.Content
			for _, tr := range m.ToolReads {
				if tr.RelPath != "" && tr.RelPath != "." && tr.RelPath != "*" {
					if _, dup := seenFiles[tr.RelPath]; !dup {
						seenFiles[tr.RelPath] = struct{}{}
						sourceFiles = append(sourceFiles, tr.RelPath)
					}
				}
			}
			break
		}
	}
	if !found {
		return HandoffDraft{}, errors.New("선택한 메시지를 찾을 수 없습니다")
	}

	wsName := filepath.Base(ws.RootPath())
	title := sess.Title
	if strings.TrimSpace(title) == "" || title == "새 대화" {
		title = wsName + " Hand-off"
	}
	slug := "session-handoff"
	formatted := handoff.DraftFromSession(wsName, "", title, sourceFiles, targetMsgContent, time.Now())

	return HandoffDraft{
		Slug:        slug,
		Title:       title,
		Content:     formatted,
		SourceFiles: sourceFiles,
	}, nil
}

func (s *HandoffService) emitUpdated(rootPath, wsHash string) {
	if docs, err := s.rt.HandoffStore.List(rootPath, wsHash); err == nil {
		s.rt.emit(EventHandoffUpdated, HandoffUpdatedEvent{
			WorkspaceHash: wsHash,
			Docs:          docs,
		})
	}
}
