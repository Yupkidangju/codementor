package handoff

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	HandoffDirName       = "_codementor_handoff"
	RemoteHandoffDirName = "remote_handoffs"
)

var (
	slugRegex          = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,48}$`)
	fileNameRegex      = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}_[a-z0-9][a-z0-9_-]{1,48}\.md$`)
	workspaceHashRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{7,63}$`)

	ErrInvalidHandoffName = errors.New("invalid handoff slug or filename")
	ErrSymlinkRejected    = errors.New("symlinks are prohibited in handoff paths")
)

// ValidateWorkspaceHash ensures workspaceHash is a safe single-segment identifier without traversal.
func ValidateWorkspaceHash(hash string) error {
	if !workspaceHashRegex.MatchString(hash) || strings.Contains(hash, "..") {
		return ErrInvalidHandoffName
	}
	return nil
}

// ValidateSlug verifies that slug matches ^[a-z0-9][a-z0-9_-]{1,48}$.
func ValidateSlug(slug string) error {
	if !slugRegex.MatchString(slug) {
		return fmt.Errorf("%w: slug must match ^[a-z0-9][a-z0-9_-]{1,48}$", ErrInvalidHandoffName)
	}
	return nil
}

// BuildFileName builds YYYY-MM-DD_<slug>.md and validates the resulting filename.
func BuildFileName(now time.Time, slug string) (string, error) {
	if err := ValidateSlug(slug); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s_%s.md", now.Format("2006-01-02"), slug)
	if !fileNameRegex.MatchString(name) {
		return "", ErrInvalidHandoffName
	}
	return name, nil
}

// ValidateFileName verifies an existing handoff filename against the canonical pattern.
func ValidateFileName(fileName string) error {
	if !fileNameRegex.MatchString(fileName) {
		return ErrInvalidHandoffName
	}
	return nil
}

// EnsureSafePath verifies that <workspaceRoot>/_codementor_handoff/<fileName> contains no symlinks
// and resolves strictly inside the handoff subdirectory.
func EnsureSafePath(workspaceRoot, fileName string) (canonicalPath string, relPath string, err error) {
	if err := ValidateFileName(fileName); err != nil {
		return "", "", err
	}
	absRoot, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve workspace root: %w", err)
	}
	absRoot = filepath.Clean(absRoot)

	if info, lerr := os.Lstat(absRoot); lerr == nil && isReparseOrSymlink(info) {
		return "", "", ErrSymlinkRejected
	}

	handoffDir := filepath.Join(absRoot, HandoffDirName)
	if info, lerr := os.Lstat(handoffDir); lerr == nil {
		if isReparseOrSymlink(info) || !info.IsDir() {
			return "", "", ErrSymlinkRejected
		}
	}

	target := filepath.Join(handoffDir, fileName)
	rel, err := filepath.Rel(handoffDir, target)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return "", "", ErrInvalidHandoffName
	}

	if info, lerr := os.Lstat(target); lerr == nil {
		if isReparseOrSymlink(info) || !info.Mode().IsRegular() {
			return "", "", ErrSymlinkRejected
		}
	}

	return target, HandoffDirName + "/" + fileName, nil
}

// EnsureSafeRemotePath verifies that <remoteBaseDir>/<workspaceHash>/<fileName> contains no symlinks
// or reparse points and resolves strictly inside the per-workspace remote handoff directory.
func EnsureSafeRemotePath(remoteBaseDir, workspaceHash, fileName string) (canonicalPath string, relPath string, err error) {
	if strings.TrimSpace(remoteBaseDir) == "" {
		return "", "", errors.New("remote handoffs base directory is not configured")
	}
	if err := ValidateWorkspaceHash(workspaceHash); err != nil {
		return "", "", err
	}
	if err := ValidateFileName(fileName); err != nil {
		return "", "", err
	}

	absBase, err := filepath.Abs(remoteBaseDir)
	if err != nil {
		return "", "", fmt.Errorf("resolve remote handoffs dir: %w", err)
	}
	absBase = filepath.Clean(absBase)

	if info, lerr := os.Lstat(absBase); lerr == nil && (isReparseOrSymlink(info) || !info.IsDir()) {
		return "", "", ErrSymlinkRejected
	}

	wsDir := filepath.Join(absBase, workspaceHash)
	if info, lerr := os.Lstat(wsDir); lerr == nil {
		if isReparseOrSymlink(info) || !info.IsDir() {
			return "", "", ErrSymlinkRejected
		}
	}

	target := filepath.Join(wsDir, fileName)
	rel, err := filepath.Rel(wsDir, target)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return "", "", ErrInvalidHandoffName
	}
	if info, lerr := os.Lstat(target); lerr == nil {
		if isReparseOrSymlink(info) || !info.Mode().IsRegular() {
			return "", "", ErrSymlinkRejected
		}
	}
	return target, RemoteHandoffDirName + "/" + workspaceHash + "/" + fileName, nil
}
