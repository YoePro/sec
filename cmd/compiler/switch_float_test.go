package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

const switchFloatFixture = "../../testdata/control_flow/switch_float/valid.sec"

// TestFloatSwitchCLI verifies source float cases reach IR with ordered IEEE
// comparisons instead of the prior unsupported switch-subject diagnostic.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–10,39;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§24–27.
func TestFloatSwitchCLI(t *testing.T) {
	out, stderr, code := runCLIForDiagnostics(t, "emit-ir", switchFloatFixture, "-o", "-")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	for _, want := range []string{"float.compare eq", "float.compare ge", "float.compare lt", "predicate=oeq", "predicate=oge"} {
		if !strings.Contains(out, want) {
			t.Fatal("missing float switch comparison", want, out)
		}
	}
}

// TestFloatSwitchNative checks endpoint membership, open ranges, signed zero,
// NaN/infinities, lazy alternatives and explicit fallthrough on the one track.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–10,16,39;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§24–27.
func TestFloatSwitchNative(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("native fixture targets linux/amd64")
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	program := filepath.Join(t.TempDir(), "switch-float")
	if _, stderr, code := runCLIForDiagnostics(t, "build", switchFloatFixture, "--target", "linux-amd64", "-o", program); code != 0 {
		t.Fatal(code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, program).CombinedOutput(); err != nil {
		t.Fatal("float switch runtime", err, string(out))
	}
}
