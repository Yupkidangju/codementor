package secret

import "regexp"

var (
	rePEMPrivateKey      = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	reURLCreds           = regexp.MustCompile(`(?i)(https?://)([^/\s:@]+):([^/\s@]+)@`)
	reHTTPURLSingleToken = regexp.MustCompile(`(?i)(https?://)([^/\s:@]+)@`)
	reSSHURLCreds        = regexp.MustCompile(`(?i)(ssh://)([^/\s:@]+):([^/\s@]+)@`)
	reBearer             = regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._\-/+]+=*`)
	reGoogleKey          = regexp.MustCompile(`AIza[0-9A-Za-z\-_]{20,}`)
	reSkKey              = regexp.MustCompile(`sk-[A-Za-z0-9\-_]{16,}`)
	reTavilyKey          = regexp.MustCompile(`\btvly-(?:dev-|prod-)?[A-Za-z0-9_\-]{16,}\b`)
	reGitHubToken        = regexp.MustCompile(`\b(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|gho_[A-Za-z0-9]{20,}|ghu_[A-Za-z0-9]{20,})\b`)
	reGitLabToken        = regexp.MustCompile(`\bglpat-[A-Za-z0-9_\-]{16,}\b`)
	reHeaderKV           = regexp.MustCompile(`(?i)(x-goog-api-key|x-api-key|x-subscription-token|private-token)(\s*[:=]\s*)([^\s"']+)`)
	reQueryKey           = regexp.MustCompile(`(?i)([?&]key=)[^&\s"']+`)
)

// Sanitize masks API keys, PATs, PEM private key blocks, URL credentials, authorization headers,
// and key query parameters in logs, errors, search queries, and Git stderr output.
// Spec: §17.4.
func Sanitize(s string) string {
	if s == "" {
		return ""
	}
	out := rePEMPrivateKey.ReplaceAllString(s, "[REDACTED]")
	out = reURLCreds.ReplaceAllString(out, "${1}[REDACTED]:[REDACTED]@")
	out = reHTTPURLSingleToken.ReplaceAllString(out, "${1}[REDACTED]@")
	out = reSSHURLCreds.ReplaceAllString(out, "${1}[REDACTED]:[REDACTED]@")
	out = reBearer.ReplaceAllString(out, "Bearer [REDACTED]")
	out = reGoogleKey.ReplaceAllString(out, "[REDACTED]")
	out = reSkKey.ReplaceAllString(out, "[REDACTED]")
	out = reTavilyKey.ReplaceAllString(out, "[REDACTED]")
	out = reGitHubToken.ReplaceAllString(out, "[REDACTED]")
	out = reGitLabToken.ReplaceAllString(out, "[REDACTED]")
	out = reHeaderKV.ReplaceAllString(out, "$1$2[REDACTED]")
	out = reQueryKey.ReplaceAllString(out, "${1}[REDACTED]")
	return out
}
