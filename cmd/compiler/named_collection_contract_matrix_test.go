package main

import (
	"errors"
	"os/exec"
	"testing"

	"sec/internal/testsupport"
)

// The full source-to-native track must use semantic direct-element equality,
// preserve Unique's effective ordinal after four static extent proofs, and
// never interpret NaN equality or signed zero as raw-bit comparison.
// Rules: rules/types/contracts.md — §§ 9(7)–(8), 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14, 16, 30.
func TestNamedCollectionContractNativeMatrix(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	fixture := "../../testdata/build/native/named_collection_contract_matrix.sec"
	_, stderr, code := runCLIForDiagnostics(t, "emit-ir", fixture, "-o", "-")
	if code != 0 {
		t.Fatalf("emit-ir: %d %s", code, stderr)
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, fixture); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("native matrix: %v; want 42, other exit status identifies failing equality case", err)
	}
	// The target-sized loop extent/index must also lower with a 32-bit plan.
	if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", fixture, "--target", "linux-armv7", "-o", "-"); code != 0 {
		t.Fatalf("32-bit emission: %d %s", code, stderr)
	}
}
