package secret

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"codementor/internal/session"
)

var (
	// ErrVaultUnreadable indicates vault.bin is corrupted or encrypted under another Windows user/salt.
	ErrVaultUnreadable = errors.New("vault is corrupted or cannot be decrypted in current user context")
	// ErrKeyNotFound indicates no API key is configured for the requested provider.
	ErrKeyNotFound = errors.New("provider API key is not configured")
	// ErrEmptyKey indicates an empty or whitespace-only API key was supplied.
	ErrEmptyKey = errors.New("API key must not be empty")
	// ErrInvalidProvider indicates an unrecognized ProviderID.
	ErrInvalidProvider = errors.New("invalid provider ID")
)

// Protector abstracts OS-backed at-rest secret encryption (Windows DPAPI first).
type Protector interface {
	Protect(plain []byte) ([]byte, error)
	Unprotect(cipher []byte) ([]byte, error)
}

// SecretStatus is the non-secret summary safe to expose to the WebView UI.
// Spec: §11.2, §17 (WebView Secret-Free Boundary).
type SecretStatus struct {
	Provider   session.ProviderID `json:"provider"`
	Configured bool               `json:"configured"`
	MaskedHint string             `json:"maskedHint"`
	BaseURL    string             `json:"baseURL"`
	UpdatedAt  string             `json:"updatedAt"`
}

type vaultEnvelope struct {
	Version int                             `json:"version"`
	Entries map[session.ProviderID]vaultEntry `json:"entries"`
}

type vaultEntry struct {
	CipherB64  string `json:"cipherB64"`
	MaskedHint string `json:"maskedHint"`
	UpdatedAt  string `json:"updatedAt"`
}

// Vault stores provider API keys encrypted at rest in vault.bin and performs
// Just-In-Time decryption with immediate zeroing on completion.
type Vault struct {
	path      string
	protector Protector
	mu        sync.Mutex
}

// NewVault constructs a Vault backed by vaultPath and protector.
func NewVault(vaultPath string, protector Protector) *Vault {
	return &Vault{
		path:      vaultPath,
		protector: protector,
	}
}

// SetKey encrypts rawKey into vault.bin and wipes rawKey before returning.
func (v *Vault) SetKey(provider session.ProviderID, rawKey []byte, baseURL string) (SecretStatus, error) {
	defer ZeroBytes(rawKey)

	if !session.IsValidProvider(provider) {
		return SecretStatus{}, ErrInvalidProvider
	}

	trimmed := bytes.TrimSpace(rawKey)
	if len(trimmed) == 0 {
		return SecretStatus{}, ErrEmptyKey
	}
	keyCopy := make([]byte, len(trimmed))
	copy(keyCopy, trimmed)
	defer ZeroBytes(keyCopy)

	cipherBytes, err := v.protector.Protect(keyCopy)
	if err != nil {
		return SecretStatus{}, fmt.Errorf("protect API key: %w", err)
	}

	hint := MaskKeyHint(keyCopy)
	now := time.Now().Format(time.RFC3339)

	v.mu.Lock()
	defer v.mu.Unlock()

	env, err := v.readEnvelopeLocked()
	if err != nil {
		return SecretStatus{}, err
	}
	env.Entries[provider] = vaultEntry{
		CipherB64:  base64.StdEncoding.EncodeToString(cipherBytes),
		MaskedHint: hint,
		UpdatedAt:  now,
	}
	if err := v.writeEnvelopeLocked(env); err != nil {
		return SecretStatus{}, err
	}

	return SecretStatus{
		Provider:   provider,
		Configured: true,
		MaskedHint: hint,
		BaseURL:    baseURL,
		UpdatedAt:  now,
	}, nil
}

// DeleteKey removes the stored key for provider from vault.bin.
func (v *Vault) DeleteKey(provider session.ProviderID, baseURL string) (SecretStatus, error) {
	if !session.IsValidProvider(provider) {
		return SecretStatus{}, ErrInvalidProvider
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	env, err := v.readEnvelopeLocked()
	if err != nil {
		return SecretStatus{}, err
	}
	delete(env.Entries, provider)
	if err := v.writeEnvelopeLocked(env); err != nil {
		return SecretStatus{}, err
	}

	return SecretStatus{
		Provider:   provider,
		Configured: false,
		MaskedHint: "",
		BaseURL:    baseURL,
		UpdatedAt:  "",
	}, nil
}

// GetStatuses returns non-secret status metadata without decrypting stored ciphertexts.
func (v *Vault) GetStatuses(endpoints map[session.ProviderID]string) ([]SecretStatus, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	env, err := v.readEnvelopeLocked()
	if err != nil {
		return nil, err
	}

	providers := session.SupportedProviders()
	statuses := make([]SecretStatus, 0, len(providers))
	for _, p := range providers {
		baseURL := ""
		if endpoints != nil {
			baseURL = endpoints[p]
		}
		entry, ok := env.Entries[p]
		statuses = append(statuses, SecretStatus{
			Provider:   p,
			Configured: ok && entry.CipherB64 != "",
			MaskedHint: entry.MaskedHint,
			BaseURL:    baseURL,
			UpdatedAt:  entry.UpdatedAt,
		})
	}
	return statuses, nil
}

// WithDecryptedKey performs JIT decryption for provider into a mutable []byte slice,
// passes it to fn, and zeroes the plaintext buffer immediately upon return.
// Spec: §17.2.
func (v *Vault) WithDecryptedKey(provider session.ProviderID, fn func(key []byte) error) error {
	if !session.IsValidProvider(provider) {
		return ErrInvalidProvider
	}

	v.mu.Lock()
	env, err := v.readEnvelopeLocked()
	if err != nil {
		v.mu.Unlock()
		return err
	}
	entry, ok := env.Entries[provider]
	v.mu.Unlock()

	if !ok || entry.CipherB64 == "" {
		return ErrKeyNotFound
	}

	cipherBytes, err := base64.StdEncoding.DecodeString(entry.CipherB64)
	if err != nil {
		return fmt.Errorf("%w: invalid base64 ciphertext", ErrVaultUnreadable)
	}

	plain, err := v.protector.Unprotect(cipherBytes)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrVaultUnreadable, err)
	}
	defer ZeroBytes(plain)

	return fn(plain)
}

// ResetCorruptVault backs up an unreadable vault.bin and writes a clean empty vault.
// Spec: §12.3.
func (v *Vault) ResetCorruptVault() (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	var backupPath string
	if _, err := os.Stat(v.path); err == nil {
		backupPath = fmt.Sprintf("%s.corrupt.%d", v.path, time.Now().Unix())
		if err := os.Rename(v.path, backupPath); err != nil {
			return "", fmt.Errorf("backup corrupt vault: %w", err)
		}
	}

	empty := vaultEnvelope{
		Version: 1,
		Entries: map[session.ProviderID]vaultEntry{},
	}
	if err := v.writeEnvelopeLocked(empty); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}

func (v *Vault) readEnvelopeLocked() (vaultEnvelope, error) {
	raw, err := os.ReadFile(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return vaultEnvelope{
			Version: 1,
			Entries: map[session.ProviderID]vaultEntry{},
		}, nil
	}
	if err != nil {
		return vaultEnvelope{}, fmt.Errorf("read vault.bin: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return vaultEnvelope{
			Version: 1,
			Entries: map[session.ProviderID]vaultEntry{},
		}, nil
	}

	var env vaultEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return vaultEnvelope{}, fmt.Errorf("%w: %v", ErrVaultUnreadable, err)
	}
	if env.Entries == nil {
		env.Entries = map[session.ProviderID]vaultEntry{}
	}
	return env, nil
}

func (v *Vault) writeEnvelopeLocked(env vaultEnvelope) error {
	if env.Version == 0 {
		env.Version = 1
	}
	data, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal vault.bin: %w", err)
	}
	return session.AtomicWriteFile(v.path, data, 0o600)
}
