package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"codementor/internal/session"
)

type braveAdapter struct{}

func (braveAdapter) DefaultBaseURL() string {
	return "https://api.search.brave.com"
}

func (braveAdapter) Capabilities() SearchCapabilities {
	return SearchCapabilities{
		EngineID:               EngineBrave,
		DisplayName:            "Brave",
		FreeTierSummary:        "무료 Data for AI 티어(월 약 1,000쿼리 · 등록 시 카드 인증 필요)",
		QueryStyle:             "keyword",
		SupportsContentExtract: false,
		SupportsTimeRange:      true,
		SupportsLocale:         true,
		GuidancePrompt:         "Brave는 독립 웹 인덱스 기반 키워드 검색엔진이다. 짧은 핵심 키워드·에러 문자열과 country/language/time_range를 조합하며, web_extract를 지원하지 않으므로 제공되는 extra_snippets를 활용하라.",
	}
}

func (a braveAdapter) Search(ctx context.Context, client *http.Client, baseURL string, apiKey []byte, req SearchRequest) (SearchResult, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/") + "/res/v1/web/search")
	if err != nil {
		return SearchResult{}, err
	}
	q := u.Query()
	q.Set("q", req.Query)
	q.Set("count", strconv.Itoa(clampMaxResults(req.MaxResults)))
	q.Set("safesearch", "moderate")
	q.Set("extra_snippets", "true")
	switch strings.ToLower(strings.TrimSpace(req.TimeRange)) {
	case "day":
		q.Set("freshness", "pd")
	case "week":
		q.Set("freshness", "pw")
	case "month":
		q.Set("freshness", "pm")
	case "year":
		q.Set("freshness", "py")
	}
	if cc := strings.ToUpper(strings.TrimSpace(req.Country)); len(cc) == 2 {
		q.Set("country", cc)
	}
	if lang := strings.ToLower(strings.TrimSpace(req.Language)); len(lang) == 2 {
		q.Set("search_lang", lang)
	}
	u.RawQuery = q.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return SearchResult{}, err
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("X-Subscription-Token", string(apiKey))

	resp, err := client.Do(httpReq)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineBrave, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	defer resp.Body.Close()

	respBytes, err := readBoundedBody(resp.Body)
	if err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineBrave, Code: ErrCodeSearchUpstream, Message: err.Error(), Retryable: true}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SearchResult{}, classifyHTTPError(EngineBrave, resp.StatusCode, respBytes)
	}

	var parsed struct {
		Web struct {
			Results []struct {
				Title         string   `json:"title"`
				URL           string   `json:"url"`
				Description   string   `json:"description"`
				ExtraSnippets []string `json:"extra_snippets"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return SearchResult{}, &SearchError{EngineID: EngineBrave, Code: ErrCodeSearchUpstream, Message: fmt.Sprintf("decode brave response: %v", err), Retryable: false}
	}

	sources := make([]session.SearchSourceItem, 0, len(parsed.Web.Results))
	for _, r := range parsed.Web.Results {
		snippet := strings.TrimSpace(r.Description)
		if len(r.ExtraSnippets) > 0 {
			joined := strings.TrimSpace(strings.Join(r.ExtraSnippets, " | "))
			if joined != "" {
				if snippet != "" {
					snippet += " — " + joined
				} else {
					snippet = joined
				}
			}
		}
		sources = append(sources, session.SearchSourceItem{
			Title:   strings.TrimSpace(r.Title),
			URL:     strings.TrimSpace(r.URL),
			Snippet: snippet,
		})
	}
	return SearchResult{
		EngineID:    EngineBrave,
		DisplayName: a.Capabilities().DisplayName,
		Sources:     sources,
	}, nil
}

func (braveAdapter) Extract(_ context.Context, _ *http.Client, _ string, _ []byte, _ string) (ExtractResult, error) {
	return ExtractResult{}, &SearchError{
		EngineID: EngineBrave,
		Code:     ErrCodeSearchUnsupported,
		Message:  "Brave search engine does not support web_extract",
	}
}
