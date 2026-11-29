package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"codementor/internal/session"
)

type firecrawlAdapter struct{}

func (firecrawlAdapter) DefaultBaseURL() string {
	return "https://api.firecrawl.dev"
}

func (firecrawlAdapter) Capabilities() SearchCapabilities {
	return SearchCapabilities{
		EngineID:               EngineFirecrawl,
		DisplayName:            "Firecrawl",
		FreeTierSummary:        "무료 500 크레딧 · 카드 불필요",
		QueryStyle:             "hybrid",
		SupportsContentExtract: true,
		SupportsTimeRange:      true,
		SupportsLocale:         true,
		GuidancePrompt:         "Firecrawl은 정제된 Markdown 본문 스크래핑에 강하다. 검색 시에는 경량 스니펫으로 후보 URL을 좁히고, 정밀한 문서 전문이 필요할 때만 web_extract(1회 1크레딧)를 호출하라.",
	}
}

func (a firecrawlAdapter) Search(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, req SearchRequest) (SearchResult, error) {
	// Deliberately omit scrapeOptions during search so credits stay low.
	body := map[string]any{
		"query": req.Query,
		"limit": clampMaxResults(req.MaxResults),
	}
	switch strings.ToLower(strings.TrimSpace(req.TimeRange)) {
	case "day":
		body["tbs"] = "qdr:d"
	case "week":
		body["tbs"] = "qdr:w"
	case "month":
		body["tbs"] = "qdr:m"
	case "year":
		body["tbs"] = "qdr:y"
	}
	if cc := strings.ToUpper(strings.TrimSpace(req.Country)); len(cc) == 2 {
		body["country"] = cc
	}
	if lang := strings.ToLower(strings.TrimSpace(req.Language)); len(lang) == 2 {
		body["lang"] = lang
	}

	rawBody, err := json.Marshal(body)
	if err != nil {
		return SearchResult{}, err
	}

	endpoint := strings.TrimRight(baseURL, "/") + "/v1/search"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return SearchResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+string(apiKey))

	resp, err := client.Do(httpReq)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineFirecrawl, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBytes, err := readBoundedBody(resp.Body)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineFirecrawl, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SearchResult{}, classifyHTTPError(EngineFirecrawl, resp.StatusCode, respBytes)
	}

	var parsed struct {
		Data []struct {
			Title       string `json:"title"`
			URL         string `json:"url"`
			Description string `json:"description"`
			Markdown    string `json:"markdown"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineFirecrawl, Code: ErrCodeSearchUpstream, Message: fmt.Sprintf("decode firecrawl response: %v", err), Retryable: false}
	}

	sources := make([]session.SearchSourceItem, 0, len(parsed.Data))
	for _, r := range parsed.Data {
		snippet := strings.TrimSpace(r.Description)
		if snippet == "" {
			snippet = TruncateRunes(strings.TrimSpace(r.Markdown), 400)
		}
		sources = append(sources, session.SearchSourceItem{
			Title:   strings.TrimSpace(r.Title),
			URL:     strings.TrimSpace(r.URL),
			Snippet: snippet,
		})
	}
	return SearchResult{
		EngineID:    EngineFirecrawl,
		DisplayName: a.Capabilities().DisplayName,
		Sources:     sources,
	}, nil
}

func (a firecrawlAdapter) Extract(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, targetURL string) (ExtractResult, error) {
	body := map[string]any{
		"url":             targetURL,
		"formats":         []string{"markdown"},
		"onlyMainContent": true,
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return ExtractResult{}, err
	}

	endpoint := strings.TrimRight(baseURL, "/") + "/v1/scrape"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return ExtractResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+string(apiKey))

	resp, err := client.Do(httpReq)
	if err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineFirecrawl, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBytes, err := readBoundedBody(resp.Body)
	if err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineFirecrawl, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ExtractResult{}, classifyHTTPError(EngineFirecrawl, resp.StatusCode, respBytes)
	}

	var parsed struct {
		Data struct {
			Markdown string `json:"markdown"`
			Metadata struct {
				Title     string `json:"title"`
				SourceURL string `json:"sourceURL"`
			} `json:"metadata"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineFirecrawl, Code: ErrCodeSearchUpstream, Message: fmt.Sprintf("decode firecrawl scrape: %v", err), Retryable: false}
	}
	md := strings.TrimSpace(parsed.Data.Markdown)
	if md == "" {
		return ExtractResult{}, &SearchError{EngineID: EngineFirecrawl, Code: ErrCodeSearchUpstream, Message: "no extractable markdown returned", Retryable: false}
	}
	u := strings.TrimSpace(parsed.Data.Metadata.SourceURL)
	if u == "" {
		u = targetURL
	}
	return ExtractResult{
		EngineID:    EngineFirecrawl,
		DisplayName: a.Capabilities().DisplayName,
		URL:         u,
		Title:       strings.TrimSpace(parsed.Data.Metadata.Title),
		Content:     md,
	}, nil
}
