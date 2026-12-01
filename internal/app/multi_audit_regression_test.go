package app

import (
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

	"codementor/internal/llm"
	"codementor/internal/llm/multimodal"
	"codementor/internal/session"
)

func TestCleanupRemoteFilesConcurrentSendAndDeleteRaceSafety(t *testing.T) {
	deleteStarted := make(chan struct{})
	releaseDelete := make(chan struct{})
	var callNum atomic.Int32

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete:
			if callNum.Add(1) == 1 {
				close(deleteStarted)
				<-releaseDelete
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case strings.Contains(r.URL.Path, "streamGenerateContent"):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"concurrent answer\"}]}}],\"usageMetadata\":{\"promptTokenCount\":30,\"candidatesTokenCount\":12,\"totalTokenCount\":42}}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "app.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.StreamClient = srv.Client()
	rt.FilesClient = multimodal.NewGeminiFilesClient(srv.Client())

	if _, err := rt.ConfigSecretService.SetProviderAPIKey(session.ProviderGemini, "AIzaRaceTestKey123456", srv.URL); err != nil {
		t.Fatal(err)
	}
	if err := rt.ConfigStore.SaveModelCache(session.ModelCache{
		session.ProviderGemini: {
			FetchedAt: time.Now().Format(time.RFC3339),
			Models:    []session.ModelSpec{{Provider: session.ProviderGemini, ID: "gem-race", DisplayName: "Gem Race", InputTokenLimit: 64000, SupportsTools: true}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ConfigSecretService.SaveActiveModel(session.ProviderGemini, "gem-race", session.ReasoningDefault, nil); err != nil {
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
	sess.RemoteFiles = []session.RemoteFileRef{{
		LocalRelPath: "big.pdf",
		RemoteName:   "files/race01",
		State:        session.RemoteStateActive,
	}}
	if err := rt.SessionStore.Save(sess); err != nil {
		t.Fatal(err)
	}

	doneCh := make(chan ChatDoneEvent, 2)
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		if name == EventChatDone {
			if ev, ok := payload.(ChatDoneEvent); ok {
				doneCh <- ev
			}
		}
	}
	rt.appMu.Unlock()

	type cleanRes struct {
		n   int
		err error
	}
	cleanCh := make(chan cleanRes, 1)
	go func() {
		n, cerr := rt.ChatService.CleanupRemoteFiles(sess.SessionID)
		cleanCh <- cleanRes{n: n, err: cerr}
	}()

	<-deleteStarted

	// Concurrent SendMessage completes while CleanupRemoteFiles is still in flight over HTTP.
	if _, err := rt.ChatService.SendMessage(SendMessageRequest{
		SessionID: sess.SessionID,
		Mode:      session.ModeReview,
		Prompt:    "Concurrent question",
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-doneCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for concurrent SendMessage completion")
	}

	close(releaseDelete)
	cr := <-cleanCh
	if cr.err != nil || cr.n != 1 {
		t.Fatalf("CleanupRemoteFiles failed: n=%d err=%v", cr.n, cr.err)
	}

	reloaded, err := rt.SessionStore.Load(sum.WorkspaceHash, sess.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Messages) != 2 || reloaded.Messages[1].Content != "concurrent answer" {
		t.Fatalf("FIN-F001: concurrent SendMessage messages lost after CleanupRemoteFiles: %+v", reloaded.Messages)
	}
	if reloaded.SessionUsage.TotalTokens != 42 {
		t.Fatalf("FIN-F001: concurrent SessionUsage lost: %+v", reloaded.SessionUsage)
	}
	if len(reloaded.RemoteFiles) != 1 || reloaded.RemoteFiles[0].State != session.RemoteStateDeleted {
		t.Fatalf("FIN-F001: expected remote file marked deleted without losing messages, got %+v", reloaded.RemoteFiles)
	}

	// Case 2: Concurrent DeleteSession while CleanupRemoteFiles finishes must NOT resurrect the deleted session file.
	sess2, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
	if err != nil {
		t.Fatal(err)
	}
	sess2.RemoteFiles = []session.RemoteFileRef{{
		LocalRelPath: "big2.pdf",
		RemoteName:   "files/race02",
		State:        session.RemoteStateActive,
	}}
	if err := rt.SessionStore.Save(sess2); err != nil {
		t.Fatal(err)
	}
	if err := rt.ChatService.DeleteSession(sum.WorkspaceHash, sess2.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ChatService.CleanupRemoteFiles(sess2.SessionID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist after deleted session cleanup, got %v", err)
	}
	if _, err := rt.SessionStore.Load(sum.WorkspaceHash, sess2.SessionID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("FIN-F001: deleted session must stay deleted, got %v", err)
	}
}

func TestFinishReasonPersistenceIncompleteHandoffAnthropicPreflightAndSlugUniqueness(t *testing.T) {
	var scenario atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case strings.Contains(r.URL.Path, "streamGenerateContent"):
			if scenario.Load() == 1 {
				// Empty blocked safety response
				_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"SAFETY\"}]}\n\n")
				return
			}
			// Truncated MAX_TOKENS partial response
			_, _ = fmt.Fprint(w, "data: {\"candidates\":[{\"finishReason\":\"MAX_TOKENS\",\"content\":{\"parts\":[{\"text\":\"Partial truncated answer\"}]}}]}\n\n")
		case strings.Contains(r.URL.Path, "/v1/messages"):
			body, _ := io.ReadAll(r.Body)
			_ = body
			_, _ = fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Anthropic partial\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"},\"usage\":{\"output_tokens\":10}}\n\ndata: {\"type\":\"message_stop\"}\n\n")
		case strings.Contains(r.URL.Path, "/chat/completions"):
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"finish_reason\":\"length\",\"delta\":{\"content\":\"OpenAI partial\"}}]}\n\ndata: [DONE]\n\n")
		}
	}))
	defer srv.Close()

	appDir := t.TempDir()
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	rt, err := NewRuntime(session.NewPaths(appDir), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown()
	rt.StreamClient = srv.Client()

	for _, prov := range []session.ProviderID{session.ProviderGemini, session.ProviderAnthropic, session.ProviderOpenAICompat} {
		if _, err := rt.ConfigSecretService.SetProviderAPIKey(prov, "sk-test-1234567890abcdef", srv.URL); err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.ConfigStore.SaveModelCache(session.ModelCache{
		session.ProviderGemini:    {FetchedAt: time.Now().Format(time.RFC3339), Models: []session.ModelSpec{{Provider: session.ProviderGemini, ID: "gem-cap", InputTokenLimit: 64000, OutputTokenLimit: 4096}}},
		session.ProviderAnthropic: {FetchedAt: time.Now().Format(time.RFC3339), Models: []session.ModelSpec{{Provider: session.ProviderAnthropic, ID: "ant-tight", InputTokenLimit: 64000, OutputTokenLimit: 1024, SupportsReasoning: true}}},
		session.ProviderOpenAICompat: {FetchedAt: time.Now().Format(time.RFC3339), Models: []session.ModelSpec{{Provider: session.ProviderOpenAICompat, ID: "oai-cap", InputTokenLimit: 64000, OutputTokenLimit: 4096}}},
	}); err != nil {
		t.Fatal(err)
	}
	sum, err := rt.WorkspaceService.OpenWorkspace(wsDir)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var doneEvents []ChatDoneEvent
	doneCh := make(chan ChatDoneEvent, 8)
	rt.appMu.Lock()
	rt.onEmit = func(name string, payload any) {
		if name == EventChatDone {
			if ev, ok := payload.(ChatDoneEvent); ok {
				mu.Lock()
				doneEvents = append(doneEvents, ev)
				mu.Unlock()
				doneCh <- ev
			}
		}
	}
	rt.appMu.Unlock()

	runTurn := func(prov session.ProviderID, modelID string, prompt string) ChatDoneEvent {
		t.Helper()
		sess, err := rt.ChatService.CreateSession(sum.WorkspaceHash, session.ModeReview)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rt.ChatService.SendMessage(SendMessageRequest{
			SessionID:  sess.SessionID,
			Mode:       session.ModeReview,
			ProviderID: prov,
			ModelID:    modelID,
			Prompt:     prompt,
		}); err != nil {
			t.Fatalf("SendMessage(%s/%s): %v", prov, modelID, err)
		}
		select {
		case ev := <-doneCh:
			reloaded, err := rt.SessionStore.Load(sum.WorkspaceHash, sess.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			_ = reloaded
			return ev
		case <-time.After(5 * time.Second):
			t.Fatalf("timeout waiting for ChatDoneEvent (%s/%s)", prov, modelID)
			return ChatDoneEvent{}
		}
	}

	// FIN-F004 across all 3 providers (capped/truncated + blocked SAFETY).
	evGemCap := runTurn(session.ProviderGemini, "gem-cap", "Test gem truncated")
	if evGemCap.Status != "truncated" || evGemCap.FinishReason != "MAX_TOKENS" || evGemCap.HandoffEligible {
		t.Fatalf("FIN-F004 gemini MAX_TOKENS event mismatch: %+v", evGemCap)
	}
	scenario.Store(1)
	evGemBlock := runTurn(session.ProviderGemini, "gem-cap", "Test gem blocked")
	if evGemBlock.Status != "blocked" || evGemBlock.FinishReason != "SAFETY" || evGemBlock.HandoffEligible {
		t.Fatalf("FIN-F004 gemini SAFETY event mismatch: %+v", evGemBlock)
	}
	evAntCap := runTurn(session.ProviderAnthropic, "ant-tight", "Test ant truncated")
	if evAntCap.Status != "truncated" || evAntCap.FinishReason != "max_tokens" || evAntCap.HandoffEligible {
		t.Fatalf("FIN-F004 anthropic max_tokens event mismatch: %+v", evAntCap)
	}
	evOaiCap := runTurn(session.ProviderOpenAICompat, "oai-cap", "Test oai truncated")
	if evOaiCap.Status != "truncated" || evOaiCap.FinishReason != "length" || evOaiCap.HandoffEligible {
		t.Fatalf("FIN-F004 openai length event mismatch: %+v", evOaiCap)
	}

	// Verify DraftHandoffFromSession injects incomplete warning banner + SuggestUniqueSlug increments suffix (FIN-F018).
	reloadedGem, err := rt.SessionStore.Load(sum.WorkspaceHash, evGemCap.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	lastMsg := reloadedGem.Messages[len(reloadedGem.Messages)-1]
	if lastMsg.Status != "truncated" || lastMsg.FinishReason != "MAX_TOKENS" {
		t.Fatalf("FIN-F004 persisted ChatMessage mismatch: %+v", lastMsg)
	}
	draft1, err := rt.HandoffService.DraftHandoffFromSession(evGemCap.SessionID, evGemCap.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(draft1.Content, "미완료 응답 기반 초안") || !strings.Contains(draft1.Content, "MAX_TOKENS") {
		t.Fatalf("FIN-F004 expected incomplete warning in HandoffDraft, got:\n%s", draft1.Content)
	}
	if draft1.Slug != "session-handoff" {
		t.Fatalf("FIN-F018 expected initial slug 'session-handoff', got %q", draft1.Slug)
	}
	if _, err := rt.HandoffService.CreateHandoffDoc(CreateHandoffRequest{Slug: draft1.Slug, Title: draft1.Title, Content: draft1.Content}); err != nil {
		t.Fatalf("CreateHandoffDoc #1: %v", err)
	}
	draft2, err := rt.HandoffService.DraftHandoffFromSession(evGemCap.SessionID, evGemCap.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	if draft2.Slug != "session-handoff-2" {
		t.Fatalf("FIN-F018 expected second slug 'session-handoff-2', got %q", draft2.Slug)
	}
	if _, err := rt.HandoffService.CreateHandoffDoc(CreateHandoffRequest{Slug: draft2.Slug, Title: draft2.Title, Content: draft2.Content}); err != nil {
		t.Fatalf("CreateHandoffDoc #2: %v", err)
	}
	draft3, err := rt.HandoffService.DraftHandoffFromSession(evGemCap.SessionID, evGemCap.MessageID)
	if err != nil || draft3.Slug != "session-handoff-3" {
		t.Fatalf("FIN-F018 expected third slug 'session-handoff-3', got %q err=%v", draft3.Slug, err)
	}

	// FIN-F008: SendMessage synchronous preflight rejects Anthropic OutputTokenLimit < 1280 when thinking is active.
	_, err = rt.ChatService.SendMessage(SendMessageRequest{
		SessionID:      evAntCap.SessionID,
		Mode:           session.ModeReview,
		ProviderID:     session.ProviderAnthropic,
		ModelID:        "ant-tight",
		ReasoningLevel: session.ReasoningHigh,
		Prompt:         "Should be blocked preflight",
	})
	if !errors.Is(err, llm.ErrThinkingExceedsOutputLimit) {
		t.Fatalf("FIN-F008 expected ErrThinkingExceedsOutputLimit on preflight, got %v", err)
	}
	_ = json.Marshal
}
