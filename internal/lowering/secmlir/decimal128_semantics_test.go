package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// decimal128 is an independent exact decimal with a signed 128-bit
// coefficient (types.md § 12.1). Its arithmetic, remainder, negation and
// comparisons lower to the same exact decimal operations as decimal with
// coefficient_bits = 128, keep their scale policies and canonical failure
// sets (scale overflow, precision exhaustion, division by zero, overflow),
// route failures to ArithmeticError under try, and pass the real dialect.
// Rules: rules/types/types.md — §§ 12(10), 12.1; rules/foundations/operators.md — decimal arithmetic.
func TestDecimal128ArithmeticComparisonAndFailures(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

fn Arithmetic(a: decimal128, b: decimal128) Result[decimal128, ArithmeticError] {
    let sum := try a + b
    let difference := try sum - b
    let product := try difference * a
    let quotient := try product / b
    let remainder := try quotient % b
    return Ok(try -remainder)
}

fn Compare(a: decimal128, b: decimal128) bool {
    return a < b || a <= b || a > b || a >= b || a == b || a != b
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
	if strings.Contains(text, "coefficient_bits = 64") {
		t.Fatalf("decimal128 must not narrow to a 64-bit coefficient:\n%s", text)
	}
	for _, want := range []string{
		`kind = "add", preferred_scale = "max-operand-scale"`,
		`kind = "sub", preferred_scale = "max-operand-scale"`,
		`kind = "mul", preferred_scale = "sum-of-operand-scales"`,
		`failures = ["division-by-zero", "scale-overflow", "precision-exhausted", "overflow"], kind = "div"`,
		`remainder = "truncating"`,
		`kind = "neg", preferred_scale = "operand-scale"`,
		`coefficient_bits = 128 : i32`,
		`"sec.arithmetic_error.from_reason"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	for _, predicate := range []string{"lt", "le", "gt", "ge", "eq", "ne"} {
		if !strings.Contains(text, `<{predicate = "`+predicate+`"}> : (!sec.decimal128, !sec.decimal128) -> i1`) {
			t.Fatalf("missing decimal128 comparison %s:\n%s", predicate, text)
		}
	}
	verify := exec.Command(tool, "-", "--sec-verify-checked-integer-guards", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}
}
