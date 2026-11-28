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
