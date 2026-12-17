package main

import (
	"errors"
	"os/exec"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/testsupport"
)

// Whole-track checks retain inherited/local ordinals, intrinsic precedence,
// proof-elided checks and nominal identities; transport is also verified without
// Sema and the represented CFG emits on a 32-bit target.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9–14,28.
func TestNamedContractOriginsNative(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	fixture := "../../testdata/build/native/named_contract_origins.sec"
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", fixture, "--json", "-o", "-")
	if code != 0 {
		t.Fatalf("emit-ir: %d %s", code, stderr)
	}
	module, err := semantic.Deserialize([]byte(stdout))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := semantic.Serialize(module); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runCLIForDiagnostics(t, "emit-llvm", fixture, "--target", "linux-armv7", "-o", "-"); code != 0 {
		t.Fatalf("32-bit emission: %d %s", code, stderr)
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, fixture); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("origin/first-failure matrix: %v", err)
	}
}
