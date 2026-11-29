//go:build windows

package gitremote

import (
	"sync"
	"testing"

	"golang.org/x/sys/windows"
)

func lockMetaFileForTest(t *testing.T, path string) func() {
	t.Helper()
	wide, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(
		wide,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		t.Fatalf("CreateFile(%s) without FILE_SHARE_DELETE: %v", path, err)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = windows.CloseHandle(h)
		})
	}
}
