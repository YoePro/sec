package semantic

import (
	"strings"
	"testing"
)

// TestDecimalUnaryPlusAndUnitQuotients checks two P21 § 36 operator forms in
// verified Semantic IR. Decimal unary plus is the SSA identity of its operand
// (operators.md § 15.1): no operation and no failure edge. A same-unit
// decimal quotient is the plain decimal Sema types it as (units.md § 8), not
// a separate structural <1> quantity, so it returns as decimal. A
// quantity scaled by a plain decimal and a quotient of different units
// compute on the shared decimal carrier.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — § 36;
// rules/foundations/operators.md — § 15.1; rules/types/units.md — § 8.
func TestDecimalUnaryPlusAndUnitQuotients(t *testing.T) {
	module, err := analyzedModule(t, `module main
unit tt physical
impl <tt> {
    Dimension: [time^1]
}
unit ll physical
impl <ll> {
    Dimension: [length^1]
}
fn Plus(a: decimal) decimal {
    return +a
}
fn Plus128(a: decimal128) decimal128 {
    return +(+a)
}
fn Ratio(a: decimal<tt>, b: decimal<tt>) decimal {
    return a / b
}
fn Scaled(a: decimal<tt>, k: decimal) decimal<tt> {
    return a * k
}
fn Speed(d: decimal<ll>, t: decimal<tt>) decimal<ll/tt> {
    return d / t
}
fn main() int {
    return 42
}
`, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, name := range []string{"Plus(decimal)", "Plus128(decimal128)"} {
		body := decimalFunctionText(t, text, name)
		if strings.Contains(body, "decimal.") || strings.Contains(body, "conditional-branch") {
			t.Fatalf("unary plus of %s is not the identity:\n%s", name, body)
		}
	}
	if strings.Contains(text, `"unit::decimal<[]>"`) {
		t.Fatalf("a same-unit quotient became a separate <1> quantity:\n%s", text)
	}
	for _, name := range []string{"Ratio(decimal,decimal)", "Scaled(decimal,decimal)", "Speed(decimal,decimal)"} {
		if body := decimalFunctionText(t, text, name); !strings.Contains(body, "decimal.binary-checked") {
			t.Fatalf("%s does not compute on the decimal carrier:\n%s", name, body)
		}
	}
}

// decimalFunctionText returns the printed body of the function whose identity
// ends in name.
func decimalFunctionText(t *testing.T, text, name string) string {
	t.Helper()
	start := strings.Index(text, "::"+name+"\"")
	if start < 0 {
		t.Fatalf("function %s not printed:\n%s", name, text)
	}
	end := strings.Index(text[start:], "\n  }")
	if end < 0 {
		return text[start:]
	}
	return text[start : start+end]
}

// TestDecimalIntegerOperandsWidenExactly checks the owner decision of
// 2026-12-17 (operators.md § 17(9a)). A typed built-in integer operand of a
// decimal operator, compound assignment or comparison is first widened by an
// exact decimal.convert at scale 0, on either side. A width whose values are
// not all exact in the coefficient is widened by the operation itself
// (TestDecimalInexactIntegerOperandsWidenInTheOperation).
// Rules: rules/foundations/operators.md — § 17(9a), § 27.
func TestDecimalIntegerOperandsWidenExactly(t *testing.T) {
	module, err := analyzedModule(t, `module main
fn Times(d: decimal, n: int) decimal {
    return d * n
}
fn Plus(n: int32, d: decimal) decimal {
    return n + d
}
fn Below(d: decimal, n: int) bool {
    return d < n
}
fn Same(n: uint32, d: decimal) bool {
    return n == d
}
fn Scale(d: decimal, n: int) decimal {
    let mut x := d
    x *= n
    return x
}
fn Wide(d: decimal128, n: uint64) decimal128 {
    return d * n
}
fn main() int {
    return 42
}
`, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, name := range []string{"Times(decimal,int)", "Plus(int32,decimal)", "Below(decimal,int)", "Same(uint32,decimal)", "Scale(decimal,int)", "Wide(decimal128,uint64)"} {
		if body := decimalFunctionText(t, text, name); !strings.Contains(body, "decimal.convert") {
			t.Fatalf("%s does not widen its integer operand exactly:\n%s", name, body)
		}
	}
}

// operators.md § 17(9a), § 27.4(2): an integer type whose values are not all
// exact in the coefficient stays a raw operand; the operation or comparison
// names it (integer-operand) and widens it itself, so no decimal.convert is
// built. The verifier rejects the fact on a decimal operand and a plan that
// does not list the widening's PrecisionExhausted.
func TestDecimalInexactIntegerOperandsWidenInTheOperation(t *testing.T) {
	module, err := analyzedModule(t, `module main
fn Inexact(d: decimal, n: uint64) decimal {
    return d + n
}
fn Left(n: int128, d: decimal) decimal {
    return n * d
}
fn Below(d: decimal128, n: uint128) bool {
    return d < n
}
fn Accumulate(d: decimal, n: uint64) decimal {
    let mut x := d
    x -= n
    return x
}
fn main() int {
    return 42
}
`, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for name, want := range map[string]string{
		"Inexact(decimal,uint64)":    "integer-operand=2",
		"Left(int128,decimal)":       "integer-operand=1",
		"Below(decimal128,uint128)":  "{integer-operand=2}",
		"Accumulate(decimal,uint64)": "integer-operand=2",
	} {
		body := decimalFunctionText(t, text, name)
		if !strings.Contains(body, want) || strings.Contains(body, "decimal.convert") {
			t.Fatalf("%s does not keep its raw integer operand (%s):\n%s", name, want, body)
		}
	}
	for _, tamper := range []struct {
		name   string
		change func(*Operation)
		want   string
	}{
		{"decimal side", func(op *Operation) { op.DecimalIntegerOperand = 1 }, "is not a builtin integer"},
		{"no widening failure", func(op *Operation) {
			op.DecimalOperation.Failures = []ArithmeticFailureReason{ArithmeticFailureScaleOverflow}
		}, "listing PrecisionExhausted"},
	} {
		module, err := analyzedModule(t, `module main
fn Inexact(d: decimal, n: uint64) decimal {
    return d + n
}
fn main() int {
    return 42
}
`, 18)
		if err != nil {
			t.Fatal(err)
		}
		if !decimalMutateFirst(decimalNegativeFunction(t, module, "Inexact"), OpDecimalBinaryChecked, tamper.change) {
			t.Fatalf("%s: no decimal.binary-checked", tamper.name)
		}
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), tamper.want) {
			t.Fatalf("%s: verifier accepted the tampered operation: %v", tamper.name, err)
		}
	}
}
