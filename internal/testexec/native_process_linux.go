//go:build linux

package testexec

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

const nativeProcessSupported = true

// prepareNativeProcess isolates the launcher and its children for cooperative
// cancellation cleanup without killing the compiler's process group.
// Rules: rules/tooling/testing.md §§35.1,37.4–37.6.
func prepareNativeProcess(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

// cleanupNativeProcess removes residual descendants after the launcher exits.
// Rules: rules/tooling/testing.md §§35.1,37.6.
func cleanupNativeProcess(command *exec.Cmd) { _ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
