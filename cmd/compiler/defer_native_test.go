package main

import (
	"os/exec"
	"testing"

	"sec/internal/testsupport"
)

// TestDeferRuns builds and runs defers natively: bodies run in reverse
// registration order at every function exit, including early return and
// error propagation; a defer registered in a branch is function-scoped and
// runs only when registered; the returned value is read before the defers
// run (sec-lower-cleanups; the exit status names the failing case).
// Rules: rules/control-flow/defer.md — §§ 5-15;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 39-44, 101-102.
func TestDeferRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	if err := runNativeProgram(t, "../../testdata/build/native/defer/main.sec"); err != nil {
		t.Fatalf("defer: status = %v, want 0 (another status names the failing case)", err)
	}
}
