package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestDecimalStaticCLI exposes exact frozen decimal initializers through emit-ir
// and transports the same pair through emit-sec-mlir without a lexeme fallback.
// Rules: rules/compiler/semantic_ir.md — §§12,28,102; MD-049 §13(1).
func TestDecimalStaticCLI(t *testing.T) {
	source := "../../testdata/semantic_ir/decimal_statics/matrix.sec"
	out, stderr, code := runCLIForDiagnostics(t, "emit-ir", source, "-o", "-")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	for _, want := range []string{"decimal.coefficient=120/scale=2", "decimal.coefficient=1/scale=-3", "decimal.coefficient=922337203685477580812345/scale=0"} {
		if !strings.Contains(out, want) {
			t.Fatal("missing", want, out)
		}
	}
	testsupport.RequireSecMLIROptPath(t)
	out, stderr, code = runCLIForDiagnostics(t, "emit-sec-mlir", source, "-o", "-")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	for _, want := range []string{`{decimal = {coefficient = "120", scale = 2 : i32}}`, `{decimal = {coefficient = "1", scale = -3 : i32}}`, `{decimal = {coefficient = "922337203685477580812345", scale = 0 : i32}}`} {
		if !strings.Contains(out, want) {
			t.Fatal("missing exact pair", want, out)
		}
	}
}

// TestDecimalStaticsRun preserves represented scales, wide/negative coefficients,
// fixed grids, CTE, mutation and once-only local initialization through LLVM.
// Rules: rules/declarations/static.md — §§15-16; rules/memory/layout.md — §19;
// rules/compiler/compile_time_evaluation.md — §32; MD-049 §13.
func TestDecimalStaticsRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, "../../testdata/semantic_ir/decimal_statics/native.sec"); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status = %v, want 42 (other statuses identify a failed check)", err)
	}
}

// TestDecimalAggregateStaticLowersToLLVM gives the exact pairs of an aggregate
// static their physical carriers in one constant LLVM global.
// Rules: rules/compiler/semantic_ir.md — §102; rules/memory/layout.md — §19.
func TestDecimalAggregateStaticLowersToLLVM(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	out, stderr, code := runCLIForDiagnostics(t, "emit-mlir", "../../testdata/semantic_ir/decimal_statics/array.sec", "-o", "-")
	if code != 0 || !strings.Contains(out, "!llvm.array<2 x struct<(i64, i32)>>") || !strings.Contains(out, "llvm.mlir.constant(120 : i64)") {
		t.Fatal("missing aggregate decimal global", code, out, stderr)
	}
	if strings.Contains(out, `"sec.static.`) || strings.Contains(out, "!sec.decimal") {
		t.Fatal("undischarged decimal static", out)
	}
}

// TestDecimalStaticTargetCarriers exercises source-to-LLVM-dialect transport
// with both pointer-width plans; decimal coefficient widths remain 64/128.
// Rules: rules/memory/layout.md — §19; rules/mlir/sec_mlir_dialect.md — §44(3).
func TestDecimalStaticTargetCarriers(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	for _, target := range []string{"linux-armv7", "linux-amd64"} {
		t.Run(target, func(t *testing.T) {
			out, stderr, code := runCLIForDiagnostics(t, "emit-mlir", "../../testdata/semantic_ir/decimal_statics/native.sec", "--target", target, "-o", "-")
			if code != 0 {
				t.Fatal(code, stderr)
			}
			for _, want := range []string{"llvm.mlir.global internal", "!llvm.struct<(i64, i32)>", "!llvm.struct<(i128, i32)>", "llvm.load", "llvm.store"} {
				if !strings.Contains(out, want) {
					t.Fatal("missing carrier", want, out)
				}
			}
			if strings.Contains(out, `"sec.static.`) || strings.Contains(out, "!sec.decimal") {
				t.Fatal("undischarged decimal static", out)
			}
		})
	}
}
