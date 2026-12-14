package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// An explicit duration(q[, mode]) of a runtime integer or decimal quantity
// lowers to one unit.to-integer into the int64 nanosecond count
// (temporal.md §§ 5.6-5.7): the exact count is rounded once by the mode or,
// without one, a fractional count is ConversionError.PrecisionLoss after the
// OutOfRange range check; Sema's bounded domain removes the failure edge.
// Rules: rules/types/temporal.md — §§ 5.6-5.7; rules/compiler/semantic_ir.md — § 20(5)-(6).
func TestRuntimeDurationConversionsNatively(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "runtime_duration.sec")
	if err := os.WriteFile(source, []byte(runtimeDurationSource), 0644); err != nil {
		t.Fatal(err)
	}
	ir, stderr, code := runCLIForDiagnostics(t, "emit-ir", source, "-o", "-")
	if code != 0 {
		t.Fatalf("emit-ir: %d %s", code, stderr)
	}
	for _, want := range []string{
		`factor=1000000000 offset=0 source="unit::decimal<s>" rounding=exact failures=OutOfRange,PrecisionLoss`,
		`factor=1000000 offset=0 source="unit::decimal<ms>" rounding=ceiling failures=OutOfRange`,
		`factor=1000000000 offset=0 source="unit::int64<s>" rounding=exact failures=OutOfRange`,
		`factor=1000000 offset=0 range=-2147483648000000..2147483647000000 source="unit::int32<ms>" rounding=exact`,
	} {
		if !strings.Contains(ir, want) {
			t.Fatalf("missing %q in:\n%s", want, ir)
		}
	}
	if mlir, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-"); code != 0 || !strings.Contains(mlir, `"sec.unit.to_integer"`) {
		t.Fatalf("emit-sec-mlir: %d %s\n%s", code, stderr, mlir)
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, source); !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("status = %v, want 7", err)
	}
}

// runtimeDurationSource converts runtime quantities inside one function and
// compares the durations there (cross-function struct passing is the general
// struct track). A failed conversion yields a marker duration: -1 ns for
// OutOfRange, -2 ns for PrecisionLoss.
const runtimeDurationSource = `module main

fn ExactIs(x: decimal<s>, want: int64<ns>) bool {
    let d := try duration(x) {
        Err(ConversionError.OutOfRange) => duration(-1<ns>)
        Err(ConversionError.PrecisionLoss) => duration(-2<ns>)
        Err(_) => duration(-3<ns>)
    }
    return d == duration(want)
}

fn CeilIs(x: decimal<ms>, want: int64<ns>) bool {
    let d := try duration(x, RoundingMode.Ceil) { Err(_) => duration(-3<ns>) }
    return d == duration(want)
}

fn IntIs(x: int64<s>, want: int64<ns>) bool {
    let d := try duration(x) {
        Err(ConversionError.OutOfRange) => duration(-1<ns>)
        Err(_) => duration(-3<ns>)
    }
    return d == duration(want)
}

fn SmallIs(x: int32<ms>, want: int64<ns>) bool {
    return duration(x) == duration(want)
}

fn main() int {
    if !ExactIs(1.5<s>, 1500000000<ns>) || !ExactIs(-2.25<s>, -2250000000<ns>) { return 1 }
    if !ExactIs(0.0000000005<s>, -2<ns>) || !ExactIs(10000000000<s>, -1<ns>) { return 2 }
    if !CeilIs(0.0000015<ms>, 2<ns>) || !CeilIs(-0.0000015<ms>, -1<ns>) { return 3 }
    if !IntIs(3<s>, 3000000000<ns>) || !IntIs(10000000000<s>, -1<ns>) || !IntIs(-9<s>, -9000000000<ns>) { return 4 }
    if !SmallIs(-7<ms>, -7000000<ns>) || !SmallIs(2147483647<ms>, 2147483647000000<ns>) { return 5 }
    return 7
}
`
