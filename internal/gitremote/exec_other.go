//go:build !windows

package gitremote

import "os/exec"

func hideCommandWindow(cmd *exec.Cmd) {}
