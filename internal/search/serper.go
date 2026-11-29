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

type serperAdapter struct{}

func (serperAdapter) DefaultBaseURL() string {
	return "https://google.serper.dev"
}

func (serperAdapter) Capabilities() SearchCapabilities {
	return SearchCapabilities{
		EngineID:               EngineSerper,
		DisplayName:            "Serper",
		FreeTierSummary:        "가입 시 2,500 무료 쿼리 · 카드 불필요",
		QueryStyle:             "keyword",
		SupportsContentExtract: false,
		SupportsTimeRange:      true,
		SupportsVerticals:      true,
		SupportedVerticals:     []string{"web", "news", "scholar"},
		SupportsLocale:         true,
		GuidancePrompt:         "Serper는 Google SERP 기반 키워드 검색이다. 정확한 에러 코드·site: 연산자와 vertical(web/news/scholar), time_range, gl/hl 로케일을 활용하라(web_extract 미지원).",
	}
}

func (a serperAdapter) Search(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, req SearchRequest) (SearchResult, error) {
	path := "/search"
	switch strings.ToLower(strings.TrimSpace(req.Vertical)) {
	case "news":
		path = "/news"
	case "scholar":
		path = "/scholar"
	}

	body := map[string]any{
		"q":   req.Query,
		"num": clampMaxResults(req.MaxResults),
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
	if gl := strings.ToLower(strings.TrimSpace(req.Country)); len(gl) == 2 {
		body["gl"] = gl
	}
	if hl := strings.ToLower(strings.TrimSpace(req.Language)); len(hl) == 2 {
		body["hl"] = hl
	}

	rawBody, err := json.Marshal(body)
	if err != nil {
		return SearchResult{}, err
	}

	endpoint := strings.TrimRight(baseURL, "/") + path
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return SearchResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-API-KEY", string(apiKey))

	resp, err := client.Do(httpReq)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineSerper, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBytes, err := readBoundedBody(resp.Body)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineSerper, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SearchResult{}, classifyHTTPError(EngineSerper, resp.StatusCode, respBytes)
	}

	var parsed struct {
		Organic []struct {
			Title   string `json:"title"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
		} `json:"organic"`
		News []struct {
			Title   string `json:"title"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
		} `json:"news"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineSerper, Code: ErrCodeSearchUpstream, Message: fmt.Sprintf("decode serper response: %v", err), Retryable: false}
	}

	sources := make([]session.SearchSourceItem, 0, len(parsed.Organic)+len(parsed.News))
	for _, r := range parsed.Organic {
		sources = append(sources, session.SearchSourceItem{
			Title:   strings.TrimSpace(r.Title),
			URL:     strings.TrimSpace(r.Link),
			Snippet: strings.TrimSpace(r.Snippet),
		})
	}
	if len(sources) == 0 {
		for _, r := range parsed.News {
			sources = append(sources, session.SearchSourceItem{
				Title:   strings.TrimSpace(r.Title),
				URL:     strings.TrimSpace(r.Link),
				Snippet: strings.TrimSpace(r.Snippet),
			})
		}
	}
	return SearchResult{
		EngineID:    EngineSerper,
		DisplayName: a.Capabilities().DisplayName,
		Sources:     sources,
	}, nil
}

func (serperAdapter) Extract(_ context.Context, _ *http.Client, _ string, _ []byte, _ string) (ExtractResult, error) {
	return ExtractResult{}, &SearchError{
		EngineID: EngineSerper,
		Code:     ErrCodeSearchUnsupported,
		Message:  "Serper search engine does not support web_extract",
	}
}
