//go:build linux

package testsupport

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// mutationProcessIsolationAvailable identifies the implemented host adapter.
// Rules: rules/compiler/compiler_testing.md sections 43,46,61.
func mutationProcessIsolationAvailable() bool { return true }

// configureMutationProcess kills the entire test/Go-tool process group on a
// deadline; no child test may survive cancellation of its observation.
// Rules: rules/compiler/compiler_testing.md sections 37-38,43,53.
func configureMutationProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
