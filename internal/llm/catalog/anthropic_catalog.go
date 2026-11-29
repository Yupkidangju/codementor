package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"codementor/internal/session"
)

type anthropicModelsResp struct {
	Data    []anthropicModelItem `json:"data"`
	HasMore bool                 `json:"has_more"`
	LastID  string               `json:"last_id"`
}

type anthropicModelItem struct {
	ID             string `json:"id"`
	DisplayName    string `json:"display_name"`
	CreatedAt      string `json:"created_at"`
	MaxInputTokens int    `json:"max_input_tokens"`
	MaxTokens      int    `json:"max_tokens"`
	Capabilities   *struct {
		ContextWindow int   `json:"context_window"`
		MaxTokens     int   `json:"max_tokens"`
		Vision        *bool `json:"vision"`
		PDF           *bool `json:"pdf"`
		ToolUse       *bool `json:"tool_use"`
		Thinking      *bool `json:"thinking"`
	} `json:"capabilities"`
}

func fetchAnthropicModels(ctx context.Context, client *http.Client, baseURL string, key []byte) ([]session.ModelSpec, error) {
	now := time.Now().Format(time.RFC3339)
	var out []session.ModelSpec
	afterID := ""

	for page := 0; page < maxCatalogPages; page++ {
		u := fmt.Sprintf("%s/v1/models?limit=100", baseURL)
		if afterID != "" {
			u += "&after_id=" + url.QueryEscape(afterID)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", string(key))
		req.Header.Set("anthropic-version", "2023-06-01")

		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}

		var parsed anthropicModelsResp
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("parse anthropic models JSON: %w", err)
		}

		for _, m := range parsed.Data {
			if m.ID == "" {
				continue
			}
			display := strings.TrimSpace(m.DisplayName)
			if display == "" {
				display = m.ID
			}
			inputLimit := m.MaxInputTokens
			outputLimit := m.MaxTokens
			supportsVision := true
			supportsPDF := true
			supportsTools := true
			supportsReasoning := false

			if m.Capabilities != nil {
				if m.Capabilities.ContextWindow > 0 {
					inputLimit = m.Capabilities.ContextWindow
				}
				if m.Capabilities.MaxTokens > 0 {
					outputLimit = m.Capabilities.MaxTokens
				}
				if m.Capabilities.Vision != nil {
					supportsVision = *m.Capabilities.Vision
				}
				if m.Capabilities.PDF != nil {
					supportsPDF = *m.Capabilities.PDF
				}
				if m.Capabilities.ToolUse != nil {
					supportsTools = *m.Capabilities.ToolUse
				}
				if m.Capabilities.Thinking != nil {
					supportsReasoning = *m.Capabilities.Thinking
				}
			}

			source := "partial_api"
			if inputLimit > 0 {
				source = "api"
			}

			out = append(out, session.ModelSpec{
				Provider:          session.ProviderAnthropic,
				ID:                m.ID,
				DisplayName:       display,
				Description:       "Fetched from Anthropic /v1/models",
				InputTokenLimit:   inputLimit,
				OutputTokenLimit:  outputLimit,
				SupportedMethods:  []string{"messages"},
				SupportsVision:    supportsVision,
				SupportsPDF:       supportsPDF,
				SupportsAudio:     false,
				SupportsVideo:     false,
				SupportsTools:     supportsTools,
				SupportsReasoning: supportsReasoning,
				SpecsSource:       source,
				FetchedAt:         now,
			})
		}

		if !parsed.HasMore || parsed.LastID == "" {
			break
		}
		afterID = parsed.LastID
	}

	return out, nil
}
