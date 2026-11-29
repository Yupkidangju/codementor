package multimodal

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
	"codementor/internal/workspace"
)

type noopProtector struct{}

func (noopProtector) Protect(b []byte) ([]byte, error)   { return append([]byte(nil), b...), nil }
func (noopProtector) Unprotect(b []byte) ([]byte, error) { return append([]byte(nil), b...), nil }

func buildZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBudgetCalculationsAndOverrides(t *testing.T) {
	// Missing API spec -> default 32000 input, 4096 output -> usable = floor(32000*0.80)-4096 = 21504
	missingSpec := session.ModelSpec{Provider: session.ProviderOpenAICompat, ID: "m1", InputTokenLimit: 0}
	b := EvaluateBudget(missingSpec, 17000)
	if !b.IsAPISpecMissing || b.UsableInputBudget != 21504 || !b.IsBudgetWarn || b.IsBudgetBlocked {
		t.Fatalf("unexpected missing-spec budget: %+v", b)
	}

	bBlocked := EvaluateBudget(missingSpec, 21000) // 21000 / 21504 = 0.976 > 0.95
	if !bBlocked.IsBudgetBlocked {
		t.Fatalf("expected IsBudgetBlocked=true, got %+v", bBlocked)
	}

	// Override takes precedence.
	customIn := 100000
	missingSpec.Override = &session.ModelUserOverride{InputTokenLimit: &customIn}
	bOverride := EvaluateBudget(missingSpec, 17000)
	if bOverride.IsAPISpecMissing || bOverride.EffectiveInputLimit != 100000 || bOverride.IsBudgetWarn {
		t.Fatalf("unexpected override budget: %+v", bOverride)
	}
}

func TestDocxXlsxExtractionAndZipBombDefense(t *testing.T) {
	docxBytes := buildZipBytes(t, map[string][]byte{
		"word/document.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Architecture Note</w:t></w:r></w:p>
    <w:p><w:r><w:t>Keep read-only boundary strict.</w:t></w:r></w:p>
    <w:tbl>
      <w:tr><w:tc><w:p><w:r><w:t>Module</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Role</w:t></w:r></w:p></w:tc></w:tr>
      <w:tr><w:tc><w:p><w:r><w:t>secret</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>DPAPI</w:t></w:r></w:p></w:tc></w:tr>
    </w:tbl>
  </w:body>
</w:document>`),
	})

	md, err := ExtractDocx(docxBytes)
	if err != nil {
		t.Fatalf("ExtractDocx: %v", err)
	}
	if !strings.Contains(md, "# Architecture Note") || !strings.Contains(md, "| secret | DPAPI |") {
		t.Fatalf("unexpected docx markdown:\n%s", md)
	}

	// Build XLSX with 2005 rows to verify 2000-row truncation.
	var sheetXML strings.Builder
	sheetXML.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for r := 1; r <= 2005; r++ {
		fmt.Fprintf(&sheetXML, `<row r="%d"><c r="A%d" t="s"><v>0</v></c><c r="C%d"><v>%d</v></c></row>`, r, r, r, r*10)
	}
	sheetXML.WriteString(`</sheetData></worksheet>`)

	xlsxBytes := buildZipBytes(t, map[string][]byte{
		"xl/sharedStrings.xml":         []byte(`<sst><si><t>Metric</t></si></sst>`),
		"xl/workbook.xml":              []byte(`<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Summary" sheetId="1" r:id="rId1"/></sheets></workbook>`),
		"xl/_rels/workbook.xml.rels": []byte(`<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`),
		"xl/worksheets/sheet1.xml":     []byte(sheetXML.String()),
	})

	csvOut, err := ExtractXlsx(xlsxBytes)
	if err != nil {
		t.Fatalf("ExtractXlsx: %v", err)
	}
	if !strings.Contains(csvOut, "## Sheet: Summary") || !strings.Contains(csvOut, "Metric,,10") || !strings.Contains(csvOut, "[truncated after 2000 rows]") {
		t.Fatalf("unexpected xlsx output:\n%s", csvOut[:min(len(csvOut), 400)])
	}

	// Zip-bomb: 52 MiB of zeros inside word/document.xml compresses tiny in ZIP.
	bombPayload := bytes.Repeat([]byte("A"), 52*1024*1024)
	bombZip := buildZipBytes(t, map[string][]byte{
		"word/document.xml": bombPayload,
	})
	if _, err := ExtractDocx(bombZip); !errors.Is(err, ErrArchiveLimit) {
		t.Fatalf("expected ErrArchiveLimit for decompressed zip bomb, got %v", err)
	}

	// Entry-count zip bomb (>500 entries).
	many := make(map[string][]byte, 505)
	for i := 0; i < 505; i++ {
		many[fmt.Sprintf("f_%03d.xml", i)] = []byte("x")
	}
	if _, err := ExtractDocx(buildZipBytes(t, many)); !errors.Is(err, ErrArchiveLimit) {
		t.Fatalf("expected ErrArchiveLimit for >500 entries, got %v", err)
	}
}

func TestGeminiFilesResumableUploadPollingAndDelete(t *testing.T) {
	var pollCount atomic.Int32
	var deleted atomic.Bool
	var srvURL string

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "AIzaTestMediaKey123456" {
			t.Fatalf("missing x-goog-api-key header on %s %s", r.Method, r.URL.Path)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			if r.Header.Get("X-Goog-Upload-Protocol") != "resumable" || r.Header.Get("X-Goog-Upload-Command") != "start" {
				t.Fatalf("unexpected start headers: %+v", r.Header)
			}
			w.Header().Set("X-Goog-Upload-URL", srvURL+"/upload/session/up_1")
			w.WriteHeader(http.StatusOK)

		case r.Method == http.MethodPost && r.URL.Path == "/upload/session/up_1":
			if r.Header.Get("X-Goog-Upload-Command") != "upload, finalize" {
				t.Fatalf("unexpected finalize command: %q", r.Header.Get("X-Goog-Upload-Command"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"file":{"name":"files/vid_99","uri":"https://generativelanguage.googleapis.com/v1beta/files/vid_99","mimeType":"video/mp4","state":"PROCESSING"}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/files/vid_99":
			n := pollCount.Add(1)
			state := "PROCESSING"
			if n >= 2 {
				state = "ACTIVE"
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"name":"files/vid_99","uri":"https://generativelanguage.googleapis.com/v1beta/files/vid_99","mimeType":"video/mp4","state":"%s"}`, state)

		case r.Method == http.MethodDelete && r.URL.Path == "/v1beta/files/vid_99":
			deleted.Store(true)
			w.WriteHeader(http.StatusOK)

		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), noopProtector{})
	if _, err := vault.SetKey(session.ProviderGemini, []byte("AIzaTestMediaKey123456"), srv.URL); err != nil {
		t.Fatal(err)
	}

	fc := NewGeminiFilesClient(srv.Client())
	fc.PollSchedule = []time.Duration{5 * time.Millisecond}
	fc.MaxPollWait = 5 * time.Second

	var states []session.RemoteFileState
	ref, err := fc.UploadAndAwaitActive(
		context.Background(),
		srv.URL,
		vault,
		"clips/demo.mp4",
		"video/mp4",
		[]byte("mp4bytes"),
		func(relPath, remoteName string, st session.RemoteFileState, pct int, msg string) {
			states = append(states, st)
		},
	)
	if err != nil {
		t.Fatalf("UploadAndAwaitActive: %v", err)
	}
	if ref.RemoteName != "files/vid_99" || ref.State != session.RemoteStateActive || pollCount.Load() < 2 {
		t.Fatalf("unexpected RemoteFileRef: %+v polls=%d", ref, pollCount.Load())
	}
	if len(states) == 0 || states[len(states)-1] != session.RemoteStateActive {
		t.Fatalf("expected final emitted state ACTIVE, got %+v", states)
	}

	if err := fc.DeleteFile(context.Background(), srv.URL, vault, ref.RemoteName); err != nil {
		t.Fatalf("DeleteFile: %v", err)
	}
	if !deleted.Load() {
		t.Fatal("expected DELETE endpoint to be called")
	}

	// Verify non-Gemini provider blocks audio/video.
	wsDir := t.TempDir()
	mp4Stub := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypmp42\x00\x00\x00\x00")...)
	if err := os.WriteFile(filepath.Join(wsDir, "demo.mp4"), mp4Stub, 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	_, err = PrepareAttachments(context.Background(), PrepareRequest{
		Workspace:  ws,
		Provider:   session.ProviderAnthropic,
		Model:      session.ModelSpec{Provider: session.ProviderAnthropic, ID: "m", SupportsVision: true, SupportsPDF: true},
		MediaPrefs: session.DefaultConfig().Media,
		RelPaths:   []string{"demo.mp4"},
	})
	if !errors.Is(err, ErrProviderUnsupportedMedia) {
		t.Fatalf("expected ErrProviderUnsupportedMedia for video on non-Gemini, got %v", err)
	}
}

func TestGeminiUploadRejectsInsecureFollowUpURLAndStripsCrossOriginKey(t *testing.T) {
	var httpUploadHits atomic.Int32
	plainHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpUploadHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer plainHTTP.Close()

	var crossKeySeen string
	crossTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crossKeySeen = r.Header.Get("x-goog-api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"file":{"name":"files/cross_1","uri":"https://generativelanguage.googleapis.com/v1beta/files/cross_1","mimeType":"video/mp4","state":"ACTIVE"}}`))
	}))
	defer crossTLS.Close()

	var targetUploadURL string
	startSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files" {
			w.Header().Set("X-Goog-Upload-URL", targetUploadURL)
			w.WriteHeader(http.StatusOK)
			return
		}
		t.Fatalf("unexpected startSrv request: %s %s", r.Method, r.URL.Path)
	}))
	defer startSrv.Close()

	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), noopProtector{})
	_, _ = vault.SetKey(session.ProviderGemini, []byte("AIzaTestMediaKey123456"), startSrv.URL)

	client := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: llm.CheckSafeRedirect,
	}
	fc := NewGeminiFilesClient(client)
	fc.PollSchedule = []time.Duration{5 * time.Millisecond}

	// Case 1: Server supplies plain HTTP upload URL -> rejected before key decryption or HTTP transmission.
	targetUploadURL = plainHTTP.URL + "/upload/leak"
	_, err := fc.UploadAndAwaitActive(context.Background(), startSrv.URL, vault, "clip.mp4", "video/mp4", []byte("mp4bytes"), nil)
	if !errors.Is(err, llm.ErrInsecureTransfer) {
		t.Fatalf("expected ErrInsecureTransfer for plain HTTP X-Goog-Upload-URL, got %v", err)
	}
	if httpUploadHits.Load() != 0 {
		t.Fatalf("expected 0 requests to plain HTTP upload URL, got %d", httpUploadHits.Load())
	}

	// Case 2: Cross-origin HTTPS upload URL -> succeeds while omitting x-goog-api-key.
	targetUploadURL = crossTLS.URL + "/upload/xhost"
	ref, err := fc.UploadAndAwaitActive(context.Background(), startSrv.URL, vault, "clip.mp4", "video/mp4", []byte("mp4bytes"), nil)
	if err != nil || ref.RemoteName != "files/cross_1" {
		t.Fatalf("expected cross-origin HTTPS upload to succeed, got ref=%+v err=%v", ref, err)
	}
	if crossKeySeen != "" {
		t.Fatalf("expected x-goog-api-key stripped for cross-origin X-Goog-Upload-URL, got %q", crossKeySeen)
	}
}

func TestPrepareAttachmentsReturnsPartialRemoteRefsOnLaterFailure(t *testing.T) {
	var srvURL string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			w.Header().Set("X-Goog-Upload-URL", srvURL+"/upload/session/p1")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/upload/session/p1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"file":{"name":"files/partial_1","uri":"https://generativelanguage.googleapis.com/v1beta/files/partial_1","mimeType":"video/mp4","state":"ACTIVE"}}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), noopProtector{})
	_, _ = vault.SetKey(session.ProviderGemini, []byte("AIzaPartialKey123456"), srv.URL)

	wsDir := t.TempDir()
	mp4Stub := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypmp42\x00\x00\x00\x00")...)
	_ = os.WriteFile(filepath.Join(wsDir, "first.mp4"), mp4Stub, 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "bad.png"), []byte("not-a-real-png"), 0o644)

	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	res, err := PrepareAttachments(context.Background(), PrepareRequest{
		Workspace:   ws,
		Provider:    session.ProviderGemini,
		BaseURL:     srv.URL,
		Model:       session.ModelSpec{Provider: session.ProviderGemini, ID: "m-gem", SupportsVision: true, SupportsVideo: true},
		MediaPrefs:  session.DefaultConfig().Media,
		Vault:       vault,
		FilesClient: NewGeminiFilesClient(srv.Client()),
		RelPaths:    []string{"first.mp4", "bad.png"},
	})
	if err == nil {
		t.Fatal("expected error on bad.png after uploading first.mp4")
	}
	if len(res.NewRemoteRefs) != 1 || res.NewRemoteRefs[0].RemoteName != "files/partial_1" {
		t.Fatalf("expected partial NewRemoteRefs preserved on failure, got %+v", res.NewRemoteRefs)
	}
}

func TestUploadCancelAndFailureDuringProcessingPreservesRemoteRef(t *testing.T) {
	var srvURL string
	pollErrMode := atomic.Bool{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			w.Header().Set("X-Goog-Upload-URL", srvURL+"/upload/session/proc1")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/upload/session/proc1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"file":{"name":"files/proc_1","uri":"https://generativelanguage.googleapis.com/v1beta/files/proc_1","mimeType":"video/mp4","state":"PROCESSING"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/files/proc_1":
			if pollErrMode.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`server error`))
				return
			}
			_, _ = w.Write([]byte(`{"name":"files/proc_1","uri":"https://generativelanguage.googleapis.com/v1beta/files/proc_1","mimeType":"video/mp4","state":"ACTIVE"}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), noopProtector{})
	_, _ = vault.SetKey(session.ProviderGemini, []byte("AIzaProcCancelKey12345"), srv.URL)

	wsDir := t.TempDir()
	mp4Stub := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypmp42\x00\x00\x00\x00")...)
	_ = os.WriteFile(filepath.Join(wsDir, "proc.mp4"), mp4Stub, 0o644)
	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	// 1. Cancel immediately when PROCESSING state and remoteName arrive -> NewRemoteRefs retains files/proc_1, Parts omits PartFileURI.
	ctx, cancel := context.WithCancel(context.Background())
	fc := NewGeminiFilesClient(srv.Client())
	fc.PollSchedule = []time.Duration{50 * time.Millisecond}
	res, err := PrepareAttachments(ctx, PrepareRequest{
		Workspace:   ws,
		Provider:    session.ProviderGemini,
		BaseURL:     srv.URL,
		Model:       session.ModelSpec{Provider: session.ProviderGemini, ID: "m-gem", SupportsVideo: true},
		MediaPrefs:  session.DefaultConfig().Media,
		Vault:       vault,
		FilesClient: fc,
		RelPaths:    []string{"proc.mp4"},
		OnMediaStatus: func(_, name string, st session.RemoteFileState, _ int, _ string) {
			if st == session.RemoteStateProcessing && name != "" {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if len(res.NewRemoteRefs) != 1 || res.NewRemoteRefs[0].RemoteName != "files/proc_1" || res.NewRemoteRefs[0].State != session.RemoteStateProcessing {
		t.Fatalf("expected tracked PROCESSING remote ref on cancel, got %+v", res.NewRemoteRefs)
	}
	if len(res.Parts) != 0 {
		t.Fatalf("non-ACTIVE file must not be added to model parts, got %+v", res.Parts)
	}

	// 2. Poll failure after file.name issuance preserves RemoteStateFailed ref for cleanup.
	pollErrMode.Store(true)
	fcFail := NewGeminiFilesClient(srv.Client())
	fcFail.PollSchedule = []time.Duration{5 * time.Millisecond}
	ref, err := fcFail.UploadAndAwaitActive(context.Background(), srv.URL, vault, "proc.mp4", "video/mp4", []byte("mp4bytes"), nil)
	if err == nil || ref.RemoteName != "files/proc_1" || ref.State != session.RemoteStateFailed {
		t.Fatalf("expected failed tracked ref on poll error, got ref=%+v err=%v", ref, err)
	}
}

func TestEstimateAttachmentsMatchesPreparedTokensWithoutUploads(t *testing.T) {
	wsDir := t.TempDir()
	shortBytes := []byte("Hello\n")
	longLinesBytes := []byte(strings.Repeat("value=1\n", 1700))
	docxBytes := buildZipBytes(t, map[string][]byte{
		"word/document.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` +
			strings.Repeat("Compressed meeting note entry approved by reviewers. ", 180) +
			`</w:t></w:r></w:p></w:body></w:document>`),
	})
	mp4Bytes := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypmp42\x00\x00\x00\x00")...)

	_ = os.WriteFile(filepath.Join(wsDir, "short.txt"), shortBytes, 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "notes.txt"), longLinesBytes, 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "minutes.docx"), docxBytes, 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "clip.mp4"), mp4Bytes, 0o644)

	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	spec := session.ModelSpec{
		Provider:         session.ProviderGemini,
		ID:               "est-m",
		InputTokenLimit:  32000,
		OutputTokenLimit: 4096,
		SupportsVideo:    true,
	}
	prefs := session.DefaultConfig().Media

	for _, name := range []string{"short.txt", "notes.txt", "minutes.docx"} {
		estRes, err := EstimateAttachments(PrepareRequest{
			Workspace:  ws,
			Provider:   session.ProviderOpenAICompat,
			Model:      spec,
			MediaPrefs: prefs,
			RelPaths:   []string{name},
		})
		if err != nil {
			t.Fatalf("EstimateAttachments(%s): %v", name, err)
		}
		prepRes, err := PrepareAttachments(context.Background(), PrepareRequest{
			Workspace:  ws,
			Provider:   session.ProviderOpenAICompat,
			Model:      spec,
			MediaPrefs: prefs,
			RelPaths:   []string{name},
		})
		if err != nil {
			t.Fatalf("PrepareAttachments(%s): %v", name, err)
		}
		if estRes.EstimatedTokens != prepRes.EstimatedTokens {
			t.Fatalf("prepared token mismatch for %s: est=%d prep=%d", name, estRes.EstimatedTokens, prepRes.EstimatedTokens)
		}
	}

	// Video GeminiFilesAPI estimation must succeed with nil FilesClient (0 network uploads).
	vidEst, err := EstimateAttachments(PrepareRequest{
		Workspace:   ws,
		Provider:    session.ProviderGemini,
		Model:       spec,
		MediaPrefs:  prefs,
		FilesClient: nil,
		RelPaths:    []string{"clip.mp4"},
	})
	if err != nil || vidEst.EstimatedTokens <= 0 || len(vidEst.Attachments) != 1 || vidEst.Attachments[0].Transport != session.TransportGeminiFilesAPI {
		t.Fatalf("unexpected video estimation: %+v err=%v", vidEst, err)
	}
}

func TestUploadTrackedPersistsBeforeStatusNotificationAndPropagatesError(t *testing.T) {
	var srvURL string
	var pollCount atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			w.Header().Set("X-Goog-Upload-URL", srvURL+"/upload/session/tr1")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/upload/session/tr1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"file":{"name":"files/tr_1","uri":"https://example.invalid/tr_1","mimeType":"video/mp4","state":"PROCESSING"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1beta/files/tr_1":
			n := pollCount.Add(1)
			st := "PROCESSING"
			if n >= 2 {
				st = "ACTIVE"
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"name":"files/tr_1","uri":"https://example.invalid/tr_1","mimeType":"video/mp4","state":"%s"}`, st)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), noopProtector{})
	_, _ = vault.SetKey(session.ProviderGemini, []byte("AIzaTrackedKey123456"), srv.URL)

	fc := NewGeminiFilesClient(srv.Client())
	fc.PollSchedule = []time.Duration{5 * time.Millisecond}

	var events []string
	var persistedStates []session.RemoteFileState
	ref, err := fc.UploadAndAwaitActiveTracked(
		context.Background(),
		srv.URL,
		vault,
		"demo.mp4",
		"video/mp4",
		[]byte("mp4bytes"),
		func(_, name string, st session.RemoteFileState, _ int, _ string) {
			if st == session.RemoteStateProcessing && len(persistedStates) == 0 {
				t.Errorf("OnMediaStatus(PROCESSING) fired BEFORE OnRefUpdate persisted %s", name)
			}
			events = append(events, fmt.Sprintf("status:%s", st))
		},
		func(r session.RemoteFileRef) error {
			persistedStates = append(persistedStates, r.State)
			events = append(events, fmt.Sprintf("persist:%s", r.State))
			return nil
		},
	)
	if err != nil || ref.State != session.RemoteStateActive {
		t.Fatalf("expected ACTIVE completion, got ref=%+v err=%v", ref, err)
	}
	if len(persistedStates) != 2 || persistedStates[0] != session.RemoteStateProcessing || persistedStates[1] != session.RemoteStateActive {
		t.Fatalf("expected persist sequence [processing, active], got %+v (events=%+v)", persistedStates, events)
	}

	// Persistence error must propagate wrapped in ErrRemoteRefPersist and abort before polling.
	persistBoom := errors.New("disk read-only")
	_, err = fc.UploadAndAwaitActiveTracked(
		context.Background(),
		srv.URL,
		vault,
		"demo.mp4",
		"video/mp4",
		[]byte("mp4bytes"),
		nil,
		func(r session.RemoteFileRef) error {
			return persistBoom
		},
	)
	if !errors.Is(err, ErrRemoteRefPersist) || !errors.Is(err, persistBoom) {
		t.Fatalf("expected ErrRemoteRefPersist wrapping disk error, got %v", err)
	}
}

func makeWavePCM(sampleVal byte, sampleBytes int) []byte {
	var b bytes.Buffer
	totalLen := uint32(36 + sampleBytes)
	b.WriteString("RIFF")
	b.Write([]byte{byte(totalLen), byte(totalLen >> 8), byte(totalLen >> 16), byte(totalLen >> 24)})
	b.WriteString("WAVEfmt ")
	b.Write([]byte{16, 0, 0, 0, 1, 0, 1, 0})
	b.Write([]byte{0x40, 0x1F, 0, 0, 0x80, 0x3E, 0, 0, 2, 0, 16, 0})
	b.WriteString("data")
	dLen := uint32(sampleBytes)
	b.Write([]byte{byte(dLen), byte(dLen >> 8), byte(dLen >> 16), byte(dLen >> 24)})
	b.Write(bytes.Repeat([]byte{sampleVal}, sampleBytes))
	return b.Bytes()
}

func TestRemoteFileRefContentHashReuseEditedLegacyAndExpired(t *testing.T) {
	var srvURL string
	var uploadSeq atomic.Int32
	var deletedNames []string
	var uploadedBodies [][]byte

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload/v1beta/files":
			w.Header().Set("X-Goog-Upload-URL", srvURL+"/upload/session/item")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/upload/session/item":
			var bodyBuf bytes.Buffer
			_, _ = bodyBuf.ReadFrom(r.Body)
			uploadedBodies = append(uploadedBodies, bodyBuf.Bytes())
			id := uploadSeq.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"file":{"name":"files/wav_%d","uri":"https://example.invalid/wav_%d","mimeType":"audio/wav","state":"ACTIVE"}}`, id, id)
		case r.Method == http.MethodDelete:
			deletedNames = append(deletedNames, strings.TrimPrefix(r.URL.Path, "/v1beta/"))
			w.WriteHeader(http.StatusOK)
		default:
			t.Fatalf("unexpected HTTP %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	wsDir := t.TempDir()
	wavPath := filepath.Join(wsDir, "recording.wav")
	wavV1 := makeWavePCM(0x01, 1600)
	wavV2 := makeWavePCM(0x02, 1600) // Identical byte length (1644B), distinct content!
	if err := os.WriteFile(wavPath, wavV1, 0o600); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	vault := secret.NewVault(filepath.Join(t.TempDir(), "vault.bin"), noopProtector{})
	_, _ = vault.SetKey(session.ProviderGemini, []byte("AIzaHashReuseKey123456"), srv.URL)
	fc := NewGeminiFilesClient(srv.Client())

	baseReq := PrepareRequest{
		Workspace:   ws,
		Provider:    session.ProviderGemini,
		BaseURL:     srv.URL,
		Model:       session.ModelSpec{Provider: session.ProviderGemini, ID: "gem-aud", SupportsAudio: true},
		MediaPrefs:  session.DefaultConfig().Media,
		Vault:       vault,
		FilesClient: fc,
		RelPaths:    []string{"recording.wav"},
	}

	// 1. Initial upload records ContentSHA256.
	res1, err := PrepareAttachments(context.Background(), baseReq)
	if err != nil || len(res1.NewRemoteRefs) != 1 || res1.NewRemoteRefs[0].ContentSHA256 == "" {
		t.Fatalf("initial upload failed or missing ContentSHA256: res=%+v err=%v", res1, err)
	}

	// 2. Re-attach unchanged file -> reuses URI (uploads == 1).
	baseReq.ExistingRemoteRefs = res1.NewRemoteRefs
	res2, err := PrepareAttachments(context.Background(), baseReq)
	if err != nil || len(res2.Parts) != 1 || res2.Parts[0].FileURI != res1.Parts[0].FileURI || uploadSeq.Load() != 1 {
		t.Fatalf("unchanged re-attach should reuse URI without re-upload: res=%+v uploads=%d err=%v", res2, uploadSeq.Load(), err)
	}

	// 3. Overwrite with same-length modified WAV & rescan -> MUST re-upload (uploads == 2) with new URI and bytes.
	if err := os.WriteFile(wavPath, wavV2, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ws.Rescan(); err != nil {
		t.Fatal(err)
	}
	res3, err := PrepareAttachments(context.Background(), baseReq)
	if err != nil || uploadSeq.Load() != 2 || res3.Parts[0].FileURI == res1.Parts[0].FileURI {
		t.Fatalf("same-length edited media must re-upload: uploads=%d uri1=%s uri3=%s err=%v",
			uploadSeq.Load(), res1.Parts[0].FileURI, res3.Parts[0].FileURI, err)
	}
	if !bytes.Equal(uploadedBodies[0], wavV1) || !bytes.Equal(uploadedBodies[1], wavV2) {
		t.Fatal("uploaded bytes do not match before/after WAV contents")
	}

	// 4. Legacy ref without ContentSHA256 must safely re-upload (no blind reuse).
	legacyReq := baseReq
	legacyReq.ExistingRemoteRefs = []session.RemoteFileRef{{
		LocalRelPath: "recording.wav",
		RemoteName:   "files/legacy_no_hash",
		FileURI:      "https://example.invalid/legacy_no_hash",
		MimeType:     "audio/wav",
		State:        session.RemoteStateActive,
		ExpiresAt:    time.Now().Add(time.Hour).Format(time.RFC3339),
	}}
	resLegacy, err := PrepareAttachments(context.Background(), legacyReq)
	if err != nil || uploadSeq.Load() != 3 || resLegacy.Parts[0].FileURI == "https://example.invalid/legacy_no_hash" {
		t.Fatalf("legacy hash-less ref must re-upload safely: uploads=%d res=%+v err=%v", uploadSeq.Load(), resLegacy, err)
	}

	// 5. Expired ref even with matching ContentSHA256 must re-upload.
	expiredRef := res3.NewRemoteRefs[0]
	expiredRef.ExpiresAt = time.Now().Add(-time.Minute).Format(time.RFC3339)
	expReq := baseReq
	expReq.ExistingRemoteRefs = []session.RemoteFileRef{expiredRef}
	resExpired, err := PrepareAttachments(context.Background(), expReq)
	if err != nil || uploadSeq.Load() != 4 || resExpired.Parts[0].FileURI == res3.Parts[0].FileURI {
		t.Fatalf("expired ref must re-upload: uploads=%d res=%+v err=%v", uploadSeq.Load(), resExpired, err)
	}

	// 6. Both old and new remote files remain deletable via DeleteFile.
	if err := fc.DeleteFile(context.Background(), srv.URL, vault, res1.NewRemoteRefs[0].RemoteName); err != nil {
		t.Fatalf("delete previous remote ref: %v", err)
	}
	if err := fc.DeleteFile(context.Background(), srv.URL, vault, res3.NewRemoteRefs[0].RemoteName); err != nil {
		t.Fatalf("delete revised remote ref: %v", err)
	}
	if len(deletedNames) != 2 || deletedNames[0] != res1.NewRemoteRefs[0].RemoteName || deletedNames[1] != res3.NewRemoteRefs[0].RemoteName {
		t.Fatalf("expected both old and new remote files deleted, got %+v", deletedNames)
	}
}

func TestExtractXlsxRejectsExcessiveColumnRefAndCapsWidth(t *testing.T) {
	makeXlsx := func(sheetXML string) []byte {
		return buildZipBytes(t, map[string][]byte{
			"[Content_Types].xml": []byte(`<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>`),
			"xl/workbook.xml": []byte(`<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`),
			"xl/_rels/workbook.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`),
			"xl/worksheets/sheet1.xml": []byte(sheetXML),
		})
	}

	// 1. Malicious 5-letter column reference must fail with ErrArchiveLimit instead of OOM slice expansion (SEC-F005).
	hugeColXlsx := makeXlsx(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="ZZZZZ1" t="inlineStr"><is><t>boom</t></is></c></row></sheetData></worksheet>`)
	if _, err := ExtractXlsx(hugeColXlsx); !errors.Is(err, ErrArchiveLimit) {
		t.Fatalf("expected ErrArchiveLimit for r=ZZZZZ1, got %v", err)
	}

	// 2. Column XFE1 (16,385 > Excel XFD 16,384) must also fail with ErrArchiveLimit.
	overMaxXlsx := makeXlsx(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="XFE1" t="inlineStr"><is><t>over</t></is></c></row></sheetData></worksheet>`)
	if _, err := ExtractXlsx(overMaxXlsx); !errors.Is(err, ErrArchiveLimit) {
		t.Fatalf("expected ErrArchiveLimit for r=XFE1, got %v", err)
	}

	// 3. Valid Excel column KN1 (col 299 >= MaxXlsxColsPerRow 256) caps width and emits truncation notice.
	wideXlsx := makeXlsx(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>head</t></is></c><c r="KN1" t="inlineStr"><is><t>wide</t></is></c></row></sheetData></worksheet>`)
	out, err := ExtractXlsx(wideXlsx)
	if err != nil {
		t.Fatalf("unexpected error for valid wide column KN1: %v", err)
	}
	if !strings.Contains(out, "head") || strings.Contains(out, "wide") || !strings.Contains(out, "# [truncated after 256 columns]") {
		t.Fatalf("expected width cap and truncation marker in output, got:\n%s", out)
	}
}
