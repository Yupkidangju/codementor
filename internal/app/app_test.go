package app

import (
	"archive/zip"
	"bytes"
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

	"codementor/internal/handoff"
	"codementor/internal/llm/multimodal"
	"codementor/internal/session"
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
	if err != nil || !wst.AlwaysOnTop || wst.Width != 420 || wst.Height != 680 {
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
