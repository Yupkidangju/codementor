package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"codementor/internal/session"
)

type geminiModelsResp struct {
	Models        []geminiModelItem `json:"models"`
	NextPageToken string            `json:"nextPageToken"`
}

type geminiModelItem struct {
	Name                       string   `json:"name"`
	BaseModelID                string   `json:"baseModelId"`
	DisplayName                string   `json:"displayName"`
	Description                string   `json:"description"`
	InputTokenLimit            int      `json:"inputTokenLimit"`
	OutputTokenLimit           int      `json:"outputTokenLimit"`
	Thinking                   bool     `json:"thinking"`
	SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
}

func fetchGeminiModels(ctx context.Context, client *http.Client, baseURL string, key []byte) ([]session.ModelSpec, error) {
	now := time.Now().Format(time.RFC3339)
	var out []session.ModelSpec
	pageToken := ""

	for page := 0; page < maxCatalogPages; page++ {
		u := fmt.Sprintf("%s/v1beta/models?pageSize=100", baseURL)
		if pageToken != "" {
			u += "&pageToken=" + url.QueryEscape(pageToken)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		// Never place Gemini API key in URL query strings; always use x-goog-api-key header.
		req.Header.Set("x-goog-api-key", string(key))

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

		var parsed geminiModelsResp
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("parse gemini models JSON: %w", err)
		}

		for _, m := range parsed.Models {
			if !slices.Contains(m.SupportedGenerationMethods, "generateContent") {
				continue
			}
			id := strings.TrimPrefix(m.Name, "models/")
			if id == "" {
				continue
			}
			display := strings.TrimSpace(m.DisplayName)
			if display == "" {
				display = id
			}
			source := "partial_api"
			if m.InputTokenLimit > 0 {
				source = "api"
			}
			out = append(out, session.ModelSpec{
				Provider:         session.ProviderGemini,
				ID:               id,
				DisplayName:      display,
				Description:      m.Description,
				InputTokenLimit:  m.InputTokenLimit,
				OutputTokenLimit: m.OutputTokenLimit,
				SupportedMethods: m.SupportedGenerationMethods,
				SupportsVision:   true,
				SupportsPDF:      true,
				SupportsAudio:     true,
				SupportsVideo:     true,
				SupportsTools:     true,
				SupportsReasoning: m.Thinking,
				SpecsSource:       source,
				FetchedAt:        now,
			})
		}

		if parsed.NextPageToken == "" {
			break
		}
		pageToken = parsed.NextPageToken
	}

	return out, nil
}
