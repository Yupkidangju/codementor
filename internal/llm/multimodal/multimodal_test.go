package multimodal

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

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

func TestExtractPptxSlideOrderNotesTablesAndZipBomb(t *testing.T) {
	// Put slide10 before slide2 inside ZIP entry map to ensure numeric ascending sort.
	pptxBytes := buildZipBytes(t, map[string][]byte{
		"ppt/presentation.xml": []byte(`<?xml version="1.0"?><p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"/>`),
		"ppt/slides/slide10.xml": []byte(`<?xml version="1.0"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Conclusion Tenth Slide</a:t></a:r></a:p></p:txBody></p:sp><a:tbl><a:tr><a:tc><a:txBody><a:p><a:r><a:t>Metric</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:p><a:r><a:t>Score</a:t></a:r></a:p></a:txBody></a:tc></a:tr><a:tr><a:tc><a:txBody><a:p><a:r><a:t>Latency</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:p><a:r><a:t>12ms</a:t></a:r></a:p></a:txBody></a:tc></a:tr></a:tbl></p:spTree></p:cSld></p:sld>`),
		"ppt/slides/slide2.xml": []byte(`<?xml version="1.0"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Architecture Second Slide</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`),
		"ppt/slides/_rels/slide2.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesSlide" Target="../notesSlides/notesSlide99.xml"/></Relationships>`),
		"ppt/notesSlides/notesSlide99.xml": []byte(`<?xml version="1.0"?><p:notes xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:p><a:r><a:t>Speaker reminder for second slide</a:t></a:r></a:p></p:notes>`),
	})

	out, err := ExtractPptx(pptxBytes)
	if err != nil {
		t.Fatalf("ExtractPptx: %v", err)
	}
	s1 := strings.Index(out, "\n## Slide 1\n")
	s2 := strings.Index(out, "\n## Slide 2\n")
	if s1 < 0 || s2 <= s1 {
		t.Fatalf("expected display slide numbers (Slide 1 -> Slide 2), got:\n%s", out)
	}
	idx2 := strings.Index(out[s1:], "Architecture Second Slide")
	idx10 := strings.Index(out[s1:], "Conclusion Tenth Slide")
	if idx2 < 0 || idx10 < 0 || idx2 >= idx10 || s1+idx2 >= s2 || s1+idx10 <= s2 {
		t.Fatalf("expected numeric fallback order slide2 before slide10, got:\n%s", out)
	}
	if !strings.Contains(out, "Speaker reminder for second slide") || !strings.Contains(out, "| Latency | 12ms |") {
		t.Fatalf("expected notes and table extracted, got:\n%s", out)
	}

	// Spoofed ZIP without slides must fail.
	spoofZip := buildZipBytes(t, map[string][]byte{"readme.txt": []byte("not a pptx")})
	if _, err := ExtractPptx(spoofZip); !errors.Is(err, ErrInvalidOOXML) {
		t.Fatalf("expected ErrInvalidOOXML for spoofed pptx, got %v", err)
	}

	// Decompressed zip bomb check.
	bombZip := buildZipBytes(t, map[string][]byte{
		"ppt/slides/slide1.xml": bytes.Repeat([]byte("A"), 52*1024*1024),
	})
	if _, err := ExtractPptx(bombZip); !errors.Is(err, ErrArchiveLimit) {
		t.Fatalf("expected ErrArchiveLimit for pptx zip bomb, got %v", err)
	}
}

func TestExtractPptxPresentationOrderAndNotesBinding(t *testing.T) {
	makeDeck := func(sldIdListXML string) []byte {
		return buildZipBytes(t, map[string][]byte{
			"_rels/.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/></Relationships>`),
			"ppt/presentation.xml": []byte(`<?xml version="1.0"?><p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` + sldIdListXML + `</p:presentation>`),
			"ppt/_rels/presentation.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
				`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>` +
				`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide2.xml"/>` +
				`<Relationship Id="rIdExt" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="https://evil.example/slide.xml" TargetMode="External"/>` +
				`<Relationship Id="rIdTrav" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="../../etc/passwd.xml"/>` +
				`</Relationships>`),
			"ppt/slides/slide1.xml": []byte(`<?xml version="1.0"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>First topic: BUILD</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`),
			"ppt/slides/slide2.xml": []byte(`<?xml version="1.0"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Second topic: RELEASE</a:t></a:r></a:p></p:txBody></p:sp><a:tbl><a:tr><a:tc><a:txBody><a:p><a:r><a:t>Gate</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:p><a:r><a:t>Status</a:t></a:r></a:p></a:txBody></a:tc></a:tr><a:tr><a:tc><a:txBody><a:p><a:r><a:t>Signoff</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:p><a:r><a:t>Green</a:t></a:r></a:p></a:txBody></a:tc></a:tr></a:tbl></p:spTree></p:cSld></p:sld>`),
			"ppt/slides/_rels/slide1.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesSlide" Target="../notesSlides/notesSlide1.xml"/></Relationships>`),
			"ppt/slides/_rels/slide2.xml.rels": []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout" Target="../slideLayouts/slideLayout1.xml"/></Relationships>`),
			"ppt/notesSlides/notesSlide1.xml": []byte(`<?xml version="1.0"?><p:notes xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:p><a:r><a:t>BUILD note stays with BUILD slide</a:t></a:r></a:p></p:notes>`),
		})
	}

	normalOut, err := ExtractPptx(makeDeck(`<p:sldIdLst><p:sldId id="256" r:id="rId1"/><p:sldId id="257" r:id="rId2"/></p:sldIdLst>`))
	if err != nil {
		t.Fatalf("ExtractPptx(normal): %v", err)
	}
	if strings.Index(normalOut, "First topic: BUILD") >= strings.Index(normalOut, "Second topic: RELEASE") {
		t.Fatalf("normal PPTX expected BUILD before RELEASE, got:\n%s", normalOut)
	}

	reorderedOut, err := ExtractPptx(makeDeck(`<p:sldIdLst><p:sldId id="257" r:id="rId2"/><p:sldId id="256" r:id="rId1"/><p:sldId id="258" r:id="rIdExt"/><p:sldId id="259" r:id="rIdTrav"/></p:sldIdLst>`))
	if err != nil {
		t.Fatalf("ExtractPptx(reordered): %v", err)
	}
	s1 := strings.Index(reorderedOut, "\n## Slide 1\n")
	s2 := strings.Index(reorderedOut, "\n## Slide 2\n")
	if s1 < 0 || s2 <= s1 {
		t.Fatalf("reordered PPTX missing Slide 1/2 headings, got:\n%s", reorderedOut)
	}
	bodyPart := reorderedOut[s1:]
	relIdx := strings.Index(bodyPart, "Second topic: RELEASE")
	tblIdx := strings.Index(bodyPart, "| Signoff | Green |")
	bldIdx := strings.Index(bodyPart, "First topic: BUILD")
	noteIdx := strings.Index(bodyPart, "BUILD note stays with BUILD slide")
	s2Rel := s2 - s1
	if relIdx <= 0 || tblIdx <= relIdx || s2Rel <= tblIdx || bldIdx <= s2Rel || noteIdx <= bldIdx {
		t.Fatalf("reordered PPTX did not bind Slide 1=RELEASE+table then Slide 2=BUILD+note, got:\n%s", reorderedOut)
	}
}

func TestExtractHwpxSectionsNestedTableAndSpoofDefense(t *testing.T) {
	hwpxBytes := buildZipBytes(t, map[string][]byte{
		"mimetype": []byte("application/hwp+zip"),
		"Contents/section0.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<hs:sec xmlns:hs="http://www.hancom.co.kr/hwpml/2011/section" xmlns:hp="http://www.hancom.co.kr/hwpml/2011/paragraph">
  <hp:p><hp:run><hp:t>한글 보고서 첫 단락</hp:t></hp:run></hp:p>
  <hp:p><hp:run><hp:tbl>
    <hp:tr>
      <hp:tc><hp:subList><hp:p><hp:run><hp:t>항목</hp:t></hp:run></hp:p></hp:subList></hp:tc>
      <hp:tc><hp:subList><hp:p><hp:run><hp:t>세부</hp:t></hp:run></hp:p></hp:subList></hp:tc>
    </hp:tr>
    <hp:tr>
      <hp:tc><hp:subList><hp:p><hp:run><hp:t>보안</hp:t></hp:run></hp:p></hp:subList></hp:tc>
      <hp:tc><hp:subList><hp:p><hp:run><hp:tbl>
        <hp:tr><hp:tc><hp:subList><hp:p><hp:run><hp:t>내부키</hp:t></hp:run></hp:p></hp:subList></hp:tc><hp:tc><hp:subList><hp:p><hp:run><hp:t>DPAPI</hp:t></hp:run></hp:p></hp:subList></hp:tc></hp:tr>
      </hp:tbl></hp:run></hp:p></hp:subList></hp:tc>
    </hp:tr>
  </hp:tbl></hp:run></hp:p>
</hs:sec>`),
		"Contents/section2.xml": []byte(`<?xml version="1.0"?><hs:sec xmlns:hp="http://www.hancom.co.kr/hwpml/2011/paragraph"><hp:p><hp:run><hp:t>두번째 섹션</hp:t></hp:run></hp:p></hs:sec>`),
		"Contents/section10.xml": []byte(`<?xml version="1.0"?><hs:sec xmlns:hp="http://www.hancom.co.kr/hwpml/2011/paragraph"><hp:p><hp:run><hp:t>열번째 섹션</hp:t></hp:run></hp:p></hs:sec>`),
	})

	out, err := ExtractHwpx(hwpxBytes)
	if err != nil {
		t.Fatalf("ExtractHwpx: %v", err)
	}
	if !strings.Contains(out, "한글 보고서 첫 단락") || !strings.Contains(out, "| 보안 | 내부키 \\| DPAPI |") {
		t.Fatalf("unexpected HWPX nested table markdown:\n%s", out)
	}
	idx2 := strings.Index(out, "## Section 2")
	idx10 := strings.Index(out, "## Section 10")
	if idx2 < 0 || idx10 < 0 || idx2 >= idx10 {
		t.Fatalf("expected Section 2 before Section 10, got:\n%s", out)
	}

	// Spoofed mimetype rejected.
	spoofHwpx := buildZipBytes(t, map[string][]byte{
		"mimetype":              []byte("application/zip"),
		"Contents/section0.xml": []byte(`<hs:sec/>`),
	})
	if _, err := ExtractHwpx(spoofHwpx); !errors.Is(err, ErrInvalidOOXML) {
		t.Fatalf("expected ErrInvalidOOXML for spoofed mimetype, got %v", err)
	}

	// Zip-Bomb rejected.
	bombHwpx := buildZipBytes(t, map[string][]byte{
		"mimetype":              []byte("application/hwp+zip"),
		"Contents/section0.xml": bytes.Repeat([]byte("H"), 52*1024*1024),
	})
	if _, err := ExtractHwpx(bombHwpx); !errors.Is(err, ErrArchiveLimit) {
		t.Fatalf("expected ErrArchiveLimit for hwpx zip bomb, got %v", err)
	}
}

func TestExtractIpynbCellsStripBinaryAndSizeCap(t *testing.T) {
	pngBase64 := strings.Repeat("iVBORw0KGgoAAAANSUhEUgAAAAEAAAAB", 20)
	ipynbJSON := fmt.Sprintf(`{
  "cells": [
    {"cell_type": "markdown", "source": ["# 분석 노트북\n", "설명 문단"]},
    {"cell_type": "code", "source": ["import pandas as pd\n", "print('rows=42')"], "outputs": [
      {"output_type": "stream", "name": "stdout", "text": ["rows=42\n"]},
      {"output_type": "display_data", "data": {
        "image/png": "%s",
        "image/jpeg": "/9j/4AAQSkZJRg==",
        "text/html": "<table><tr><td>giant html</td></tr></table>",
        "text/plain": ["<Figure size 640x480 with 1 Axes>"]
      }},
      {"output_type": "error", "ename": "ValueError", "evalue": "bad column", "traceback": ["\u001b[31mTraceback line 1\u001b[0m"]}
    ]}
  ],
  "metadata": {"kernelspec": {"language": "python"}}
}`, pngBase64)

	out, err := ExtractIpynb([]byte(ipynbJSON))
	if err != nil {
		t.Fatalf("ExtractIpynb: %v", err)
	}
	if !strings.Contains(out, "# 분석 노트북") || !strings.Contains(out, "```python") || !strings.Contains(out, "rows=42") || !strings.Contains(out, "ValueError: bad column") {
		t.Fatalf("unexpected ipynb extracted text:\n%s", out)
	}
	if strings.Contains(out, "iVBORw0KGgo") || strings.Contains(out, "/9j/4AAQ") || strings.Contains(out, "<table><tr><td>giant html") {
		t.Fatalf("expected binary image/html outputs stripped completely, got:\n%s", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("expected ANSI escape sequences stripped from traceback, got:\n%s", out)
	}

	// Missing cells array fails.
	if _, err := ExtractIpynb([]byte(`{"metadata":{}}`)); !errors.Is(err, ErrInvalidOOXML) {
		t.Fatalf("expected ErrInvalidOOXML when cells array missing, got %v", err)
	}
}

func TestCapExtractedDocumentAndSmartPreviewParity(t *testing.T) {
	// 1. UTF-8 rune boundary safety + outline preservation under small model budget.
	smallSpec := session.ModelSpec{
		Provider:         session.ProviderOpenAICompat,
		ID:               "local-8k",
		InputTokenLimit:  8192,
		OutputTokenLimit: 2048,
	}
	smallCap := EffectiveExtractedTextCap(smallSpec)
	// Usable = floor(8192*0.8) - 2048 = 6553 - 2048 = 4505 tok -> 4505*3.5*0.4 = 6307 -> floor 8192 (8 KiB)
	if smallCap != MinExtractedTextBytes {
		t.Fatalf("expected MinExtractedTextBytes (8 KiB) for 8K model, got %d", smallCap)
	}
	medSpec := session.ModelSpec{
		Provider:         session.ProviderOpenAICompat,
		ID:               "local-32k",
		InputTokenLimit:  32768,
		OutputTokenLimit: 4096,
	}
	medCap := EffectiveExtractedTextCap(medSpec)
	if medCap <= MinExtractedTextBytes || medCap >= MaxExtractedTextBytes {
		t.Fatalf("expected scaled cap between 8 KiB and 64 KiB for 32K model, got %d", medCap)
	}

	koLine := strings.Repeat("가나다라마바사아자차카타파하 ", 300)
	capped := CapExtractedDocument("[Document Outline: Test]\nSlides: S1", koLine, smallCap)
	if len(capped) > smallCap || !utf8.ValidString(capped) {
		t.Fatalf("CapExtractedDocument violated cap or UTF-8 validity: len=%d cap=%d valid=%v", len(capped), smallCap, utf8.ValidString(capped))
	}
	if !strings.HasPrefix(capped, "[Document Outline: Test]") || !strings.Contains(capped, "[truncated at ") {
		t.Fatalf("expected outline header and truncation footer, got:\n%s", capped[:min(len(capped), 240)])
	}

	// 2. EstimateSingleAttachment == PrepareAttachments token parity across new extractors and large structured CSV.
	wsDir := t.TempDir()
	pptxBytes := buildZipBytes(t, map[string][]byte{
		"ppt/slides/slide1.xml": []byte(`<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>` + strings.Repeat("SlideText-", 1200) + `</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`),
	})
	_ = os.WriteFile(filepath.Join(wsDir, "deck.pptx"), pptxBytes, 0o644)

	var bigCSV strings.Builder
	bigCSV.WriteString("id,amount,active\n")
	for i := 1; i <= 400; i++ {
		fmt.Fprintf(&bigCSV, "%d,%.2f,%v\n", i, float64(i)*1.5, i%2 == 0)
	}
	_ = os.WriteFile(filepath.Join(wsDir, "metrics.csv"), []byte(bigCSV.String()), 0o644)

	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	for _, rel := range []string{"deck.pptx", "metrics.csv"} {
		entry, ok := ws.FindEntry(rel)
		if !ok {
			t.Fatalf("missing indexed entry %s", rel)
		}
		_, estToks, err := EstimateSingleAttachment(ws, session.ProviderOpenAICompat, smallSpec, session.DefaultConfig().Media, entry, false)
		if err != nil {
			t.Fatalf("EstimateSingleAttachment(%s): %v", rel, err)
		}
		prep, err := PrepareAttachments(context.Background(), PrepareRequest{
			Workspace:  ws,
			Provider:   session.ProviderOpenAICompat,
			Model:      smallSpec,
			MediaPrefs: session.DefaultConfig().Media,
			RelPaths:   []string{rel},
		})
		if err != nil {
			t.Fatalf("PrepareAttachments(%s): %v", rel, err)
		}
		if estToks != prep.EstimatedTokens {
			t.Fatalf("parity mismatch for %s: EstimateSingleAttachment=%d != PrepareAttachments=%d", rel, estToks, prep.EstimatedTokens)
		}
		if rel == "metrics.csv" && (!strings.Contains(prep.Parts[0].Text, "Column Schema & Statistics") || !strings.Contains(prep.Parts[0].Text, "Data Rows: 400")) {
			t.Fatalf("expected structured preview for large CSV, got:\n%s", prep.Parts[0].Text)
		}
		if rel == "deck.pptx" && len(prep.Parts[0].Text) > smallCap+256 {
			t.Fatalf("expected small-model extracted pptx bounded near 8 KiB, got %d bytes", len(prep.Parts[0].Text))
		}
	}
}

func buildTestPDFForMultimodal(objects map[int]string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xff\xff\xff\xff\n")
	var nums []int
	for k := range objects {
		nums = append(nums, k)
	}
	sort.Ints(nums)
	offsets := make(map[int]int)
	for _, n := range nums {
		offsets[n] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", n, objects[n])
	}
	xrefStart := buf.Len()
	maxNum := nums[len(nums)-1]
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", maxNum+1)
	for i := 1; i <= maxNum; i++ {
		if off, ok := offsets[i]; ok {
			fmt.Fprintf(&buf, "%010d 00000 n \n", off)
		} else {
			buf.WriteString("0000000000 65535 f \n")
		}
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", maxNum+1, xrefStart)
	return buf.Bytes()
}

func zlibWrapPDFObj(b []byte) string {
	var out bytes.Buffer
	zw := zlib.NewWriter(&out)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", out.Len(), out.String())
}

func TestExtractPDFTextKoreanWordHancomScannedAndLimits(t *testing.T) {
	// 1. Word-style CIDFontType2 + Identity-H + ToUnicode beginbfchar + FlateDecode
	wordCMap := `/CIDInit /ProcSet findresource begin
begincmap
1 begincodespacerange <0000> <FFFF> endcodespacerange
12 beginbfchar
<0010> <D55C>
<0011> <AE00>
<0012> <0020>
<0013> <C6CC>
<0014> <B4DC>
<0015> <0020>
<0016> <BB38>
<0017> <C11C>
<0018> <0020>
<0019> <D14C>
<001A> <C2A4>
<001B> <D2B8>
endbfchar
endcmap`
	wordContent := strings.Repeat("BT /F1 12 Tf 72 720 Td <0010001100120013001400150016001700180019001A001B> Tj ET\n", 6)
	wordPDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /ToUnicode 6 0 R >>",
		5: zlibWrapPDFObj([]byte(wordContent)),
		6: zlibWrapPDFObj([]byte(wordCMap)),
	})
	txtWord, err := ExtractPDFText(wordPDF)
	if err != nil {
		t.Fatalf("ExtractPDFText(Word Korean): %v", err)
	}
	if !strings.Contains(txtWord, "한글 워드 문서 테스트") || !strings.Contains(txtWord, "Pages: 1") {
		t.Fatalf("unexpected Word Korean PDF text:\n%s", txtWord)
	}

	// 2. Hancom-style beginbfrange (scalar increment + array) + TJ kerning
	hancomCMap := `/CIDInit /ProcSet findresource begin
begincmap
1 begincodespacerange <0000> <FFFF> endcodespacerange
2 beginbfrange
<0100> <0103> <AC00>
<0200> <0204> [<D55C> <CEF4> <D50C> <C624> <D53C>]
endbfrange
4 beginbfchar
<0300> <C2A4>
<0301> <0020>
<0302> <BCF4>
<0303> <ACE0>
endbfchar
endcmap`
	hancomContent := "BT /F1 11 Tf 50 750 Td [<020002010202020302040300> -250 <03020303> -50 <0100010101020103>] TJ ET\n" +
		strings.Repeat("BT /F1 11 Tf 50 720 Td [<0200020102020203020403000301030203030100010101020103>] TJ ET\n", 3)
	hancomPDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /ToUnicode 6 0 R >>",
		5: zlibWrapPDFObj([]byte(hancomContent)),
		6: zlibWrapPDFObj([]byte(hancomCMap)),
	})
	txtHancom, err := ExtractPDFText(hancomPDF)
	if err != nil {
		t.Fatalf("ExtractPDFText(Hancom Korean): %v", err)
	}
	if !strings.Contains(txtHancom, "한컴플오피스") || !strings.Contains(txtHancom, "보고") || !strings.Contains(txtHancom, "가각갂갃") {
		t.Fatalf("unexpected Hancom Korean PDF text:\n%s", txtHancom)
	}

	// 3. Multi-page scanned image PDF with tiny page footer numbers (<40 non-space raw runes) must trigger ErrPDFScannedNoText.
	scannedObjs := map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R 6 0 R 7 0 R 8 0 R] /Count 6 >>",
	}
	for i := 0; i < 6; i++ {
		cNum := 20 + i
		scannedObjs[3+i] = fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R >>", cNum)
		scannedObjs[cNum] = zlibWrapPDFObj([]byte(fmt.Sprintf("q 500 0 0 700 0 0 cm Q BT 12 Tf (%d) Tj ET", i+1)))
	}
	scannedPDF := buildTestPDFForMultimodal(scannedObjs)
	if _, err := ExtractPDFText(scannedPDF); !errors.Is(err, ErrPDFScannedNoText) {
		t.Fatalf("expected ErrPDFScannedNoText on multi-page scanned stub, got %v", err)
	}

	// 4. Encrypted PDF rejection.
	encPDF := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\n3 0 obj\n<< /Filter /Standard /U (abc) /O (def) >>\nendobj\ntrailer\n<< /Root 1 0 R /Encrypt 3 0 R >>\n%%EOF\n")
	if _, err := ExtractPDFText(encPDF); !errors.Is(err, ErrPDFEncrypted) {
		t.Fatalf("expected ErrPDFEncrypted, got %v", err)
	}

	// 5. Zlib-bomb PDF rejection without panic.
	bombPDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Contents 4 0 R >>",
		4: zlibWrapPDFObj(bytes.Repeat([]byte("A"), 20<<20)),
	})
	if _, err := ExtractPDFText(bombPDF); !errors.Is(err, ErrArchiveLimit) {
		t.Fatalf("expected ErrArchiveLimit for zlib bomb PDF, got %v", err)
	}

	// 6. PlanAttachment fallback + EstimateSingleAttachment/PrepareAttachments parity for non-PDF model.
	wsDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(wsDir, "korean.pdf"), wordPDF, 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "scanned.pdf"), scannedPDF, 0o644)
	ws, err := workspace.Open(wsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	localNoPDFModel := session.ModelSpec{
		Provider:         session.ProviderOpenAICompat,
		ID:               "local-8k",
		InputTokenLimit:  8192,
		OutputTokenLimit: 2048,
		SupportsPDF:      false,
	}
	entry, ok := ws.FindEntry("korean.pdf")
	if !ok {
		t.Fatal("missing korean.pdf in index")
	}
	att, estToks, err := EstimateSingleAttachment(ws, session.ProviderOpenAICompat, localNoPDFModel, session.DefaultConfig().Media, entry, false)
	if err != nil {
		t.Fatalf("EstimateSingleAttachment(korean.pdf): %v", err)
	}
	if att.Transport != session.TransportOfficeExtractedText {
		t.Fatalf("expected TransportOfficeExtractedText for !SupportsPDF model, got %s", att.Transport)
	}
	prep, err := PrepareAttachments(context.Background(), PrepareRequest{
		Workspace:  ws,
		Provider:   session.ProviderOpenAICompat,
		Model:      localNoPDFModel,
		MediaPrefs: session.DefaultConfig().Media,
		RelPaths:   []string{"korean.pdf"},
	})
	if err != nil {
		t.Fatalf("PrepareAttachments(korean.pdf): %v", err)
	}
	if prep.EstimatedTokens != estToks || len(prep.Parts) != 1 || !strings.Contains(prep.Parts[0].Text, "한글 워드 문서 테스트") {
		t.Fatalf("unexpected prepared PDF extraction result: est=%d prepToks=%d parts=%+v", estToks, prep.EstimatedTokens, prep.Parts)
	}

	scannedEntry, _ := ws.FindEntry("scanned.pdf")
	if _, _, err := EstimateSingleAttachment(ws, session.ProviderOpenAICompat, localNoPDFModel, session.DefaultConfig().Media, scannedEntry, false); !errors.Is(err, ErrPDFScannedNoText) {
		t.Fatalf("expected ErrPDFScannedNoText on EstimateSingleAttachment for scanned PDF on non-PDF model, got %v", err)
	}
}

func TestExtractPDFTextRepeatedFormXObjectAndCycleGuard(t *testing.T) {
	phrase := "Approval mark repeated on each line"
	headerLine := "BT /F1 12 Tf 32 320 Td (Weekly review checklist header) Tj ET\n"

	// 1. Direct control PDF (3 direct draw calls).
	plainStream := headerLine + strings.Repeat("BT /F1 12 Tf 32 220 Td ("+phrase+") Tj ET\n", 3)
	plainPDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		5: zlibWrapPDFObj([]byte(plainStream)),
	})
	plainOut, err := ExtractPDFText(plainPDF)
	if err != nil {
		t.Fatalf("ExtractPDFText(plain): %v", err)
	}
	if got := strings.Count(plainOut, phrase); got != 3 {
		t.Fatalf("plain PDF expected 3 occurrences, got %d:\n%s", got, plainOut)
	}

	// 2. Repeated Form XObject (/Stamp invoked 3 times on same page).
	formPageStream := headerLine +
		"q 1 0 0 1 32 265 cm /Stamp Do Q\n" +
		"q 1 0 0 1 32 190 cm /Stamp Do Q\n" +
		"q 1 0 0 1 32 115 cm /Stamp Do Q\n"
	formPDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> /XObject << /Stamp 6 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		5: zlibWrapPDFObj([]byte(formPageStream)),
		6: fmt.Sprintf("<< /Type /XObject /Subtype /Form /Resources << /Font << /F1 4 0 R >> >> /Length %d >>\nstream\nBT /F1 12 Tf 0 0 Td (%s) Tj ET\nendstream", len("BT /F1 12 Tf 0 0 Td ("+phrase+") Tj ET\n"), phrase),
	})
	formOut, err := ExtractPDFText(formPDF)
	if err != nil {
		t.Fatalf("ExtractPDFText(forms): %v", err)
	}
	if got := strings.Count(formOut, phrase); got != 3 {
		t.Fatalf("Form XObject PDF expected 3 occurrences, got %d:\n%s", got, formOut)
	}

	// 3. Cyclic Form XObject graph (FormA -> FormB -> FormA) must terminate safely without infinite recursion.
	formABody := "BT /F1 12 Tf 32 240 Td (Cyclic form alpha entry with enough readable text) Tj ET /FormB Do"
	formBBody := "BT /F1 12 Tf 32 200 Td (Cyclic form beta entry) Tj ET /FormA Do"
	cyclicPDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> /XObject << /FormA 6 0 R /FormB 7 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		5: zlibWrapPDFObj([]byte("/FormA Do")),
		6: fmt.Sprintf("<< /Type /XObject /Subtype /Form /Resources << /Font << /F1 4 0 R >> /XObject << /FormB 7 0 R >> >> /Length %d >>\nstream\n%s\nendstream", len(formABody), formABody),
		7: fmt.Sprintf("<< /Type /XObject /Subtype /Form /Resources << /Font << /F1 4 0 R >> /XObject << /FormA 6 0 R >> >> /Length %d >>\nstream\n%s\nendstream", len(formBBody), formBBody),
	})
	cyclicOut, err := ExtractPDFText(cyclicPDF)
	if err != nil {
		t.Fatalf("ExtractPDFText(cyclic): %v", err)
	}
	if !strings.Contains(cyclicOut, "Cyclic form alpha") || !strings.Contains(cyclicOut, "Cyclic form beta") {
		t.Fatalf("expected both acyclic visits in cyclic PDF, got:\n%s", cyclicOut)
	}

	// 4. High-repeat Do calls (300x) must be bounded by maxPDFFormCallsPerPage (256).
	floodStream := headerLine + strings.Repeat("/Stamp Do\n", 300)
	floodPDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> /XObject << /Stamp 6 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		5: zlibWrapPDFObj([]byte(floodStream)),
		6: fmt.Sprintf("<< /Type /XObject /Subtype /Form /Resources << /Font << /F1 4 0 R >> >> /Length %d >>\nstream\nBT /F1 12 Tf 0 0 Td (REPEATED_TOKEN_X) Tj ET\nendstream", len("BT /F1 12 Tf 0 0 Td (REPEATED_TOKEN_X) Tj ET\n")),
	})
	floodOut, err := ExtractPDFText(floodPDF)
	if err != nil {
		t.Fatalf("ExtractPDFText(flood): %v", err)
	}
	if got := strings.Count(floodOut, "REPEATED_TOKEN_X"); got != maxPDFFormCallsPerPage {
		t.Fatalf("expected Do flood to be bounded at %d calls, got %d", maxPDFFormCallsPerPage, got)
	}
}

func TestExtractXlsxPreservesUncachedFormulaAndPrefersCachedValue(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>`)
	writeEntry("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheets><sheet name="Calc" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	writeEntry("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	writeEntry("xl/sharedStrings.xml", `<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>Metric</t></si><si><t>Result</t></si></sst>`)
	writeEntry("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`+
		`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>`+
		`<row r="2"><c r="A2"><v>10</v></c><c r="B2"><f>A2*3</f></c></row>`+
		`<row r="3"><c r="A3"><v>20</v></c><c r="B3"><f>=SUM(A2:A3)</f><v>30</v></c></row>`+
		`</sheetData></worksheet>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	out, err := ExtractXlsx(buf.Bytes())
	if err != nil {
		t.Fatalf("ExtractXlsx: %v", err)
	}
	if !strings.Contains(out, "[formula B2: =A2*3 (uncached)]") {
		t.Fatalf("FIN-F010: expected uncached formula B2 preserved, got:\n%s", out)
	}
	if !strings.Contains(out, "20,30") || strings.Contains(out, "[formula B3:") {
		t.Fatalf("FIN-F010: cached cell B3 should emit cached value 30, got:\n%s", out)
	}
}

func TestExtractPDFTextFontWidthsSpacingAndShortTextMessage(t *testing.T) {
	// Edge/Skia Type0 CID font with DW=600, W mapping narrow 'i'/'l'/'t'/'r' + space (0x0001 -> ' ', width=280),
	// split mid-word using both Td and Tm coordinates plus small kerning adjustment (-45) that must NOT insert spaces.
	cmap := `/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
17 beginbfchar
<0001> <0020>
<0002> <0045>
<0003> <0078>
<0004> <0070>
<0005> <006F>
<0006> <0072>
<0007> <0074>
<0008> <0065>
<0009> <0064>
<000A> <006E>
<000B> <0075>
<000C> <006D>
<000D> <0062>
<000E> <0066>
<000F> <0079>
<0010> <0077>
<0011> <002E>
endbfchar
endcmap`
	// Glyph advance calculation check:
	// "Expor" CIDs 2,3,4,5,6 with widths [650,500,550,550,350] -> sum=2600 -> at 12pt: 31.2pt.
	// Immediate next Tm at +31.3pt (gap 0.1pt < threshold) + "ted" -> "Exported" (no false space!).
	// Next Tm after "ted" ([350,600,600]=1550 -> 18.6pt -> end 99.9pt) moves to 102.5pt (gap 2.6pt > threshold) -> inserts " "!
	// Plus Td mid-word split on "num" + "ber" where dx equals width of "num" -> no false space!
	// Plus TJ with small kerning -45 inside "forty" -> no false space, and real word gap -280 before "two." -> inserts space!
	// Repeat on a second line so total extracted text exceeds the 40-non-space-rune minimum.
	content := strings.Join([]string{
		"BT /F1 12 Tf",
		"1 0 0 -1 50 100 Tm <00020003000400050006> Tj",        // Expor (width 31.2)
		"1 0 0 -1 81.3 100 Tm <000700080009> Tj",              // ted (end 81.3+18.6=99.9)
		"1 0 0 -1 102.5 100 Tm <000600080004000500060007> Tj", // report
		"ET",
		"BT /F1 12 Tf 1 0 0 -1 50 130 Tm <000A000B000C> Tj 21.6 0 Td <000D00080006> Tj", // num (600*3=1800 -> 21.6pt) + ber -> number
		"1 0 0 -1 100 130 Tm [<000E00050006> -45 <0007000F> -280 <0007001000050011>] TJ ET",
		"BT /F1 12 Tf 1 0 0 -1 50 160 Tm <0002000300040005000600070008000900010006000800040005000600070001000A000B000C000D000800060001000E000500060007000F00010007001000050011> Tj ET",
	}, "\n")

	edgePDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type0 /Encoding /Identity-H /ToUnicode 6 0 R /DescendantFonts [7 0 R] >>",
		5: zlibWrapPDFObj([]byte(content)),
		6: zlibWrapPDFObj([]byte(cmap)),
		7: "<< /Type /Font /Subtype /CIDFontType2 /DW 600 /W [1 [280 650 500 550 550 350 350]] >>",
	})
	txt, err := ExtractPDFText(edgePDF)
	if err != nil {
		t.Fatalf("FIN-F014 ExtractPDFText(Edge Skia simulation): %v", err)
	}
	if !strings.Contains(txt, "Exported report") {
		t.Fatalf("FIN-F014: expected clean 'Exported report' without intra-word split, got:\n%s", txt)
	}
	if !strings.Contains(txt, "number") {
		t.Fatalf("FIN-F014: expected clean 'number' across Td boundary, got:\n%s", txt)
	}
	if !strings.Contains(txt, "forty two.") {
		t.Fatalf("FIN-F014: expected clean 'forty two.' across TJ kerning/space, got:\n%s", txt)
	}

	// A04-F004: Short <40-char PDF error retains sentinel while explaining short-text possibility.
	shortPDF := buildTestPDFForMultimodal(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		4: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		5: zlibWrapPDFObj([]byte("BT /F1 12 Tf 72 720 Td (Hi) Tj ET")),
	})
	_, serr := ExtractPDFText(shortPDF)
	if !errors.Is(serr, ErrPDFScannedNoText) || !strings.Contains(serr.Error(), "ERR_PDF_SCANNED_NO_TEXT") || !strings.Contains(serr.Error(), "짧은 문서") {
		t.Fatalf("A04-F004: expected clarified ErrPDFScannedNoText message, got %v", serr)
	}
}

func TestExtractDocxPreservesOMMLAccentsAndBars(t *testing.T) {
	docxBytes := buildZipBytes(t, map[string][]byte{
		"word/document.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math">
  <w:body>
    <w:p>
      <m:oMath>
        <m:acc><m:accPr><m:chr m:val="&#x0302;"/></m:accPr><m:e><m:r><m:t>x</m:t></m:r></m:e></m:acc>
        <m:r><m:t> + </m:t></m:r>
        <m:acc><m:accPr><m:chr m:val="&#x0304;"/></m:accPr><m:e><m:r><m:t>y</m:t></m:r></m:e></m:acc>
        <m:r><m:t> + </m:t></m:r>
        <m:bar><m:barPr><m:pos m:val="top"/></m:barPr><m:e><m:r><m:t>a+b</m:t></m:r></m:e></m:bar>
        <m:r><m:t> + </m:t></m:r>
        <m:bar><m:barPr><m:pos m:val="bot"/></m:barPr><m:e><m:r><m:t>u</m:t></m:r></m:e></m:bar>
        <m:r><m:t> + </m:t></m:r>
        <m:acc><m:e><m:sSub><m:e><m:r><m:t>v</m:t></m:r></m:e><m:sub><m:r><m:t>i</m:t></m:r></m:sub></m:sSub></m:e></m:acc>
      </m:oMath>
    </w:p>
  </w:body>
</w:document>`),
	})
	got, err := ExtractDocx(docxBytes)
	if err != nil {
		t.Fatalf("ExtractDocx OMML accents: %v", err)
	}
	for _, want := range []string{"hat(x)", "bar(y)", "overline(a+b)", "underline(u)", "hat(v_i)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("FIN-F012 ExtractDocx missing %q in:\n%s", want, got)
		}
	}
}
