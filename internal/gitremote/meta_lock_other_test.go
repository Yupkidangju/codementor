//go:build !windows

package gitremote

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func lockMetaFileForTest(t *testing.T, path string) func() {
	t.Helper()
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod %s 0555: %v", dir, err)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = os.Chmod(dir, 0o755)
		})
	}
}
