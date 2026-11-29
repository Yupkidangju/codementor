package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"codementor/internal/session"
)

type exaAdapter struct{}

func (exaAdapter) DefaultBaseURL() string {
	return "https://api.exa.ai"
}

func (exaAdapter) Capabilities() SearchCapabilities {
	return SearchCapabilities{
		EngineID:               EngineExa,
		DisplayName:            "Exa",
		FreeTierSummary:        "가입 시 $10 무료 크레딧 · 카드 불필요",
		QueryStyle:             "semantic",
		SupportsContentExtract: true,
		SupportsTimeRange:      true,
		SupportsDomainFilter:   true,
		SupportsCategories:     true,
		SupportedCategories:    []string{"github", "research paper", "news", "pdf", "company"},
		GuidancePrompt:         "Exa는 의미 기반(semantic) 검색에 강하다. 서술형 문장이나 논문/GitHub/공식문서 탐색에 category·include_domains를 조합하고, 기본 하이라이트만으로 충분할 때는 web_extract 호출을 아껴 크레딧을 절약하라.",
	}
}

func (a exaAdapter) Search(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, req SearchRequest) (SearchResult, error) {
	body := map[string]any{
		"query":      req.Query,
		"type":       "auto",
		"numResults": clampMaxResults(req.MaxResults),
		"contents": map[string]any{
			"highlights": map[string]any{
				"maxCharacters": 1200,
			},
		},
	}
	if days := timeRangeToDays(req.TimeRange); days > 0 {
		body["startPublishedDate"] = time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339)
	}
	if domains := cleanStringList(req.IncludeDomains, 10); len(domains) > 0 {
		body["includeDomains"] = domains
	}
	if domains := cleanStringList(req.ExcludeDomains, 10); len(domains) > 0 {
		body["excludeDomains"] = domains
	}
	if cat := strings.TrimSpace(req.Category); cat != "" {
		body["category"] = cat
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
	httpReq.Header.Set("x-api-key", string(apiKey))

	resp, err := client.Do(httpReq)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineExa, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBytes, err := readBoundedBody(resp.Body)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineExa, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SearchResult{}, classifyHTTPError(EngineExa, resp.StatusCode, respBytes)
	}

	var parsed struct {
		Results []struct {
			Title      string   `json:"title"`
			URL        string   `json:"url"`
			Highlights []string `json:"highlights"`
			Text       string   `json:"text"`
		} `json:"results"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineExa, Code: ErrCodeSearchUpstream, Message: fmt.Sprintf("decode exa response: %v", err), Retryable: false}
	}

	sources := make([]session.SearchSourceItem, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		snippet := strings.TrimSpace(strings.Join(r.Highlights, " ... "))
		if snippet == "" {
			snippet = TruncateRunes(strings.TrimSpace(r.Text), 400)
		}
		sources = append(sources, session.SearchSourceItem{
			Title:   strings.TrimSpace(r.Title),
			URL:     strings.TrimSpace(r.URL),
			Snippet: snippet,
		})
	}
	return SearchResult{
		EngineID:    EngineExa,
		DisplayName: a.Capabilities().DisplayName,
		Sources:     sources,
	}, nil
}

func (a exaAdapter) Extract(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, targetURL string) (ExtractResult, error) {
	body := map[string]any{
		"urls": []string{targetURL},
		"text": map[string]any{
			"maxCharacters": 16000,
		},
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return ExtractResult{}, err
	}

	endpoint := strings.TrimRight(baseURL, "/") + "/contents"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return ExtractResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", string(apiKey))

	resp, err := client.Do(httpReq)
	if err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineExa, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBytes, err := readBoundedBody(resp.Body)
	if err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineExa, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ExtractResult{}, classifyHTTPError(EngineExa, resp.StatusCode, respBytes)
	}

	var parsed struct {
		Results []struct {
			Title string `json:"title"`
			URL   string `json:"url"`
			Text  string `json:"text"`
		} `json:"results"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return ExtractResult{}, &SearchError{EngineID: EngineExa, Code: ErrCodeSearchUpstream, Message: fmt.Sprintf("decode exa contents: %v", err), Retryable: false}
	}
	if len(parsed.Results) == 0 || strings.TrimSpace(parsed.Results[0].Text) == "" {
		return ExtractResult{}, &SearchError{EngineID: EngineExa, Code: ErrCodeSearchUpstream, Message: "no extractable page content returned", Retryable: false}
	}
	item := parsed.Results[0]
	u := strings.TrimSpace(item.URL)
	if u == "" {
		u = targetURL
	}
	return ExtractResult{
		EngineID:    EngineExa,
		DisplayName: a.Capabilities().DisplayName,
		URL:         u,
		Title:       strings.TrimSpace(item.Title),
		Content:     item.Text,
	}, nil
}
