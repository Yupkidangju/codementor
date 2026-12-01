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
	Data    []json.RawMessage `json:"data"`
	HasMore bool              `json:"has_more"`
	LastID  string            `json:"last_id"`
}

// capabilityFlag tolerates both compatible-gateway booleans (`true`/`false`)
// and official Anthropic `/v1/models` capability objects (`{"supported": true, ...}`),
// leaving `set=false` when null, missing, or unrecognized so defaults are preserved.
type capabilityFlag struct {
	set bool
	val bool
}

func (c *capabilityFlag) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*c = capabilityFlag{}
		return nil
	}
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		*c = capabilityFlag{set: true, val: b}
		return nil
	}
	var obj struct {
		Supported *bool `json:"supported"`
		Enabled   *bool `json:"enabled"`
	}
	if err := json.Unmarshal(data, &obj); err == nil {
		if obj.Supported != nil {
			*c = capabilityFlag{set: true, val: *obj.Supported}
			return nil
		}
		if obj.Enabled != nil {
			*c = capabilityFlag{set: true, val: *obj.Enabled}
			return nil
		}
		*c = capabilityFlag{}
		return nil
	}
	*c = capabilityFlag{}
	return nil
}

type anthropicCapabilities struct {
	ContextWindow int            `json:"context_window"`
	MaxTokens     int            `json:"max_tokens"`
	Vision        capabilityFlag `json:"vision"`
	ImageInput    capabilityFlag `json:"image_input"`
	PDF           capabilityFlag `json:"pdf"`
	PDFInput      capabilityFlag `json:"pdf_input"`
	ToolUse       capabilityFlag `json:"tool_use"`
	Tools         capabilityFlag `json:"tools"`
	Thinking      capabilityFlag `json:"thinking"`
}

type anthropicModelItem struct {
	ID             string          `json:"id"`
	DisplayName    string          `json:"display_name"`
	CreatedAt      string          `json:"created_at"`
	MaxInputTokens int             `json:"max_input_tokens"`
	MaxTokens      int             `json:"max_tokens"`
	Capabilities   json.RawMessage `json:"capabilities"`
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

		for _, rawItem := range parsed.Data {
			var m anthropicModelItem
			if err := json.Unmarshal(rawItem, &m); err != nil {
				continue
			}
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

			if len(m.Capabilities) > 0 && string(m.Capabilities) != "null" {
				var caps anthropicCapabilities
				if json.Unmarshal(m.Capabilities, &caps) == nil {
					if caps.ContextWindow > 0 {
						inputLimit = caps.ContextWindow
					}
					if caps.MaxTokens > 0 {
						outputLimit = caps.MaxTokens
					}
					if caps.ImageInput.set {
						supportsVision = caps.ImageInput.val
					} else if caps.Vision.set {
						supportsVision = caps.Vision.val
					}
					if caps.PDFInput.set {
						supportsPDF = caps.PDFInput.val
					} else if caps.PDF.set {
						supportsPDF = caps.PDF.val
					}
					if caps.ToolUse.set {
						supportsTools = caps.ToolUse.val
					} else if caps.Tools.set {
						supportsTools = caps.Tools.val
					}
					if caps.Thinking.set {
						supportsReasoning = caps.Thinking.val
					}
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
