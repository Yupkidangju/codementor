package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"codementor/internal/gitremote"
	"codementor/internal/handoff"
	"codementor/internal/llm/multimodal"
	"codementor/internal/search"
	"codementor/internal/session"
	"codementor/internal/skills"
	"codementor/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type testProtector struct{}

func (testProtector) Protect(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func (testProtector) Unprotect(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }

func TestAppServicesHeadlessIntegration(t *testing.T) {
	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, ".env"), []byte("SECRET=1"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown()

	// 1. Secret write-only + GetSecretStatuses never leaks plaintext.
	st, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaHeadlessTestKey9988", "")
	if err != nil {
		t.Fatalf("SetProviderAPIKey: %v", err)
	}
	if !st.Configured || st.MaskedHint != "AIza••••9988" {
		t.Fatalf("unexpected SecretStatus: %+v", st)
	}

	// 2. OpenWorkspace + SearchFiles + SaveActiveModel + PreviewFileMeta.
	sum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}
	if !sum.ReadOnly || sum.TotalFiles != 1 {
		t.Fatalf("expected 1 read-only file (.env excluded), got %+v", sum)
	}

	matches, err := rt.WorkspaceService.SearchFiles("main")
	if err != nil || len(matches) != 1 || matches[0].RelPath != "main.go" {
		t.Fatalf("unexpected SearchFiles: %+v err=%v", matches, err)
	}

	lim := 100000
	cfgSaved, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "dyn-test-model", session.ReasoningHigh, &session.ModelUserOverride{InputTokenLimit: &lim})
	if err != nil {
		t.Fatalf("SaveActiveModel: %v", err)
	}
	if cfgSaved.ActiveReasoningLevel != session.ReasoningHigh {
		t.Fatalf("expected ActiveReasoningLevel=high, got %q", cfgSaved.ActiveReasoningLevel)
	}

	prev, err := rt.WorkspaceService.PreviewFileMeta([]string{"main.go"})
	if err != nil || len(prev.Attachments) != 1 || prev.Budget.EffectiveInputLimit != 100000 {
		t.Fatalf("unexpected PreviewFileMeta: %+v err=%v", prev, err)
	}

	// 3. HandoffService create, list, read, update, conflict, and session draft.
	created, err := rt.HandoffService.CreateHandoffDoc(CreateHandoffRequest{
		Slug:    "initial-review",
		Title:   "Initial Review",
		Content: "# Findings\n",
	})
	if err != nil {
		t.Fatalf("CreateHandoffDoc: %v", err)
	}
	docs, err := rt.HandoffService.ListHandoffDocs("")
	if err != nil || len(docs) != 1 || docs[0].DocID != created.DocID {
		t.Fatalf("unexpected ListHandoffDocs: %+v err=%v", docs, err)
	}

	// Modify externally to verify conflict detection.
	_ = os.WriteFile(filepath.Join(wsDir, handoff.HandoffDirName, created.FileName), []byte("external edit"), 0o644)
	_, err = rt.HandoffService.UpdateHandoffDoc(UpdateHandoffRequest{
		DocID:          created.DocID,
		Content:        "overwrite?",
		ExpectedSHA256: created.SHA256,
	})
	if !errors.Is(err, handoff.ErrHandoffConflict) {
		t.Fatalf("expected ErrHandoffConflict, got %v", err)
	}

	// 4. Session lifecycle, RenameSession & DraftHandoffFromSession.
	sess, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	renamed, err := rt.ChatService.RenameSession(sum.WorkspaceHash, sess.SessionID, "인증 미들웨어 검토")
	if err != nil || renamed.Title != "인증 미들웨어 검토" {
		t.Fatalf("RenameSession failed: %+v err=%v", renamed, err)
	}
	sess = renamed
	sess.Messages = append(sess.Messages, session.ChatMessage{
		MessageID: "m_assistant",
		Role:      "assistant",
		Mode:      session.ModeReview,
		Content:   "Review findings here",
		ToolReads: []session.ToolReadRecord{{ToolName: "read_file", RelPath: "main.go"}},
	})
	if err := rt.SessionStore.Save(sess); err != nil {
		t.Fatal(err)
	}
	draft, err := rt.HandoffService.DraftHandoffFromSession(sess.SessionID, "m_assistant")
	if err != nil || !strings.Contains(draft.Content, "main.go") || !strings.Contains(draft.Content, "Review findings here") {
		t.Fatalf("unexpected DraftHandoffFromSession: %+v err=%v", draft, err)
	}

	// DeleteHandoffDoc rejects externally drifted document until explicitly confirmed via ForceDeleteHandoffDoc.
	if err := rt.HandoffService.DeleteHandoffDoc(created.DocID); !errors.Is(err, handoff.ErrHandoffConflict) {
		t.Fatalf("expected ErrHandoffConflict on DeleteHandoffDoc, got %v", err)
	}
	if err := rt.HandoffService.ForceDeleteHandoffDoc(created.DocID); err != nil {
		t.Fatalf("ForceDeleteHandoffDoc: %v", err)
	}
	docsAfterDel, err := rt.HandoffService.ListHandoffDocs("")
	if err != nil || len(docsAfterDel) != 0 {
		t.Fatalf("expected 0 handoff docs after delete, got %+v err=%v", docsAfterDel, err)
	}

	// 5. WindowService AlwaysOnTop persistence.
	if err := rt.WindowService.SetAlwaysOnTop(true); err != nil {
		t.Fatal(err)
	}
	wst, err := rt.WindowService.GetWindowState()
	if err != nil || !wst.AlwaysOnTop || wst.Width != session.DefaultWindowWidth || wst.Height != session.DefaultWindowHeight ||
		wst.RightPanelWidth != session.DefaultRightPanelWidth || wst.RightPanelCollapsed {
		t.Fatalf("unexpected WindowState: %+v err=%v", wst, err)
	}
}

func TestPreviewFileMetaForModelParityAndRescanWorkspace(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"Vision ok\"}]}}],\"usageMetadata\":{\"promptTokenCount\":20,\"candidatesTokenCount\":5,\"totalTokenCount\":25}}\n\n")
	}))
	defer srv.Close()

	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "shot.png"), []byte("\x89PNG\r\n\x1a\n1234"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.StreamClient = srv.Client()

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaParityTestKey1234", srv.URL); err != nil {
		t.Fatal(err)
	}

	// Cache two dynamic model specs: vision-enabled vs text-only.
	if err := rt.ConfigStore.SaveModelCache(session.ModelCache{
		session.ProviderGemini: {
			FetchedAt: time.Now().Format(time.RFC3339),
			Models: []session.ModelSpec{
				{Provider: session.ProviderGemini, ID: "text-only", DisplayName: "Text Only", InputTokenLimit: 64000, SupportsVision: false, SupportsTools: true},
				{Provider: session.ProviderGemini, ID: "vision-pro", DisplayName: "Vision Pro", InputTokenLimit: 64000, SupportsVision: true, SupportsTools: true},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Set active model to text-only, then verify PreviewFileMetaForModel("vision-pro") overrides it consistently with SendMessage.
	if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "text-only", session.ReasoningDefault, nil); err != nil {
		t.Fatal(err)
	}

	sum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := rt.WorkspaceService.PreviewFileMeta([]string{"shot.png"}); !errors.Is(err, multimodal.ErrProviderUnsupportedMedia) {
		t.Fatalf("expected active text-only model to reject shot.png, got %v", err)
	}

	prevVision, err := rt.WorkspaceService.PreviewFileMetaForModel(session.ProviderGemini, "vision-pro", []string{"shot.png"})
	if err != nil || len(prevVision.Attachments) != 1 || prevVision.Attachments[0].Transport != session.TransportBinaryInline {
		t.Fatalf("expected PreviewFileMetaForModel(vision-pro) to accept shot.png, got %+v err=%v", prevVision, err)
	}

	sess, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var events []string
	var errEvs []ChatErrorEvent
	doneCh := make(chan string, 4)
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		mu.Lock()
		events = append(events, name)
		switch ev := payload.(type) {
		case ChatErrorEvent:
			errEvs = append(errEvs, ev)
			select {
			case doneCh <- name:
			default:
			}
		case ChatDoneEvent:
			select {
			case doneCh <- name:
			default:
			}
		}
		mu.Unlock()
	}
	rt.appMu.Unlock()

	// SendMessage targeting text-only fails similarly to PreviewFileMetaForModel(text-only).
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:   sess.SessionID,
		Mode:        session.ModeReview,
		ProviderID:  session.ProviderGemini,
		ModelID:     "text-only",
		Prompt:      "Inspect png",
		AttachPaths: []string{"shot.png"},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case evName := <-doneCh:
		if evName != EventChatError {
			t.Fatalf("expected EventChatError on text-only vision attempt, got %s", evName)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for text-only vision error")
	}
	mu.Lock()
	if len(errEvs) == 0 || !strings.Contains(errEvs[0].Message, "ERR_PROVIDER_UNSUPPORTED_MEDIA") {
		mu.Unlock()
		t.Fatalf("expected ERR_PROVIDER_UNSUPPORTED_MEDIA in ChatErrorEvent, got %+v", errEvs)
	}
	mu.Unlock()

	// SendMessage targeting vision-pro succeeds identically to PreviewFileMetaForModel(vision-pro).
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:   sess.SessionID,
		Mode:        session.ModeReview,
		ProviderID:  session.ProviderGemini,
		ModelID:     "vision-pro",
		Prompt:      "Inspect png with vision",
		AttachPaths: []string{"shot.png"},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case evName := <-doneCh:
		if evName != EventChatDone {
			mu.Lock()
			t.Fatalf("expected EventChatDone on vision-pro, got %s errs=%+v", evName, errEvs)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for vision-pro completion")
	}

	// IMP-F003: Add & delete workspace files, then RescanWorkspace updates index while preserving session.
	_ = os.WriteFile(filepath.Join(wsDir, "added.md"), []byte("# Added\n"), 0o644)
	_ = os.Remove(filepath.Join(wsDir, "shot.png"))
	rescanSum, err := rt.WorkspaceService.RescanWorkspace()
	if err != nil || rescanSum.TotalFiles != 1 {
		t.Fatalf("expected TotalFiles=1 after RescanWorkspace, got %+v err=%v", rescanSum, err)
	}
	addedHits, _ := rt.WorkspaceService.SearchFiles("added")
	shotHits, _ := rt.WorkspaceService.SearchFiles("shot.png")
	if len(addedHits) != 1 || addedHits[0].RelPath != "added.md" || len(shotHits) != 0 {
		t.Fatalf("unexpected RescanWorkspace search results: added=%+v shot=%+v", addedHits, shotHits)
	}
	loadedSess, err := rt.ChatService.LoadSession(sum.WorkspaceHash, sess.SessionID)
	if err != nil || len(loadedSess.Messages) == 0 {
		t.Fatalf("expected session preserved after RescanWorkspace, got %+v err=%v", loadedSess, err)
	}
}

func TestDeleteSessionAutoDeletePolicyAndRetry(t *testing.T) {
	var failDelete atomic.Bool
	var deleteCalls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Path == "/v1beta/files/vid_xpf" {
			deleteCalls.Add(1)
			if failDelete.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("transient server error"))
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		t.Fatalf("unexpected HTTP request: %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()

	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\n"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.FilesClient = multimodal.NewGeminiFilesClient(srv.Client())

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaXpfTestKey12345", srv.URL); err != nil {
		t.Fatal(err)
	}
	sum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: AutoDeleteRemoteOnSessionClose=false deletes local session with zero remote DELETE calls.
	s1, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}
	s1.RemoteFiles = []session.RemoteFileRef{{
		LocalRelPath: "a.mp4",
		RemoteName:   "files/vid_xpf",
		FileURI:      srv.URL + "/v1beta/files/vid_xpf",
		MimeType:     "video/mp4",
		State:        session.RemoteStateActive,
		ExpiresAt:    time.Now().Add(time.Hour).Format(time.RFC3339),
	}}
	if err := rt.SessionStore.Save(s1); err != nil {
		t.Fatal(err)
	}
	if err := rt.ChatService.DeleteSession(sum.WorkspaceHash, s1.SessionID); err != nil {
		t.Fatalf("DeleteSession with AutoDelete=false: %v", err)
	}
	if deleteCalls.Load() != 0 {
		t.Fatalf("expected 0 remote DELETE calls when AutoDelete=false, got %d", deleteCalls.Load())
	}

	// Case 2: Enable AutoDeleteRemoteOnSessionClose; failed remote DELETE preserves local session + marks failed.
	if _, err := rt.ConfigSecretService.SavePreferences(UserPreferences{
		Media: session.MediaPreferences{
			MaxUploadMiB:                   200,
			InlineThresholdMiB:             15,
			AutoDeleteRemoteOnSessionClose: true,
		},
	}); err != nil {
		t.Fatal(err)
	}

	s2, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}
	s2.RemoteFiles = []session.RemoteFileRef{{
		LocalRelPath: "b.mp4",
		RemoteName:   "files/vid_xpf",
		FileURI:      srv.URL + "/v1beta/files/vid_xpf",
		MimeType:     "video/mp4",
		State:        session.RemoteStateActive,
		ExpiresAt:    time.Now().Add(time.Hour).Format(time.RFC3339),
	}}
	if err := rt.SessionStore.Save(s2); err != nil {
		t.Fatal(err)
	}

	failDelete.Store(true)
	if err := rt.ChatService.DeleteSession(sum.WorkspaceHash, s2.SessionID); err == nil {
		t.Fatal("expected DeleteSession to fail and preserve session when remote DELETE returns HTTP 500")
	}
	preserved, err := rt.ChatService.LoadSession(sum.WorkspaceHash, s2.SessionID)
	if err != nil || len(preserved.RemoteFiles) != 1 || preserved.RemoteFiles[0].State != session.RemoteStateFailed || preserved.RemoteFiles[0].DeleteError == "" {
		t.Fatalf("expected preserved session with failed ref and deleteError, got %+v err=%v", preserved, err)
	}

	// Once remote endpoint recovers, CleanupRemoteFiles retries RemoteStateFailed -> RemoteStateDeleted.
	failDelete.Store(false)
	delCount, err := rt.ChatService.CleanupRemoteFiles(s2.SessionID)
	if err != nil || delCount != 1 {
		t.Fatalf("expected CleanupRemoteFiles retry count=1 nil err, got count=%d err=%v", delCount, err)
	}
	retried, err := rt.ChatService.LoadSession(sum.WorkspaceHash, s2.SessionID)
	if err != nil || retried.RemoteFiles[0].State != session.RemoteStateDeleted || retried.RemoteFiles[0].DeleteError != "" {
		t.Fatalf("expected deleted state after retry, got %+v err=%v", retried, err)
	}
	if err := rt.ChatService.DeleteSession(sum.WorkspaceHash, s2.SessionID); err != nil {
		t.Fatalf("expected DeleteSession to succeed after remote cleanup retry, got %v", err)
	}
	if _, err := rt.ChatService.LoadSession(sum.WorkspaceHash, s2.SessionID); err == nil {
		t.Fatal("expected local session deleted after successful DeleteSession")
	}
}

func TestSendMessageFinalSaveFailureEmitsSaveFailedWithoutDone(t *testing.T) {
	streamStarted := make(chan struct{})
	proceedStream := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(streamStarted)
		select {
		case <-proceedStream:
		case <-time.After(5 * time.Second):
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"Important streamed answer\"}]}}]}\n\n")
	}))
	defer srv.Close()

	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\n"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.StreamClient = srv.Client()

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaSaveFailTest1234", srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "save-fail-model", session.ReasoningDefault, nil); err != nil {
		t.Fatal(err)
	}
	sum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	doneCount := 0
	var saveErrEvents []ChatErrorEvent
	terminalCh := make(chan string, 4)
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		mu.Lock()
		switch ev := payload.(type) {
		case ChatDoneEvent:
			doneCount++
			select {
			case terminalCh <- name:
			default:
			}
		case ChatErrorEvent:
			saveErrEvents = append(saveErrEvents, ev)
			select {
			case terminalCh <- name:
			default:
			}
		}
		mu.Unlock()
	}
	rt.appMu.Unlock()

	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID: sess.SessionID,
		Mode:      session.ModeReview,
		Prompt:    "Review main.go",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	// Wait until initial user-message save has completed and provider HTTP request has started,
	// then replace session JSON path with a non-empty directory to force final save failure.
	<-streamStarted
	sessFile := filepath.Join(rt.Paths.SessionsDir, sum.WorkspaceHash, sess.SessionID+".json")
	if err := os.Remove(sessFile); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sessFile, "blocker"), 0o755); err != nil {
		t.Fatal(err)
	}
	close(proceedStream)

	select {
	case evName := <-terminalCh:
		if evName != EventChatError {
			t.Fatalf("expected EventChatError, got %s", evName)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for save failure event")
	}

	mu.Lock()
	defer mu.Unlock()
	if doneCount != 0 {
		t.Fatalf("expected EventChatDone NOT emitted on save failure, got %d", doneCount)
	}
	if len(saveErrEvents) != 1 || saveErrEvents[0].Code != "ERR_SESSION_SAVE_FAILED" {
		t.Fatalf("expected ERR_SESSION_SAVE_FAILED event, got %+v", saveErrEvents)
	}
}

func TestPromptProfileCRUDAndLiveMidSessionSwitch(t *testing.T) {
	var reqMu sync.Mutex
	var capturedSysPrompts []string

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		var payload struct {
			SystemInstruction struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"systemInstruction"`
		}
		_ = json.Unmarshal(rawBody, &payload)
		if len(payload.SystemInstruction.Parts) > 0 {
			reqMu.Lock()
			capturedSysPrompts = append(capturedSysPrompts, payload.SystemInstruction.Parts[0].Text)
			reqMu.Unlock()
		}

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"Turn response OK\"}]}}]}\n\n")
	}))
	defer srv.Close()

	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "AGENTS.md"), []byte("# Workspace Agent Rule\nVerify concurrency.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.StreamClient = srv.Client()

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaLiveSwitchTest1234", srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "dyn-switch-model", session.ReasoningDefault, nil); err != nil {
		t.Fatal(err)
	}

	custom, err := rt.ConfigSecretService.SavePromptProfile(session.PromptProfile{
		Name:        "커스텀 보안 페르소나",
		Description: "라이브 전환 테스트용",
		Content:     "모든 답변에서 위협 모델링과 레이스 컨디션을 최우선으로 검토하라.",
	})
	if err != nil {
		t.Fatalf("SavePromptProfile: %v", err)
	}

	sum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}

	doneCh := make(chan string, 4)
	errCh := make(chan ChatErrorEvent, 4)
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		switch ev := payload.(type) {
		case ChatDoneEvent:
			doneCh <- ev.MessageID
		case ChatErrorEvent:
			errCh <- ev
		}
	}
	rt.appMu.Unlock()

	// Turn 1 with builtin_default inside the open session.
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:       sess.SessionID,
		Mode:            session.ModeReview,
		PromptProfileID: session.DefaultPromptProfileID,
		Prompt:          "1차 검토",
	}); err != nil {
		t.Fatalf("SendMessage turn 1: %v", err)
	}
	select {
	case <-doneCh:
	case e := <-errCh:
		t.Fatalf("unexpected error turn 1: %+v", e)
	case <-time.After(5 * time.Second):
		t.Fatal("timeout turn 1")
	}

	// Switch active prompt profile WITHOUT creating a new session, then run Turn 2 on the SAME session.
	updatedCfg, err := rt.ConfigSecretService.SetActivePromptProfile(custom.ID)
	if err != nil || updatedCfg.ActivePromptProfileID != custom.ID {
		t.Fatalf("SetActivePromptProfile: cfg=%+v err=%v", updatedCfg, err)
	}
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID: sess.SessionID,
		Mode:      session.ModeReview,
		Prompt:    "2차 검토",
	}); err != nil {
		t.Fatalf("SendMessage turn 2: %v", err)
	}
	select {
	case <-doneCh:
	case e := <-errCh:
		t.Fatalf("unexpected error turn 2: %+v", e)
	case <-time.After(5 * time.Second):
		t.Fatal("timeout turn 2")
	}

	reqMu.Lock()
	if len(capturedSysPrompts) != 2 {
		reqMu.Unlock()
		t.Fatalf("expected 2 captured system prompts, got %d", len(capturedSysPrompts))
	}
	sys1, sys2 := capturedSysPrompts[0], capturedSysPrompts[1]
	reqMu.Unlock()

	if !strings.Contains(sys1, "Verify concurrency.") || strings.Contains(sys1, "[프로파일 전환 안내]") {
		t.Fatalf("unexpected turn 1 system prompt: %q", sys1)
	}
	if !strings.Contains(sys2, "Verify concurrency.") || !strings.Contains(sys2, "위협 모델링과 레이스 컨디션을 최우선") || !strings.Contains(sys2, "[프로파일 전환 안내]") {
		t.Fatalf("expected live profile switch + cue in turn 2 system prompt, got: %q", sys2)
	}

	reloaded, err := rt.ChatService.LoadSession(sum.WorkspaceHash, sess.SessionID)
	if err != nil {
		t.Fatalf("LoadSession: %v", err)
	}
	if len(reloaded.Messages) != 4 {
		t.Fatalf("expected 4 messages in single session, got %d", len(reloaded.Messages))
	}
	if reloaded.Messages[1].PromptProfileID != session.DefaultPromptProfileID {
		t.Fatalf("expected turn 1 assistant profile %q, got %q", session.DefaultPromptProfileID, reloaded.Messages[1].PromptProfileID)
	}
	if reloaded.Messages[3].PromptProfileID != custom.ID || reloaded.Messages[3].PromptProfileName != custom.Name {
		t.Fatalf("expected turn 2 assistant profile %q/%q, got %+v", custom.ID, custom.Name, reloaded.Messages[3])
	}

	// Deleting active custom profile falls back to builtin_default.
	if err := rt.ConfigSecretService.DeletePromptProfile(custom.ID); err != nil {
		t.Fatalf("DeletePromptProfile: %v", err)
	}
	afterCfg, err := rt.ConfigSecretService.GetConfig()
	if err != nil || afterCfg.ActivePromptProfileID != session.DefaultPromptProfileID {
		t.Fatalf("expected active profile fallback to builtin_default, got %+v err=%v", afterCfg, err)
	}
}

func TestCompoundStreamAndSaveFailureEmitsSaveFailed(t *testing.T) {
	streamStarted := make(chan struct{})
	proceedStream := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(streamStarted)
		<-proceedStream
		w.Header().Set("Content-Type", "text/event-stream")
		// Partial delta without finishReason -> ErrUnexpectedStreamEOF after delta.
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Partial unsaved answer\"}]}}]}\n\n")
	}))
	defer srv.Close()

	rt, err := NewRuntime(session.NewPaths(t.TempDir()), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.StreamClient = srv.Client()

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaCompoundSaveErr12", srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "comp-m", session.ReasoningDefault, nil); err != nil {
		t.Fatal(err)
	}
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\n"), 0o644)
	sum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	doneCount := 0
	var errEvents []ChatErrorEvent
	termCh := make(chan string, 4)
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		mu.Lock()
		switch ev := payload.(type) {
		case ChatDoneEvent:
			doneCount++
			termCh <- name
		case ChatErrorEvent:
			errEvents = append(errEvents, ev)
			termCh <- name
		}
		mu.Unlock()
	}
	rt.appMu.Unlock()

	if _, err := rt.ChatService.SendMessage(SendMessageRequest{SessionID: sess.SessionID, Mode: session.ModeReview, Prompt: "Check"}); err != nil {
		t.Fatal(err)
	}
	<-streamStarted
	sessFile := filepath.Join(rt.Paths.SessionsDir, sum.WorkspaceHash, sess.SessionID+".json")
	_ = os.Remove(sessFile)
	_ = os.MkdirAll(filepath.Join(sessFile, "blocker"), 0o755)
	close(proceedStream)

	select {
	case <-termCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for compound error event")
	}

	mu.Lock()
	defer mu.Unlock()
	if doneCount != 0 || len(errEvents) != 1 || errEvents[0].Code != "ERR_SESSION_SAVE_FAILED" || errEvents[0].Retryable {
		t.Fatalf("expected ERR_SESSION_SAVE_FAILED retryable=false doneCount=0, got done=%d errEvents=%+v", doneCount, errEvents)
	}
}

func TestDeleteSessionFailsClosedWhenConfigOrSessionUnreadable(t *testing.T) {
	var delHits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "files/ref_xpf") {
			delHits.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	rt, err := NewRuntime(session.NewPaths(t.TempDir()), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.FilesClient = multimodal.NewGeminiFilesClient(srv.Client())
	_, _ = rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaXpfFailClosed123", srv.URL)

	cfg, _ := rt.ConfigStore.LoadConfig()
	cfg.Media.AutoDeleteRemoteOnSessionClose = true
	_ = rt.ConfigStore.SaveConfig(cfg)

	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "a.go"), []byte("package a\n"), 0o644)
	sum, _ := rt.WorkspaceService.OpenWorkspace(wsDir)
	sess, _ := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	sess.RemoteFiles = []session.RemoteFileRef{{RemoteName: "files/ref_xpf", State: session.RemoteStateActive}}
	_ = rt.SessionStore.Save(sess)

	// 1. Corrupt config.json -> DeleteSession must fail closed and preserve session.
	origCfgBytes, _ := os.ReadFile(rt.Paths.ConfigFile)
	_ = os.WriteFile(rt.Paths.ConfigFile, []byte("{"), 0o600)
	if err := rt.ChatService.DeleteSession(sum.WorkspaceHash, sess.SessionID); err == nil {
		t.Fatal("expected DeleteSession error when config.json is corrupt")
	}
	if _, err := rt.ChatService.LoadSession(sum.WorkspaceHash, sess.SessionID); err != nil {
		t.Fatalf("expected session preserved on corrupt config.json: %v", err)
	}
	_ = os.WriteFile(rt.Paths.ConfigFile, origCfgBytes, 0o600)

	// 2. Corrupt session JSON -> DeleteSession must fail closed and keep file on disk.
	sessFile := filepath.Join(rt.Paths.SessionsDir, sum.WorkspaceHash, sess.SessionID+".json")
	origSessBytes, _ := os.ReadFile(sessFile)
	_ = os.WriteFile(sessFile, []byte("{"), 0o600)
	if err := rt.ChatService.DeleteSession(sum.WorkspaceHash, sess.SessionID); err == nil {
		t.Fatal("expected DeleteSession error when session JSON is corrupt")
	}
	if _, statErr := os.Stat(sessFile); statErr != nil {
		t.Fatalf("expected corrupt session file preserved when refs unreadable: %v", statErr)
	}
	_ = os.WriteFile(sessFile, origSessBytes, 0o600)

	// 3. Recovered config & session -> remote DELETE runs and local session deletes cleanly.
	if err := rt.ChatService.DeleteSession(sum.WorkspaceHash, sess.SessionID); err != nil {
		t.Fatalf("expected DeleteSession recovery pass, got %v", err)
	}
	if delHits.Load() != 1 {
		t.Fatalf("expected 1 remote DELETE after recovery, got %d", delHits.Load())
	}
}

func TestEstimateTurnBudgetParityWithSendMessage(t *testing.T) {
	var providerCalls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"ok\"}]}}]}\n\n")
	}))
	defer srv.Close()

	rt, err := NewRuntime(session.NewPaths(t.TempDir()), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.StreamClient = srv.Client()

	_, _ = rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaBudgetParity1234", srv.URL)
	lim := 8000 // usable budget = floor(8000*0.8) - 4096 = 2304
	_, _ = rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "tight-parity", session.ReasoningDefault, &session.ModelUserOverride{InputTokenLimit: &lim})

	longProf, err := rt.ConfigSecretService.SavePromptProfile(session.PromptProfile{
		Name:    "Long Profile 12KB",
		Content: strings.Repeat("X", 12000),
	})
	if err != nil {
		t.Fatal(err)
	}

	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "a.go"), []byte("package a\n"), 0o644)
	sum, _ := rt.WorkspaceService.OpenWorkspace(wsDir)
	sess, _ := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)

	// Under 12KB active profile, pre-send EstimateTurnBudget MUST mark IsBudgetBlocked == true
	// matching backend SendMessage rejection.
	est, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
		SessionID:       sess.SessionID,
		PromptProfileID: longProf.ID,
	})
	if err != nil {
		t.Fatalf("EstimateTurnBudget: %v", err)
	}
	if !est.IsBudgetBlocked || est.UsableInputBudget != 2304 || est.EstimatedPromptTokens <= est.UsableInputBudget {
		t.Fatalf("expected EstimateTurnBudget blocked > 2304, got %+v", est)
	}

	// Default short profile fits comfortably under 95%.
	estOK, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
		SessionID:       sess.SessionID,
		PromptProfileID: session.DefaultPromptProfileID,
	})
	if err != nil || estOK.IsBudgetBlocked {
		t.Fatalf("expected short default profile not blocked, got %+v err=%v", estOK, err)
	}
}

func makeTestDocx(t *testing.T, bodyText string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(w, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>%s</w:t></w:r></w:p></w:body></w:document>`, bodyText); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEstimateAndPreviewBudgetMatchSendMessageAcrossEdgeCases(t *testing.T) {
	wsDir := t.TempDir()
	shortBytes := []byte("Hello\n")
	longLinesBytes := []byte(strings.Repeat("value=1\n", 1700)) // 13,600B -> 300-line truncated on send
	docxBytes := makeTestDocx(t, strings.Repeat("The committee reviewed every module and approved release notes. ", 160))
	mp4Stub := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypmp42\x00\x00\x00\x00")...)

	_ = os.WriteFile(filepath.Join(wsDir, "short.txt"), shortBytes, 0o600)
	_ = os.WriteFile(filepath.Join(wsDir, "notes.txt"), longLinesBytes, 0o600)
	_ = os.WriteFile(filepath.Join(wsDir, "minutes.docx"), docxBytes, 0o600)
	_ = os.WriteFile(filepath.Join(wsDir, "clip.mp4"), mp4Stub, 0o600)

	for _, fileName := range []string{"short.txt", "notes.txt", "minutes.docx"} {
		t.Run(fileName, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
			}))
			defer srv.Close()

			rt, err := NewRuntime(session.NewPaths(t.TempDir()), testProtector{})
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Shutdown()

			cfg, _ := rt.ConfigStore.LoadConfig()
			cfg.Endpoints[session.ProviderOpenAICompat] = srv.URL
			_ = rt.ConfigStore.SaveConfig(cfg)
			lim := 8000
			_, err = rt.ConfigSecretService.SaveActiveModel(session.ProviderOpenAICompat, "edge-budget", session.ReasoningDefault, &session.ModelUserOverride{InputTokenLimit: &lim})
			if err != nil {
				t.Fatal(err)
			}

			ws, err := rt.WorkspaceService.OpenWorkspace(wsDir)
			if err != nil {
				t.Fatal(err)
			}
			sess, err := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)
			if err != nil {
				t.Fatal(err)
			}

			pmPrev, err := rt.WorkspaceService.PreviewFileMetaForModel(session.ProviderOpenAICompat, "edge-budget", []string{fileName})
			if err != nil {
				t.Fatalf("PreviewFileMetaForModel: %v", err)
			}
			baseEst, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
				SessionID:   sess.SessionID,
				DraftPrompt: "Review",
			})
			if err != nil {
				t.Fatalf("EstimateTurnBudget base: %v", err)
			}
			est, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
				SessionID:   sess.SessionID,
				DraftPrompt: "Review",
				AttachPaths: []string{fileName},
			})
			if err != nil {
				t.Fatalf("EstimateTurnBudget with attachment: %v", err)
			}
			if delta := est.EstimatedPromptTokens - baseEst.EstimatedPromptTokens; delta != pmPrev.Budget.EstimatedPromptTokens {
				t.Fatalf("PreviewFileMetaForModel (%d) and EstimateTurnBudget delta (%d) disagree", pmPrev.Budget.EstimatedPromptTokens, delta)
			}

			terminalCh := make(chan string, 1)
			rt.appMu.Lock()
			rt.onEmit = func(_ string, payload any) {
				switch ev := payload.(type) {
				case ChatDoneEvent:
					terminalCh <- "done"
				case ChatErrorEvent:
					terminalCh <- ev.Message
				}
			}
			rt.appMu.Unlock()

			if _, err := rt.ChatService.SendMessage(SendMessageRequest{
				SessionID:   sess.SessionID,
				Prompt:      "Review",
				AttachPaths: []string{fileName},
			}); err != nil {
				t.Fatal(err)
			}
			var outcome string
			select {
			case outcome = <-terminalCh:
			case <-time.After(5 * time.Second):
				t.Fatal("timeout waiting for SendMessage outcome")
			}
			wantBlocked := fileName == "minutes.docx"
			if est.IsBudgetBlocked != wantBlocked {
				t.Fatalf("EstimateTurnBudget.IsBudgetBlocked=%v, want %v (tokens=%d usable=%d)", est.IsBudgetBlocked, wantBlocked, est.EstimatedPromptTokens, est.UsableInputBudget)
			}
			if (outcome == "done") != !wantBlocked || (calls.Load() == 1) != !wantBlocked {
				t.Fatalf("preview vs send mismatch for %s: blocked=%v outcome=%q calls=%d", fileName, est.IsBudgetBlocked, outcome, calls.Load())
			}
		})
	}

	// Verify 95% threshold boundary without attachments (usable=2304 -> 95% floor=2188 vs 2189).
	t.Run("no_attachment_threshold_boundary", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
		}))
		defer srv.Close()

		rt, err := NewRuntime(session.NewPaths(t.TempDir()), testProtector{})
		if err != nil {
			t.Fatal(err)
		}
		defer rt.Shutdown()
		cfg, _ := rt.ConfigStore.LoadConfig()
		cfg.Endpoints[session.ProviderOpenAICompat] = srv.URL
		_ = rt.ConfigStore.SaveConfig(cfg)
		lim := 8000
		_, _ = rt.ConfigSecretService.SaveActiveModel(session.ProviderOpenAICompat, "thresh-m", session.ReasoningDefault, &session.ModelUserOverride{InputTokenLimit: &lim})

		ws, _ := rt.WorkspaceService.OpenWorkspace(wsDir)
		sess, _ := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)

		baseEst, _ := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{SessionID: sess.SessionID})
		// usable=2304; 2304*0.95 = 2188.8 -> 2188 allowed, 2190 blocked.
		underBytes := (2188 - baseEst.EstimatedPromptTokens) * 3
		overBytes := (2195 - baseEst.EstimatedPromptTokens) * 35 / 10
		if underBytes < 10 {
			underBytes = 10
		}
		if overBytes < underBytes+200 {
			overBytes = underBytes + 200
		}

		estUnder, _ := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
			SessionID:   sess.SessionID,
			DraftPrompt: strings.Repeat("a", underBytes),
		})
		estOver, _ := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
			SessionID:   sess.SessionID,
			DraftPrompt: strings.Repeat("a", overBytes),
		})
		if estUnder.IsBudgetBlocked || !estOver.IsBudgetBlocked {
			t.Fatalf("unexpected 95%% boundary behavior: under=%+v over=%+v", estUnder, estOver)
		}

		// Gemini preview with video attachment must make 0 network requests even without FilesClient hits.
		var gemHits atomic.Int32
		gemSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gemHits.Add(1)
			http.NotFound(w, r)
		}))
		defer gemSrv.Close()
		_, _ = rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaGemPreview0000", gemSrv.URL)
		vidOn := true
		_, _ = rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "gem-vid", session.ReasoningDefault, &session.ModelUserOverride{SupportsVideo: &vidOn})
		if _, err := rt.WorkspaceService.PreviewFileMetaForModel(session.ProviderGemini, "gem-vid", []string{"clip.mp4"}); err != nil {
			t.Fatalf("PreviewFileMetaForModel(video): %v", err)
		}
		if _, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{SessionID: sess.SessionID, ProviderID: session.ProviderGemini, ModelID: "gem-vid", AttachPaths: []string{"clip.mp4"}}); err != nil {
			t.Fatalf("EstimateTurnBudget(video): %v", err)
		}
		if gemHits.Load() != 0 {
			t.Fatalf("expected 0 network calls during media budget estimation, got %d", gemHits.Load())
		}
	})
}

func TestRemoteRefPersistedPerFileWhileBatchProcessingAndSaveFailurePropagates(t *testing.T) {
	var issued atomic.Int32
	var pollTransition atomic.Bool
	var sabotageOnFinish atomic.Bool
	var sabotageFilePath string
	var seenModelReq atomic.Int32
	var seenChatBody string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/upload/v1beta/files":
			w.Header().Set("X-Goog-Upload-URL", "https://"+r.Host+"/finish")
			w.WriteHeader(http.StatusOK)
		case "/finish":
			if sabotageOnFinish.Load() {
				_ = os.Remove(sabotageFilePath)
				_ = os.MkdirAll(filepath.Join(sabotageFilePath, "blocker"), 0o755)
			}
			n := issued.Add(1)
			st := "ACTIVE"
			if n == 2 {
				st = "PROCESSING"
			}
			_, _ = fmt.Fprintf(w, `{"file":{"name":"files/b%d","uri":"https://example.invalid/b%d","state":"%s","mimeType":"video/mp4"}}`, n, n, st)
		case "/v1beta/files/b2":
			if pollTransition.Load() {
				_, _ = w.Write([]byte(`{"name":"files/b2","uri":"https://example.invalid/b2","state":"ACTIVE","mimeType":"video/mp4"}`))
				return
			}
			_, _ = w.Write([]byte(`{"name":"files/b2","uri":"https://example.invalid/b2","state":"PROCESSING","mimeType":"video/mp4"}`))
		default:
			seenModelReq.Add(1)
			raw, _ := io.ReadAll(r.Body)
			seenChatBody = string(raw)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"done\"}]}}]}\n\n")
		}
	}))
	defer srv.Close()

	rt, err := NewRuntime(session.NewPaths(t.TempDir()), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.FilesClient.HTTPClient = srv.Client()
	rt.StreamClient = srv.Client()
	rt.FilesClient.PollSchedule = []time.Duration{20 * time.Second}

	_, _ = rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaBatchPersist123", srv.URL)
	vidOn := true
	_, _ = rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "vid-m", session.ReasoningDefault, &session.ModelUserOverride{SupportsVideo: &vidOn})

	wsDir := t.TempDir()
	mp4 := append([]byte{0, 0, 0, 24}, []byte("ftypmp42test")...)
	_ = os.WriteFile(filepath.Join(wsDir, "first.mp4"), mp4, 0o600)
	_ = os.WriteFile(filepath.Join(wsDir, "second.mp4"), mp4, 0o600)
	ws, _ := rt.WorkspaceService.OpenWorkspace(wsDir)

	// 1. Batch upload: as soon as second file enters PROCESSING, LoadSession must already show 2 persisted refs.
	s1, _ := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)
	processingCh := make(chan struct{})
	termCh := make(chan string, 4)
	var procOnce sync.Once
	rt.appMu.Lock()
	rt.onEmit = func(_ string, payload any) {
		switch ev := payload.(type) {
		case MediaStatusEvent:
			if ev.RemoteName == "files/b2" && ev.State == session.RemoteStateProcessing {
				procOnce.Do(func() { close(processingCh) })
			}
		case ChatDoneEvent:
			termCh <- "done"
		case ChatErrorEvent:
			termCh <- ev.Code
		}
	}
	rt.appMu.Unlock()

	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:   s1.SessionID,
		Prompt:      "Inspect both",
		AttachPaths: []string{"first.mp4", "second.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-processingCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for files/b2 PROCESSING event")
	}

	midSess, err := rt.ChatService.LoadSession(ws.WorkspaceHash, s1.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(midSess.RemoteFiles) != 2 || midSess.RemoteFiles[0].State != session.RemoteStateActive || midSess.RemoteFiles[1].State != session.RemoteStateProcessing {
		t.Fatalf("expected [active, processing] persisted mid-batch, got %+v", midSess.RemoteFiles)
	}
	if err := rt.ChatService.CancelRun(s1.SessionID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-termCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for cancel termination")
	}
	afterCancel, _ := rt.ChatService.LoadSession(ws.WorkspaceHash, s1.SessionID)
	if len(afterCancel.RemoteFiles) != 2 || seenModelReq.Load() != 0 {
		t.Fatalf("expected 2 refs retained & 0 model requests, got refs=%d reqs=%d", len(afterCancel.RemoteFiles), seenModelReq.Load())
	}

	// 2. PROCESSING -> ACTIVE transition persists active state and sends only ACTIVE refs to model.
	issued.Store(0)
	pollTransition.Store(true)
	rt.FilesClient.PollSchedule = []time.Duration{5 * time.Millisecond}
	s2, _ := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:   s2.SessionID,
		Prompt:      "Complete both",
		AttachPaths: []string{"first.mp4", "second.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-termCh:
		if out != "done" {
			t.Fatalf("expected done, got %s", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for ACTIVE completion")
	}
	afterDone, _ := rt.ChatService.LoadSession(ws.WorkspaceHash, s2.SessionID)
	if len(afterDone.RemoteFiles) != 2 || afterDone.RemoteFiles[0].State != session.RemoteStateActive || afterDone.RemoteFiles[1].State != session.RemoteStateActive {
		t.Fatalf("expected both refs updated to active on disk, got %+v", afterDone.RemoteFiles)
	}
	if !strings.Contains(seenChatBody, "example.invalid/b1") || !strings.Contains(seenChatBody, "example.invalid/b2") {
		t.Fatalf("expected both ACTIVE file URIs in model request, got %s", seenChatBody)
	}

	// 3. Persistence error during OnRemoteRefUpdate must emit ERR_SESSION_SAVE_FAILED without invoking model chat.
	seenModelReq.Store(0)
	issued.Store(0)
	s3, _ := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)
	sabotageFilePath = filepath.Join(rt.Paths.SessionsDir, ws.WorkspaceHash, s3.SessionID+".json")
	sabotageOnFinish.Store(true)
	var errMu sync.Mutex
	var lastErr ChatErrorEvent
	errDoneCh := make(chan string, 1)
	rt.appMu.Lock()
	rt.onEmit = func(_ string, payload any) {
		switch ev := payload.(type) {
		case ChatErrorEvent:
			errMu.Lock()
			lastErr = ev
			errMu.Unlock()
			errDoneCh <- ev.Code
		case ChatDoneEvent:
			errDoneCh <- "done"
		}
	}
	rt.appMu.Unlock()

	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:   s3.SessionID,
		Prompt:      "Fail persist",
		AttachPaths: []string{"first.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-errDoneCh:
		if code != "ERR_SESSION_SAVE_FAILED" {
			t.Fatalf("expected ERR_SESSION_SAVE_FAILED, got %s", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for ERR_SESSION_SAVE_FAILED")
	}
	errMu.Lock()
	gotErr := lastErr
	errMu.Unlock()
	if gotErr.Retryable || seenModelReq.Load() != 0 {
		t.Fatalf("expected Retryable=false and 0 model calls on remote ref persist failure, got %+v reqs=%d", gotErr, seenModelReq.Load())
	}
}

func makeMinimalValidPDF(pad int) []byte {
	var b strings.Builder
	b.WriteString("%PDF-1.4\n%")
	b.WriteString(strings.Repeat("x", pad))
	b.WriteByte('\n')
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> >>",
	}
	offsets := make([]int, 0, len(objs))
	for i, o := range objs {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xrefPos := b.Len()
	b.WriteString("xref\n0 4\n0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefPos)
	return []byte(b.String())
}

func TestLivePDFReplacementAndModelSwitchAttachmentErrorGating(t *testing.T) {
	// 1. Live PDF replacement without workspace rescan: preview and send both use live bytes
	// and blocked sends must NOT leave lone user messages in session history.
	for _, replaced := range []bool{false, true} {
		t.Run(fmt.Sprintf("pdf_replaced=%t", replaced), func(t *testing.T) {
			var providerCalls atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				providerCalls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"pdf ok\"}]}}]}\n\n")
			}))
			defer srv.Close()

			rt, err := NewRuntime(session.NewPaths(t.TempDir()), testProtector{})
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Shutdown()
			rt.StreamClient = srv.Client()

			if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaPdfLiveKey12345", srv.URL); err != nil {
				t.Fatal(err)
			}
			lim := 8000 // usable=2304
			pdfOn := true
			if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "pdf-m", session.ReasoningDefault, &session.ModelUserOverride{
				InputTokenLimit: &lim,
				SupportsPDF:     &pdfOn,
			}); err != nil {
				t.Fatal(err)
			}

			wsDir := t.TempDir()
			pdfPath := filepath.Join(wsDir, "report.pdf")
			if err := os.WriteFile(pdfPath, makeMinimalValidPDF(24), 0o600); err != nil {
				t.Fatal(err)
			}
			ws, err := rt.WorkspaceService.OpenWorkspace(wsDir)
			if err != nil {
				t.Fatal(err)
			}
			sess, err := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)
			if err != nil {
				t.Fatal(err)
			}

			if replaced {
				if err := os.WriteFile(pdfPath, makeMinimalValidPDF(2000000), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			est, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
				SessionID:   sess.SessionID,
				DraftPrompt: "Review",
				AttachPaths: []string{"report.pdf"},
			})
			if err != nil {
				t.Fatal(err)
			}
			prevMeta, err := rt.WorkspaceService.PreviewFileMeta([]string{"report.pdf"})
			if err != nil {
				t.Fatal(err)
			}
			if prevMeta.Attachments[0].SizeBytes < int64(len(makeMinimalValidPDF(24))) || (replaced && prevMeta.Attachments[0].SizeBytes < 2000000) {
				t.Fatalf("expected PreviewFileMeta live size for replaced=%v, got %d", replaced, prevMeta.Attachments[0].SizeBytes)
			}

			termCh := make(chan string, 1)
			rt.appMu.Lock()
			rt.onEmit = func(_ string, payload any) {
				switch ev := payload.(type) {
				case ChatDoneEvent:
					termCh <- "done"
				case ChatErrorEvent:
					termCh <- ev.Message
				}
			}
			rt.appMu.Unlock()

			if _, err := rt.ChatService.SendMessage(SendMessageRequest{
				SessionID:   sess.SessionID,
				Prompt:      "Review",
				AttachPaths: []string{"report.pdf"},
			}); err != nil {
				t.Fatal(err)
			}
			var outcome string
			select {
			case outcome = <-termCh:
			case <-time.After(5 * time.Second):
				t.Fatal("timeout waiting for PDF send outcome")
			}

			if replaced {
				if !est.IsBudgetBlocked || providerCalls.Load() != 0 || outcome == "done" {
					t.Fatalf("expected replaced 2MB PDF blocked in preview & send with 0 calls, est=%+v calls=%d out=%q", est, providerCalls.Load(), outcome)
				}
				reloaded, _ := rt.ChatService.LoadSession(ws.WorkspaceHash, sess.SessionID)
				if len(reloaded.Messages) != 0 {
					t.Fatalf("blocked turn must not leave orphaned user message in session, got %+v", reloaded.Messages)
				}
			} else {
				if est.IsBudgetBlocked || providerCalls.Load() != 1 || outcome != "done" {
					t.Fatalf("expected small PDF allowed with 1 call, est=%+v calls=%d out=%q", est, providerCalls.Load(), outcome)
				}
			}
		})
	}

	// 2. Attaching PNG under vision model, switching to text-only model, blocking cleanly without orphaned user message,
	// and recovering on switching back to vision model.
	t.Run("image_model_switch_validation", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"image ok\"}]}}]}\n\n")
		}))
		defer srv.Close()

		rt, err := NewRuntime(session.NewPaths(t.TempDir()), testProtector{})
		if err != nil {
			t.Fatal(err)
		}
		defer rt.Shutdown()
		rt.StreamClient = srv.Client()

		if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaSwitchImgKey1234", srv.URL); err != nil {
			t.Fatal(err)
		}
		lim := 8000
		if err := rt.ConfigStore.SaveModelCache(session.ModelCache{
			session.ProviderGemini: {
				FetchedAt: time.Now().Format(time.RFC3339),
				Models: []session.ModelSpec{
					{Provider: session.ProviderGemini, ID: "vision-m", DisplayName: "Vision Model", InputTokenLimit: lim, SupportsVision: true},
					{Provider: session.ProviderGemini, ID: "text-m", DisplayName: "Text Model", InputTokenLimit: lim, SupportsVision: false},
				},
			},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "vision-m", session.ReasoningDefault, nil); err != nil {
			t.Fatal(err)
		}

		wsDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(wsDir, "photo.png"), []byte("\x89PNG\r\n\x1a\n1234"), 0o600)
		ws, _ := rt.WorkspaceService.OpenWorkspace(wsDir)
		sess, _ := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)

		estVision, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
			SessionID:   sess.SessionID,
			ProviderID:  session.ProviderGemini,
			ModelID:     "vision-m",
			AttachPaths: []string{"photo.png"},
		})
		if err != nil || estVision.AttachmentError != "" {
			t.Fatalf("expected vision model to accept photo.png without attachmentError, got %+v err=%v", estVision, err)
		}

		estText, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
			SessionID:   sess.SessionID,
			ProviderID:  session.ProviderGemini,
			ModelID:     "text-m",
			AttachPaths: []string{"photo.png"},
		})
		if err != nil || !strings.Contains(estText.AttachmentError, "ERR_PROVIDER_UNSUPPORTED_MEDIA") {
			t.Fatalf("expected EstimateTurnBudget AttachmentError on text-m switch, got %+v err=%v", estText, err)
		}

		errCh := make(chan ChatErrorEvent, 1)
		doneCh := make(chan struct{}, 1)
		rt.appMu.Lock()
		rt.onEmit = func(_ string, payload any) {
			switch ev := payload.(type) {
			case ChatErrorEvent:
				errCh <- ev
			case ChatDoneEvent:
				doneCh <- struct{}{}
			}
		}
		rt.appMu.Unlock()

		// Even if a caller bypasses UI disabled button, SendMessage rejects before saving a lone user message.
		if _, err := rt.ChatService.SendMessage(SendMessageRequest{
			SessionID:   sess.SessionID,
			ProviderID:  session.ProviderGemini,
			ModelID:     "text-m",
			Prompt:      "Inspect",
			AttachPaths: []string{"photo.png"},
		}); err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-errCh:
			if !strings.Contains(ev.Message, "ERR_PROVIDER_UNSUPPORTED_MEDIA") {
				t.Fatalf("unexpected error event: %+v", ev)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timeout waiting for unsupported media error")
		}
		reloadedAfterFail, _ := rt.ChatService.LoadSession(ws.WorkspaceHash, sess.SessionID)
		if len(reloadedAfterFail.Messages) != 0 || calls.Load() != 0 {
			t.Fatalf("expected 0 saved messages and 0 provider calls on rejected attachment turn, msgs=%d calls=%d",
				len(reloadedAfterFail.Messages), calls.Load())
		}

		// Switching back to vision-m clears AttachmentError and succeeds.
		estBack, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
			SessionID:   sess.SessionID,
			ProviderID:  session.ProviderGemini,
			ModelID:     "vision-m",
			AttachPaths: []string{"photo.png"},
		})
		if err != nil || estBack.AttachmentError != "" {
			t.Fatalf("expected AttachmentError cleared on switch back to vision-m, got %+v err=%v", estBack, err)
		}
		if _, err := rt.ChatService.SendMessage(SendMessageRequest{
			SessionID:   sess.SessionID,
			ProviderID:  session.ProviderGemini,
			ModelID:     "vision-m",
			Prompt:      "Inspect",
			AttachPaths: []string{"photo.png"},
		}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-doneCh:
		case ev := <-errCh:
			t.Fatalf("unexpected error on vision-m send: %+v", ev)
		case <-time.After(5 * time.Second):
			t.Fatal("timeout waiting for vision-m send")
		}
		if calls.Load() != 1 {
			t.Fatalf("expected 1 provider call on vision-m, got %d", calls.Load())
		}
	})
}

func TestWorkspaceRestoreClosePruneAndLiveGuards(t *testing.T) {
	paths := session.NewPaths(t.TempDir())
	wsValid := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsValid, "app.go"), []byte("package main\n"), 0o644)
	wsDeadParent := t.TempDir()
	wsDead := filepath.Join(wsDeadParent, "deleted_project")
	_ = os.MkdirAll(wsDead, 0o755)
	_ = os.WriteFile(filepath.Join(wsDead, "temp.go"), []byte("package main\n"), 0o644)

	// 1. Open valid workspace and verify restart auto-restores LastWorkspace (IMP-F008).
	rt1, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt1.WorkspaceService.OpenWorkspace(wsValid); err != nil {
		t.Fatalf("OpenWorkspace valid: %v", err)
	}
	rt1.Shutdown()

	rt2, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	res1, err := rt2.WorkspaceService.RestoreLastWorkspace()
	if err != nil || !res1.Connected || res1.Summary == nil || res1.Summary.RootPath != filepath.Clean(wsValid) {
		t.Fatalf("expected auto-restore of wsValid, got res=%+v err=%v", res1, err)
	}
	if cur, err := rt2.WorkspaceService.GetCurrentWorkspace(); err != nil || cur == nil || cur.RootPath != filepath.Clean(wsValid) {
		t.Fatalf("expected GetCurrentWorkspace to return wsValid, got %+v err=%v", cur, err)
	}

	// 2. Active run must block switching or closing workspace (DBG-F010).
	rt2.runsMu.Lock()
	rt2.activeRuns["active-turn"] = func() {}
	rt2.runsMu.Unlock()
	if _, err := rt2.WorkspaceService.OpenWorkspace(wsValid); err == nil {
		t.Fatal("expected OpenWorkspace to fail during active run")
	}
	if err := rt2.WorkspaceService.CloseWorkspace(); err == nil {
		t.Fatal("expected CloseWorkspace to fail during active run")
	}
	rt2.runsMu.Lock()
	delete(rt2.activeRuns, "active-turn")
	rt2.runsMu.Unlock()

	// 3. Explicit CloseWorkspace clears LastWorkspace and keeps UI disconnected on next launch while preserving recents.
	if err := rt2.WorkspaceService.CloseWorkspace(); err != nil {
		t.Fatalf("CloseWorkspace: %v", err)
	}
	if cur, err := rt2.WorkspaceService.GetCurrentWorkspace(); err != nil || cur != nil {
		t.Fatalf("expected nil current workspace after CloseWorkspace, got %+v err=%v", cur, err)
	}
	rt2.Shutdown()

	rt3, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	resClosed, err := rt3.WorkspaceService.RestoreLastWorkspace()
	if err != nil || resClosed.Connected || resClosed.ClearedReason != "" {
		t.Fatalf("expected clean empty state after explicit CloseWorkspace, got res=%+v err=%v", resClosed, err)
	}
	cfgAfterClose, _ := rt3.ConfigSecretService.GetConfig()
	if len(cfgAfterClose.RecentWorkspaces) != 1 || cfgAfterClose.RecentWorkspaces[0] != filepath.Clean(wsValid) {
		t.Fatalf("expected valid recent workspace preserved, got %+v", cfgAfterClose.RecentWorkspaces)
	}

	// 4. Stale open root handle (simulated inaccessible directory) auto-disconnects on GetWorkspaceTree/RescanWorkspace/SendMessage.
	if _, err := rt3.WorkspaceService.OpenWorkspace(wsValid); err != nil {
		t.Fatal(err)
	}
	_ = rt3.currentWorkspace().Close()
	if _, err := rt3.WorkspaceService.GetWorkspaceTree(4); err == nil {
		t.Fatal("expected GetWorkspaceTree to propagate root access error")
	}
	if cur, err := rt3.WorkspaceService.GetCurrentWorkspace(); err != nil || cur != nil {
		t.Fatalf("expected stale workspace auto-disconnected after GetWorkspaceTree failure, got %+v err=%v", cur, err)
	}
	if _, err := rt3.WorkspaceService.OpenWorkspace(wsValid); err != nil {
		t.Fatal(err)
	}
	_ = rt3.currentWorkspace().Close()
	if _, err := rt3.ChatService.SendMessage(SendMessageRequest{Prompt: "hello"}); err == nil {
		t.Fatal("expected SendMessage to reject inaccessible root and disconnect")
	}
	if cur, err := rt3.WorkspaceService.GetCurrentWorkspace(); err != nil || cur != nil {
		t.Fatalf("expected stale workspace auto-disconnected after SendMessage failure, got %+v err=%v", cur, err)
	}
	rt3.Shutdown()

	// 5. Missing LastWorkspace + dead recent entries are pruned and ClearedReason is surfaced on startup.
	if err := os.RemoveAll(wsDead); err != nil {
		t.Fatalf("RemoveAll wsDead: %v", err)
	}
	cfgPre := session.DefaultConfig()
	cfgPre.LastWorkspace = wsDead
	cfgPre.RecentWorkspaces = []string{wsDead, wsValid}
	if err := rt3.ConfigStore.SaveConfig(cfgPre); err != nil {
		t.Fatal(err)
	}

	rt4, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt4.Shutdown()
	resMissing, err := rt4.WorkspaceService.RestoreLastWorkspace()
	if err != nil || resMissing.Connected || !strings.Contains(resMissing.ClearedReason, "존재하지 않아") {
		t.Fatalf("expected cleared empty state with ClearedReason for deleted LastWorkspace, got res=%+v err=%v", resMissing, err)
	}
	cfgPruned, _ := rt4.ConfigSecretService.GetConfig()
	if cfgPruned.LastWorkspace != "" || len(cfgPruned.RecentWorkspaces) != 1 || cfgPruned.RecentWorkspaces[0] != filepath.Clean(wsValid) {
		t.Fatalf("expected missing wsDead pruned and wsValid kept, got %+v", cfgPruned)
	}

	// OpenWorkspace on missing path also rejects and cleans cleanly.
	if _, err := rt4.WorkspaceService.OpenWorkspace(wsDead); err == nil {
		t.Fatal("expected OpenWorkspace on deleted directory to return error")
	}
}

func TestSearchServiceAndChatIntegration(t *testing.T) {
	paths := session.NewPaths(t.TempDir())
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	rt, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()

	caps, err := rt.SearchService.GetSearchCapabilities()
	if err != nil || len(caps) != 5 {
		t.Fatalf("expected 5 search engine capabilities, got %d err=%v", len(caps), err)
	}

	// Unconfigured engine must be rejected by SaveSearchConfig.
	if _, err := rt.SearchService.SaveSearchConfig(session.SearchConfig{ActiveEngine: "exa", MaxResults: 5}); err == nil {
		t.Fatal("expected SaveSearchConfig to reject unconfigured engine")
	}

	st, err := rt.SearchService.SetSearchAPIKey(search.EngineExa, "exa-app-test-secret-8899")
	if err != nil || !st.Configured || st.MaskedHint != "exa-••••8899" {
		t.Fatalf("unexpected SetSearchAPIKey status: %+v err=%v", st, err)
	}

	statuses, err := rt.SearchService.GetSearchStatuses()
	if err != nil || len(statuses) != 5 || !statuses[0].Configured || statuses[1].Configured {
		t.Fatalf("unexpected GetSearchStatuses: %+v err=%v", statuses, err)
	}

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaAppSearchTestKey0001", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "dyn-m", session.ReasoningDefault, nil); err != nil {
		t.Fatal(err)
	}
	ws, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}

	// EstimateTurnBudget increases when Exa search is activated (Layer 5 harness included).
	estOff, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{SessionID: sess.SessionID, DraftPrompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	cfgSaved, err := rt.SearchService.SaveSearchConfig(session.SearchConfig{
		ActiveEngine:  "exa",
		AutoFallback:  false,
		FallbackOrder: []string{"exa", "tavily"},
		MaxResults:    3,
	})
	if err != nil || cfgSaved.Search.ActiveEngine != "exa" || cfgSaved.Search.MaxResults != 3 {
		t.Fatalf("SaveSearchConfig failed: %+v err=%v", cfgSaved.Search, err)
	}
	estOn, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{SessionID: sess.SessionID, DraftPrompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if estOn.EstimatedPromptTokens <= estOff.EstimatedPromptTokens {
		t.Fatalf("expected EstimateTurnBudget with Exa Layer 5 > OFF (%d <= %d)", estOn.EstimatedPromptTokens, estOff.EstimatedPromptTokens)
	}

	// Mock TLS server handling both Exa search API and Gemini streaming SSE (two-step tool call -> final answer).
	var geminiStep atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/search":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"results":[{"title":"Go Docs","url":"https://pkg.go.dev","highlights":["ctx cancel"]}]}`))
		case strings.Contains(r.URL.Path, ":streamGenerateContent"):
			step := geminiStep.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			if step == 1 {
				_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"web_search\",\"args\":{\"query\":\"golang context\"}}}]}}]}\n\n")
			} else {
				_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Referenced Go Docs\"}]},\"finishReason\":\"STOP\"}]}\n\n")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rt.SearchRouter = search.NewRouterWithOptions(rt.Vault, search.RouterOptions{
		APIClient: srv.Client(),
		BaseURLs:  map[search.EngineID]string{search.EngineExa: srv.URL},
	})
	rt.StreamClient = srv.Client()
	_, _ = rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaAppSearchTestKey0001", srv.URL)

	tRes, err := rt.SearchService.TestSearchEngine(search.EngineExa)
	if err != nil || !tRes.OK || tRes.ResultCount != 1 {
		t.Fatalf("expected TestSearchEngine OK, got %+v err=%v", tRes, err)
	}

	searchEventCh := make(chan SearchReadEvent, 4)
	doneCh := make(chan ChatDoneEvent, 2)
	errCh := make(chan ChatErrorEvent, 2)
	rt.onEmit = func(name string, payload any) {
		switch name {
		case EventChatSearchRead:
			if ev, ok := payload.(SearchReadEvent); ok {
				searchEventCh <- ev
			}
		case EventChatDone:
			if ev, ok := payload.(ChatDoneEvent); ok {
				doneCh <- ev
			}
		case EventChatError:
			if ev, ok := payload.(ChatErrorEvent); ok {
				errCh <- ev
			}
		}
	}

	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:  sess.SessionID,
		ProviderID: session.ProviderGemini,
		ModelID:    "dyn-m",
		Prompt:     "Find golang context docs",
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case <-doneCh:
	case ev := <-errCh:
		t.Fatalf("unexpected chat error: %+v", ev)
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for ChatDoneEvent")
	}

	select {
	case ev := <-searchEventCh:
		if ev.Record.EngineID != "exa" || ev.Record.ResultCount != 1 || ev.Record.Sources[0].URL != "https://pkg.go.dev" {
			t.Fatalf("unexpected SearchReadEvent: %+v", ev)
		}
	default:
		t.Fatal("expected EventChatSearchRead emitted during turn")
	}

	reloadedSess, err := rt.ChatService.LoadSession(ws.WorkspaceHash, sess.SessionID)
	if err != nil || len(reloadedSess.Messages) < 2 {
		t.Fatalf("unexpected reloaded session: %+v err=%v", reloadedSess, err)
	}
	lastMsg := reloadedSess.Messages[len(reloadedSess.Messages)-1]
	if len(lastMsg.SearchReads) != 1 || lastMsg.SearchReads[0].EngineID != "exa" {
		t.Fatalf("expected SearchReads persisted on assistant message, got %+v", lastMsg.SearchReads)
	}

	// DeleteSearchAPIKey resets ActiveEngine to "" safely when the active engine's key is deleted.
	if _, err := rt.SearchService.DeleteSearchAPIKey(search.EngineExa); err != nil {
		t.Fatal(err)
	}
	cfgAfterDel, err := rt.ConfigSecretService.GetConfig()
	if err != nil || cfgAfterDel.Search.ActiveEngine != "" {
		t.Fatalf("expected ActiveEngine cleared after DeleteSearchAPIKey, got %+v err=%v", cfgAfterDel.Search, err)
	}
}

func TestSkillServiceAndChatIntegration(t *testing.T) {
	paths := session.NewPaths(t.TempDir())
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	var llmStep atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
			http.NotFound(w, r)
			return
		}
		rawBody, _ := io.ReadAll(r.Body)
		bodyStr := string(rawBody)
		w.Header().Set("Content-Type", "text/event-stream")

		// Author/Refine/Message draft requests use authorSystemPrompt containing "agentskills.io 표준 SKILL.md 설계자".
		if strings.Contains(bodyStr, "SKILL.md 설계자") {
			jsonDraft := `{"name":"go-err-audit","description":"Inspect Go error wrapping and sentinel checks.","license":"MIT","allowed_tools":["list_dir","read_file"],"body":"# Go Error Audit\n1. Check errors.Is usage."}`
			respPayload, _ := json.Marshal(map[string]any{
				"candidates": []map[string]any{
					{
						"finishReason": "STOP",
						"content": map[string]any{
							"parts": []map[string]any{{"text": "```json\n" + jsonDraft + "\n```"}},
						},
					},
				},
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", string(respPayload))
			return
		}

		// Regular chat turn: Step 1 -> read_skill + propose_skill_draft, Step 2 -> final response.
		step := llmStep.Add(1)
		if step == 1 {
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"read_skill\",\"args\":{\"name\":\"go-err-audit\"}}},{\"functionCall\":{\"name\":\"propose_skill_draft\",\"args\":{\"name\":\"follow-up-skill\",\"description\":\"Suggested checklist skill.\",\"body\":\"# Checklist\\n- Verify tests.\"}}}]} }]}\n\n")
		} else {
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Audited with go-err-audit.\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		}
	}))
	defer srv.Close()

	rt, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.StreamClient = srv.Client()

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaAppSkillTestKey0001", srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "dyn-m", session.ReasoningDefault, nil); err != nil {
		t.Fatal(err)
	}
	ws, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := rt.ChatService.CreateSession(ws.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}

	// Baseline budget with 0 skills.
	estOff, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{SessionID: sess.SessionID, DraftPrompt: "Review"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Entry A AI vibe drafting/refining writes 0 files to disk.
	draft, err := rt.SkillService.GenerateSkillDraft("Audit Go error handling", true)
	if err != nil || !draft.Valid || draft.Name != "go-err-audit" {
		t.Fatalf("GenerateSkillDraft failed: %+v err=%v", draft, err)
	}
	refined, err := rt.SkillService.RefineSkillDraft(draft, "Include %w check")
	if err != nil || !refined.Valid {
		t.Fatalf("RefineSkillDraft failed: %+v err=%v", refined, err)
	}
	if entries, err := os.ReadDir(paths.SkillsDir); err == nil && len(entries) > 0 {
		t.Fatalf("expected 0 files written before explicit SaveSkillDraft, found %v", entries)
	}

	var updatedEvents []SkillsUpdatedEvent
	var skillReadCh = make(chan SkillReadEvent, 2)
	var skillDraftCh = make(chan SkillDraftEvent, 2)
	var doneCh = make(chan ChatDoneEvent, 2)
	var errCh = make(chan ChatErrorEvent, 2)
	var evMu sync.Mutex
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		switch ev := payload.(type) {
		case SkillsUpdatedEvent:
			evMu.Lock()
			updatedEvents = append(updatedEvents, ev)
			evMu.Unlock()
		case SkillReadEvent:
			skillReadCh <- ev
		case SkillDraftEvent:
			skillDraftCh <- ev
		case ChatDoneEvent:
			doneCh <- ev
		case ChatErrorEvent:
			errCh <- ev
		}
	}
	rt.appMu.Unlock()

	// 2. Explicit SaveSkillDraft(enableAfterSave=true) creates O_EXCL and turns skill ON.
	saved, err := rt.SkillService.SaveSkillDraft(refined, false, true)
	if err != nil || !saved.Enabled || !saved.Valid {
		t.Fatalf("SaveSkillDraft failed: %+v err=%v", saved, err)
	}
	if _, err := rt.SkillService.SaveSkillDraft(refined, false, false); !errors.Is(err, skills.ErrSkillExists) {
		t.Fatalf("expected ErrSkillExists on duplicate save without overwrite, got %v", err)
	}

	// EstimateTurnBudget reflects active Layer 6 skill catalog + explicit skill.
	estOn, err := rt.ChatService.EstimateTurnBudget(EstimateTurnBudgetRequest{
		SessionID:      sess.SessionID,
		DraftPrompt:    "Review",
		ExplicitSkills: []string{"go-err-audit"},
	})
	if err != nil || estOn.EstimatedPromptTokens <= estOff.EstimatedPromptTokens {
		t.Fatalf("expected EstimateTurnBudget with enabled skill > OFF (%d <= %d), err=%v", estOn.EstimatedPromptTokens, estOff.EstimatedPromptTokens, err)
	}

	// 3. Live SendMessage triggers read_skill + propose_skill_draft; SkillReads saved, draft card NOT written to disk.
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:      sess.SessionID,
		ProviderID:     session.ProviderGemini,
		ModelID:        "dyn-m",
		Prompt:         "Inspect error wrapping",
		ExplicitSkills: []string{"go-err-audit"},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-doneCh:
	case ev := <-errCh:
		t.Fatalf("unexpected chat error: %+v", ev)
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for ChatDoneEvent")
	}

	select {
	case sr := <-skillReadCh:
		if sr.Record.SkillName != "go-err-audit" || sr.Record.ToolName != "read_skill" {
			t.Fatalf("unexpected SkillReadEvent: %+v", sr)
		}
	default:
		t.Fatal("expected EventChatSkillRead emitted")
	}
	select {
	case sd := <-skillDraftCh:
		if sd.Draft.Name != "follow-up-skill" || !sd.Draft.Valid {
			t.Fatalf("unexpected SkillDraftEvent: %+v", sd)
		}
	default:
		t.Fatal("expected EventChatSkillDraft emitted")
	}
	if _, statErr := os.Stat(filepath.Join(paths.SkillsDir, "follow-up-skill")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("propose_skill_draft must NOT write follow-up-skill to disk, stat=%v", statErr)
	}

	reloadedSess, err := rt.ChatService.LoadSession(ws.WorkspaceHash, sess.SessionID)
	if err != nil || len(reloadedSess.Messages) < 2 {
		t.Fatalf("unexpected reloaded session: %+v err=%v", reloadedSess, err)
	}
	lastMsg := reloadedSess.Messages[len(reloadedSess.Messages)-1]
	if len(lastMsg.SkillReads) != 1 || lastMsg.SkillReads[0].SkillName != "go-err-audit" {
		t.Fatalf("expected SkillReads persisted on assistant message, got %+v", lastMsg.SkillReads)
	}
	if len(lastMsg.SkillDrafts) != 1 || lastMsg.SkillDrafts[0].Name != "follow-up-skill" || !lastMsg.SkillDrafts[0].Valid {
		t.Fatalf("expected SkillDrafts persisted on assistant message across LoadSession, got %+v", lastMsg.SkillDrafts)
	}

	// 4. DraftSkillFromMessage produces valid draft without writing disk.
	msgDraft, err := rt.SkillService.DraftSkillFromMessage(sess.SessionID, lastMsg.MessageID)
	if err != nil || !msgDraft.Valid {
		t.Fatalf("DraftSkillFromMessage failed: %+v err=%v", msgDraft, err)
	}

	// 5. importSkillFromPath, SetSkillEnabled(false), OpenSkillFolder guard, DeleteSkill.
	extDir := filepath.Join(t.TempDir(), "ext-script-skill")
	_ = os.MkdirAll(filepath.Join(extDir, "scripts"), 0o755)
	_ = os.WriteFile(filepath.Join(extDir, "SKILL.md"), []byte("---\nname: ext-script-skill\ndescription: Has scripts folder\n---\nBody"), 0o600)
	_ = os.WriteFile(filepath.Join(extDir, "scripts", "check.sh"), []byte("echo hi"), 0o600)
	imp, err := rt.SkillService.importSkillFromPath(extDir, false)
	if err != nil || !imp.HasScripts || imp.Enabled {
		t.Fatalf("unexpected importSkillFromPath result: %+v err=%v", imp, err)
	}

	toggled, err := rt.SkillService.SetSkillEnabled("go-err-audit", false)
	if err != nil || len(toggled) != 2 {
		t.Fatalf("SetSkillEnabled failed: %+v err=%v", toggled, err)
	}
	if err := rt.SkillService.OpenSkillFolder("does-not-exist"); !errors.Is(err, skills.ErrSkillNotFound) {
		t.Fatalf("expected ErrSkillNotFound on nonexistent folder, got %v", err)
	}
	if err := rt.SkillService.DeleteSkill("go-err-audit"); err != nil {
		t.Fatalf("DeleteSkill failed: %v", err)
	}
	if err := rt.SkillService.DeleteSkill("ext-script-skill"); err != nil {
		t.Fatalf("DeleteSkill ext failed: %v", err)
	}
	afterDel, err := rt.SkillService.ListSkills()
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("expected 0 skills after delete, got %+v err=%v", afterDel, err)
	}
	evMu.Lock()
	evCount := len(updatedEvents)
	evMu.Unlock()
	if evCount < 4 {
		t.Fatalf("expected multiple EventSkillsUpdated events, got %d", evCount)
	}
}

func TestGitServiceRemoteMirrorAndHandoffIsolation(t *testing.T) {
	paths := session.NewPaths(t.TempDir())
	rt, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()

	var syncRev int
	runner := &mockGitCmdRunner{
		fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (gitremote.CmdResult, error) {
			for i, a := range args {
				switch a {
				case "--version":
					return gitremote.CmdResult{Stdout: "git version 2.47.1\n"}, nil
				case "clone":
					targetDir := args[len(args)-1]
					_ = os.MkdirAll(filepath.Join(targetDir, ".git"), 0o755)
					_ = os.WriteFile(filepath.Join(targetDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
					_ = os.WriteFile(filepath.Join(targetDir, ".env"), []byte("API_SECRET=do_not_read\n"), 0o644)
					_ = os.WriteFile(filepath.Join(targetDir, "AGENTS.md"), []byte("Follow Go error wrapping.\n"), 0o644)
					_ = os.WriteFile(filepath.Join(targetDir, "server.go"), []byte("package main\nfunc serve() {}\n"), 0o644)
					return gitremote.CmdResult{}, nil
				case "rev-parse":
					if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
						return gitremote.CmdResult{Stdout: "main\n"}, nil
					}
					if syncRev == 0 {
						return gitremote.CmdResult{Stdout: "a1b2c3d\n"}, nil
					}
					return gitremote.CmdResult{Stdout: "deadbee\n"}, nil
				case "fetch":
					syncRev++
					return gitremote.CmdResult{}, nil
				case "reset":
					for j, x := range args {
						if x == "-C" && j+1 < len(args) {
							_ = os.WriteFile(filepath.Join(args[j+1], "fresh_after_sync.go"), []byte("package main\n"), 0o644)
						}
					}
					return gitremote.CmdResult{}, nil
				}
			}
			return gitremote.CmdResult{}, nil
		},
	}
	rt.GitManager.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return `C:\Git\cmd\git.exe`, nil
			}
			return "", errors.New("not found")
		},
		func(p string) (os.FileInfo, error) { return os.Stat(p) },
		func() (string, error) { return t.TempDir(), nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	// Configure PAT on github.com + mock OpenAI server to verify Prefix stability after SyncCurrentRemoteRepo.
	patStatus, err := rt.GitService.SetGitHostPAT("github.com", "ghp_RemoteTestToken1234567890")
	if err != nil || !patStatus.Configured || patStatus.Slot != "git:pat:github.com" {
		t.Fatalf("SetGitHostPAT failed: %+v err=%v", patStatus, err)
	}

	var srvCalls atomic.Int32
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srvCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"reviewed\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer llmSrv.Close()
	cfg, _ := rt.ConfigStore.LoadConfig()
	cfg.Endpoints[session.ProviderOpenAICompat] = llmSrv.URL
	_ = rt.ConfigStore.SaveConfig(cfg)
	_, _ = rt.ConfigSecretService.SaveActiveModel(session.ProviderOpenAICompat, "git-test-m", session.ReasoningDefault, nil)

	sum, err := rt.GitService.OpenRemoteRepo("https://github.com/org/demo-repo/tree/main", "")
	if err != nil {
		t.Fatalf("OpenRemoteRepo: %v", err)
	}
	if sum.Grounding.Kind != workspace.GroundingGitHub || sum.Grounding.DisplayLabel != "GITHUB" || sum.Grounding.CommitSHA != "a1b2c3d" {
		t.Fatalf("unexpected remote summary grounding: %+v", sum.Grounding)
	}
	if len(sum.Grounding.RuleFiles) != 1 || sum.Grounding.RuleFiles[0].RelPath != "AGENTS.md" {
		t.Fatalf("expected AGENTS.md recognized in remote mirror, got %+v", sum.Grounding.RuleFiles)
	}

	wsCur := rt.currentWorkspace()
	if wsCur == nil || !wsCur.IsRemote() {
		t.Fatal("expected current workspace to be remote")
	}
	if _, ok := wsCur.FindEntry(".env"); ok {
		t.Fatal("expected .env blocked by Hard Denylist in remote workspace")
	}
	if _, err := wsCur.ReadFileLines(".git/HEAD", 1, 10); err == nil {
		t.Fatal("expected .git/HEAD blocked in remote workspace")
	}

	// Create Hand-off on remote repo -> must write under RemoteHandoffsDir, NEVER inside cloned repo cache!
	hoDoc, err := rt.HandoffService.CreateHandoffDoc(CreateHandoffRequest{
		Slug:    "remote-audit",
		Title:   "Remote Audit",
		Content: "# Findings\n- Clean",
	})
	if err != nil {
		t.Fatalf("CreateHandoffDoc on remote: %v", err)
	}
	if !strings.HasPrefix(hoDoc.RelPath, "remote_handoffs/"+sum.WorkspaceHash+"/") {
		t.Fatalf("expected remote handoff path isolation, got %q", hoDoc.RelPath)
	}
	if _, statErr := os.Stat(filepath.Join(sum.RootPath, "_codementor_handoff")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cloned repo cache must NOT contain _codementor_handoff, err=%v", statErr)
	}

	// Run 1st turn to pin ProjectMap & WorkspaceRules on session, then SyncCurrentRemoteRepo and verify pins stay immutable.
	sess, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}
	doneCh := make(chan string, 2)
	rt.appMu.Lock()
	rt.onEmit = func(_ string, payload any) {
		switch ev := payload.(type) {
		case ChatDoneEvent:
			doneCh <- "done"
		case ChatErrorEvent:
			doneCh <- "err:" + ev.Message
		}
	}
	rt.appMu.Unlock()

	if _, err := rt.ChatService.SendMessage(SendMessageRequest{SessionID: sess.SessionID, Prompt: "inspect server.go"}); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-doneCh:
		if out != "done" {
			t.Fatalf("turn 1 failed: %s", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for turn 1")
	}

	pinnedSess, _ := rt.ChatService.LoadSession(sum.WorkspaceHash, sess.SessionID)
	if pinnedSess.PinnedProjectMap == "" || pinnedSess.PinnedWorkspaceRules == "" {
		t.Fatalf("expected pinned project map & rules on remote session, got %+v", pinnedSess)
	}

	syncedSum, err := rt.GitService.SyncCurrentRemoteRepo()
	if err != nil {
		t.Fatalf("SyncCurrentRemoteRepo: %v", err)
	}
	if syncedSum.Grounding.CommitSHA != "deadbee" {
		t.Fatalf("expected CommitSHA updated to deadbee, got %q", syncedSum.Grounding.CommitSHA)
	}
	if _, ok := rt.currentWorkspace().FindEntry("fresh_after_sync.go"); !ok {
		t.Fatal("expected newly synced file visible in workspace index")
	}

	afterSyncSess, _ := rt.ChatService.LoadSession(sum.WorkspaceHash, sess.SessionID)
	if afterSyncSess.PinnedProjectMap != pinnedSess.PinnedProjectMap || afterSyncSess.PinnedWorkspaceRules != pinnedSess.PinnedWorkspaceRules {
		t.Fatal("existing session Prefix Cache pins must remain immutable across SyncCurrentRemoteRepo")
	}

	// DeleteCachedRepo while open disconnects cleanly and removes cache.
	cached, _ := rt.GitService.ListCachedRepos()
	if len(cached) != 1 {
		t.Fatalf("expected 1 cached repo, got %+v", cached)
	}
	if err := rt.GitService.DeleteCachedRepo(cached[0].RepoKey); err != nil {
		t.Fatalf("DeleteCachedRepo: %v", err)
	}
	if rt.currentWorkspace() != nil {
		t.Fatal("expected currentWorkspace disconnected after deleting active cached repo")
	}
	if srvCalls.Load() != 1 {
		t.Fatalf("expected 1 LLM call, got %d", srvCalls.Load())
	}
}

type mockGitCmdRunner struct {
	fn func(ctx context.Context, exe string, args []string, env []string, dir string) (gitremote.CmdResult, error)
}

func (m *mockGitCmdRunner) Run(ctx context.Context, exe string, args []string, env []string, dir string) (gitremote.CmdResult, error) {
	return m.fn(ctx, exe, args, env, dir)
}

func TestAppAudit6SecurityAndConcurrencyContracts(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	rt, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()

	// 1. SEC-F014 / XPF-F005: OpenHandoffFolder on empty local workspace does NOT create _codementor_handoff/.
	emptyLocalDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(emptyLocalDir, "main.go"), []byte("package main\n"), 0o644)
	if _, err := rt.WorkspaceService.OpenWorkspace(emptyLocalDir); err != nil {
		t.Fatal(err)
	}
	if err := rt.HandoffService.OpenHandoffFolder(); err == nil {
		t.Fatal("expected OpenHandoffFolder error on empty local workspace")
	}
	if _, statErr := os.Stat(filepath.Join(emptyLocalDir, handoff.HandoffDirName)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected %s NOT created on empty local workspace, got %v", handoff.HandoffDirName, statErr)
	}

	// 2. SEC-F012: SaveGitConfig rejects UNC, non-git.exe, relative paths, and invalid sshKeyPath.
	for _, badCfg := range []session.GitConfig{
		{CustomGitPath: `\\evil\share\git.exe`, MaxRepoSizeMiB: 500, Hosts: session.DefaultGitConfig().Hosts},
		{CustomGitPath: `C:\Windows\System32\cmd.exe`, MaxRepoSizeMiB: 500, Hosts: session.DefaultGitConfig().Hosts},
		{CustomGitPath: `..\git.exe`, MaxRepoSizeMiB: 500, Hosts: session.DefaultGitConfig().Hosts},
		{MaxRepoSizeMiB: 500, Hosts: []session.GitHostConfig{{Host: "github.com", Platform: "github", AuthMode: "ssh_key", SSHKeyPath: `\\evil\share\id_rsa`}}},
	} {
		if _, err := rt.GitService.SaveGitConfig(badCfg); err == nil {
			t.Fatalf("expected SaveGitConfig to reject %+v", badCfg)
		}
	}

	// 3. Setup remote mock + OpenRemoteRepo + DBG-F012 reopen while open + XPF-F004 SwitchRemoteBranch fail-closed + IMP-F012 + DBG-F013.
	customGit := filepath.Join(tmp, "git.exe")
	_ = os.WriteFile(customGit, []byte("git"), 0o755)
	var failFeatSync atomic.Bool
	var blockClone atomic.Bool
	cloneEntered := make(chan struct{}, 2)
	cloneRelease := make(chan struct{})

	runner := &mockGitCmdRunner{
		fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (gitremote.CmdResult, error) {
			for i, a := range args {
				switch a {
				case "--version":
					return gitremote.CmdResult{Stdout: "git version 2.47.1\n"}, nil
				case "clone":
					if blockClone.Load() {
						select {
						case cloneEntered <- struct{}{}:
						default:
						}
						<-cloneRelease
					}
					targetDir := args[len(args)-1]
					branchName := "main"
					for j := 0; j+1 < len(args); j++ {
						if args[j] == "--branch" {
							branchName = args[j+1]
						}
					}
					_ = os.MkdirAll(filepath.Join(targetDir, ".git"), 0o755)
					_ = os.WriteFile(filepath.Join(targetDir, ".git", "HEAD"), []byte("ref: refs/heads/"+branchName+"\n"), 0o644)
					_ = os.WriteFile(filepath.Join(targetDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
					return gitremote.CmdResult{}, nil
				case "fetch":
					if failFeatSync.Load() {
						return gitremote.CmdResult{ExitCode: 1, Stderr: "fatal: sync denied"}, errors.New("exit 1")
					}
					return gitremote.CmdResult{}, nil
				case "reset":
					return gitremote.CmdResult{}, nil
				case "rev-parse":
					if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
						return gitremote.CmdResult{Stdout: "main\n"}, nil
					}
					return gitremote.CmdResult{Stdout: "b1c2d3e\n"}, nil
				}
			}
			return gitremote.CmdResult{}, nil
		},
	}
	rt.GitManager.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return customGit, nil
			}
			return "", errors.New("not found")
		},
		os.Stat,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	// Configure active OpenAI mock for /skill-only SendMessage & concurrency check.
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"stop\",\"delta\":{\"content\":\"skill analyzed\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer llmSrv.Close()
	cfg, _ := rt.ConfigStore.LoadConfig()
	cfg.Endpoints[session.ProviderOpenAICompat] = llmSrv.URL
	_ = rt.ConfigStore.SaveConfig(cfg)
	_, _ = rt.ConfigSecretService.SaveActiveModel(session.ProviderOpenAICompat, "m-audit6", session.ReasoningDefault, nil)

	// Open "feat" once so its cache exists, then switch back to "main", then reopen "main" while open (DBG-F012 Windows os.Root swap).
	if _, err := rt.GitService.OpenRemoteRepo("https://github.com/org/audit6-repo.git", "feat"); err != nil {
		t.Fatalf("OpenRemoteRepo feat: %v", err)
	}
	mainSum, err := rt.GitService.OpenRemoteRepo("https://github.com/org/audit6-repo.git", "main")
	if err != nil {
		t.Fatalf("OpenRemoteRepo main: %v", err)
	}
	if _, err := rt.GitService.OpenRemoteRepo("https://github.com/org/audit6-repo.git", ""); err != nil {
		t.Fatalf("DBG-F012 reopen while os.Root mounted on Windows failed: %v", err)
	}

	// XPF-F004 / SEC-F011: SwitchRemoteBranch to cached "feat" must propagate SyncRepo error without fallback!
	failFeatSync.Store(true)
	if _, err := rt.GitService.SwitchRemoteBranch("feat"); err == nil || !strings.Contains(err.Error(), "원격 동기화") {
		t.Fatalf("expected SwitchRemoteBranch to propagate SyncRepo error cleanly without fallback, got %v", err)
	}
	failFeatSync.Store(false)
	if cur := rt.currentWorkspace(); cur == nil || cur.Summary().Grounding.GitBranch != "main" {
		t.Fatalf("expected active branch to remain main after failed SwitchRemoteBranch, got %v", cur)
	}

	// IMP-F012: Remote HandoffCount == 1 and DraftHandoffFromSession uses RemoteRepoSlug (not cache hash).
	if _, err := rt.HandoffService.CreateHandoffDoc(CreateHandoffRequest{
		Slug:    "remote-notes",
		Title:   "Remote Notes",
		Content: "# Remote Notes\nChecked.",
	}); err != nil {
		t.Fatal(err)
	}
	refreshedSum, err := rt.WorkspaceService.GetCurrentWorkspace()
	if err != nil || refreshedSum == nil || refreshedSum.HandoffCount != 1 {
		t.Fatalf("expected remote HandoffCount=1, got %+v err=%v", refreshedSum, err)
	}

	// DBG-F013: /skill-only SendMessage succeeds when enabled skill provided; rejects disabled/unknown skill.
	if _, err := rt.SkillService.SaveSkillDraft(skills.ValidateSkillDraft(skills.SkillDraft{
		Name:        "quick-audit",
		Description: "Quick audit checklist skill.",
		Body:        "# Quick Audit\n1. Inspect errors.",
	}), false, true); err != nil {
		t.Fatal(err)
	}
	sess, err := rt.ChatService.CreateSession(mainSum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}
	doneCh := make(chan string, 4)
	rt.appMu.Lock()
	rt.onEmit = func(_ string, payload any) {
		switch ev := payload.(type) {
		case ChatDoneEvent:
			doneCh <- "done:" + ev.MessageID
		case ChatErrorEvent:
			doneCh <- "err:" + ev.Message
		}
	}
	rt.appMu.Unlock()

	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:      sess.SessionID,
		Prompt:         "",
		ExplicitSkills: []string{"nonexistent-skill"},
	}); err == nil {
		t.Fatal("expected SendMessage to reject /skill-only turn with invalid/disabled skill")
	}
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:      sess.SessionID,
		Prompt:         "",
		ExplicitSkills: []string{"quick-audit"},
	}); err != nil {
		t.Fatalf("DBG-F013: expected /skill-only SendMessage to succeed, got %v", err)
	}
	var lastMsgID string
	select {
	case out := <-doneCh:
		if !strings.HasPrefix(out, "done:") {
			t.Fatalf("/skill-only turn failed: %s", out)
		}
		lastMsgID = strings.TrimPrefix(out, "done:")
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for /skill-only turn")
	}

	if _, err := rt.ChatService.RenameSession(mainSum.WorkspaceHash, sess.SessionID, "새 대화"); err != nil {
		t.Fatal(err)
	}
	hoDraft, err := rt.HandoffService.DraftHandoffFromSession(sess.SessionID, lastMsgID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hoDraft.Title, "org/audit6-repo") || !strings.Contains(hoDraft.Content, "org/audit6-repo") || strings.Contains(hoDraft.Content, filepath.Base(mainSum.RootPath)) {
		t.Fatalf("IMP-F012: expected RemoteRepoSlug (not cache hash) in DraftHandoffFromSession, got title=%q content=%q", hoDraft.Title, hoDraft.Content)
	}

	// DBG-F012 concurrency (-race): SendMessage blocked cleanly while workspace/git transition is in flight.
	blockClone.Store(true)
	openDone := make(chan error, 1)
	go func() {
		_, oErr := rt.GitService.OpenRemoteRepo("https://github.com/org/concurrent-repo.git", "main")
		openDone <- oErr
	}()
	select {
	case <-cloneEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for blocked clone to start")
	}
	if _, sErr := rt.ChatService.SendMessage(SendMessageRequest{SessionID: sess.SessionID, Prompt: "hello during transition"}); sErr == nil {
		close(cloneRelease)
		<-openDone
		t.Fatal("expected SendMessage rejected during active workspace/git transition")
	}
	close(cloneRelease)
	if oErr := <-openDone; oErr != nil {
		t.Fatalf("concurrent OpenRemoteRepo failed after release: %v", oErr)
	}
}

func TestAudit7StyleMetaLockRollbackAndPortIsolation(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	rt, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()

	customGit := filepath.Join(tmp, "git.exe")
	_ = os.WriteFile(customGit, []byte("git"), 0o755)

	var v2For8443 atomic.Bool
	runner := &mockGitCmdRunner{
		fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (gitremote.CmdResult, error) {
			urlArg := args[len(args)-1]
			if len(args) >= 2 && args[len(args)-2] != "--" && len(args) >= 3 {
				for j := 0; j < len(args)-1; j++ {
					if args[j] == "--" {
						urlArg = args[j+1]
						break
					}
				}
			}
			for i, a := range args {
				switch a {
				case "--version":
					return gitremote.CmdResult{Stdout: "git version 2.47.1\n"}, nil
				case "clone":
					targetDir := args[len(args)-1]
					_ = os.MkdirAll(filepath.Join(targetDir, ".git"), 0o755)
					marker := "port-9443\n"
					if strings.Contains(urlArg, ":8443") {
						if v2For8443.Load() {
							marker = "port-8443-v2\n"
						} else {
							marker = "port-8443-v1\n"
						}
					}
					_ = os.WriteFile(filepath.Join(targetDir, "app.txt"), []byte(marker), 0o644)
					return gitremote.CmdResult{}, nil
				case "rev-parse":
					if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
						return gitremote.CmdResult{Stdout: "main\n"}, nil
					}
					if len(args) > 0 && args[len(args)-1] == "HEAD" {
						var repoDir string
						for j := 0; j+1 < len(args); j++ {
							if args[j] == "-C" {
								repoDir = args[j+1]
							}
						}
						if b, rErr := os.ReadFile(filepath.Join(repoDir, "app.txt")); rErr == nil && strings.Contains(string(b), "v2") {
							return gitremote.CmdResult{Stdout: "2222222\n"}, nil
						}
						return gitremote.CmdResult{Stdout: "1111111\n"}, nil
					}
				case "reset":
					return gitremote.CmdResult{}, nil
				case "ls-remote":
					return gitremote.CmdResult{Stdout: "1111111\trefs/heads/main\n1111111\trefs/heads/dev\n"}, nil
				}
			}
			return gitremote.CmdResult{}, nil
		},
	}
	rt.GitManager.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return customGit, nil
			}
			return "", errors.New("not found")
		},
		os.Stat,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	// Configure corp.local with anonymous auth.
	appCfg, err := rt.ConfigStore.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg := appCfg.Git
	cfg.Hosts = append(cfg.Hosts, session.GitHostConfig{
		Host:     "corp.local",
		Platform: "gitlab",
		AuthMode: "anonymous",
	})
	if _, err := rt.GitService.SaveGitConfig(cfg); err != nil {
		t.Fatal(err)
	}

	ws9443, err := rt.GitService.OpenRemoteRepo("https://corp.local:9443/org/app.git", "main")
	if err != nil {
		t.Fatalf("OpenRemoteRepo :9443: %v", err)
	}
	b9443, err := os.ReadFile(filepath.Join(ws9443.RootPath, "app.txt"))
	if err != nil || string(b9443) != "port-9443\n" {
		t.Fatalf("expected port-9443 in :9443 workspace, got %q err=%v", string(b9443), err)
	}

	// Open :8443 v1 (default branch "") so :8443 is currently active and isolated from :9443.
	ws8443, err := rt.GitService.OpenRemoteRepo("https://corp.local:8443/org/app.git", "")
	if err != nil {
		t.Fatalf("OpenRemoteRepo :8443: %v", err)
	}
	if ws8443.WorkspaceHash == ws9443.WorkspaceHash || ws8443.RootPath == ws9443.RootPath {
		t.Fatalf("IMP-F015: expected isolated hash & cache dir for :8443 vs :9443, got same hash=%s dir=%s", ws8443.WorkspaceHash, ws8443.RootPath)
	}
	b8443, err := os.ReadFile(filepath.Join(ws8443.RootPath, "app.txt"))
	if err != nil || string(b8443) != "port-8443-v1\n" {
		t.Fatalf("expected port-8443-v1 in :8443 workspace, got %q err=%v", string(b8443), err)
	}

	// DBG-F012: Lock active :8443 meta file without FILE_SHARE_DELETE before failed reopen of :8443 v2.
	key8443 := gitremote.ComputeRepoKeyForURL("https://corp.local:8443/org/app.git", "main")
	meta8443Path := filepath.Join(paths.ReposDir, key8443+".meta.json")
	unlockMeta := lockMetaFileForTest(t, meta8443Path)
	defer unlockMeta()

	v2For8443.Store(true)
	if _, openErr := rt.GitService.OpenRemoteRepo("https://corp.local:8443/org/app.git", ""); openErr == nil {
		t.Fatal("expected OpenRemoteRepo to fail while .meta.json is locked")
	}

	cur, curErr := rt.WorkspaceService.GetCurrentWorkspace()
	if curErr != nil || cur == nil || cur.Grounding.CommitSHA != "1111111" {
		t.Fatalf("DBG-F012: expected rolled-back commit 1111111 remounted, got %+v err=%v", cur, curErr)
	}
	remountedBody, err := os.ReadFile(filepath.Join(cur.RootPath, "app.txt"))
	if err != nil || string(remountedBody) != "port-8443-v1\n" {
		t.Fatalf("DBG-F012: expected remounted disk file to match CommitSHA 1111111 (port-8443-v1), got %q err=%v", string(remountedBody), err)
	}
}

func TestAudit8StyleSyncHeadReadbackAndLegacyMigration(t *testing.T) {
	tmp := t.TempDir()
	paths := session.NewPaths(tmp)
	rt, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()

	customGit := filepath.Join(tmp, "git.exe")
	_ = os.WriteFile(customGit, []byte("git"), 0o755)

	var (
		mu           sync.Mutex
		revOnServer  = "1111111"
		failReadback = false
	)
	runner := &mockGitCmdRunner{
		fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (gitremote.CmdResult, error) {
			mu.Lock()
			curRev := revOnServer
			shouldFail := failReadback
			mu.Unlock()

			var repoDir string
			for j := 0; j+1 < len(args); j++ {
				if args[j] == "-C" {
					repoDir = args[j+1]
				}
			}
			for i, a := range args {
				switch a {
				case "--version":
					return gitremote.CmdResult{Stdout: "git version 2.47.1\n"}, nil
				case "clone":
					target := args[len(args)-1]
					_ = os.MkdirAll(filepath.Join(target, ".git"), 0o755)
					_ = os.WriteFile(filepath.Join(target, "rev.txt"), []byte(curRev), 0o644)
					return gitremote.CmdResult{}, nil
				case "fetch":
					return gitremote.CmdResult{}, nil
				case "reset":
					targetRef := args[len(args)-1]
					writeRev := curRev
					if targetRef != "FETCH_HEAD" && targetRef != "" {
						writeRev = targetRef
					}
					_ = os.WriteFile(filepath.Join(repoDir, "rev.txt"), []byte(writeRev), 0o644)
					return gitremote.CmdResult{}, nil
				case "rev-parse":
					if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
						return gitremote.CmdResult{Stdout: "main\n"}, nil
					}
					if i+1 < len(args) && args[i+1] == "--short=7" {
						b, _ := os.ReadFile(filepath.Join(repoDir, "rev.txt"))
						diskRev := strings.TrimSpace(string(b))
						if shouldFail && diskRev == "3333333" {
							return gitremote.CmdResult{ExitCode: 1, Stderr: "head lookup failed"}, errors.New("exit 1")
						}
						return gitremote.CmdResult{Stdout: diskRev + "\n"}, nil
					}
					b, _ := os.ReadFile(filepath.Join(repoDir, "rev.txt"))
					return gitremote.CmdResult{Stdout: strings.TrimSpace(string(b)) + "\n"}, nil
				}
			}
			return gitremote.CmdResult{}, nil
		},
	}
	rt.GitManager.SetTestHooks(
		runner,
		func(bin string) (string, error) {
			if bin == "git" {
				return customGit, nil
			}
			return "", errors.New("not found")
		},
		os.Stat,
		func() (string, error) { return tmp, nil },
		func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
	)

	appCfg, err := rt.ConfigStore.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	appCfg.Git.Hosts = append(appCfg.Git.Hosts, session.GitHostConfig{
		Host:     "corp.local",
		Platform: "custom",
		AuthMode: "anonymous",
	})
	if _, err := rt.GitService.SaveGitConfig(appCfg.Git); err != nil {
		t.Fatal(err)
	}

	// Part 1 (IMP-F016): Seed identifiable legacy bucket for :8443 plus :9443 isolation check.
	url8443 := "https://corp.local:8443/org/legacy.git"
	url9443 := "https://corp.local:9443/org/legacy.git"
	oldKey := gitremote.ComputeRepoKey("corp.local", "org/legacy", "main")
	oldDir := filepath.Join(paths.ReposDir, oldKey)
	_ = os.MkdirAll(oldDir, 0o700)
	oldMeta := gitremote.CachedRepoMeta{
		RepoKey:       oldKey,
		Host:          "corp.local",
		RepoSlug:      "org/legacy",
		Branch:        "main",
		CleanURL:      url8443,
		Platform:      "custom",
		GroundingKind: workspace.GroundingGitCustom,
		CommitSHA:     "1111111",
		CachePath:     oldDir,
	}
	oldMetaBytes, _ := json.Marshal(oldMeta)
	if err := os.WriteFile(filepath.Join(paths.ReposDir, oldKey+".meta.json"), oldMetaBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	oldHash := workspace.ComputeRemoteWorkspaceHash("corp.local", "org/legacy", "main")
	if _, err := rt.ChatService.CreateSession(oldHash, session.ModeReview); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.HandoffStore.Create(handoff.CreateRequest{
		WorkspaceRoot: oldDir,
		WorkspaceHash: oldHash,
		IsRemote:      true,
		Slug:          "legacy-note",
		Title:         "Legacy Note",
		Content:       "Old port note",
	}); err != nil {
		t.Fatal(err)
	}

	// Opening :9443 MUST NOT inherit :8443's legacy sessions or handoffs!
	ws9443, err := rt.GitService.OpenRemoteRepo(url9443, "main")
	if err != nil {
		t.Fatalf("OpenRemoteRepo :9443: %v", err)
	}
	if sess9443, _ := rt.ChatService.ListSessions(ws9443.WorkspaceHash); len(sess9443) != 0 {
		t.Fatalf("IMP-F016: :9443 stole :8443 legacy sessions: %+v", sess9443)
	}
	if docs9443, _ := rt.HandoffService.ListHandoffDocs(ws9443.WorkspaceHash); len(docs9443) != 0 {
		t.Fatalf("IMP-F016: :9443 stole :8443 legacy handoffs: %+v", docs9443)
	}
	// ListLegacyRemoteHistories while :9443 is active must also filter out :8443's verified bucket.
	if cands9443, _ := rt.GitService.ListLegacyRemoteHistories(); len(cands9443) != 0 {
		t.Fatalf("expected :8443 legacy bucket hidden while :9443 active, got %+v", cands9443)
	}

	// Opening :8443 inherits its identifiable legacy session and handoff cleanly without duplicating on retry.
	ws8443, err := rt.GitService.OpenRemoteRepo(url8443, "main")
	if err != nil {
		t.Fatalf("OpenRemoteRepo :8443: %v", err)
	}
	if sess8443, _ := rt.ChatService.ListSessions(""); len(sess8443) != 1 {
		t.Fatalf("IMP-F016: expected 1 inherited session on :8443, got %d", len(sess8443))
	}
	if docs8443, _ := rt.HandoffService.ListHandoffDocs(""); len(docs8443) != 1 || ws8443.HandoffCount != 1 {
		t.Fatalf("IMP-F016: expected 1 inherited handoff on :8443, docs=%d HandoffCount=%d", len(docs8443), ws8443.HandoffCount)
	}
	// Retry reopen stays idempotent (1 session, 1 doc).
	if _, err := rt.GitService.OpenRemoteRepo(url8443, "main"); err != nil {
		t.Fatal(err)
	}
	if sessRetry, _ := rt.ChatService.ListSessions(""); len(sessRetry) != 1 {
		t.Fatalf("expected idempotent 1 session on retry, got %d", len(sessRetry))
	}

	// Ambiguous orphaned hash (no .meta.json) is NOT auto-merged, surfaces in ListLegacyRemoteHistories,
	// and can be explicitly adopted without overwriting identically-named existing handoff docs!
	ambigHash := "deadbeefcafebabe"
	if _, err := rt.ChatService.CreateSession(ambigHash, session.ModeDesign); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.HandoffStore.Create(handoff.CreateRequest{
		WorkspaceRoot: oldDir,
		WorkspaceHash: ambigHash,
		IsRemote:      true,
		Slug:          "legacy-note",
		Title:         "Orphan Collision Note",
		Content:       "Ambiguous orphan body",
	}); err != nil {
		t.Fatal(err)
	}
	if sessBeforeAdopt, _ := rt.ChatService.ListSessions(""); len(sessBeforeAdopt) != 1 {
		t.Fatalf("ambiguous orphan hash must not auto-merge, got %d sessions", len(sessBeforeAdopt))
	}
	legacyList, err := rt.GitService.ListLegacyRemoteHistories()
	if err != nil || len(legacyList) != 1 || !legacyList[0].Ambiguous || legacyList[0].LegacyHash != ambigHash {
		t.Fatalf("expected 1 ambiguous candidate %s, got %+v err=%v", ambigHash, legacyList, err)
	}
	adoptedSum, err := rt.GitService.AdoptLegacyRemoteHistory(ambigHash)
	if err != nil {
		t.Fatalf("AdoptLegacyRemoteHistory: %v", err)
	}
	if adoptedSum.HandoffCount != 2 {
		t.Fatalf("expected HandoffCount=2 after adopting non-overwriting doc, got %d", adoptedSum.HandoffCount)
	}
	if docsAfterAdopt, _ := rt.HandoffService.ListHandoffDocs(""); len(docsAfterAdopt) != 2 {
		t.Fatalf("expected 2 non-overwritten handoff docs, got %d", len(docsAfterAdopt))
	}
	if sessAfterAdopt, _ := rt.ChatService.ListSessions(""); len(sessAfterAdopt) != 2 {
		t.Fatalf("expected 2 sessions after explicit adoption, got %d", len(sessAfterAdopt))
	}

	// Part 2 (DBG-F012): Healthy Sync updates to 2222222; failed HEAD readback keeps 2222222 & rolls back file.
	mu.Lock()
	revOnServer = "2222222"
	failReadback = false
	mu.Unlock()
	sum2, err := rt.GitService.SyncCurrentRemoteRepo()
	if err != nil || sum2.Grounding.CommitSHA != "2222222" {
		t.Fatalf("expected healthy sync to 2222222, got sum=%+v err=%v", sum2, err)
	}

	mu.Lock()
	revOnServer = "3333333"
	failReadback = true
	mu.Unlock()
	if _, err := rt.GitService.SyncCurrentRemoteRepo(); err == nil {
		t.Fatal("DBG-F012: expected SyncCurrentRemoteRepo error when HEAD lookup fails")
	}
	cur, curErr := rt.WorkspaceService.GetCurrentWorkspace()
	if curErr != nil || cur == nil {
		t.Fatalf("expected rolled-back workspace active at 2222222, got cur=%+v err=%v", cur, curErr)
	}
	diskRev, _ := os.ReadFile(filepath.Join(cur.RootPath, "rev.txt"))
	if cur.Grounding.CommitSHA != "2222222" || strings.TrimSpace(string(diskRev)) != "2222222" {
		t.Fatalf("DBG-F012: expected commit & file rolled back to 2222222, got commit=%s disk=%q", cur.Grounding.CommitSHA, string(diskRev))
	}
}

func TestAudit9StyleRollbackFailureReopenAndPartialLegacyMigration(t *testing.T) {
	customURL := "https://corp.local:8443/team/project.git"

	t.Run("DBG-F012_rollback_failure_restart_and_reopen", func(t *testing.T) {
		for _, failRollback := range []bool{false, true} {
			t.Run(fmt.Sprintf("rollbackFailure=%t", failRollback), func(t *testing.T) {
				tmp := t.TempDir()
				paths := session.NewPaths(tmp)
				customGit := filepath.Join(tmp, "git.exe")
				_ = os.WriteFile(customGit, []byte("git"), 0o755)

				var (
					head             string
					failRead         bool
					shouldFailRollbk bool
					failClone        bool
				)
				runner := &mockGitCmdRunner{
					fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (gitremote.CmdResult, error) {
						var dir string
						for i, arg := range args {
							if arg == "-C" && i+1 < len(args) {
								dir = args[i+1]
							}
							if arg == "clone" {
								if failClone {
									return gitremote.CmdResult{ExitCode: 1, Stderr: "clone denied"}, errors.New("exit 1")
								}
								dir = args[len(args)-1]
								_ = os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
								head = "1111111"
								return gitremote.CmdResult{}, os.WriteFile(filepath.Join(dir, "source.txt"), []byte(head), 0o600)
							}
						}
						last := args[len(args)-1]
						for i, arg := range args {
							switch arg {
							case "--version":
								return gitremote.CmdResult{Stdout: "git version 2.47.1\n"}, nil
							case "reset":
								if last == "FETCH_HEAD" {
									head = "2222222"
								} else {
									if shouldFailRollbk {
										return gitremote.CmdResult{ExitCode: 1, Stderr: "rollback failed"}, errors.New("exit 1")
									}
									head = last
								}
								return gitremote.CmdResult{}, os.WriteFile(filepath.Join(dir, "source.txt"), []byte(head), 0o600)
							case "rev-parse":
								if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
									return gitremote.CmdResult{Stdout: "main\n"}, nil
								}
								if failRead && head == "2222222" {
									return gitremote.CmdResult{ExitCode: 1, Stderr: "lookup failed"}, errors.New("exit 1")
								}
								return gitremote.CmdResult{Stdout: head + "\n"}, nil
							}
						}
						return gitremote.CmdResult{}, nil
					},
				}

				setupRT := func() *Runtime {
					rt, err := NewRuntime(paths, testProtector{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(rt.Shutdown)
					rt.GitManager.SetTestHooks(
						runner,
						func(bin string) (string, error) {
							if bin == "git" {
								return customGit, nil
							}
							return "", errors.New("not found")
						},
						os.Stat,
						func() (string, error) { return tmp, nil },
						func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
					)
					_, err = rt.GitService.SaveGitConfig(session.GitConfig{
						MaxRepoSizeMiB: 100,
						Hosts:          []session.GitHostConfig{{Host: "corp.local", Platform: "custom", AuthMode: "anonymous"}},
					})
					if err != nil {
						t.Fatal(err)
					}
					return rt
				}

				rt1 := setupRT()
				if _, err := rt1.GitService.OpenRemoteRepo(customURL, "main"); err != nil {
					t.Fatal(err)
				}
				failRead = true
				shouldFailRollbk = failRollback
				_, syncErr := rt1.GitService.SyncCurrentRemoteRepo()
				if syncErr == nil {
					t.Fatal("expected sync error")
				}
				w1, _ := rt1.currentRemoteState()
				if failRollback {
					if !errors.Is(syncErr, gitremote.ErrCacheRollbackFailed) {
						t.Fatalf("expected ErrCacheRollbackFailed, got %v", syncErr)
					}
					if w1 != nil {
						t.Fatal("expected workspace disconnected on ErrCacheRollbackFailed")
					}
				} else if w1 == nil {
					t.Fatal("expected rolled-back workspace to stay mounted")
				}

				// Simulate full app restart before reopening.
				rt2 := setupRT()
				failRead = false
				shouldFailRollbk = false
				if failRollback {
					// If fresh re-clone fails while cache is tainted, OpenRemoteRepo MUST fail and mount nothing.
					failClone = true
					if _, err := rt2.GitService.OpenRemoteRepo(customURL, "main"); err == nil {
						t.Fatal("DBG-F012: tainted cache must not be mounted when fresh clone fails")
					}
					if ws, _ := rt2.currentRemoteState(); ws != nil {
						t.Fatal("expected no workspace mounted after failed recovery clone")
					}
					failClone = false
				}

				opened, err := rt2.GitService.OpenRemoteRepo(customURL, "main")
				if err != nil {
					t.Fatalf("OpenRemoteRepo after restart failed: %v", err)
				}
				diskRev, err := os.ReadFile(filepath.Join(opened.RootPath, "source.txt"))
				if err != nil {
					t.Fatal(err)
				}
				if opened.Grounding.CommitSHA != strings.TrimSpace(string(diskRev)) {
					t.Fatalf("DBG-F012: CommitSHA=%s differs from disk %q", opened.Grounding.CommitSHA, string(diskRev))
				}
				if !failRollback && opened.Grounding.CommitSHA != "1111111" {
					t.Fatalf("expected 1111111 on healthy control, got %s", opened.Grounding.CommitSHA)
				}
			})
		}
	})

	t.Run("IMP-F016_partial_migration_visibility_and_both_retry_paths", func(t *testing.T) {
		for _, retryViaAdopt := range []bool{false, true} {
			t.Run(fmt.Sprintf("retryViaAdopt=%t", retryViaAdopt), func(t *testing.T) {
				tmp := t.TempDir()
				paths := session.NewPaths(tmp)
				rt, err := NewRuntime(paths, testProtector{})
				if err != nil {
					t.Fatal(err)
				}
				defer rt.Shutdown()

				customGit := filepath.Join(tmp, "git.exe")
				_ = os.WriteFile(customGit, []byte("git"), 0o755)
				runner := &mockGitCmdRunner{
					fn: func(_ context.Context, _ string, args []string, _ []string, _ string) (gitremote.CmdResult, error) {
						for i, a := range args {
							switch a {
							case "--version":
								return gitremote.CmdResult{Stdout: "git version 2.47.1\n"}, nil
							case "clone":
								dir := args[len(args)-1]
								_ = os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
								_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644)
								return gitremote.CmdResult{}, nil
							case "rev-parse":
								if i+1 < len(args) && args[i+1] == "--abbrev-ref" {
									return gitremote.CmdResult{Stdout: "main\n"}, nil
								}
								return gitremote.CmdResult{Stdout: "1111111\n"}, nil
							}
						}
						return gitremote.CmdResult{}, nil
					},
				}
				rt.GitManager.SetTestHooks(
					runner,
					func(bin string) (string, error) {
						if bin == "git" {
							return customGit, nil
						}
						return "", errors.New("not found")
					},
					os.Stat,
					func() (string, error) { return tmp, nil },
					func() (string, error) { return `C:\App\CodeMentor.exe`, nil },
				)
				_, err = rt.GitService.SaveGitConfig(session.GitConfig{
					MaxRepoSizeMiB: 100,
					Hosts:          []session.GitHostConfig{{Host: "corp.local", Platform: "custom", AuthMode: "anonymous"}},
				})
				if err != nil {
					t.Fatal(err)
				}

				host, slug, branch := "corp.local", "team/project", "main"
				oldHash := workspace.ComputeRemoteWorkspaceHash(host, slug, branch)
				oldKey := gitremote.ComputeRepoKey(host, slug, branch)
				oldDir := filepath.Join(paths.ReposDir, oldKey)
				_ = os.MkdirAll(oldDir, 0o700)
				oldMetaBytes, _ := json.Marshal(gitremote.CachedRepoMeta{
					RepoKey:       oldKey,
					Host:          host,
					RepoSlug:      slug,
					Branch:        branch,
					CleanURL:      customURL,
					Platform:      "custom",
					GroundingKind: workspace.GroundingGitCustom,
					CommitSHA:     "1111111",
					CachePath:     oldDir,
				})
				if err := os.WriteFile(filepath.Join(paths.ReposDir, oldKey+".meta.json"), oldMetaBytes, 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := rt.ChatService.CreateSession(oldHash, session.ModeReview); err != nil {
					t.Fatal(err)
				}
				if _, err := rt.HandoffStore.Create(handoff.CreateRequest{
					WorkspaceRoot: oldDir,
					WorkspaceHash: oldHash,
					IsRemote:      true,
					Slug:          "audit9-notes",
					Title:         "Audit9 Notes",
					Content:       "legacy body",
				}); err != nil {
					t.Fatal(err)
				}

				unlock := lockMetaFileForTest(t, paths.HandoffRegistryFile)
				defer unlock()

				opened, openErr := rt.GitService.OpenRemoteRepo(customURL, branch)
				if !errors.Is(openErr, ErrPartialLegacyMigration) {
					t.Fatalf("IMP-F016: expected ErrPartialLegacyMigration when handoff_registry is locked, got %v", openErr)
				}
				if opened.WorkspaceHash == "" || opened.LegacyMigrationWarning == nil {
					t.Fatalf("IMP-F016: expected mounted summary with LegacyMigrationWarning, got %+v", opened)
				}
				warn := opened.LegacyMigrationWarning
				if warn.MigratedSessions != 1 || warn.MigratedHandoffs != 0 || warn.RemainingSessions != 0 || warn.RemainingHandoffs != 1 || warn.RetryHint == "" {
					t.Fatalf("IMP-F016: unexpected LegacyMigrationWarning counts/hint: %+v", warn)
				}

				cands, err := rt.GitService.ListLegacyRemoteHistories()
				if err != nil || len(cands) != 1 || cands[0].SessionCount != 0 || cands[0].HandoffCount != 1 {
					t.Fatalf("expected remaining candidate 0/1 in ListLegacyRemoteHistories, got %+v err=%v", cands, err)
				}

				unlock()
				var retrySum workspace.WorkspaceSummary
				var retryErr error
				if retryViaAdopt {
					retrySum, retryErr = rt.GitService.AdoptLegacyRemoteHistory(warn.LegacyHash)
				} else {
					retrySum, retryErr = rt.GitService.OpenRemoteRepo(customURL, branch)
				}
				if retryErr != nil {
					t.Fatalf("retry failed after unlock: %v", retryErr)
				}
				if retrySum.LegacyMigrationWarning != nil || retrySum.HandoffCount != 1 {
					t.Fatalf("expected cleared warning & HandoffCount=1 after retry, got %+v", retrySum)
				}

				newHash := workspace.ComputeRemoteWorkspaceHashForURL(customURL, host, slug, branch)
				newSess, _ := rt.ChatService.ListSessions(newHash)
				newDocs, _ := rt.HandoffStore.ListForTarget("", newHash, true)
				oldSess, _ := rt.ChatService.ListSessions(oldHash)
				oldDocs, _ := rt.HandoffStore.ListForTarget("", oldHash, true)
				if len(newSess) != 1 || len(newDocs) != 1 || len(oldSess) != 0 || len(oldDocs) != 0 {
					t.Fatalf("IMP-F016: expected 1/1 new and 0/0 old after retry, got %d/%d new, %d/%d old", len(newSess), len(newDocs), len(oldSess), len(oldDocs))
				}
			})
		}
	})
}

func TestWindowServiceContentScalePersistence(t *testing.T) {
	appDir := t.TempDir()
	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()

	initial, err := rt.WindowService.GetWindowState()
	if err != nil || initial.ContentScalePct != 100 {
		t.Fatalf("expected default ContentScalePct=100, got %+v err=%v", initial, err)
	}

	cases := []struct {
		in   int
		want int
	}{
		{in: 30, want: 50},
		{in: 250, want: 200},
		{in: 114, want: 110},
		{in: 116, want: 120},
		{in: 0, want: 100},
		{in: 130, want: 130},
	}
	for _, tc := range cases {
		got, err := rt.WindowService.SetContentScale(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("SetContentScale(%d) = (%d, %v), want (%d, nil)", tc.in, got, err, tc.want)
		}
		st, err := rt.WindowService.GetWindowState()
		if err != nil || st.ContentScalePct != tc.want {
			t.Fatalf("GetWindowState after SetContentScale(%d) = %+v err=%v", tc.in, st, err)
		}
	}

	// Re-open runtime on the same appDir to verify config.json round-trip persistence.
	rt2, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt2.Shutdown()
	persisted, err := rt2.WindowService.GetWindowState()
	if err != nil || persisted.ContentScalePct != 130 {
		t.Fatalf("expected persisted ContentScalePct=130 after restart, got %+v err=%v", persisted, err)
	}

	// Verify SavePreferences also synchronizes positive ContentScalePct and ignores 0.
	cfg, err := rt2.ConfigSecretService.GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt2.ConfigSecretService.SavePreferences(UserPreferences{
		Media:                  cfg.Media,
		AutoLoadWorkspaceRules: cfg.AutoLoadWorkspaceRules,
		Window: session.WindowPreferences{
			AlwaysOnTop:     true,
			ContentScalePct: 164,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	afterPref, err := rt2.WindowService.GetWindowState()
	if err != nil || !afterPref.AlwaysOnTop || afterPref.ContentScalePct != 160 {
		t.Fatalf("expected SavePreferences to normalize ContentScalePct=160 and AlwaysOnTop=true, got %+v err=%v", afterPref, err)
	}
}

func TestClampWindowSizeToWorkAreaBoundaries(t *testing.T) {
	// 1. FHD monitor with 48px taskbar: requested 1920x1080 clamps cleanly to 1920x1032.
	w1, h1 := ClampWindowSizeToWorkArea(1920, 1080, application.Rect{Width: 1920, Height: 1032}, 1.0)
	if w1 != 1920 || h1 != 1032 {
		t.Fatalf("FHD taskbar clamp = (%d, %d), want (1920, 1032)", w1, h1)
	}

	// 2. High-DPI logical WorkArea (1920x1080 physical @ 1.5x = 1280x720 DIP): must NOT double-scale!
	w2, h2 := ClampWindowSizeToWorkArea(1920, 1080, application.Rect{Width: 1280, Height: 720}, 1.5)
	if w2 != 1280 || h2 != 720 {
		t.Fatalf("High-DPI logical clamp = (%d, %d), want (1280, 720)", w2, h2)
	}

	// 3. Normal size smaller than WorkArea stays unchanged; sub-minimum clamps up to 420x540.
	w3, h3 := ClampWindowSizeToWorkArea(1440, 900, application.Rect{Width: 2560, Height: 1392}, 1.0)
	if w3 != 1440 || h3 != 900 {
		t.Fatalf("normal control clamp = (%d, %d), want (1440, 900)", w3, h3)
	}
	w4, h4 := ClampWindowSizeToWorkArea(200, 300, application.Rect{Width: 1920, Height: 1032}, 1.0)
	if w4 != session.MinWindowWidth || h4 != session.MinWindowHeight {
		t.Fatalf("min floor clamp = (%d, %d), want (%d, %d)", w4, h4, session.MinWindowWidth, session.MinWindowHeight)
	}

	// 4. Tiny WorkArea narrower/shorter than 420x540 caps to the available WorkArea so bottom controls stay visible.
	w5, h5 := ClampWindowSizeToWorkArea(1920, 1080, application.Rect{Width: 380, Height: 500}, 1.0)
	if w5 != 380 || h5 != 500 {
		t.Fatalf("tiny screen clamp = (%d, %d), want (380, 500)", w5, h5)
	}
}

func TestWindowServiceSavePanelLayoutRoundTripAndLegacyBootstrap(t *testing.T) {
	appDir := t.TempDir()
	paths := session.NewPaths(appDir)
	if err := paths.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	// Seed a legacy v0.8.2 config.json and verify InitialWindowPrefs persists the 1-time migration.
	if err := os.WriteFile(paths.ConfigFile, []byte(`{"window":{"width":420,"height":680,"alwaysOnTop":true,"contentScalePct":120}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	rt, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	initWin := rt.InitialWindowPrefs()
	if initWin.Width != 1920 || initWin.Height != 1080 || initWin.LayoutVersion != session.CurrentWindowLayoutVersion ||
		initWin.RightPanelWidth != 480 || initWin.RightPanelCollapsed || !initWin.AlwaysOnTop || initWin.ContentScalePct != 120 {
		t.Fatalf("unexpected migrated InitialWindowPrefs: %+v", initWin)
	}

	// Clamping low/high widths and preserving <= 0 width while toggling collapsed state.
	stLow, err := rt.WindowService.SavePanelLayout(300, false)
	if err != nil || stLow.RightPanelWidth != session.MinRightPanelWidth || stLow.RightPanelCollapsed {
		t.Fatalf("SavePanelLayout(300, false) = %+v err=%v", stLow, err)
	}
	stHigh, err := rt.WindowService.SavePanelLayout(900, true)
	if err != nil || stHigh.RightPanelWidth != session.MaxRightPanelWidth || !stHigh.RightPanelCollapsed {
		t.Fatalf("SavePanelLayout(900, true) = %+v err=%v", stHigh, err)
	}
	stZero, err := rt.WindowService.SavePanelLayout(0, false)
	if err != nil || stZero.RightPanelWidth != session.MaxRightPanelWidth || stZero.RightPanelCollapsed {
		t.Fatalf("SavePanelLayout(0, false) should preserve existing width 680: %+v err=%v", stZero, err)
	}
	stCustom, err := rt.WindowService.SavePanelLayout(520, true)
	if err != nil || stCustom.RightPanelWidth != 520 || !stCustom.RightPanelCollapsed {
		t.Fatalf("SavePanelLayout(520, true) = %+v err=%v", stCustom, err)
	}
	rt.Shutdown()

	// Fresh runtime restart preserves 520 / collapsed=true as well as migrated AlwaysOnTop/ContentScalePct.
	rt2, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt2.Shutdown()
	st2, err := rt2.WindowService.GetWindowState()
	if err != nil || st2.RightPanelWidth != 520 || !st2.RightPanelCollapsed || !st2.AlwaysOnTop || st2.ContentScalePct != 120 {
		t.Fatalf("reloaded WindowState = %+v err=%v", st2, err)
	}
}

func TestWindowResizeGuardAndFlushPersistence(t *testing.T) {
	if !ShouldPersistWindowResize(false, false, 1440, 900) {
		t.Fatalf("expected normal 1440x900 resize to persist")
	}
	if ShouldPersistWindowResize(true, false, 1440, 900) {
		t.Fatalf("minimised window must NOT persist")
	}
	if ShouldPersistWindowResize(false, true, 1920, 1080) {
		t.Fatalf("maximised window must NOT persist")
	}
	if ShouldPersistWindowResize(false, false, 200, 120) {
		t.Fatalf("sub-minimum transient resize must NOT persist")
	}

	paths := session.NewPaths(t.TempDir())
	rt, err := NewRuntime(paths, testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()

	// Flush valid resize -> persists 1440x900.
	rt.scheduleWindowResizePersist(1440, 900)
	rt.flushPendingWindowResize()
	st, err := rt.WindowService.GetWindowState()
	if err != nil || st.Width != 1440 || st.Height != 900 {
		t.Fatalf("expected flushed geometry 1440x900, got %+v err=%v", st, err)
	}

	// Schedule another resize, then cancel due to minimised/maximised transition -> saved 1440x900 must remain intact.
	rt.scheduleWindowResizePersist(1600, 960)
	rt.cancelPendingWindowResize()
	rt.flushPendingWindowResize()
	stAfterCancel, err := rt.WindowService.GetWindowState()
	if err != nil || stAfterCancel.Width != 1440 || stAfterCancel.Height != 900 {
		t.Fatalf("cancelled resize must preserve 1440x900, got %+v err=%v", stAfterCancel, err)
	}
}
