package app

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"codementor/internal/handoff"
	"codementor/internal/session"
	"os"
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
	return s.rt.HandoffStore.ListForTarget(ws.RootPath(), wh, ws.IsRemote())
}

// ReadHandoffDoc returns the Markdown body and conflict status of an owned handoff document.
func (s *HandoffService) ReadHandoffDoc(docID string) (handoff.HandoffDocDetail, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return handoff.HandoffDocDetail{}, errors.New("열린 작업 폴더가 없습니다")
	}
	return s.rt.HandoffStore.ReadForTarget(ws.RootPath(), ws.WorkspaceHash(), docID, ws.IsRemote())
}

// CreateHandoffDoc creates a new YYYY-MM-DD_<slug>.md file in _codementor_handoff/ (or remote_handoffs/<wsHash>/) with O_CREATE|O_EXCL.
func (s *HandoffService) CreateHandoffDoc(req CreateHandoffRequest) (handoff.HandoffDocDetail, error) {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return handoff.HandoffDocDetail{}, errors.New("열린 작업 폴더가 없습니다")
	}
	detail, err := s.rt.HandoffStore.Create(handoff.CreateRequest{
		WorkspaceRoot: ws.RootPath(),
		WorkspaceHash: ws.WorkspaceHash(),
		IsRemote:      ws.IsRemote(),
		Slug:          req.Slug,
		Title:         req.Title,
		Content:       req.Content,
	})
	if err != nil {
		return handoff.HandoffDocDetail{}, err
	}

	_ = ws.Rescan()
	s.emitUpdated(ws.RootPath(), ws.WorkspaceHash(), ws.IsRemote())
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
		IsRemote:           ws.IsRemote(),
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
	s.emitUpdated(ws.RootPath(), ws.WorkspaceHash(), ws.IsRemote())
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
		IsRemote:           ws.IsRemote(),
		DocID:              docID,
		ForceAfterConflict: force,
	}); err != nil {
		return err
	}
	_ = ws.Rescan()
	s.emitUpdated(ws.RootPath(), ws.WorkspaceHash(), ws.IsRemote())
	s.rt.emit(EventWorkspaceUpdated, WorkspaceUpdatedEvent{Summary: ws.Summary()})
	return nil
}

// OpenHandoffFolder opens the verified local _codementor_handoff/ or isolated remote_handoffs/<wsHash>/ directory in Windows Explorer.
// For local workspaces, preserves ADR-003 lazy creation by not creating an empty folder before the first handoff document exists.
func (s *HandoffService) OpenHandoffFolder() error {
	ws := s.rt.currentWorkspace()
	if ws == nil {
		return errors.New("열린 작업 폴더가 없습니다")
	}
	createIfMissing := ws.IsRemote()
	target, err := s.rt.HandoffStore.ResolveSafeFolderPath(ws.RootPath(), ws.WorkspaceHash(), ws.IsRemote(), createIfMissing)
	if err != nil {
		if !ws.IsRemote() && errors.Is(err, os.ErrNotExist) {
			return errors.New("아직 생성된 Hand-off 문서가 없어 _codementor_handoff 폴더가 생성되지 않았습니다")
		}
		return err
	}
	if runtime.GOOS != "windows" {
		return fmt.Errorf("folder launch supported on Windows only (path: %s)", target)
	}
	return exec.Command("explorer.exe", target).Start()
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

	var targetMsg session.ChatMessage
	var targetMsgContent string
	seenFiles := map[string]struct{}{}
	var sourceFiles []string
	found := false

	for idx, m := range sess.Messages {
		if m.MessageID == messageID {
			found = true
			targetMsg = m
			targetMsgContent = m.Content
			if idx > 0 && sess.Messages[idx-1].Role == "user" {
				for _, att := range sess.Messages[idx-1].Attachments {
					if att.RelPath != "" && att.RelPath != "." && att.RelPath != "*" {
						if _, dup := seenFiles[att.RelPath]; !dup {
							seenFiles[att.RelPath] = struct{}{}
							sourceFiles = append(sourceFiles, att.RelPath)
						}
					}
				}
			}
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
	if targetMsg.Status != "" && targetMsg.Status != "complete" {
		finishLabel := targetMsg.FinishReason
		if finishLabel == "" {
			finishLabel = targetMsg.Status
		}
		targetMsgContent = fmt.Sprintf(
			"> **주의: 미완료 응답 기반 초안** (상태: `%s`, 종료 사유: `%s`). 내용이 잘렸거나 차단되었을 수 있으므로 저장 전 본문을 확인하세요.\n\n%s",
			targetMsg.Status, finishLabel, targetMsgContent,
		)
	}

	wsName := filepath.Base(ws.RootPath())
	if ws.IsRemote() {
		sum := ws.Summary()
		if strings.TrimSpace(sum.Grounding.RemoteRepoSlug) != "" {
			wsName = strings.TrimSpace(sum.Grounding.RemoteRepoSlug)
		} else if strings.TrimSpace(sum.Grounding.TargetPath) != "" {
			wsName = strings.TrimSpace(sum.Grounding.TargetPath)
		}
	}
	title := sess.Title
	if strings.TrimSpace(title) == "" || title == "새 대화" {
		title = wsName + " Hand-off"
	}
	now := time.Now()
	slug := s.rt.HandoffStore.SuggestUniqueSlug(ws.RootPath(), ws.WorkspaceHash(), ws.IsRemote(), "session-handoff", now)
	formatted := handoff.DraftFromSession(wsName, "", title, sourceFiles, targetMsgContent, now)

	return HandoffDraft{
		Slug:        slug,
		Title:       title,
		Content:     formatted,
		SourceFiles: sourceFiles,
	}, nil
}

func (s *HandoffService) emitUpdated(rootPath, wsHash string, isRemote bool) {
	if docs, err := s.rt.HandoffStore.ListForTarget(rootPath, wsHash, isRemote); err == nil {
		s.rt.emit(EventHandoffUpdated, HandoffUpdatedEvent{
			WorkspaceHash: wsHash,
			Docs:          docs,
		})
	}
}
