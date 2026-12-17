package main

import (
	"errors"
	"os/exec"
	"testing"

	"sec/internal/testsupport"
)

// A proven-true predicate between two dynamic ones retains the later failure's
// ordinal; intrinsic carrier failure precedes every declared check.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 11–13, 17.
func TestNamedContractProofOrderRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	err := runNativeProgram(t, "../../testdata/build/native/named_contract_proofs.sec")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("proof/first-failure matrix: %v", err)
	}
}
