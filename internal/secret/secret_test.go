package secret

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"codementor/internal/session"
)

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
		{"Query", "GET https://example.com/v1?key=secretQueryVal123&foo=bar", "secretQueryVal123"},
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
