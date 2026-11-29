package gitremote

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"codementor/internal/session"
	"codementor/internal/workspace"
)

var (
	reSCPLike     = regexp.MustCompile(`^([a-zA-Z0-9._-]+)@([a-zA-Z0-9.-]+):(.+)$`)
	reSafeSSHUser = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	reSafeHost    = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,252}$`)
	reSafeSegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// ParseRepoURL validates and normalizes GitHub, GitLab (including nested subgroups & /-/tree/),
// and SSH (git@ and ssh://) URLs. It strictly rejects http://, embedded user/pass credentials,
// option-injection prefixes, percent-encoded escapes, and traversal segments.
func ParseRepoURL(rawURL, branchOverride string, hosts []session.GitHostConfig) (ParsedRepoURL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ParsedRepoURL{}, fmt.Errorf("%s: 저장소 URL을 입력하세요", ErrCodeGitInvalidURL)
	}
	if strings.HasPrefix(trimmed, "-") || strings.ContainsAny(trimmed, " \t\r\n\x00\\") {
		return ParsedRepoURL{}, fmt.Errorf("%s: URL에 공백·백슬래시·제어문자 또는 '-' 접두어를 포함할 수 없습니다", ErrCodeGitInvalidURL)
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return ParsedRepoURL{}, fmt.Errorf("%s: URL에 제어문자를 포함할 수 없습니다", ErrCodeGitInvalidURL)
		}
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") {
		return ParsedRepoURL{}, fmt.Errorf("%s: 평문 http:// 원격 Git URL은 보안상 차단됩니다 (https:// 또는 ssh 사용)", ErrCodeGitInvalidURL)
	}
	if strings.HasPrefix(lower, "ext::") || strings.HasPrefix(lower, "file://") {
		return ParsedRepoURL{}, fmt.Errorf("%s: 허용되지 않은 원격 프로토콜입니다", ErrCodeGitInvalidURL)
	}

	var parsed ParsedRepoURL
	parsed.RawURL = trimmed

	if !strings.Contains(trimmed, "://") {
		if m := reSCPLike.FindStringSubmatch(trimmed); len(m) == 4 {
			user := m[1]
			host := strings.ToLower(strings.TrimSpace(m[2]))
			if strings.HasPrefix(user, "-") || !reSafeSSHUser.MatchString(user) || !reSafeHost.MatchString(host) || strings.Contains(host, "..") {
				return ParsedRepoURL{}, fmt.Errorf("%s: 유효하지 않은 SSH 호스트/사용자 형식입니다", ErrCodeGitInvalidURL)
			}
			if strings.Contains(m[3], "%") {
				return ParsedRepoURL{}, fmt.Errorf("%s: SSH 경로에 퍼센트 인코딩(%%)을 허용하지 않습니다", ErrCodeGitInvalidURL)
			}
			slug, _, err := parseRepoPathSegments(strings.Split(strings.Trim(m[3], "/"), "/"), true)
			if err != nil {
				return ParsedRepoURL{}, err
			}
			parsed.Scheme = "ssh"
			parsed.Host = host
			parsed.Port = 22
			parsed.RepoSlug = slug
			parsed.CleanURL = fmt.Sprintf("%s@%s:%s.git", user, host, slug)
		} else {
			return ParsedRepoURL{}, fmt.Errorf("%s: https:// 또는 SSH(git@host:owner/repo.git) 형식의 URL을 입력하세요", ErrCodeGitInvalidURL)
		}
	} else {
		u, err := url.Parse(trimmed)
		if err != nil {
			return ParsedRepoURL{}, fmt.Errorf("%s: URL 구문 오류: %w", ErrCodeGitInvalidURL, err)
		}
		if u.RawQuery != "" || u.Fragment != "" {
			return ParsedRepoURL{}, fmt.Errorf("%s: URL 쿼리(?) 또는 프래그먼트(#)는 허용되지 않습니다", ErrCodeGitInvalidURL)
		}
		scheme := strings.ToLower(u.Scheme)
		host := strings.ToLower(strings.TrimSpace(u.Hostname()))
		if host == "" || !reSafeHost.MatchString(host) || strings.Contains(host, "..") {
			return ParsedRepoURL{}, fmt.Errorf("%s: 호스트명이 유효하지 않습니다", ErrCodeGitInvalidURL)
		}

		port := 0
		if pStr := u.Port(); pStr != "" {
			pVal, pErr := strconv.Atoi(pStr)
			if pErr != nil || pVal <= 0 || pVal > 65535 {
				return ParsedRepoURL{}, fmt.Errorf("%s: 포트 번호가 유효하지 않습니다", ErrCodeGitInvalidURL)
			}
			port = pVal
		}

		switch scheme {
		case "https":
			if u.User != nil {
				return ParsedRepoURL{}, fmt.Errorf("%s: HTTPS URL 안에 사용자명 또는 토큰/비밀번호를 포함할 수 없습니다", ErrCodeGitInvalidURL)
			}
			if port == 0 {
				port = 443
			}
			segs := splitNonEmpty(u.Path)
			slug, urlBranch, pErr := parseRepoPathSegments(segs, false)
			if pErr != nil {
				return ParsedRepoURL{}, pErr
			}
			hostPort := host
			if port != 443 {
				hostPort = fmt.Sprintf("%s:%d", host, port)
			}
			parsed.Scheme = "https"
			parsed.Host = host
			parsed.Port = port
			parsed.RepoSlug = slug
			parsed.Branch = urlBranch
			parsed.CleanURL = fmt.Sprintf("https://%s/%s.git", hostPort, slug)

		case "ssh":
			if u.User == nil || u.User.Username() == "" {
				return ParsedRepoURL{}, fmt.Errorf("%s: ssh:// URL에는 git@ 같은 사용자명이 필요합니다", ErrCodeGitInvalidURL)
			}
			if _, hasPass := u.User.Password(); hasPass {
				return ParsedRepoURL{}, fmt.Errorf("%s: URL 안에 비밀번호를 포함할 수 없습니다", ErrCodeGitInvalidURL)
			}
			if strings.Contains(trimmed, "%") || strings.Contains(u.User.String(), "%") || strings.Contains(u.RawPath, "%") {
				return ParsedRepoURL{}, fmt.Errorf("%s: ssh:// URL에 퍼센트 인코딩(%%)을 허용하지 않습니다", ErrCodeGitInvalidURL)
			}
			user := u.User.Username()
			if strings.HasPrefix(user, "-") || !reSafeSSHUser.MatchString(user) {
				return ParsedRepoURL{}, fmt.Errorf("%s: 유효하지 않은 SSH 사용자명입니다", ErrCodeGitInvalidURL)
			}
			if port == 0 {
				port = 22
			}
			segs := splitNonEmpty(u.Path)
			slug, _, pErr := parseRepoPathSegments(segs, true)
			if pErr != nil {
				return ParsedRepoURL{}, pErr
			}
			portSuffix := ""
			if port != 22 {
				portSuffix = fmt.Sprintf(":%d", port)
			}
			parsed.Scheme = "ssh"
			parsed.Host = host
			parsed.Port = port
			parsed.RepoSlug = slug
			parsed.CleanURL = fmt.Sprintf("ssh://%s@%s%s/%s.git", user, host, portSuffix, slug)

		default:
			return ParsedRepoURL{}, fmt.Errorf("%s: https:// 또는 ssh:// 프로토콜만 지원합니다", ErrCodeGitInvalidURL)
		}
	}

	if br := strings.TrimSpace(branchOverride); br != "" {
		if err := ValidateBranchName(br); err != nil {
			return ParsedRepoURL{}, err
		}
		parsed.Branch = br
	} else if parsed.Branch != "" {
		if err := ValidateBranchName(parsed.Branch); err != nil {
			return ParsedRepoURL{}, err
		}
	}

	parsed.Platform, parsed.GroundingKind = classifyHostPlatform(parsed.Host, hosts)
	return parsed, nil
}

// ValidateBranchName ensures a branch name is safe for CLI git invocations and cache keys.
func ValidateBranchName(branch string) error {
	b := strings.TrimSpace(branch)
	if b == "" {
		return errors.New("branch name is empty")
	}
	if strings.HasPrefix(b, "-") || strings.HasSuffix(b, "/") || strings.HasSuffix(b, ".") || strings.HasSuffix(b, ".lock") {
		return fmt.Errorf("%s: 유효하지 않은 브랜치명입니다: %q", ErrCodeGitInvalidURL, branch)
	}
	if strings.Contains(b, "..") || strings.ContainsAny(b, " \t\r\n\x00\\:~^?*[]@") {
		return fmt.Errorf("%s: 브랜치명에 허용되지 않은 문자가 포함되어 있습니다", ErrCodeGitInvalidURL)
	}
	return nil
}

// CanonicalRemoteEndpoint delegates to session.CanonicalRemoteEndpoint so repository cache keys,
// workspace hashes, and recent remote entries share one exact scheme/host/port/path contract.
func CanonicalRemoteEndpoint(rawOrCleanURL string) string {
	return session.CanonicalRemoteEndpoint(rawOrCleanURL)
}

// ComputeRepoKeyForURL computes the deterministic 16-char hex cache key from canonical remote URL + branch:
// SHA-256(CanonicalRemoteEndpoint(cleanURL) + "@" + branch)[:16].
func ComputeRepoKeyForURL(cleanURL, branch string) string {
	canon := CanonicalRemoteEndpoint(cleanURL)
	if canon == "" {
		return ComputeRepoKey("", "", branch)
	}
	norm := canon + "@" + strings.TrimSpace(branch)
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}

// ComputeRepoKey computes the legacy 16-char hex cache key:
// SHA-256(normalizedHost + "/" + repoSlug + "@" + branch)[:16].
func ComputeRepoKey(host, repoSlug, branch string) string {
	norm := strings.ToLower(strings.TrimSpace(host)) + "/" + strings.TrimSpace(repoSlug) + "@" + strings.TrimSpace(branch)
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}

func splitNonEmpty(path string) []string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseRepoPathSegments(segs []string, sshOnly bool) (slug string, branch string, err error) {
	if len(segs) < 2 {
		return "", "", fmt.Errorf("%s: 소유자/저장소 경로(예: owner/repo)가 필요합니다", ErrCodeGitInvalidURL)
	}

	if !sshOnly {
		// Check GitLab `.../-/tree/<branch...>` pattern first (supports multi-level subgroups).
		for i := 2; i < len(segs); i++ {
			if segs[i] == "-" {
				if i+2 < len(segs) && segs[i+1] == "tree" {
					branch = strings.Join(segs[i+2:], "/")
					segs = segs[:i]
					break
				}
				return "", "", fmt.Errorf("%s: 지원되지 않는 저장소 하위 URL 경로입니다 (/-/tree/<branch>만 허용)", ErrCodeGitInvalidURL)
			}
		}
		// Check GitHub `<owner>/<repo>/tree/<branch...>` pattern.
		if branch == "" && len(segs) >= 4 && segs[2] == "tree" {
			branch = strings.Join(segs[3:], "/")
			segs = segs[:2]
		}
	}

	if len(segs) < 2 {
		return "", "", fmt.Errorf("%s: 소유자/저장소 경로가 불완전합니다", ErrCodeGitInvalidURL)
	}
	lastIdx := len(segs) - 1
	segs[lastIdx] = strings.TrimSuffix(segs[lastIdx], ".git")

	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, "-") || !reSafeSegment.MatchString(seg) {
			return "", "", fmt.Errorf("%s: 유효하지 않은 저장소 경로 세그먼트: %q", ErrCodeGitInvalidURL, seg)
		}
	}
	return strings.Join(segs, "/"), branch, nil
}

func classifyHostPlatform(host string, hosts []session.GitHostConfig) (string, workspace.GroundingKind) {
	hNorm := strings.ToLower(strings.TrimSpace(host))
	platform := ""
	for _, hc := range hosts {
		if strings.EqualFold(strings.TrimSpace(hc.Host), hNorm) {
			plat := strings.ToLower(strings.TrimSpace(hc.Platform))
			if session.IsValidGitPlatform(plat) {
				platform = plat
			}
			break
		}
	}
	if platform == "" {
		switch hNorm {
		case "github.com":
			platform = "github"
		case "gitlab.com":
			platform = "gitlab"
		default:
			platform = "custom"
		}
	}
	switch platform {
	case "github":
		return "github", workspace.GroundingGitHub
	case "gitlab":
		return "gitlab", workspace.GroundingGitLab
	default:
		return "custom", workspace.GroundingGitCustom
	}
}
