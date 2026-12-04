//go:build !linux

package testexec

import "os/exec"

// No host is advertised before its process-tree cleanup has been implemented.
const nativeProcessSupported = false

// prepareNativeProcess is unreachable because admission rejects unsupported hosts.
// Rules: rules/tooling/testing.md §35.3.
func prepareNativeProcess(command *exec.Cmd) {}

// cleanupNativeProcess is unreachable on unsupported hosts.
// Rules: rules/tooling/testing.md §35.3.
func cleanupNativeProcess(command *exec.Cmd) {}
