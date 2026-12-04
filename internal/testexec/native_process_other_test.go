//go:build !linux

package testexec

import "testing"

// assertNativeChildStopped is unreachable because unsupported hosts skip execution.
// Rules: rules/tooling/testing.md §35.3.
func assertNativeChildStopped(t *testing.T, pid int) { t.Fatal("unsupported native host") }
