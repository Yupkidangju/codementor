//go:build !windows

package workspace

import "os"

func isReparseOrSymlink(info os.FileInfo) bool {
	if info == nil {
		return true
	}
	return info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0
}
