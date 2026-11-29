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

type tavilyAdapter struct{}

func (tavilyAdapter) DefaultBaseURL() string {
	return "https://api.tavily.com"
}

func (tavilyAdapter) Capabilities() SearchCapabilities {
	return SearchCapabilities{
		EngineID:               EngineTavily,
		DisplayName:            "Tavily",
		FreeTierSummary:        "월 1,000 크레딧 무료 · 카드 불필요",
		QueryStyle:             "hybrid",
		SupportsContentExtract: true,
		SupportsTimeRange:      true,
		SupportsDomainFilter:   true,
		SupportsSearchDepth:    true,
		GuidancePrompt:         "Tavily는 AI 최적화 하이브리드 검색을 제공한다. 크레딧 절약을 위해 기본 search_depth='basic'(1크레딧)을 우선 사용하고 심층 본문이 꼭 필요한 공식 URL에만 web_extract를 호출하라.",
	}
}

func (a tavilyAdapter) Search(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, req SearchRequest) (SearchResult, error) {
	depth := "basic"
	if strings.EqualFold(strings.TrimSpace(req.SearchDepth), "advanced") {
		depth = "advanced"
	}
	body := map[string]any{
		"query":               req.Query,
		"search_depth":        depth,
		"max_results":         clampMaxResults(req.MaxResults),
		"include_answer":      false,
		"include_raw_content": false,
	}
	switch strings.ToLower(strings.TrimSpace(req.TimeRange)) {
	case "day", "week", "month", "year":
		body["time_range"] = strings.ToLower(strings.TrimSpace(req.TimeRange))
	}
	if domains := cleanStringList(req.IncludeDomains, 10); len(domains) > 0 {
		body["include_domains"] = domains
	}
	if domains := cleanStringList(req.ExcludeDomains, 10); len(domains) > 0 {
		body["exclude_domains"] = domains
	}

	rawBody, err := json.Marshal(body)
	if err != nil {
		return SearchResult{}, err
	}

	endpoint := strings.TrimRight(baseURL, "/") + "/search"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return SearchResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+string(apiKey))

	resp, err := client.Do(httpReq)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineTavily, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBytes, err := readBoundedBody(resp.Body)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineTavily, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SearchResult{}, classifyHTTPError(EngineTavily, resp.StatusCode, respBytes)
	}

	var parsed struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineTavily, Code: ErrCodeSearchUpstream, Message: fmt.Sprintf("decode tavily response: %v", err), Retryable: false}
	}

	sources := make([]session.SearchSourceItem, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		sources = append(sources, session.SearchSourceItem{
			Title:   strings.TrimSpace(r.Title),
			URL:     strings.TrimSpace(r.URL),
			Snippet: strings.TrimSpace(r.Content),
		})
	}
	return SearchResult{
		EngineID:    EngineTavily,
		DisplayName: a.Capabilities().DisplayName,
		Sources:     sources,
	}, nil
}

func (a tavilyAdapter) Extract(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, targetURL string) (ExtractResult, error) {
	body := map[string]any{
		"urls": []string{targetURL},
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return ExtractResult{}, err
	}

	endpoint := strings.TrimRight(baseURL, "/") + "/extract"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return ExtractResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+string(apiKey))

	resp, err := client.Do(httpReq)
	if err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineTavily, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBytes, err := readBoundedBody(resp.Body)
	if err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineTavily, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ExtractResult{}, classifyHTTPError(EngineTavily, resp.StatusCode, respBytes)
	}

	var parsed struct {
		Results []struct {
			URL        string `json:"url"`
			RawContent string `json:"raw_content"`
			Content    string `json:"content"`
		} `json:"results"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineTavily, Code: ErrCodeSearchUpstream, Message: fmt.Sprintf("decode tavily extract: %v", err), Retryable: false}
	}
	if len(parsed.Results) == 0 {
		return ExtractResult{}, &SearchError{EngineID: EngineTavily, Code: ErrCodeSearchUpstream, Message: "no extractable page content returned", Retryable: false}
	}
	item := parsed.Results[0]
	content := strings.TrimSpace(item.RawContent)
	if content == "" {
		content = strings.TrimSpace(item.Content)
	}
	if content == "" {
		return ExtractResult{}, &SearchError{EngineID: EngineTavily, Code: ErrCodeSearchUpstream, Message: "empty extracted content", Retryable: false}
	}
	u := strings.TrimSpace(item.URL)
	if u == "" {
		u = targetURL
	}
	return ExtractResult{
		EngineID:    EngineTavily,
		DisplayName: a.Capabilities().DisplayName,
		URL:         u,
		Content:     content,
	}, nil
}
