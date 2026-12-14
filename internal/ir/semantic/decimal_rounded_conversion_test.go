package semantic

import (
	"strings"
	"testing"
)

const decimalRoundedSource = roundedConversionPrelude + `
fn Floor(x: decimal) Result[int64, ConversionError] {
    return Ok(try int64(x, RoundingMode.Floor))
}

fn Wide(x: decimal128) uint8 {
    return try uint8(x, RoundingMode.NearestAwayFromZero) { Err(_) => 0 }
}

fn main() int {
    return 0
}
`

// MD-047 (units.md § 30): T(decimalValue, RoundingMode.M) at run time is one
// decimal.to-integer — the value rounds exactly once by the mode and the
// rounded integer is range-checked — whose only failure,
// ConversionError.OutOfRange, routes through the conversion's try; no
// float.round, numeric.convert or intermediate value takes part.
//
// Rules:
//   - rules/types/units.md — § 30
//   - rules/library/core-library.md — § 10.3
func TestDecimalRoundedConversionLowering(t *testing.T) {
	module, err := buildPackage15Source(t, decimalRoundedSource, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]string{"Floor": "floor", "Wide": "nearest-away"} {
		var out strings.Builder
		formatFunction(&out, loopFunction(t, module, name))
		text := out.String()
		if strings.Count(text, "decimal.to-integer") != 1 || !strings.Contains(text, "rounding="+mode+" failures=OutOfRange") ||
			strings.Contains(text, "float.round") || strings.Contains(text, "numeric.convert") || !strings.Contains(text, "union.construct") {
			t.Fatalf("%s: want one decimal.to-integer routing OutOfRange:\n%s", name, text)
		}
	}
}

// The verifier rejects a decimal.to-integer with a non-decimal operand, an
// unknown rounding, other failures, or a non-integer candidate.
func TestDecimalRoundedConversionVerifierRejectsTampering(t *testing.T) {
	for _, test := range []struct {
		name, want string
		mutate     func(*Module, *Operation)
	}{
		{"rounding", "unknown rounding", func(_ *Module, op *Operation) { op.RoundingMode = "up" }},
		{"failures", "yields a candidate, failed and the OutOfRange reason", func(_ *Module, op *Operation) { op.ConversionFailures = []string{"PrecisionLoss"} }},
		{"results", "yields a candidate, failed and the OutOfRange reason", func(_ *Module, op *Operation) { op.Results = op.Results[:2] }},
		{"candidate", "integer candidate", func(_ *Module, op *Operation) { op.Results[0].Type = op.Results[1].Type }},
		{"operand", "requires one decimal or decimal128 operand", func(m *Module, op *Operation) { op.Operands = nil }},
	} {
		module, err := buildPackage15Source(t, decimalRoundedSource, "")
		if err != nil {
			t.Fatal(err)
		}
		var target *Operation
		for _, block := range loopFunction(t, module, "Floor").Blocks {
			for index := range block.Operations {
				if block.Operations[index].Kind == OpDecimalToInteger {
					target = &block.Operations[index]
				}
			}
		}
		if target == nil {
			t.Fatal("no decimal.to-integer")
		}
		test.mutate(module, target)
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: want %q, got %v", test.name, test.want, err)
		}
	}
}

// operators.md § 17(7): a folded decimal constant takes its contextual
// decimal128 type (`let x: decimal128 := -2.5`), so passing it on needs no
// conversion and the call argument matches the parameter type.
func TestFoldedDecimalConstantTakesContextualWidth(t *testing.T) {
	module, err := hostedModule(t, "module main\n\nfn W(x: decimal128) decimal128 {\n    return x\n}\n\nfn F() decimal128 {\n    let a: decimal128 := -2.5\n    return W(a)\n}\n\nfn main() int {\n    return 0\n}\n", 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
}
