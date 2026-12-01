package browser

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"codementor/internal/search"
)

var (
	reDestructiveEnglish = regexp.MustCompile(`(?i)\b(?:delete|remove|drop|destroy|reset|submit|pay|purchase|checkout|logout|sign[\s_-]*out|revoke)\b`)
	reDestructiveKorean  = regexp.MustCompile(`삭제|제거|결제|주문|전송|제출|로그아웃|탈퇴|초기화|파기`)
)

// NormalizeLocalPreviewOrigin validates strict Mode B loopback origins:
// http://localhost:<port> or http://127.0.0.1:<port> with explicit port 1..65535 and no credentials/path/query/fragment.
func NormalizeLocalPreviewOrigin(raw string) (origin string, host string, port int, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", 0, fmt.Errorf("%w: 로컬 프리뷰 URL이 비어 있습니다", ErrBrowserLocalOriginMismatch)
	}
	u, perr := url.Parse(trimmed)
	if perr != nil {
		return "", "", 0, fmt.Errorf("%w: 올바른 URL 형식이 아닙니다 (%v)", ErrBrowserLocalOriginMismatch, perr)
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return "", "", 0, fmt.Errorf("%w: 로컬 프리뷰는 http:// 스킴만 허용합니다", ErrBrowserLocalOriginMismatch)
	}
	if u.User != nil || strings.Contains(u.Host, "@") {
		return "", "", 0, fmt.Errorf("%w: 인증 정보가 포함된 URL은 허용되지 않습니다", ErrBrowserLocalOriginMismatch)
	}
	if u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", "", 0, fmt.Errorf("%w: 오리진(scheme://host:port)만 입력해야 합니다 (경로·쿼리 불가)", ErrBrowserLocalOriginMismatch)
	}
	host = strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host != "localhost" && host != "127.0.0.1" {
		return "", "", 0, fmt.Errorf("%w: localhost 또는 127.0.0.1만 허용됩니다", ErrBrowserLocalOriginMismatch)
	}
	portStr := strings.TrimSpace(u.Port())
	if portStr == "" {
		return "", "", 0, fmt.Errorf("%w: 포트 번호를 명시해야 합니다 (예: http://localhost:5173)", ErrBrowserLocalOriginMismatch)
	}
	port, cerr := strconv.Atoi(portStr)
	if cerr != nil || port < 1 || port > 65535 {
		return "", "", 0, fmt.Errorf("%w: 유효한 포트 범위(1..65535)가 아닙니다", ErrBrowserLocalOriginMismatch)
	}
	return fmt.Sprintf("http://%s:%d", host, port), host, port, nil
}

// OriginKey returns a canonical lowercase scheme://host[:port] key, or "" if invalid.
func OriginKey(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return ""
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	port := strings.TrimSpace(u.Port())
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		return fmt.Sprintf("%s://%s:%s", scheme, host, port)
	}
	return fmt.Sprintf("%s://%s", scheme, host)
}

// IsAllowedReadOnlyMethod permits strictly non-mutating HTTP methods:
// GET, HEAD, and CORS preflight OPTIONS only when Access-Control-Request-Method is empty, GET, or HEAD.
func IsAllowedReadOnlyMethod(method string, reqHeaders map[string]string) bool {
	m := strings.ToUpper(strings.TrimSpace(method))
	switch m {
	case "GET", "HEAD":
		return true
	case "OPTIONS":
		acrm := ""
		for k, v := range reqHeaders {
			if strings.EqualFold(strings.TrimSpace(k), "Access-Control-Request-Method") {
				acrm = strings.ToUpper(strings.TrimSpace(v))
				break
			}
		}
		return acrm == "" || acrm == "GET" || acrm == "HEAD"
	default:
		return false
	}
}

func isForbiddenBrowserScheme(scheme string) bool {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "file", "chrome", "chrome-extension", "devtools", "edge", "view-source", "javascript", "vbscript", "ftp", "mailto", "tel":
		return true
	default:
		return false
	}
}

func isLocalOrNonPublicLiteral(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".arpa") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil && !search.IsPublicIP(ip) {
		return true
	}
	return false
}

// ValidateNavigationURL validates top-level navigation targets under ModeExternalWeb or ModeLocalPreview.
func ValidateNavigationURL(
	ctx context.Context,
	mode BrowserMode,
	approvedOrigin string,
	rawURL string,
	resolve search.IPResolver,
) (*url.URL, error) {
	if mode == ModeOff {
		return nil, ErrBrowserDisabled
	}
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: 대상 URL이 비어 있습니다", ErrBrowserModeMismatch)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: 잘못된 URL 형식 (%v)", ErrBrowserModeMismatch, err)
	}
	if u.User != nil || strings.Contains(u.Host, "@") {
		return nil, fmt.Errorf("%w: 자격증명이 포함된 URL은 차단됩니다", ErrBrowserSSRFBlocked)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if isForbiddenBrowserScheme(scheme) || scheme == "data" || scheme == "blob" {
		return nil, fmt.Errorf("%w: 허용되지 않는 스킴 %q", ErrBrowserSSRFBlocked, scheme)
	}

	switch mode {
	case ModeExternalWeb:
		host := strings.TrimSpace(u.Hostname())
		if scheme == "http" && (host == "localhost" || host == "127.0.0.1") {
			return nil, errors.Join(ErrBrowserModeMismatch, ErrBrowserSSRFBlocked, errors.New("외부 웹 모드에서는 로컬 호스트에 접근할 수 없습니다"))
		}
		if scheme != "https" {
			return nil, fmt.Errorf("%w: 외부 웹 모드는 https://만 허용합니다 (요청 스킴: %s)", ErrBrowserSSRFBlocked, scheme)
		}
		port := strings.TrimSpace(u.Port())
		if port != "" && port != "443" {
			return nil, fmt.Errorf("%w: 외부 웹 모드는 표준 443 포트만 허용합니다 (요청 포트: %s)", ErrBrowserSSRFBlocked, port)
		}
		parsed, _, verr := search.ValidateExtractURL(ctx, "browser", trimmed, resolve)
		if verr != nil {
			return nil, fmt.Errorf("%w: %v", ErrBrowserSSRFBlocked, verr)
		}
		return parsed, nil

	case ModeLocalPreview:
		_, appHost, appPort, oerr := NormalizeLocalPreviewOrigin(approvedOrigin)
		if oerr != nil {
			return nil, oerr
		}
		if scheme != "http" {
			return nil, fmt.Errorf("%w: 로컬 프리뷰 모드의 최상위 문서는 승인된 http:// 오리진만 허용합니다", ErrBrowserModeMismatch)
		}
		reqHost := strings.ToLower(strings.TrimSpace(u.Hostname()))
		reqPortStr := strings.TrimSpace(u.Port())
		reqPort, cerr := strconv.Atoi(reqPortStr)
		if cerr != nil || !strings.EqualFold(reqHost, appHost) || reqPort != appPort {
			return nil, fmt.Errorf("%w: 승인된 오리진(%s) 외부 이동 차단 (%s)", ErrBrowserLocalOriginMismatch, approvedOrigin, trimmed)
		}
		return u, nil

	default:
		return nil, ErrBrowserDisabled
	}
}

// ValidateSubresourceURL enforces RISK-12 read-only & 2-mode subresource isolation
// across proxy and CDP Fetch.requestPaused interception.
func ValidateSubresourceURL(
	ctx context.Context,
	mode BrowserMode,
	approvedOrigin string,
	rawURL string,
	resourceType string,
	method string,
	reqHeaders map[string]string,
	resolve search.IPResolver,
) error {
	if mode == ModeOff {
		return ErrBrowserDisabled
	}
	if !IsAllowedReadOnlyMethod(method, reqHeaders) {
		return fmt.Errorf("%w: HTTP 메서드 %q는 차단됩니다", ErrBrowserWriteBlocked, method)
	}
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return fmt.Errorf("%w: 빈 요청 URL 차단", ErrBrowserSSRFBlocked)
	}
	if strings.EqualFold(trimmed, "about:blank") {
		return nil
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("%w: 잘못된 URL (%v)", ErrBrowserSSRFBlocked, err)
	}
	if u.User != nil || strings.Contains(u.Host, "@") {
		return fmt.Errorf("%w: 자격증명 포함 URL 차단", ErrBrowserSSRFBlocked)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	resType := strings.ToLower(strings.TrimSpace(resourceType))
	isDoc := resType == "document" || resType == "navigation" || resType == "sub_frame" || resType == "iframe"

	if isForbiddenBrowserScheme(scheme) {
		return fmt.Errorf("%w: 금지된 스킴 %q", ErrBrowserSSRFBlocked, scheme)
	}
	if scheme == "data" || scheme == "blob" {
		if isDoc {
			return fmt.Errorf("%w: 최상위/프레임 %s 네비게이션 차단", ErrBrowserSSRFBlocked, scheme)
		}
		return nil
	}
	if resType == "document" || resType == "navigation" {
		_, navErr := ValidateNavigationURL(ctx, mode, approvedOrigin, trimmed, resolve)
		return navErr
	}

	switch mode {
	case ModeExternalWeb:
		if scheme != "https" {
			return fmt.Errorf("%w: 외부 웹 서브요청은 https://만 허용됩니다 (%s)", ErrBrowserSSRFBlocked, scheme)
		}
		if port := strings.TrimSpace(u.Port()); port != "" && port != "443" {
			return fmt.Errorf("%w: 외부 웹 서브요청 비표준 포트 차단 (%s)", ErrBrowserSSRFBlocked, port)
		}
		if _, _, verr := search.ValidateExtractURL(ctx, "browser", trimmed, resolve); verr != nil {
			return fmt.Errorf("%w: %v", ErrBrowserSSRFBlocked, verr)
		}
		return nil

	case ModeLocalPreview:
		_, appHost, appPort, oerr := NormalizeLocalPreviewOrigin(approvedOrigin)
		if oerr != nil {
			return oerr
		}
		reqHost := strings.ToLower(strings.TrimSpace(u.Hostname()))
		switch scheme {
		case "http", "ws":
			if scheme == "ws" && resType != "" && resType != "websocket" {
				return fmt.Errorf("%w: WebSocket 외 요청의 ws:// 차단", ErrBrowserSSRFBlocked)
			}
			reqPort, perr := strconv.Atoi(strings.TrimSpace(u.Port()))
			if perr != nil || !strings.EqualFold(reqHost, appHost) || reqPort != appPort {
				if isLocalOrNonPublicLiteral(reqHost) {
					return fmt.Errorf("%w: 타 로컬/사설 포트 접근 차단 (%s)", ErrBrowserLocalOriginMismatch, trimmed)
				}
				return fmt.Errorf("%w: 비승인 평문 %s 서브요청 차단 (%s)", ErrBrowserSSRFBlocked, scheme, trimmed)
			}
			return nil
		case "https":
			if isDoc {
				return fmt.Errorf("%w: 로컬 프리뷰 내부 외부 https:// 프레임 차단", ErrBrowserLocalOriginMismatch)
			}
			if port := strings.TrimSpace(u.Port()); port != "" && port != "443" {
				return fmt.Errorf("%w: 외부 HTTPS 서브요청 비표준 포트 차단 (%s)", ErrBrowserSSRFBlocked, port)
			}
			if _, _, verr := search.ValidateExtractURL(ctx, "browser", trimmed, resolve); verr != nil {
				return fmt.Errorf("%w: %v", ErrBrowserSSRFBlocked, verr)
			}
			return nil
		default:
			return fmt.Errorf("%w: 비허용 스킴 %q", ErrBrowserSSRFBlocked, scheme)
		}

	default:
		return ErrBrowserDisabled
	}
}

// IsSafeClickTarget runs the fail-closed 6-step allow-list validation before browser_interact click_safe.
func IsSafeClickTarget(t SafeTargetInfo, mode BrowserMode, approvedOrigin, pageOrigin string) (bool, string) {
	if strings.TrimSpace(t.TargetID) == "" || t.Disabled || !t.Visible {
		return false, "존재하지 않거나 비활성/비가시 요소입니다"
	}
	if t.ContentEdit {
		return false, "편집 가능한(contenteditable) 요소 클릭은 차단됩니다"
	}

	tag := strings.ToLower(strings.TrimSpace(t.Tag))
	role := strings.ToLower(strings.TrimSpace(t.Role))
	inputType := strings.ToLower(strings.TrimSpace(t.InputType))
	targetAttr := strings.ToLower(strings.TrimSpace(t.TargetAttr))
	href := strings.TrimSpace(t.Href)

	switch tag {
	case "input", "textarea", "select", "option", "optgroup", "form", "label":
		return false, fmt.Sprintf("폼/입력 요소 <%s> 클릭은 비파괴 정책에 의해 차단됩니다", tag)
	}
	if role == "textbox" || role == "searchbox" || role == "combobox" || role == "listbox" || role == "spinbutton" || role == "slider" {
		return false, fmt.Sprintf("입력 역할(role=%q) 요소는 차단됩니다", role)
	}
	if inputType == "submit" || inputType == "reset" {
		return false, fmt.Sprintf("type=%q 버튼은 차단됩니다", inputType)
	}
	if tag == "button" && t.InsideForm && inputType != "button" {
		return false, "폼 내부의 기본 submit 가능 버튼은 차단됩니다 (type='button' 필요)"
	}

	nameLower := strings.ToLower(strings.TrimSpace(t.Name))
	if reDestructiveEnglish.MatchString(nameLower) || reDestructiveKorean.MatchString(nameLower) {
		return false, "상태 변경 또는 파괴적 라벨이 포함된 컨트롤은 차단됩니다"
	}

	if tag == "a" || role == "link" {
		if t.HasDownload {
			return false, "파일 다운로드 링크는 차단됩니다"
		}
		if targetAttr == "_blank" {
			return false, "새 탭/창(_blank) 열기 링크는 차단됩니다"
		}
		if href != "" && !strings.HasPrefix(href, "#") {
			u, err := url.Parse(href)
			if err != nil {
				return false, "유효하지 않은 링크 대상입니다"
			}
			if isForbiddenBrowserScheme(u.Scheme) || strings.EqualFold(u.Scheme, "data") || strings.EqualFold(u.Scheme, "blob") {
				return false, "비허용 스킴 링크는 차단됩니다"
			}
			if u.Scheme != "" || u.Host != "" {
				linkOrigin := OriginKey(href)
				if linkOrigin == "" {
					return false, "오리진을 확인할 수 없는 링크입니다"
				}
				switch mode {
				case ModeLocalPreview:
					appKey := OriginKey(approvedOrigin)
					if appKey == "" || !strings.EqualFold(linkOrigin, appKey) {
						return false, "승인된 로컬 프리뷰 오리진 외부 링크는 차단됩니다"
					}
				case ModeExternalWeb:
					pageKey := OriginKey(pageOrigin)
					if pageKey != "" && !strings.EqualFold(linkOrigin, pageKey) {
						return false, "외부 웹 출처 보호를 위해 타 도메인 링크 클릭은 차단됩니다 (browser_open 사용)"
					}
				default:
					return false, "브라우저 모드가 꺼져 있습니다"
				}
			}
		}
		return true, ""
	}

	// Explicit non-mutating UI widget allow-list.
	if role == "tab" || role == "switch" || strings.TrimSpace(t.AriaExpanded) != "" || tag == "summary" || tag == "button" {
		return true, ""
	}
	return false, fmt.Sprintf("비파괴 허용 목록(tab/accordion/summary/button/safe link)에 속하지 않는 요소 <%s role=%q> 입니다", tag, role)
}
