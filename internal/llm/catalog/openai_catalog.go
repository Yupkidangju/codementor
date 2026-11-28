package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"codementor/internal/session"
)

type openaiModelsResp struct {
	Data []openaiModelItem `json:"data"`
}

type openaiModelItem struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	OwnedBy       string `json:"owned_by"`
	ContextLength int    `json:"context_length"`
	TopProvider   *struct {
		ContextLength       int `json:"context_length"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Architecture *struct {
		InputModalities []string `json:"input_modalities"`
	} `json:"architecture"`
	SupportedParameters []string `json:"supported_parameters"`
}

func fetchOpenAIModels(ctx context.Context, client *http.Client, baseURL string, key []byte) ([]session.ModelSpec, error) {
	now := time.Now().Format(time.RFC3339)

	u := baseURL + "/v1/models"
	if strings.HasSuffix(baseURL, "/v1") {
		u = baseURL + "/models"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if len(key) > 0 {
		req.Header.Set("Authorization", "Bearer "+string(key))
	}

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

	var parsed openaiModelsResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("parse openai models JSON: %w", err)
	}

	out := make([]session.ModelSpec, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if m.ID == "" {
			continue
		}
		display := strings.TrimSpace(m.DisplayName)
		if display == "" {
			display = strings.TrimSpace(m.Name)
		}
		if display == "" {
			display = m.ID
		}

		inputLimit := m.ContextLength
		outputLimit := 0
		if m.TopProvider != nil {
			if inputLimit == 0 && m.TopProvider.ContextLength > 0 {
				inputLimit = m.TopProvider.ContextLength
			}
			if m.TopProvider.MaxCompletionTokens > 0 {
				outputLimit = m.TopProvider.MaxCompletionTokens
			}
		}

		supportsVision := false
		supportsPDF := false
		supportsAudio := false
		supportsVideo := false
		if m.Architecture != nil && len(m.Architecture.InputModalities) > 0 {
			mods := m.Architecture.InputModalities
			supportsVision = slices.Contains(mods, "image")
			supportsPDF = slices.Contains(mods, "file")
			supportsAudio = slices.Contains(mods, "audio")
			supportsVideo = slices.Contains(mods, "video")
		}

		supportsReasoning := slices.Contains(m.SupportedParameters, "reasoning") || slices.Contains(m.SupportedParameters, "include_reasoning")

		source := "partial_api"
		if inputLimit > 0 {
			source = "api"
		}

		desc := "Fetched from /v1/models"
		if m.OwnedBy != "" {
			desc = fmt.Sprintf("Owned by %s (/v1/models)", m.OwnedBy)
		}

		out = append(out, session.ModelSpec{
			Provider:          session.ProviderOpenAICompat,
			ID:                m.ID,
			DisplayName:       display,
			Description:       desc,
			InputTokenLimit:   inputLimit,
			OutputTokenLimit:  outputLimit,
			SupportedMethods:  []string{"chat.completions"},
			SupportsVision:    supportsVision,
			SupportsPDF:       supportsPDF,
			SupportsAudio:     supportsAudio,
			SupportsVideo:     supportsVideo,
			SupportsTools:     true,
			SupportsReasoning: supportsReasoning,
			SpecsSource:       source,
			FetchedAt:         now,
		})
	}
	return out, nil
}
