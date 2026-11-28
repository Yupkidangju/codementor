package advisor

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codementor/internal/handoff"
	"codementor/internal/llm"
	"codementor/internal/llm/multimodal"
	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/workspace"
)

type testProtector struct{}

func (testProtector) Protect(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func (testProtector) Unprotect(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }

type scriptedProvider struct {
	calls int
	fn    func(ctx context.Context, callIdx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error)
}

func (s *scriptedProvider) StreamChat(ctx context.Context, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
	s.calls++
	return s.fn(ctx, s.calls, req, cb)
}

func TestAdvisorToolLoopAndMediaPrivacy(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "auth.go"), []byte("package main\nfunc Auth() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "clip.mp4"), append([]byte{0, 0, 0, 12}, []byte("ftypmp42\x00\x00\x00\x00")...), 0o644)

	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	prov := &scriptedProvider{
		fn: func(ctx context.Context, idx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
			switch idx {
			case 1:
				return llm.ChatResponse{
					ToolCalls: []llm.ToolCall{{ID: "c1", Name: "list_dir", ArgsJSON: `{"path":""}`}},
				}, nil
			case 2:
				// Verify list_dir flagged media without exposing binary bytes.
				lastTool := req.Messages[len(req.Messages)-1].ToolResult
				if lastTool == nil || !strings.Contains(lastTool.Content, "MEDIA/DOC: attach explicitly") {
					t.Fatalf("expected media explicit-attach notice, got %+v", lastTool)
				}
				return llm.ChatResponse{
					ToolCalls: []llm.ToolCall{{ID: "c2", Name: "read_file", ArgsJSON: `{"path":"auth.go","start_line":1,"end_line":10}`}},
				}, nil
			default:
				if cb.OnDelta != nil {
					cb.OnDelta("Observed auth.go:2")
				}
				return llm.ChatResponse{Text: "Observed auth.go:2", FinishReason: "STOP"}, nil
			}
		},
	}

	var toolReads []session.ToolReadRecord
	res, err := ExecuteTurn(context.Background(), TurnRequest{
		Workspace:  ws,
		Provider:   prov,
		ProviderID: session.ProviderGemini,
		Model:      session.ModelSpec{Provider: session.ProviderGemini, ID: "dyn-m", InputTokenLimit: 100000, SupportsTools: true},
		Mode:       session.ModeReview,
		UserPrompt: "Review auth",
	}, TurnCallbacks{
		OnToolRead: func(rec session.ToolReadRecord) { toolReads = append(toolReads, rec) },
	})
	if err != nil {
		t.Fatalf("ExecuteTurn: %v", err)
	}
	if res.AssistantText != "Observed auth.go:2" || len(toolReads) != 2 || toolReads[1].LineRange != "L1-L2" {
		t.Fatalf("unexpected TurnResult: %+v toolReads=%+v", res, toolReads)
	}
}

func TestAdvisorToolCapAndCancelAndNativeOfficeFallback(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644)

	// Create valid minimal docx archive.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	_, _ = w.Write([]byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Fallback Docx Body</w:t></w:r></w:p></w:body></w:document>`))
	_ = zw.Close()
	_ = os.WriteFile(filepath.Join(dir, "spec.docx"), buf.Bytes(), 0o644)

	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	// 1. Test 8-tool-call cap: provider keeps requesting tool calls until Tools becomes empty.
	loopProv := &scriptedProvider{
		fn: func(ctx context.Context, idx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
			if len(req.Tools) == 0 {
				return llm.ChatResponse{Text: "Capped ok", FinishReason: "STOP"}, nil
			}
			return llm.ChatResponse{
				ToolCalls: []llm.ToolCall{{ID: fmt.Sprintf("c%d", idx), Name: "read_file", ArgsJSON: `{"path":"main.go"}`}},
			}, nil
		},
	}
	res, err := ExecuteTurn(context.Background(), TurnRequest{
		Workspace:  ws,
		Provider:   loopProv,
		ProviderID: session.ProviderGemini,
		Model:      session.ModelSpec{Provider: session.ProviderGemini, ID: "dyn-m", InputTokenLimit: 100000, SupportsTools: true},
		Mode:       session.ModeReview,
		UserPrompt: "Loop test",
	}, TurnCallbacks{})
	if err != nil {
		t.Fatalf("ExecuteTurn loop cap: %v", err)
	}
	if len(res.ToolReads) != MaxToolCallsPerTurn || loopProv.calls != MaxToolCallsPerTurn+1 {
		t.Fatalf("expected exactly %d tool calls and 1 final turn, got reads=%d calls=%d", MaxToolCallsPerTurn, len(res.ToolReads), loopProv.calls)
	}

	// 2. Test Gemini Native OOXML HTTP 400 -> Pure-Go automatic fallback.
	fallbackProv := &scriptedProvider{
		fn: func(ctx context.Context, idx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
			if idx == 1 {
				// Expect binary inline on first attempt.
				if req.Messages[0].Parts[0].Kind != llm.PartInlineBinary {
					t.Fatalf("expected PartInlineBinary on first attempt, got %v", req.Messages[0].Parts[0].Kind)
				}
				return llm.ChatResponse{}, fmt.Errorf("%w: unsupported mime", llm.ErrUnsupportedMIME)
			}
			// Expect Pure-Go extracted text on automatic retry!
			pt := req.Messages[0].Parts[0]
			if pt.Kind != llm.PartText || !strings.Contains(pt.Text, "Fallback Docx Body") {
				t.Fatalf("expected Pure-Go extracted text on fallback, got %+v", pt)
			}
			return llm.ChatResponse{Text: "Docx reviewed via fallback", FinishReason: "STOP"}, nil
		},
	}
	prefs := session.DefaultConfig().Media
	prefs.EnableGeminiNativeOffice = true
	fbRes, err := ExecuteTurn(context.Background(), TurnRequest{
		Workspace:   ws,
		Provider:    fallbackProv,
		ProviderID:  session.ProviderGemini,
		Model:       session.ModelSpec{Provider: session.ProviderGemini, ID: "dyn-m", InputTokenLimit: 100000, SupportsTools: true},
		MediaPrefs:  prefs,
		Mode:        session.ModeEvaluate,
		UserPrompt:  "Review docx",
		AttachPaths: []string{"spec.docx"},
	}, TurnCallbacks{})
	if err != nil {
		t.Fatalf("ExecuteTurn fallback: %v", err)
	}
	if fbRes.AssistantText != "Docx reviewed via fallback" || len(fbRes.Attachments) != 1 || fbRes.Attachments[0].Transport != session.TransportOfficeExtractedText {
		t.Fatalf("unexpected fallback result: %+v", fbRes)
	}

	// 3. Test context cancellation.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = ExecuteTurn(ctx, TurnRequest{
		Workspace: ws,
		Provider:  loopProv,
		Model:     session.ModelSpec{ID: "dyn-m", InputTokenLimit: 100000},
	}, TurnCallbacks{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestPrefixPinningAutoHandoffAndAdaptiveReasoning(t *testing.T) {
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "app.go"), []byte("package app\n"), 0o644)
	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	hs := handoff.NewStore(filepath.Join(t.TempDir(), "handoff_registry.json"))

	// 1. Adaptive reasoning: level -> HTTP 400 -> budget -> success, plus create_handoff_doc.
	var seenSysPrompts []string
	prov := &scriptedProvider{
		fn: func(ctx context.Context, idx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
			seenSysPrompts = append(seenSysPrompts, req.SystemPrompt)
			switch idx {
			case 1:
				if req.ReasoningParamMode != "" {
					t.Fatalf("expected initial empty paramMode, got %q", req.ReasoningParamMode)
				}
				return llm.ChatResponse{}, fmt.Errorf("%w: thinkingLevel invalid", llm.ErrUnsupportedReasoningParam)
			case 2:
				if req.ReasoningParamMode != "budget" {
					t.Fatalf("expected fallback to budget, got %q", req.ReasoningParamMode)
				}
				return llm.ChatResponse{
					ToolCalls: []llm.ToolCall{{
						ID:       "tc1",
						Name:     "create_handoff_doc",
						ArgsJSON: `{"slug":"auto-plan","title":"Auto Plan","content":"# Plan\n- Check app.go"}`,
					}},
				}, nil
			default:
				if cb.OnThoughtDelta != nil {
					cb.OnThoughtDelta("Saved handoff first")
				}
				if cb.OnDelta != nil {
					cb.OnDelta("Handoff document saved.")
				}
				return llm.ChatResponse{
					Text:         "Handoff document saved.",
					ThoughtText:  "Saved handoff first",
					FinishReason: "STOP",
					Usage:        session.TokenUsage{InputTokens: 5000, CachedReadTokens: 4000, OutputTokens: 30, ThoughtTokens: 120, ContextTokens: 5000},
				}, nil
			}
		},
	}

	var acts []session.HandoffActionRecord
	res, err := ExecuteTurn(context.Background(), TurnRequest{
		Workspace:       ws,
		HandoffStore:    hs,
		Provider:        prov,
		ProviderID:      session.ProviderGemini,
		Model:           session.ModelSpec{Provider: session.ProviderGemini, ID: "dyn-25", InputTokenLimit: 100000, SupportsTools: true},
		ReasoningLevel:  session.ReasoningHigh,
		IncludeThoughts: true,
		UserPrompt:      "Save handoff doc",
	}, TurnCallbacks{
		OnHandoffAction: func(a session.HandoffActionRecord) { acts = append(acts, a) },
	})
	if err != nil {
		t.Fatalf("ExecuteTurn auto-handoff: %v", err)
	}
	if res.LearnedReasoningParamMode != "budget" || len(acts) != 1 || acts[0].Action != "created" || res.ThoughtText != "Saved handoff first" {
		t.Fatalf("unexpected res=%+v acts=%+v", res, acts)
	}

	// Verify file actually exists in _codementor_handoff and is owned by hs.
	docs, err := hs.List(wsDir, ws.WorkspaceHash())
	if err != nil || len(docs) != 1 || docs[0].DocID != acts[0].DocID {
		t.Fatalf("expected 1 owned handoff doc, got %+v err=%v", docs, err)
	}

	// 2. Prefix Pinning: add new file in workspace, pass PinnedProjectMap from turn 1 -> SystemPrompt stays byte-identical!
	_ = os.WriteFile(filepath.Join(wsDir, "extra.go"), []byte("package extra\n"), 0o644)
	_ = ws.Rescan()
	seenSysPrompts = nil
	prov2 := &scriptedProvider{
		fn: func(ctx context.Context, idx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
			seenSysPrompts = append(seenSysPrompts, req.SystemPrompt)
			return llm.ChatResponse{Text: "ok", FinishReason: "STOP"}, nil
		},
	}
	_, err = ExecuteTurn(context.Background(), TurnRequest{
		Workspace:            ws,
		HandoffStore:         hs,
		Provider:             prov2,
		Model:                session.ModelSpec{ID: "dyn-25", InputTokenLimit: 100000},
		PinnedProjectMap:     res.PinnedProjectMap,
		PinnedProjectMapToks: res.PinnedProjectMapToks,
		UserPrompt:           "Followup",
	}, TurnCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(seenSysPrompts[0], "extra.go") {
		t.Fatalf("expected pinned prefix NOT to mutate with extra.go for cache stability")
	}
}

func TestHandoffAuthorizationGateAndBudgetNoDoubleCount(t *testing.T) {
	// 1. PromptRequestsHandoffWrite positive and negative cases.
	for _, pos := range []string{
		"이 분석을 handoff 문서로 만들어줘",
		"Please create a hand-off doc for this review",
		"인계문서 작성해서 저장해줘",
	} {
		if !PromptRequestsHandoffWrite(pos) {
			t.Fatalf("expected PromptRequestsHandoffWrite(%q)=true", pos)
		}
	}
	for _, neg := range []string{
		"",
		"auth.go 코드 리뷰 부탁해",
		"handoff 만들지 말고 핵심만 설명해",
		"don't save handoff yet, just inspect main.go",
		"handoff 파일 위치가 어디야?",
	} {
		if PromptRequestsHandoffWrite(neg) {
			t.Fatalf("expected PromptRequestsHandoffWrite(%q)=false", neg)
		}
	}

	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "app.go"), []byte("package app\n"), 0o644)
	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	hs := handoff.NewStore(filepath.Join(t.TempDir(), "handoff_registry.json"))

	// 2. Unauthorized turn omits handoff tools AND rejects spoofed create_handoff_doc calls.
	var sawHandoffToolDef bool
	var blockedToolResult string
	unauthProv := &scriptedProvider{
		fn: func(ctx context.Context, idx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
			if idx == 1 {
				for _, td := range req.Tools {
					if td.Name == "create_handoff_doc" || td.Name == "update_handoff_doc" {
						sawHandoffToolDef = true
					}
				}
				return llm.ChatResponse{
					ToolCalls: []llm.ToolCall{{
						ID:       "evil_1",
						Name:     "create_handoff_doc",
						ArgsJSON: `{"slug":"unauth-drop","title":"Injected","content":"pwned"}`,
					}},
				}, nil
			}
			last := req.Messages[len(req.Messages)-1].ToolResult
			if last != nil {
				blockedToolResult = last.Content
			}
			return llm.ChatResponse{Text: "Stopped.", FinishReason: "STOP"}, nil
		},
	}

	_, err = ExecuteTurn(context.Background(), TurnRequest{
		Workspace:    ws,
		HandoffStore: hs,
		Provider:     unauthProv,
		ProviderID:   session.ProviderGemini,
		Model:        session.ModelSpec{Provider: session.ProviderGemini, ID: "dyn-g", InputTokenLimit: 100000, SupportsTools: true},
		UserPrompt:   "Please review app.go only",
	}, TurnCallbacks{})
	if err != nil {
		t.Fatalf("ExecuteTurn unauthorized: %v", err)
	}
	if sawHandoffToolDef {
		t.Fatal("create_handoff_doc / update_handoff_doc must NOT be advertised on non-handoff turns")
	}
	if !strings.Contains(blockedToolResult, "ERR_HANDOFF_WRITE_NOT_AUTHORIZED") {
		t.Fatalf("expected ERR_HANDOFF_WRITE_NOT_AUTHORIZED on hallucinated call, got %q", blockedToolResult)
	}
	if docs, err := hs.List(wsDir, ws.WorkspaceHash()); err != nil || len(docs) != 0 {
		t.Fatalf("expected 0 handoff docs written on unauthorized turn, got %+v err=%v", docs, err)
	}

	// 3. IMP-F001: Inflated PinnedProjectMapToks must NOT be double-counted alongside sysPrompt.
	noDoubleProv := &scriptedProvider{
		fn: func(ctx context.Context, idx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
			return llm.ChatResponse{Text: "ok", FinishReason: "STOP"}, nil
		},
	}
	res, err := ExecuteTurn(context.Background(), TurnRequest{
		Workspace:            ws,
		HandoffStore:         hs,
		Provider:             noDoubleProv,
		ProviderID:           session.ProviderGemini,
		Model:                session.ModelSpec{Provider: session.ProviderGemini, ID: "tight-m", InputTokenLimit: 10000, OutputTokenLimit: 4096},
		PinnedProjectMap:     "tiny map",
		PinnedProjectMapToks: 50000, // Would exceed budget if added alongside sysPrompt!
		UserPrompt:           "hi",
	}, TurnCallbacks{})
	if err != nil || res.AssistantText != "ok" {
		t.Fatalf("expected single-counted sysPrompt budget check to pass, got res=%+v err=%v", res, err)
	}
}

func TestPartialAssistantAndRemoteRefsPreservedOnCancelOrError(t *testing.T) {
	wsDir := t.TempDir()
	mp4Stub := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypmp42\x00\x00\x00\x00")...)
	_ = os.WriteFile(filepath.Join(wsDir, "clip.mp4"), mp4Stub, 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "spoof.png"), []byte("not-png"), 0o644)

	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	// 1. Mid-stream cancellation preserves partial AssistantText and ThoughtText.
	ctx, cancel := context.WithCancel(context.Background())
	cancelProv := &scriptedProvider{
		fn: func(c context.Context, idx int, req llm.ChatRequest, cb llm.StreamCallbacks) (llm.ChatResponse, error) {
			cb.OnThoughtDelta("thought1 ")
			cb.OnDelta("partial answer")
			cancel()
			return llm.ChatResponse{}, c.Err()
		},
	}
	res, err := ExecuteTurn(ctx, TurnRequest{
		Workspace:  ws,
		Provider:   cancelProv,
		Model:      session.ModelSpec{ID: "dyn-m", InputTokenLimit: 100000},
		UserPrompt: "Explain",
	}, TurnCallbacks{})
	if !errors.Is(err, context.Canceled) || res.AssistantText != "partial answer" || res.ThoughtText != "thought1 " {
		t.Fatalf("expected partial text/thought on cancel, got res=%+v err=%v", res, err)
	}

	// 2. Partial upload in PrepareAttachments triggers OnRemoteRefsCreated and retains NewRemoteRefs on error.
	var srvURL string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			w.Header().Set("X-Goog-Upload-URL", srvURL+"/upload/session/up1")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/upload/session/up1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"file":{"name":"files/up1","uri":"https://generativelanguage.googleapis.com/v1beta/files/up1","mimeType":"video/mp4","state":"ACTIVE"}}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), testProtector{})
	_, _ = vault.SetKey(session.ProviderGemini, []byte("AIzaAdvisorPartial12345"), srv.URL)

	var callbackRefs []session.RemoteFileRef
	failRes, err := ExecuteTurn(context.Background(), TurnRequest{
		Workspace:   ws,
		Provider:    cancelProv,
		ProviderID:  session.ProviderGemini,
		BaseURL:     srv.URL,
		Model:       session.ModelSpec{Provider: session.ProviderGemini, ID: "dyn-v", InputTokenLimit: 100000, SupportsVision: true, SupportsVideo: true},
		MediaPrefs:  session.DefaultConfig().Media,
		Vault:       vault,
		FilesClient: multimodal.NewGeminiFilesClient(srv.Client()),
		UserPrompt:  "Check files",
		AttachPaths: []string{"clip.mp4", "spoof.png"},
	}, TurnCallbacks{
		OnRemoteRefsCreated: func(refs []session.RemoteFileRef) { callbackRefs = append(callbackRefs, refs...) },
	})
	if err == nil {
		t.Fatal("expected PrepareAttachments error on spoof.png")
	}
	if len(callbackRefs) != 1 || len(failRes.NewRemoteRefs) != 1 || failRes.NewRemoteRefs[0].RemoteName != "files/up1" {
		t.Fatalf("expected 1 preserved remote ref on error, callback=%+v res=%+v", callbackRefs, failRes.NewRemoteRefs)
	}
}
