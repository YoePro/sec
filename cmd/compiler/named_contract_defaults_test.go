package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// Named defaults survive nominal construction, aggregate storage and native
// lowering; invalid explicit defaults are rejected before IR without fallback.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/types/default_values.md — §§ 4, 9(7)–(8), 20–23, 28.
func TestNamedContractDefaultsRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	err := runNativeProgram(t, "../../testdata/build/native/named_contract_defaults.sec")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("named defaults: %v", err)
	}
	llvm, stderr, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/build/native/named_contract_defaults.sec", "--target", "linux-armv7", "-o", "-")
	if code != 0 || !strings.Contains(llvm, "target triple") {
		t.Fatalf("32-bit emission: %d %s", code, stderr)
	}
}

// Rejected explicit defaults cannot be replaced by implicit values in an
// aggregate that contains their nominal types.
// Rules: rules/types/default_values.md — §§ 9(7)–(8).
func TestNamedContractDefaultNoFallback(t *testing.T) {
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", "../../testdata/sema/named_contract_defaults_invalid.sec", "-o", "-")
	if code == 0 || stdout != "" {
		t.Fatalf("invalid defaults emitted IR: code %d, stdout %s", code, stdout)
	}
	for _, name := range []string{"BadPort", "BadLabel", "BadEven"} {
		if !strings.Contains(stderr, name) {
			t.Fatalf("missing invalid default %s: %s", name, stderr)
		}
	}
}
