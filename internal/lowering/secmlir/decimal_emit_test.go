package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// P21 §§ 16–20 and dialect v17 §§ 3, 6–7: decimal operators emit
// sec.decimal.binary_checked / sec.decimal.unary with Sema's plan and the
// (candidate, failed, reason) results, comparisons emit sec.decimal.cmp, and
// the dialect verifies the module including the guarded failure CFG.
func TestDecimalOperatorEmission(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

fn Arithmetic(a: decimal, b: decimal) decimal {
    let quotient := (a + b) * b / a
    return -(quotient % b)
}

fn Wide(a: decimal128, b: decimal128) bool {
    return a - b >= b
}

fn Handled(a: decimal, b: decimal) Result[decimal, ArithmeticError] {
    let value := try a / b
    return Ok(value)
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19Source(t, source, "amd64", 64)
	if err != nil {
		t.Fatal(err)
	}
	output, err := EmitWithOptions(module, testPlan(64), EmitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(output)
	for _, want := range []string{
		`"sec.decimal.binary_checked"(%`,
		`<{coefficient_bits = 64 : i32, failures = ["scale-overflow", "precision-exhausted"], kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)`,
		`kind = "mul", preferred_scale = "sum-of-operand-scales"`,
		`failures = ["division-by-zero", "scale-overflow", "precision-exhausted", "overflow"], kind = "div", preferred_scale = "max-operand-scale", quotient = "nearest-even"`,
		`remainder = "truncating"`,
		`"sec.decimal.unary"(%`,
		`kind = "neg", preferred_scale = "operand-scale"`,
		`coefficient_bits = 128 : i32`,
		`"sec.decimal.cmp"(%`,
		`<{predicate = "ge"}> : (!sec.decimal128, !sec.decimal128) -> i1`,
		`"sec.arithmetic_error.from_reason"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	verify := exec.Command(tool, "-", "--sec-verify-checked-integer-guards", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}
}

// P21-25/26 and dialect v17 §§ 1, 13: schema 17 is selectable explicitly,
// declares itself, and the emitted decimal conversions satisfy the three
// named v17 verifiers (values, guards, conversions).
func TestSchema17DecimalVerifiers(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

type ConversionError union error {
    OutOfRange,
    InvalidScalar,
    PrecisionLoss,
}

fn Narrow(v: decimal128) Result[decimal, ConversionError] {
    return Ok(try decimal(v))
}

fn Exact(v: decimal) Result[int, ConversionError] {
    return Ok(try int(v))
}

fn Wide(v: decimal) decimal128 {
    return decimal128(v) * decimal128(v)
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19Source(t, source, "amd64", 64)
	if err != nil {
		t.Fatal(err)
	}
	output, err := EmitWithOptions(module, testPlan(64), EmitOptions{DialectVersion: 17})
	if err != nil {
		t.Fatal(err)
	}
	text := string(output)
	for _, want := range []string{"sec.dialect_version = 17 : i32", `"sec.decimal.convert"(%`, `"sec.decimal.to_integer"(%`, `"sec.decimal.convert"(%v0) <{failures = []}> : (!sec.decimal) -> !sec.decimal128`} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	verify := exec.Command(tool, "-", "--sec-verify-decimal-values", "--sec-verify-decimal-conversions", "--sec-verify-decimal-guards", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}
}

// P21-27 (package21 §§ 20-29, dialect v17 §§ 5-10, 13): every decimal
// Semantic IR operation reaches Sec MLIR only through EmitWithOptions, which
// verifies the module first. The emitted op keeps the exact coefficient and
// semantic scale of a constant with its lexeme, the source and target kinds
// in its operand and result types, and the plan as attributes. The module
// verifies, and the native pipeline lowers it through --sec-lower-decimal-core.
// decimal.abs needs core's OverflowError and is covered natively by
// testdata/build/native/decimal_core_members.sec.
func TestDecimalSemanticOperationsEmitPlans(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

type ConversionError union error {
    OutOfRange,
    InvalidScalar,
    PrecisionLoss,
}

fn Mixed(a: decimal, b: decimal128) bool {
    return a + b > b
}

fn Members(v: decimal, s: int32) Result[decimal, PrecisionError] {
    let mut r := v.Floor().Normalize()
    try r.Scale = s
    return r.RoundTo(s)
}

fn ScaleOf(v: decimal) int32 {
    return v.Scale
}

fn Product(v: decimal) decimal {
    return -v * 1.50m
}

fn Exact(v: decimal) Result[int, ConversionError] {
    return Ok(try int(v))
}

fn Into(v: int64) decimal128 {
    return decimal128(v)
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19Source(t, source, "amd64", 64)
	if err != nil {
		t.Fatal(err)
	}
	output, err := EmitWithOptions(module, testPlan(64), EmitOptions{DialectVersion: 17})
	if err != nil {
		t.Fatal(err)
	}
	text := string(output)
	for _, want := range []string{
		`"sec.const.decimal"() <{coefficient = "150", lexeme = "1.50m", scale = 2 : i32}> : () -> !sec.decimal`,
		`"sec.decimal.widen"(%`,
		`kind = "add", preferred_scale = "max-operand-scale"`,
		`"sec.decimal.cmp"(%`,
		`"sec.decimal.unary"(%`,
		`kind = "mul", preferred_scale = "sum-of-operand-scales"`,
		`"sec.decimal.integral"(%`,
		`"sec.decimal.normalize"(%`,
		`"sec.decimal.rescale"(%`,
		`"sec.decimal.round_to"(%`,
		`"sec.decimal.scale"(%`,
		`"sec.decimal.to_integer"(%`,
		`"sec.decimal.convert"(%`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	for _, passes := range [][]string{
		{"--sec-verify-decimal-values", "--sec-verify-decimal-conversions", "--sec-verify-decimal-guards", "--sec-verify-checked-integer-guards"},
		// The full pipeline runs sec-lower-decimal-core after scalar layout.
		{"--sec-lower-to-llvm=entry="},
	} {
		verify := exec.Command(tool, append([]string{"-", "-o", os.DevNull}, passes...)...)
		verify.Stdin = bytes.NewReader(output)
		if result, err := verify.CombinedOutput(); err != nil {
			t.Fatalf("%v %v\n%s\n%s", passes, err, result, text)
		}
	}
}
