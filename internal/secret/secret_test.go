package secret

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"codementor/internal/session"
)

func encodeB64(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

func testSalt(fill byte) []byte {
	s := make([]byte, 32)
	for i := range s {
		s[i] = fill + byte(i)
	}
	return s
}

func TestDPAPIVaultRoundTripAndZeroing(t *testing.T) {
	protector, err := NewDPAPIProtectorWithSalt(testSalt(0x11))
	if err != nil {
		t.Fatalf("NewDPAPIProtectorWithSalt: %v", err)
	}

	vaultPath := filepath.Join(t.TempDir(), "vault.bin")
	vault := NewVault(vaultPath, protector)

	rawSecret := "AIzaSyTestSecretKeyValue123456789c2F"
	inputBuf := []byte("  " + rawSecret + "\n")

	status, err := vault.SetKey(session.ProviderGemini, inputBuf, "https://generativelanguage.googleapis.com")
	if err != nil {
		t.Fatalf("SetKey: %v", err)
	}
	// Verify caller input buffer was wiped.
	for i, b := range inputBuf {
		if b != 0 {
			t.Fatalf("inputBuf[%d] not zeroed: %d", i, b)
		}
	}
	if !status.Configured || status.MaskedHint != "AIza••••9c2F" {
		t.Fatalf("unexpected SecretStatus: %+v", status)
	}

	// Verify vault.bin on disk contains NO plaintext key.
	diskBytes, err := os.ReadFile(vaultPath)
	if err != nil {
		t.Fatalf("read vault.bin: %v", err)
	}
	if strings.Contains(string(diskBytes), rawSecret) {
		t.Fatal("vault.bin must never contain plaintext API key")
	}

	// Verify short key masking (<10 chars -> ••••••••).
	shortStatus, err := vault.SetKey(session.ProviderOpenAICompat, []byte("shortkey"), "https://api.openai.com")
	if err != nil {
		t.Fatalf("SetKey short: %v", err)
	}
	if shortStatus.MaskedHint != "••••••••" {
		t.Fatalf("expected 8 bullets for short key, got %q", shortStatus.MaskedHint)
	}

	// Verify GetStatuses returns safe summaries only.
	statuses, err := vault.GetStatuses(session.DefaultConfig().Endpoints)
	if err != nil {
		t.Fatalf("GetStatuses: %v", err)
	}
	if len(statuses) != 3 || !statuses[0].Configured || statuses[2].Configured {
		t.Fatalf("unexpected GetStatuses: %+v", statuses)
	}

	// Verify WithDecryptedKey passes plaintext inside callback and zeroes buffer afterward.
	var captured []byte
	err = vault.WithDecryptedKey(session.ProviderGemini, func(key []byte) error {
		if string(key) != rawSecret {
			t.Fatalf("expected %q, got %q", rawSecret, string(key))
		}
		captured = key
		return nil
	})
	if err != nil {
		t.Fatalf("WithDecryptedKey: %v", err)
	}
	if !bytes.Equal(captured, make([]byte, len(rawSecret))) {
		t.Fatalf("expected decrypted slice to be zeroed after callback, got %v", captured)
	}

	// Different salt cannot decrypt the stored ciphertext.
	wrongProtector, err := NewDPAPIProtectorWithSalt(testSalt(0x88))
	if err != nil {
		t.Fatalf("NewDPAPIProtectorWithSalt wrong: %v", err)
	}
	wrongVault := NewVault(vaultPath, wrongProtector)
	err = wrongVault.WithDecryptedKey(session.ProviderGemini, func(key []byte) error {
		t.Fatal("callback must not run on wrong entropy")
		return nil
	})
	if !errors.Is(err, ErrVaultUnreadable) {
		t.Fatalf("expected ErrVaultUnreadable with wrong salt, got %v", err)
	}

	// DeleteKey removes entry cleanly.
	delStatus, err := vault.DeleteKey(session.ProviderGemini, "https://generativelanguage.googleapis.com")
	if err != nil {
		t.Fatalf("DeleteKey: %v", err)
	}
	if delStatus.Configured {
		t.Fatal("expected Configured=false after DeleteKey")
	}
	if err := vault.WithDecryptedKey(session.ProviderGemini, func(key []byte) error { return nil }); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("expected ErrKeyNotFound after delete, got %v", err)
	}
}

func TestCorruptVaultRecoveryAndConcurrency(t *testing.T) {
	protector, err := NewDPAPIProtectorWithSalt(testSalt(0x22))
	if err != nil {
		t.Fatalf("NewDPAPIProtectorWithSalt: %v", err)
	}
	vaultPath := filepath.Join(t.TempDir(), "vault.bin")
	if err := os.WriteFile(vaultPath, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatalf("write corrupt vault: %v", err)
	}

	vault := NewVault(vaultPath, protector)
	if _, err := vault.GetStatuses(nil); !errors.Is(err, ErrVaultUnreadable) {
		t.Fatalf("expected ErrVaultUnreadable on corrupt json, got %v", err)
	}
	backup, err := vault.ResetCorruptVault()
	if err != nil {
		t.Fatalf("ResetCorruptVault: %v", err)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("expected backup file at %s: %v", backup, err)
	}

	// Concurrent reads/writes under -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = vault.SetKey(session.ProviderAnthropic, []byte("sk-ant-api03-concurrent-secret"), "https://api.anthropic.com")
			_, _ = vault.GetStatuses(nil)
			_ = vault.WithDecryptedKey(session.ProviderAnthropic, func(k []byte) error {
				if len(k) == 0 {
					t.Error("empty key")
				}
				return nil
			})
		}()
	}
	wg.Wait()
}

func TestSecretRedactor(t *testing.T) {
	cases := []struct {
		name  string
		input string
		leak  string
	}{
		{"Bearer", "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.secret.sig failed", "eyJhbGciOiJIUzI1NiJ9"},
		{"Google", "rejected key AIzaSyD_1234567890abcdefghijk in call", "AIzaSyD_1234567890abcdefghijk"},
		{"OpenAI/Anthropic", "invalid token sk-proj-abcdef1234567890xyz", "sk-proj-abcdef1234567890xyz"},
		{"Header", "x-goog-api-key: myTopSecretHeaderValue999", "myTopSecretHeaderValue999"},
		{"HeaderSub", "X-Subscription-Token: brvSecretSubToken777", "brvSecretSubToken777"},
		{"HeaderPrivate", "PRIVATE-TOKEN=glSecretHeaderValue888", "glSecretHeaderValue888"},
		{"Query", "GET https://example.com/v1?key=secretQueryVal123&foo=bar", "secretQueryVal123"},
		{"GitHubGHP", "token ghp_0123456789abcdef0123456789abcdef", "ghp_0123456789abcdef"},
		{"GitHubFine", "auth github_pat_11AAAAA0000bbbbCCCCddddEEEEffffGGGG", "github_pat_11AAAAA0000"},
		{"GitHubOAuth", "token gho_0123456789abcdef0123456789abcdef", "gho_0123456789abcdef"},
		{"GitHubUser", "token ghu_0123456789abcdef0123456789abcdef", "ghu_0123456789abcdef"},
		{"GitLabPAT", "clone glpat-AbCdEf123456_ghIjKl", "glpat-AbCdEf123456_ghIjKl"},
		{"TavilyKey", "err tvly-dev-abcdef1234567890xyz", "tvly-dev-abcdef1234567890xyz"},
		{"PEMBlock", "key:\n-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAA=\n-----END OPENSSH PRIVATE KEY-----\nend", "b3BlbnNzaC1rZXktdjEAAAA="},
		{"URLCreds", "fatal: unable to access 'https://alice:SuperSecretPass!@gitlab.com/org/repo.git/'", "SuperSecretPass!"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sanitized := Sanitize(tc.input)
			if strings.Contains(sanitized, tc.leak) {
				t.Fatalf("secret leaked in sanitized output: %q", sanitized)
			}
			if !strings.Contains(sanitized, "[REDACTED]") {
				t.Fatalf("expected [REDACTED] marker in %q", sanitized)
			}
		})
	}
}

func TestVaultV2MigrationAndSlotOperations(t *testing.T) {
	protector, err := NewDPAPIProtectorWithSalt(testSalt(0x33))
	if err != nil {
		t.Fatalf("NewDPAPIProtectorWithSalt: %v", err)
	}

	// Build a v1 ciphertext under an unprefixed "gemini" key.
	cipherGemini, err := protector.Protect([]byte("AIzaLegacyGeminiSecret9999"))
	if err != nil {
		t.Fatal(err)
	}
	v1VaultPath := filepath.Join(t.TempDir(), "vault.bin")
	v1JSON := `{
  "version": 1,
  "entries": {
    "gemini": {
      "cipherB64": "` + strings.TrimSpace(encodeB64(cipherGemini)) + `",
      "maskedHint": "AIza••••9999",
      "updatedAt": "2026-11-28T10:00:00+09:00"
    }
  }
}`
	if err := os.WriteFile(v1VaultPath, []byte(v1JSON), 0o600); err != nil {
		t.Fatal(err)
	}

	vault := NewVault(v1VaultPath, protector)

	// 1. V1 legacy key is transparently accessible via both WithDecryptedKey and WithDecryptedSlot("llm:gemini").
	if err := vault.WithDecryptedKey(session.ProviderGemini, func(key []byte) error {
		if string(key) != "AIzaLegacyGeminiSecret9999" {
			t.Fatalf("unexpected migrated gemini key: %q", string(key))
		}
		return nil
	}); err != nil {
		t.Fatalf("WithDecryptedKey after v1 load: %v", err)
	}

	// 2. Writing a search slot and git PAT upgrades vault.bin atomically to version 2 while keeping llm:gemini intact.
	stExa, err := vault.SetSlot(SearchSlot("exa"), []byte("exa-secret-key-123456"))
	if err != nil {
		t.Fatalf("SetSlot search:exa: %v", err)
	}
	if !stExa.Configured || stExa.Slot != "search:exa" || stExa.MaskedHint != "exa-••••3456" {
		t.Fatalf("unexpected SlotStatus: %+v", stExa)
	}
	if _, err := vault.SetSlot(GitPATSlot("github.com"), []byte("ghp_1234567890abcdefghij1234")); err != nil {
		t.Fatalf("SetSlot git:pat:github.com: %v", err)
	}

	diskBytes, err := os.ReadFile(v1VaultPath)
	if err != nil {
		t.Fatal(err)
	}
	diskStr := string(diskBytes)
	if !strings.Contains(diskStr, `"version": 2`) || !strings.Contains(diskStr, `"llm:gemini"`) || !strings.Contains(diskStr, `"search:exa"`) || !strings.Contains(diskStr, `"git:pat:github.com"`) {
		t.Fatalf("expected v2 namespaced slots in vault.bin, got:\n%s", diskStr)
	}
	if strings.Contains(diskStr, `"gemini":`) {
		t.Fatalf("expected legacy unprefixed 'gemini' key removed on v2 write, got:\n%s", diskStr)
	}

	// Reload cleanly and verify all slots remain decryptable.
	vault2 := NewVault(v1VaultPath, protector)
	if err := vault2.WithDecryptedSlot("llm:gemini", func(k []byte) error {
		if string(k) != "AIzaLegacyGeminiSecret9999" {
			t.Fatalf("unexpected reloaded gemini key: %q", string(k))
		}
		return nil
	}); err != nil {
		t.Fatalf("WithDecryptedSlot llm:gemini: %v", err)
	}
	if err := vault2.WithDecryptedSlot("search:exa", func(k []byte) error {
		if string(k) != "exa-secret-key-123456" {
			t.Fatalf("unexpected reloaded exa key: %q", string(k))
		}
		return nil
	}); err != nil {
		t.Fatalf("WithDecryptedSlot search:exa: %v", err)
	}

	// 3. Invalid slot names must be rejected.
	for _, badSlot := range []string{"bad", "llm:unknown", "search:unknown", "git:pat:", "git:pat:../evil", "git:ssh_passphrase:bad host"} {
		if _, err := vault2.SetSlot(badSlot, []byte("secret-value")); !errors.Is(err, ErrInvalidSlot) {
			t.Fatalf("expected ErrInvalidSlot for %q, got %v", badSlot, err)
		}
	}
}

func TestRedactorSingleTokenAndSSHCredentials(t *testing.T) {
	samples := []struct {
		in      string
		mustNot string
		mustHas string
	}{
		{
			in:      "fetch https://mytoken12345@gitlab.corp/a/b.git failed",
			mustNot: "mytoken12345",
			mustHas: "[REDACTED]",
		},
		{
			in:      "push ssh://deployuser:s3cr3tPass@git.corp:2222/org/repo.git error",
			mustNot: "s3cr3tPass",
			mustHas: "[REDACTED]",
		},
	}
	for _, tc := range samples {
		out := Sanitize(tc.in)
		if strings.Contains(out, tc.mustNot) || !strings.Contains(out, tc.mustHas) {
			t.Fatalf("Sanitize(%q) = %q, expected %q redacted", tc.in, out, tc.mustNot)
		}
	}

	sshNormal := "cloning ssh://git@github.com/org/repo.git and git@github.com:org/repo.git"
	if got := Sanitize(sshNormal); got != sshNormal {
		t.Fatalf("expected standard ssh://git@ URL untouched, got %q", got)
	}
}
