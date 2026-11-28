//go:build windows

package workspace

import (
	"os"
	"syscall"
)

func isReparseOrSymlink(info os.FileInfo) bool {
	if info == nil {
		return true
	}
	if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return true
	}
	if wa, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return wa.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return false
}
