package browser

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image/jpeg"
	"image/png"
	"time"

	"codementor/internal/secret"
)

func (m *Manager) takeScreenshotLocked(ctx context.Context, preset ViewportPreset) (ScreenshotResult, error) {
	w, h, normPreset := ViewportDimensions(string(preset))
	if preset != "" && normPreset != m.viewport {
		if err := m.applyViewportLocked(ctx, normPreset); err != nil {
			return ScreenshotResult{}, err
		}
	} else {
		w, h, normPreset = ViewportDimensions(string(m.viewport))
	}

	var capResp struct {
		Data string `json:"data"`
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := m.cdp.Call(callCtx, m.pageSessID, "Page.captureScreenshot", map[string]any{
		"format":      "png",
		"fromSurface": true,
	}, &capResp); err != nil {
		return ScreenshotResult{}, err
	}

	imgBytes, err := base64.StdEncoding.DecodeString(capResp.Data)
	if err != nil {
		return ScreenshotResult{}, fmt.Errorf("decode screenshot base64: %w", err)
	}

	mimeType := "image/png"
	if cfg, cerr := png.DecodeConfig(bytes.NewReader(imgBytes)); cerr == nil {
		if cfg.Width > 0 {
			w = cfg.Width
		}
		if cfg.Height > 0 {
			h = cfg.Height
		}
	}
	if w <= 0 || h <= 0 || w > MaxViewportWidth || h > MaxViewportHeight || w*h > MaxScreenshotPixels {
		return ScreenshotResult{}, fmt.Errorf("%w: captured dimensions %dx%d exceed %dx%d max axes / %d px limit",
			ErrBrowserScreenshotTooLarge, w, h, MaxViewportWidth, MaxViewportHeight, MaxScreenshotPixels)
	}

	if len(imgBytes) > MaxScreenshotPNGBytes {
		img, derr := png.Decode(bytes.NewReader(imgBytes))
		if derr == nil {
			for _, q := range []int{85, 70} {
				var buf bytes.Buffer
				if jerr := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); jerr == nil {
					if buf.Len() <= MaxScreenshotBytes {
						imgBytes = buf.Bytes()
						mimeType = "image/jpeg"
						break
					}
					if q == 70 {
						imgBytes = buf.Bytes()
						mimeType = "image/jpeg"
					}
				}
			}
		}
	}

	if len(imgBytes) > MaxScreenshotBytes {
		return ScreenshotResult{}, fmt.Errorf("%w (%d bytes > %d)", ErrBrowserScreenshotTooLarge, len(imgBytes), MaxScreenshotBytes)
	}

	capID := newCaptureID()
	curURL := secret.Sanitize(m.currentPageURL(ctx))
	m.storeCaptureFrame(CapturedFrame{
		CaptureID:  capID,
		URL:        curURL,
		Viewport:   normPreset,
		MimeType:   mimeType,
		Data:       append([]byte(nil), imgBytes...),
		Width:      w,
		Height:     h,
		CapturedAt: time.Now(),
	})

	return ScreenshotResult{
		CaptureID: capID,
		URL:       curURL,
		Viewport:  normPreset,
		Width:     w,
		Height:    h,
		MimeType:  mimeType,
		Data:      imgBytes,
		SizeBytes: len(imgBytes),
	}, nil
}

func newCaptureID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "cap_" + hex.EncodeToString(b[:])
}

func (m *Manager) storeCaptureFrame(frame CapturedFrame) {
	m.capMu.Lock()
	defer m.capMu.Unlock()
	if m.captureMap == nil {
		m.captureMap = map[string]CapturedFrame{}
	}
	if len(m.captureOrder) >= MaxInMemoryCaptures {
		oldest := m.captureOrder[0]
		m.captureOrder = m.captureOrder[1:]
		delete(m.captureMap, oldest)
	}
	m.captureOrder = append(m.captureOrder, frame.CaptureID)
	m.captureMap[frame.CaptureID] = frame
}

func (m *Manager) clearCaptures() {
	m.capMu.Lock()
	m.captureEpoch++
	m.captureOrder = nil
	m.captureMap = map[string]CapturedFrame{}
	m.capMu.Unlock()
}

func (m *Manager) currentCaptureEpoch() uint64 {
	m.capMu.Lock()
	defer m.capMu.Unlock()
	return m.captureEpoch
}

// GetCapturePreview returns the in-memory screenshot data URI or marks Expired=true after eviction/restart.
func (m *Manager) GetCapturePreview(captureID string) CapturePreview {
	m.capMu.Lock()
	frame, ok := m.captureMap[captureID]
	m.capMu.Unlock()
	if !ok || len(frame.Data) == 0 {
		return CapturePreview{
			CaptureID: captureID,
			Expired:   true,
		}
	}
	return CapturePreview{
		CaptureID: frame.CaptureID,
		URL:       secret.Sanitize(frame.URL),
		Viewport:  string(frame.Viewport),
		MimeType:  frame.MimeType,
		DataURI:   fmt.Sprintf("data:%s;base64,%s", frame.MimeType, base64.StdEncoding.EncodeToString(frame.Data)),
		Width:     frame.Width,
		Height:    frame.Height,
		Expired:   false,
	}
}
