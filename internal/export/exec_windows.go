//go:build windows

package export

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func configureHiddenCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true,
	}
}

func runHiddenBrowserCommand(ctx context.Context, exePath string, args []string) (stdout, stderr string, err error) {
	job, jerr := windows.CreateJobObject(nil, nil)
	if jerr != nil {
		return "", "", fmt.Errorf("create windows job object: %w", jerr)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return "", "", fmt.Errorf("set job object kill-on-close limit: %w", err)
	}
	defer func() {
		// Terminate the entire browser process tree (including Crashpad/GPU children) so temp profiles unlock promptly.
		_ = windows.TerminateJobObject(job, 0)
		_ = windows.CloseHandle(job)
	}()

	cmd := exec.Command(exePath, args...)
	configureHiddenCmd(cmd)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	if err := cmd.Start(); err != nil {
		return "", "", err
	}
	if cmd.Process != nil {
		if procHandle, oerr := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid)); oerr == nil {
			_ = windows.AssignProcessToJobObject(job, procHandle)
			_ = windows.CloseHandle(procHandle)
		}
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	select {
	case waitErr := <-waitCh:
		return outBuf.String(), errBuf.String(), waitErr
	case <-ctx.Done():
		_ = windows.TerminateJobObject(job, 1)
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-waitCh:
		case <-time.After(2 * time.Second):
		}
		return outBuf.String(), errBuf.String(), ctx.Err()
	}
}
