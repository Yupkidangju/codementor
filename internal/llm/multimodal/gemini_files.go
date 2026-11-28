package multimodal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"codementor/internal/llm"
	"codementor/internal/secret"
	"codementor/internal/session"
)

// MediaStatusFunc receives resumable upload and PROCESSING -> ACTIVE polling status updates.
type MediaStatusFunc func(relPath, remoteName string, state session.RemoteFileState, progressPct int, message string)

// GeminiFilesClient implements the Gemini Files API resumable upload, polling, and deletion lifecycle.
// Spec: §10.3, §13.3.
type GeminiFilesClient struct {
	HTTPClient   *http.Client
	PollSchedule []time.Duration
	MaxPollWait  time.Duration
}

// NewGeminiFilesClient creates a GeminiFilesClient with spec.md §13.3 polling defaults.
func NewGeminiFilesClient(client *http.Client) *GeminiFilesClient {
	if client == nil {
		client = llm.NewSecureHTTPClient(0)
	}
	return &GeminiFilesClient{
		HTTPClient: client,
		PollSchedule: []time.Duration{
			2 * time.Second, 2 * time.Second, 2 * time.Second,
			3 * time.Second, 3 * time.Second, 3 * time.Second,
			3 * time.Second, 3 * time.Second, 3 * time.Second,
			3 * time.Second, 5 * time.Second,
		},
		MaxPollWait: 180 * time.Second,
	}
}

type geminiFileEnvelope struct {
	File *geminiFileMeta `json:"file"`
	Name string          `json:"name"`
	URI  string          `json:"uri"`
	Mime string          `json:"mimeType"`
	Stat string          `json:"state"`
	Err  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type geminiFileMeta struct {
	Name     string `json:"name"`
	URI      string `json:"uri"`
	MimeType string `json:"mimeType"`
	State    string `json:"state"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (e geminiFileEnvelope) normalize() (name, uri, mime, state, errMsg string) {
	if e.File != nil {
		name = e.File.Name
		uri = e.File.URI
		mime = e.File.MimeType
		state = e.File.State
		if e.File.Error != nil {
			errMsg = e.File.Error.Message
		}
		return
	}
	name = e.Name
	uri = e.URI
	mime = e.Mime
	state = e.Stat
	if e.Err != nil {
		errMsg = e.Err.Message
	}
	return
}

// UploadAndAwaitActive uploads data using Gemini Resumable Upload and polls until state == ACTIVE.
func (c *GeminiFilesClient) UploadAndAwaitActive(
	ctx context.Context,
	baseURL string,
	vault *secret.Vault,
	relPath string,
	mimeType string,
	data []byte,
	onStatus MediaStatusFunc,
) (session.RemoteFileRef, error) {
	normBase, _, err := llm.ValidateEndpointURL(session.ProviderGemini, baseURL)
	if err != nil {
		return session.RemoteFileRef{}, err
	}

	emit := func(remoteName string, st session.RemoteFileState, pct int, msg string) {
		if onStatus != nil {
			onStatus(relPath, remoteName, st, pct, msg)
		}
	}

	emit("", session.RemoteStateUploading, 0, "Resumable upload initializing")

	uploadURL, err := c.startResumableSession(ctx, normBase, vault, filepath.Base(relPath), mimeType, int64(len(data)))
	if err != nil {
		emit("", session.RemoteStateFailed, 0, secret.Sanitize(err.Error()))
		return session.RemoteFileRef{}, err
	}

	name, uri, respMime, state, errMsg, err := c.uploadFinalize(ctx, normBase, uploadURL, vault, relPath, data, emit)
	if err != nil {
		emit(name, session.RemoteStateFailed, 0, secret.Sanitize(err.Error()))
		return session.RemoteFileRef{}, err
	}
	if respMime != "" {
		mimeType = respMime
	}

	deadline := time.Now().Add(c.MaxPollWait)
	attempt := 0
	for state == "" || strings.EqualFold(state, "PROCESSING") {
		if time.Now().After(deadline) {
			emit(name, session.RemoteStateFailed, 100, "Gemini server processing timed out")
			return session.RemoteFileRef{}, fmt.Errorf("gemini file %s timed out waiting for ACTIVE", name)
		}
		emit(name, session.RemoteStateProcessing, 100, "Gemini server indexing (PROCESSING)...")

		wait := 5 * time.Second
		if len(c.PollSchedule) > 0 {
			if attempt < len(c.PollSchedule) {
				wait = c.PollSchedule[attempt]
			} else {
				wait = c.PollSchedule[len(c.PollSchedule)-1]
			}
		}
		attempt++

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return session.RemoteFileRef{}, ctx.Err()
		case <-timer.C:
		}

		name, uri, respMime, state, errMsg, err = c.getFileStatus(ctx, normBase, vault, name)
		if err != nil {
			emit(name, session.RemoteStateFailed, 100, secret.Sanitize(err.Error()))
			return session.RemoteFileRef{}, err
		}
		if respMime != "" {
			mimeType = respMime
		}
	}

	if !strings.EqualFold(state, "ACTIVE") {
		msg := fmt.Sprintf("gemini file %s entered state %s (%s)", name, state, errMsg)
		emit(name, session.RemoteStateFailed, 100, secret.Sanitize(msg))
		return session.RemoteFileRef{}, errors.New(secret.Sanitize(msg))
	}

	now := time.Now()
	emit(name, session.RemoteStateActive, 100, "Gemini server ready (ACTIVE)")
	return session.RemoteFileRef{
		LocalRelPath: relPath,
		RemoteName:   name,
		FileURI:      uri,
		MimeType:     mimeType,
		State:        session.RemoteStateActive,
		UploadedAt:   now.Format(time.RFC3339),
		ExpiresAt:    now.Add(47 * time.Hour).Format(time.RFC3339),
	}, nil
}

// DeleteFile deletes an uploaded remote file from Gemini Files API (ignores 404).
func (c *GeminiFilesClient) DeleteFile(ctx context.Context, baseURL string, vault *secret.Vault, remoteName string) error {
	if strings.TrimSpace(remoteName) == "" {
		return nil
	}
	normBase, _, err := llm.ValidateEndpointURL(session.ProviderGemini, baseURL)
	if err != nil {
		return err
	}
	targetURL := normBase + "/v1beta/" + strings.TrimPrefix(remoteName, "/")

	return vault.WithDecryptedKey(session.ProviderGemini, func(key []byte) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, targetURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("x-goog-api-key", string(key))

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusNotFound || (resp.StatusCode >= 200 && resp.StatusCode < 300) {
			return nil
		}
		return fmt.Errorf("delete remote file HTTP %d: %s", resp.StatusCode, secret.Sanitize(string(body)))
	})
}

func (c *GeminiFilesClient) startResumableSession(
	ctx context.Context,
	normBase string,
	vault *secret.Vault,
	displayName string,
	mimeType string,
	contentLen int64,
) (string, error) {
	startURL := normBase + "/upload/v1beta/files"
	metaBody, err := json.Marshal(map[string]any{
		"file": map[string]string{
			"display_name": displayName,
		},
	})
	if err != nil {
		return "", err
	}

	var uploadURL string
	err = vault.WithDecryptedKey(session.ProviderGemini, func(key []byte) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, startURL, bytes.NewReader(metaBody))
		if err != nil {
			return err
		}
		req.Header.Set("x-goog-api-key", string(key))
		req.Header.Set("X-Goog-Upload-Protocol", "resumable")
		req.Header.Set("X-Goog-Upload-Command", "start")
		req.Header.Set("X-Goog-Upload-Header-Content-Length", strconv.FormatInt(contentLen, 10))
		req.Header.Set("X-Goog-Upload-Header-Content-Type", mimeType)
		req.Header.Set("Content-Type", "application/json")

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		_ = resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("start resumable upload HTTP %d: %s", resp.StatusCode, secret.Sanitize(string(body)))
		}
		uploadURL = strings.TrimSpace(resp.Header.Get("X-Goog-Upload-URL"))
		if uploadURL == "" {
			return errors.New("missing X-Goog-Upload-URL header from Gemini upload start")
		}
		return nil
	})
	return uploadURL, err
}

func (c *GeminiFilesClient) uploadFinalize(
	ctx context.Context,
	normBase string,
	uploadURL string,
	vault *secret.Vault,
	relPath string,
	data []byte,
	emit func(string, session.RemoteFileState, int, string),
) (name, uri, mime, state, errMsg string, err error) {
	baseParsed, _ := url.Parse(normBase)
	upParsed, sameOrig, uerr := llm.ValidateFollowUpTransferURL(baseParsed, false, uploadURL)
	if uerr != nil {
		return "", "", "", "", "", uerr
	}

	reader := &progressReader{
		r:     bytes.NewReader(data),
		total: int64(len(data)),
		onProgress: func(pct int) {
			if pct > 95 {
				pct = 95
			}
			emit("", session.RemoteStateUploading, pct, fmt.Sprintf("Uploading (%d%%)", pct))
		},
	}

	var respBody []byte
	var statusCode int
	sendUpload := func(key []byte) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, upParsed.String(), reader)
		if err != nil {
			return err
		}
		req.ContentLength = int64(len(data))
		if sameOrig && len(key) > 0 {
			req.Header.Set("x-goog-api-key", string(key))
		}
		req.Header.Set("X-Goog-Upload-Offset", "0")
		req.Header.Set("X-Goog-Upload-Command", "upload, finalize")

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		statusCode = resp.StatusCode
		respBody, err = io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		_ = resp.Body.Close()
		return err
	}

	if sameOrig {
		err = vault.WithDecryptedKey(session.ProviderGemini, sendUpload)
	} else {
		err = sendUpload(nil)
	}
	if err != nil {
		return "", "", "", "", "", err
	}
	if statusCode < 200 || statusCode >= 300 {
		return "", "", "", "", "", fmt.Errorf("upload finalize HTTP %d: %s", statusCode, secret.Sanitize(string(respBody)))
	}

	var env geminiFileEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return "", "", "", "", "", fmt.Errorf("parse upload response JSON: %w", err)
	}
	name, uri, mime, state, errMsg = env.normalize()
	return name, uri, mime, state, errMsg, nil
}

func (c *GeminiFilesClient) getFileStatus(
	ctx context.Context,
	normBase string,
	vault *secret.Vault,
	remoteName string,
) (name, uri, mime, state, errMsg string, err error) {
	statusURL := normBase + "/v1beta/" + strings.TrimPrefix(remoteName, "/")
	var respBody []byte
	var statusCode int

	err = vault.WithDecryptedKey(session.ProviderGemini, func(key []byte) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, statusURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("x-goog-api-key", string(key))

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return err
		}
		statusCode = resp.StatusCode
		respBody, err = io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		_ = resp.Body.Close()
		return err
	})
	if err != nil {
		return remoteName, "", "", "", "", err
	}
	if statusCode < 200 || statusCode >= 300 {
		return remoteName, "", "", "", "", fmt.Errorf("poll file status HTTP %d: %s", statusCode, secret.Sanitize(string(respBody)))
	}

	var env geminiFileEnvelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return remoteName, "", "", "", "", fmt.Errorf("parse file status JSON: %w", err)
	}
	name, uri, mime, state, errMsg = env.normalize()
	return name, uri, mime, state, errMsg, nil
}

type progressReader struct {
	r          io.Reader
	total      int64
	readSoFar  int64
	lastPct    int
	onProgress func(pct int)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 && p.total > 0 && p.onProgress != nil {
		p.readSoFar += int64(n)
		pct := int((p.readSoFar * 100) / p.total)
		if pct >= p.lastPct+10 || pct == 100 {
			p.lastPct = pct
			p.onProgress(pct)
		}
	}
	return n, err
}
