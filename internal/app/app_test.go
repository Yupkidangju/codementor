package app

import (
	"errors"
	"fmt"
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
