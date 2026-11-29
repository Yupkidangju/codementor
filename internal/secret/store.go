package secret

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"codementor/internal/session"
)

const currentVaultVersion = 2

var (
	// ErrVaultUnreadable indicates vault.bin is corrupted or encrypted under another Windows user/salt.
	ErrVaultUnreadable = errors.New("vault is corrupted or cannot be decrypted in current user context")
	// ErrKeyNotFound indicates no secret is configured for the requested slot or provider.
	ErrKeyNotFound = errors.New("provider API key is not configured")
	// ErrEmptyKey indicates an empty or whitespace-only API key was supplied.
	ErrEmptyKey = errors.New("API key must not be empty")
	// ErrInvalidProvider indicates an unrecognized ProviderID.
	ErrInvalidProvider = errors.New("invalid provider ID")
	// ErrInvalidSlot indicates an invalid namespaced vault slot key.
	ErrInvalidSlot = errors.New("invalid vault slot identifier")

	reVaultHost = regexp.MustCompile(`^[a-z0-9][a-z0-9.\-:]{0,254}$`)
)

// Protector abstracts OS-backed at-rest secret encryption (Windows DPAPI first).
type Protector interface {
	Protect(plain []byte) ([]byte, error)
	Unprotect(cipher []byte) ([]byte, error)
}

// SecretStatus is the non-secret LLM provider summary safe to expose to the WebView UI.
// Spec: §11.2, §17 (WebView Secret-Free Boundary).
type SecretStatus struct {
	Provider   session.ProviderID `json:"provider"`
	Configured bool               `json:"configured"`
	MaskedHint string             `json:"maskedHint"`
	BaseURL    string             `json:"baseURL"`
	UpdatedAt  string             `json:"updatedAt"`
}

// SlotStatus is the generic non-secret status summary for any v2 namespaced vault slot
// (`llm:<provider>`, `search:<engine>`, `git:pat:<host>`, `git:ssh_passphrase:<host>`).
type SlotStatus struct {
	Slot       string `json:"slot"`
	Configured bool   `json:"configured"`
	MaskedHint string `json:"maskedHint"`
	UpdatedAt  string `json:"updatedAt"`
}

type vaultEnvelope struct {
	Version int                   `json:"version"`
	Entries map[string]vaultEntry `json:"entries"`
}

type vaultEntry struct {
	CipherB64  string `json:"cipherB64"`
	MaskedHint string `json:"maskedHint"`
	UpdatedAt  string `json:"updatedAt"`
}

// LLMSlot returns the v2 vault slot name for an LLM provider.
func LLMSlot(provider session.ProviderID) string {
	return "llm:" + string(provider)
}

// SearchSlot returns the v2 vault slot name for a search engine.
func SearchSlot(engineID string) string {
	return "search:" + strings.ToLower(strings.TrimSpace(engineID))
}

// GitPATSlot returns the v2 vault slot name for a host-bound Git PAT.
func GitPATSlot(host string) string {
	return "git:pat:" + strings.ToLower(strings.TrimSpace(host))
}

// GitSSHPassphraseSlot returns the v2 vault slot name for an optional host-bound SSH passphrase.
func GitSSHPassphraseSlot(host string) string {
	return "git:ssh_passphrase:" + strings.ToLower(strings.TrimSpace(host))
}

// ValidateSlot checks whether slot conforms to the v2 vault namespace specification.
func ValidateSlot(slot string) error {
	if strings.HasPrefix(slot, "llm:") {
		prov := session.ProviderID(strings.TrimPrefix(slot, "llm:"))
		if !session.IsValidProvider(prov) {
			return fmt.Errorf("%w: %s", ErrInvalidSlot, slot)
		}
		return nil
	}
	if strings.HasPrefix(slot, "search:") {
		eng := strings.TrimPrefix(slot, "search:")
		if eng == "" || !session.IsValidSearchEngine(eng) {
			return fmt.Errorf("%w: %s", ErrInvalidSlot, slot)
		}
		return nil
	}
	var host string
	switch {
	case strings.HasPrefix(slot, "git:pat:"):
		host = strings.TrimPrefix(slot, "git:pat:")
	case strings.HasPrefix(slot, "git:ssh_passphrase:"):
		host = strings.TrimPrefix(slot, "git:ssh_passphrase:")
	default:
		return fmt.Errorf("%w: %s", ErrInvalidSlot, slot)
	}
	if host == "" || strings.Contains(host, "..") || !reVaultHost.MatchString(host) {
		return fmt.Errorf("%w: invalid host %q", ErrInvalidSlot, host)
	}
	return nil
}

// Vault stores encrypted secrets at rest in vault.bin v2 and performs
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

// SetSlot encrypts rawKey into vault.bin v2 under slot and wipes rawKey before returning.
func (v *Vault) SetSlot(slot string, rawKey []byte) (SlotStatus, error) {
	defer ZeroBytes(rawKey)

	if err := ValidateSlot(slot); err != nil {
		return SlotStatus{}, err
	}

	trimmed := bytes.TrimSpace(rawKey)
	if len(trimmed) == 0 {
		return SlotStatus{}, ErrEmptyKey
	}
	keyCopy := make([]byte, len(trimmed))
	copy(keyCopy, trimmed)
	defer ZeroBytes(keyCopy)

	cipherBytes, err := v.protector.Protect(keyCopy)
	if err != nil {
		return SlotStatus{}, fmt.Errorf("protect secret: %w", err)
	}

	hint := MaskKeyHint(keyCopy)
	now := time.Now().Format(time.RFC3339)

	v.mu.Lock()
	defer v.mu.Unlock()

	env, err := v.readEnvelopeLocked()
	if err != nil {
		return SlotStatus{}, err
	}
	env.Version = currentVaultVersion
	env.Entries[slot] = vaultEntry{
		CipherB64:  base64.StdEncoding.EncodeToString(cipherBytes),
		MaskedHint: hint,
		UpdatedAt:  now,
	}
	if err := v.writeEnvelopeLocked(env); err != nil {
		return SlotStatus{}, err
	}

	return SlotStatus{
		Slot:       slot,
		Configured: true,
		MaskedHint: hint,
		UpdatedAt:  now,
	}, nil
}

// DeleteSlot removes the stored secret under slot from vault.bin v2.
func (v *Vault) DeleteSlot(slot string) (SlotStatus, error) {
	if err := ValidateSlot(slot); err != nil {
		return SlotStatus{}, err
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	env, err := v.readEnvelopeLocked()
	if err != nil {
		return SlotStatus{}, err
	}
	env.Version = currentVaultVersion
	delete(env.Entries, slot)
	if err := v.writeEnvelopeLocked(env); err != nil {
		return SlotStatus{}, err
	}

	return SlotStatus{
		Slot:       slot,
		Configured: false,
		MaskedHint: "",
		UpdatedAt:  "",
	}, nil
}

// GetSlotStatuses returns non-secret metadata for the requested slots without decrypting ciphertexts.
func (v *Vault) GetSlotStatuses(slots []string) ([]SlotStatus, error) {
	for _, slot := range slots {
		if err := ValidateSlot(slot); err != nil {
			return nil, err
		}
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	env, err := v.readEnvelopeLocked()
	if err != nil {
		return nil, err
	}

	statuses := make([]SlotStatus, 0, len(slots))
	for _, slot := range slots {
		entry, ok := env.Entries[slot]
		statuses = append(statuses, SlotStatus{
			Slot:       slot,
			Configured: ok && entry.CipherB64 != "",
			MaskedHint: entry.MaskedHint,
			UpdatedAt:  entry.UpdatedAt,
		})
	}
	return statuses, nil
}

// WithDecryptedSlot performs JIT decryption for slot into a mutable []byte slice,
// passes it to fn, and zeroes the plaintext buffer immediately upon return.
func (v *Vault) WithDecryptedSlot(slot string, fn func(key []byte) error) error {
	if err := ValidateSlot(slot); err != nil {
		return err
	}

	v.mu.Lock()
	env, err := v.readEnvelopeLocked()
	if err != nil {
		v.mu.Unlock()
		return err
	}
	entry, ok := env.Entries[slot]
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

// SetKey encrypts rawKey into vault.bin under llm:<provider> and wipes rawKey before returning.
func (v *Vault) SetKey(provider session.ProviderID, rawKey []byte, baseURL string) (SecretStatus, error) {
	if !session.IsValidProvider(provider) {
		ZeroBytes(rawKey)
		return SecretStatus{}, ErrInvalidProvider
	}
	st, err := v.SetSlot(LLMSlot(provider), rawKey)
	if err != nil {
		return SecretStatus{}, err
	}
	return SecretStatus{
		Provider:   provider,
		Configured: st.Configured,
		MaskedHint: st.MaskedHint,
		BaseURL:    baseURL,
		UpdatedAt:  st.UpdatedAt,
	}, nil
}

// DeleteKey removes the stored LLM key for provider from vault.bin.
func (v *Vault) DeleteKey(provider session.ProviderID, baseURL string) (SecretStatus, error) {
	if !session.IsValidProvider(provider) {
		return SecretStatus{}, ErrInvalidProvider
	}
	st, err := v.DeleteSlot(LLMSlot(provider))
	if err != nil {
		return SecretStatus{}, err
	}
	return SecretStatus{
		Provider:   provider,
		Configured: st.Configured,
		MaskedHint: st.MaskedHint,
		BaseURL:    baseURL,
		UpdatedAt:  st.UpdatedAt,
	}, nil
}

// GetStatuses returns non-secret LLM provider status metadata without decrypting stored ciphertexts.
func (v *Vault) GetStatuses(endpoints map[session.ProviderID]string) ([]SecretStatus, error) {
	providers := session.SupportedProviders()
	slots := make([]string, len(providers))
	for i, p := range providers {
		slots[i] = LLMSlot(p)
	}
	slotStatuses, err := v.GetSlotStatuses(slots)
	if err != nil {
		return nil, err
	}

	statuses := make([]SecretStatus, 0, len(providers))
	for i, p := range providers {
		baseURL := ""
		if endpoints != nil {
			baseURL = endpoints[p]
		}
		statuses = append(statuses, SecretStatus{
			Provider:   p,
			Configured: slotStatuses[i].Configured,
			MaskedHint: slotStatuses[i].MaskedHint,
			BaseURL:    baseURL,
			UpdatedAt:  slotStatuses[i].UpdatedAt,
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
	return v.WithDecryptedSlot(LLMSlot(provider), fn)
}

// ResetCorruptVault backs up an unreadable vault.bin and writes a clean empty v2 vault.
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
		Version: currentVaultVersion,
		Entries: map[string]vaultEntry{},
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
			Version: currentVaultVersion,
			Entries: map[string]vaultEntry{},
		}, nil
	}
	if err != nil {
		return vaultEnvelope{}, fmt.Errorf("read vault.bin: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return vaultEnvelope{
			Version: currentVaultVersion,
			Entries: map[string]vaultEntry{},
		}, nil
	}

	var env vaultEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return vaultEnvelope{}, fmt.Errorf("%w: %v", ErrVaultUnreadable, err)
	}
	if env.Entries == nil {
		env.Entries = map[string]vaultEntry{}
	}

	// Lossless v1 -> v2 migration: prefix legacy un-namespaced LLM provider keys with "llm:".
	if env.Version <= 1 {
		migrated := make(map[string]vaultEntry, len(env.Entries))
		for k, entry := range env.Entries {
			if !strings.Contains(k, ":") && session.IsValidProvider(session.ProviderID(k)) {
				k = LLMSlot(session.ProviderID(k))
			}
			migrated[k] = entry
		}
		env.Entries = migrated
		env.Version = currentVaultVersion
	}
	return env, nil
}

func (v *Vault) writeEnvelopeLocked(env vaultEnvelope) error {
	if env.Version < currentVaultVersion {
		env.Version = currentVaultVersion
	}
	data, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal vault.bin: %w", err)
	}
	return session.AtomicWriteFile(v.path, data, 0o600)
}
