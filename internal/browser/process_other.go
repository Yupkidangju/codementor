//go:build !windows

package browser

import (
	"os/exec"
	"time"
)

type managedProc struct {
	cmd *exec.Cmd
}

func startManagedBrowserProcess(exePath string, args []string) (*managedProc, error) {
	cmd := exec.Command(exePath, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &managedProc{cmd: cmd}, nil
}

func (p *managedProc) Terminate() {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Kill()
	done := make(chan struct{})
	go func() {
		_ = p.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}
