//go:build !windows

package export

import (
	"bytes"
	"context"
	"os/exec"
)

func configureHiddenCmd(_ *exec.Cmd) {}

func runHiddenBrowserCommand(ctx context.Context, exePath string, args []string) (stdout, stderr string, err error) {
	cmd := exec.CommandContext(ctx, exePath, args...)
	configureHiddenCmd(cmd)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err
}
