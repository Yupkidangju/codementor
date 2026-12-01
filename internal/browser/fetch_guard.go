package browser

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"time"
)

type fetchRequestPausedParams struct {
	RequestID string `json:"requestId"`
	Request   struct {
		URL     string            `json:"url"`
		Method  string            `json:"method"`
		Headers map[string]string `json:"headers"`
	} `json:"request"`
	FrameID            string `json:"frameId"`
	ResourceType       string `json:"resourceType"`
	RedirectedRequestID string `json:"redirectedRequestId"`
}

func enableCDPGuards(ctx context.Context, client *cdpClient, browserSessID, pageSessID string) error {
	// Deny downloads and reset/deny permission prompts at browser context level.
	_ = client.Call(ctx, browserSessID, "Browser.setDownloadBehavior", map[string]any{
		"behavior": "deny",
	}, nil)
	_ = client.Call(ctx, browserSessID, "Browser.resetPermissions", nil, nil)

	if err := client.Call(ctx, pageSessID, "Page.enable", nil, nil); err != nil {
		return err
	}
	if err := client.Call(ctx, pageSessID, "Runtime.enable", nil, nil); err != nil {
		return err
	}
	if err := client.Call(ctx, pageSessID, "Network.enable", nil, nil); err != nil {
		return err
	}
	_ = client.Call(ctx, pageSessID, "Page.setInterceptFileChooserDialog", map[string]any{
		"enabled": true,
	}, nil)
	_ = client.Call(ctx, pageSessID, "Page.setLifecycleEventsEnabled", map[string]any{
		"enabled": false,
	}, nil)
	return client.Call(ctx, pageSessID, "Fetch.enable", map[string]any{
		"patterns": []map[string]any{
			{
				"urlPattern":   "*",
				"requestStage": "Request",
			},
		},
	}, nil)
}

func (m *Manager) handleConcurrentCDPEvent(method, sessionID string, params json.RawMessage) {
	switch method {
	case "Fetch.requestPaused":
		var p fetchRequestPausedParams
		if err := json.Unmarshal(params, &p); err != nil {
			return
		}
		m.handleFetchPaused(sessionID, p)

	case "Page.javascriptDialogOpening":
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = m.activeCDP().Call(ctx, sessionID, "Page.handleJavaScriptDialog", map[string]any{
			"accept": false,
		}, nil)
		m.recordBlockedEvent(CodeBrowserWriteBlocked, "JS_DIALOG", "alert/confirm/prompt auto-dismissed")

	case "Page.fileChooserOpened":
		m.recordBlockedEvent(CodeBrowserWriteBlocked, "FILE_CHOOSER", "file chooser cancelled")
	}
}

func (m *Manager) activeCDP() *cdpClient {
	m.cdpMu.RLock()
	defer m.cdpMu.RUnlock()
	return m.cdp
}

func (m *Manager) handleFetchPaused(sessionID string, p fetchRequestPausedParams) {
	client := m.activeCDP()
	if client == nil {
		return
	}

	m.muPolicy.RLock()
	mode := m.mode
	approvedOrigin := m.approvedOrigin
	resolve := m.resolve
	m.muPolicy.RUnlock()
	if resolve == nil {
		resolve = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Allow neutral internal blank page without network resolution.
	if strings.EqualFold(strings.TrimSpace(p.Request.URL), "about:blank") {
		_ = client.Call(ctx, sessionID, "Fetch.continueRequest", map[string]any{
			"requestId": p.RequestID,
		}, nil)
		return
	}

	err := ValidateSubresourceURL(
		ctx,
		mode,
		approvedOrigin,
		p.Request.URL,
		p.ResourceType,
		p.Request.Method,
		p.Request.Headers,
		resolve,
	)
	if err != nil {
		m.recordBlockedEvent(ClassifyErrorCode(err), p.Request.Method, p.Request.URL)
		_ = client.Call(ctx, sessionID, "Fetch.failRequest", map[string]any{
			"requestId":   p.RequestID,
			"errorReason": "BlockedByClient",
		}, nil)
		return
	}

	_ = client.Call(ctx, sessionID, "Fetch.continueRequest", map[string]any{
		"requestId": p.RequestID,
	}, nil)
}
