//go:build !windows

package export

import "os/exec"

func configureHiddenCmd(_ *exec.Cmd) {}
