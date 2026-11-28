package secret

import "runtime"

// ZeroBytes overwrites every byte in b with zeros and keeps the slice alive past the wipe
// so sensitive material does not linger in reusable Go buffers.
// Spec: §17.2, ADR-002.
func ZeroBytes(b []byte) {
	if len(b) == 0 {
		return
	}
	clear(b)
	runtime.KeepAlive(b)
}

// MaskKeyHint produces a non-sensitive UI hint from key bytes without storing plaintext.
// Spec: §13.4: len >= 10 -> prefix(4) + "••••" + suffix(4); len < 10 -> "••••••••".
func MaskKeyHint(key []byte) string {
	n := len(key)
	if n < 10 {
		return "••••••••"
	}
	return string(key[:4]) + "••••" + string(key[n-4:])
}
