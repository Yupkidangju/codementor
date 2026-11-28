//go:build windows

package secret

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	entropyDomainTag        = "CodeMentor.DPAPI.Entropy.v1"
	installSaltRegistryPath = `Software\CodeMentor`
	installSaltValueName    = "InstallSalt"
	installSaltLen          = 32
)

// DPAPIProtector encrypts and decrypts secrets bound to the current Windows user
// using CryptProtectData + Optional Entropy (domain tag || per-install salt).
// Spec: §17.1, ADR-002.
type DPAPIProtector struct {
	entropy []byte
}

// NewWindowsDPAPIProtector loads or generates the 32-byte installation salt in
// HKCU\Software\CodeMentor\InstallSalt and initializes a DPAPIProtector.
func NewWindowsDPAPIProtector() (*DPAPIProtector, error) {
	salt, err := loadOrCreateInstallSalt()
	if err != nil {
		return nil, err
	}
	defer ZeroBytes(salt)
	return NewDPAPIProtectorWithSalt(salt)
}

// NewDPAPIProtectorWithSalt builds a DPAPIProtector using an explicit 32-byte salt
// (used by tests to avoid touching HKCU\Software\CodeMentor).
func NewDPAPIProtectorWithSalt(salt []byte) (*DPAPIProtector, error) {
	if len(salt) != installSaltLen {
		return nil, fmt.Errorf("install salt must be %d bytes, got %d", installSaltLen, len(salt))
	}
	tagHash := sha256.Sum256([]byte(entropyDomainTag))
	entropy := make([]byte, 0, len(tagHash)+len(salt))
	entropy = append(entropy, tagHash[:]...)
	entropy = append(entropy, salt...)
	return &DPAPIProtector{entropy: entropy}, nil
}

// Protect encrypts plain using Current User Windows DPAPI with CRYPTPROTECT_UI_FORBIDDEN.
// Never sets CRYPTPROTECT_LOCAL_MACHINE.
func (p *DPAPIProtector) Protect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, ErrEmptyKey
	}

	inBlob := windows.DataBlob{
		Size: uint32(len(plain)),
		Data: &plain[0],
	}
	entropyBlob := windows.DataBlob{
		Size: uint32(len(p.entropy)),
		Data: &p.entropy[0],
	}
	var outBlob windows.DataBlob

	err := windows.CryptProtectData(
		&inBlob,
		nil,
		&entropyBlob,
		0,
		nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN,
		&outBlob,
	)
	if err != nil {
		return nil, fmt.Errorf("CryptProtectData: %w", err)
	}
	return copyAndFreeDataBlob(&outBlob), nil
}

// Unprotect decrypts DPAPI ciphertext back into a mutable byte slice.
func (p *DPAPIProtector) Unprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, errors.New("empty ciphertext")
	}

	inBlob := windows.DataBlob{
		Size: uint32(len(cipher)),
		Data: &cipher[0],
	}
	entropyBlob := windows.DataBlob{
		Size: uint32(len(p.entropy)),
		Data: &p.entropy[0],
	}
	var outBlob windows.DataBlob

	err := windows.CryptUnprotectData(
		&inBlob,
		nil,
		&entropyBlob,
		0,
		nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN,
		&outBlob,
	)
	if err != nil {
		return nil, fmt.Errorf("CryptUnprotectData: %w", err)
	}
	return copyAndFreeDataBlob(&outBlob), nil
}

func copyAndFreeDataBlob(blob *windows.DataBlob) []byte {
	if blob.Data == nil || blob.Size == 0 {
		return nil
	}
	src := unsafe.Slice(blob.Data, blob.Size)
	dst := make([]byte, blob.Size)
	copy(dst, src)
	// Wipe unmanaged Win32 buffer before handing it back to LocalFree.
	clear(src)
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(blob.Data)))
	return dst
}

func loadOrCreateInstallSalt() ([]byte, error) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, installSaltRegistryPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return nil, fmt.Errorf("open/create HKCU\\%s: %w", installSaltRegistryPath, err)
	}
	defer key.Close()

	val, _, err := key.GetBinaryValue(installSaltValueName)
	if err == nil && len(val) == installSaltLen {
		return val, nil
	}
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return nil, fmt.Errorf("read HKCU InstallSalt: %w", err)
	}

	salt := make([]byte, installSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate InstallSalt: %w", err)
	}
	if err := key.SetBinaryValue(installSaltValueName, salt); err != nil {
		ZeroBytes(salt)
		return nil, fmt.Errorf("persist HKCU InstallSalt: %w", err)
	}
	return salt, nil
}
