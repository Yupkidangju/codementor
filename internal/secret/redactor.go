package secret

import "regexp"

var (
	reBearer      = regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._\-/+]+=*`)
	reGoogleKey   = regexp.MustCompile(`AIza[0-9A-Za-z\-_]{20,}`)
	reSkKey       = regexp.MustCompile(`sk-[A-Za-z0-9\-_]{16,}`)
	reHeaderKV    = regexp.MustCompile(`(?i)(x-goog-api-key|x-api-key)(\s*[:=]\s*)([^\s"']+)`)
	reQueryKey    = regexp.MustCompile(`(?i)([?&]key=)[^&\s"']+`)
)

// Sanitize masks API keys, authorization headers, and key query parameters in logs or errors.
// Spec: §17.4.
func Sanitize(s string) string {
	if s == "" {
		return ""
	}
	out := reBearer.ReplaceAllString(s, "Bearer [REDACTED]")
	out = reGoogleKey.ReplaceAllString(out, "[REDACTED]")
	out = reSkKey.ReplaceAllString(out, "[REDACTED]")
	out = reHeaderKV.ReplaceAllString(out, "$1$2[REDACTED]")
	out = reQueryKey.ReplaceAllString(out, "${1}[REDACTED]")
	return out
}
