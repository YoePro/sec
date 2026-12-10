package semantic

import (
	"strings"
	"testing"
)

// MD-049 § 12(4): T op T reads its operands as the decimal carrier, computes
// the exact result on T's grid in one checked decimal operation with
// fixed-scale=S (no quotient rounding), checks T's range contract on the
// carrier value against bounds on the grid, and publishes T last.
func TestFixedScaleDecimalOperatorLowersOnTheGrid(t *testing.T) {
	source := `module main

type Cents decimal scale 2
type Amount decimal scale 2 range 0m..<1000m

fn Divide(a: Cents, b: Cents) Cents {
    return a / b
}

fn Total(a: Amount, b: Amount) Amount {
    return a + b
}

fn Grow(a: Cents) Cents {
    let mut total := a
    total *= a
    return total
}
`
	module, err := analyzedModule(t, source, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{
		"decimal.binary-checked div",
		"fixed-scale=2, failures=[division-by-zero, precision-exhausted]",
		"decimal.binary-checked add",
		"decimal.binary-checked mul",
		// The exclusive upper bound 1000 is the last grid value 999.99.
		"coefficient=99999 scale=2",
		"coefficient=0 scale=2",
		"panic",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "quotient=nearest-even") {
		t.Fatalf("a fixed-scale quotient must never round:\n%s", text)
	}
}

// A fixed-scale operation cannot report the generic or scale overflow, and
// its quotient never rounds.
func TestFixedScaleDecimalVerifierRejectsRoundingPlan(t *testing.T) {
	module, err := analyzedModule(t, "module main\n\ntype Cents decimal scale 2\n\nfn Divide(a: Cents, b: Cents) Cents {\n    return a / b\n}\n", 21)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range module.Functions {
		for b := range fn.Blocks {
			for o := range fn.Blocks[b].Operations {
				if op := &fn.Blocks[b].Operations[o]; op.Kind == OpDecimalBinaryChecked {
					facts := *op.DecimalOperation
					facts.RoundsInexactQuotient = true
					op.DecimalOperation = &facts
				}
			}
		}
	}
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "rounding") {
		t.Fatalf("verify = %v", err)
	}
}

// MD-049 § 15(4): inside try a contract-bearing T op T has two failure
// points on one operator, ArithmeticError first and then
// ConversionError.Contract. A test boundary routes both (run natively by
// cmd/compiler TestFixedScaleDecimalTryRoutesArithmeticAndContract);
// propagation into Result[_, error] needs the open error root that Semantic
// IR does not represent yet (generics.yaml MD-120 backend gates), and a
// contract-free T inside try keeps the single arithmetic point.
func TestFixedScaleDecimalContractInsideTryRoutesBothPoints(t *testing.T) {
	_, err := analyzedModule(t, "module main\n\ntype Amount decimal scale 2 range 0m..1000m\n\nfn Total(a: Amount, b: Amount) Result[Amount, error] {\n    return Ok(try a + b)\n}\n", 21)
	if err == nil || !strings.Contains(err.Error(), "type error") {
		t.Fatalf("err = %v", err)
	}
	module, err := analyzedModule(t, "module main\n\ntype Cents decimal scale 2\n\nfn Total(a: Cents, b: Cents) Result[Cents, ArithmeticError] {\n    return Ok(try a + b)\n}\n", 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
}
