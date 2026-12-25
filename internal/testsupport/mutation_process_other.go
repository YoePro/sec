//go:build !linux

package testsupport

import "os/exec"

// mutationProcessIsolationAvailable fails closed until a host adapter exists.
// Rules: rules/compiler/compiler_testing.md sections 43,46,61.
func mutationProcessIsolationAvailable() bool { return false }

// configureMutationProcess is unreachable without supported process isolation.
// Rules: rules/compiler/compiler_testing.md sections 43,46,61.
func configureMutationProcess(cmd *exec.Cmd) {}
