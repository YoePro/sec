package semantic

import (
	"strings"
	"testing"
)

// TestFloatingUnitConversionsLowerToUnitConvert keeps every exact floating
// plan explicit: a proven float conversion becomes one unit.convert with the
// floating-value-range proof, the exact factor and both quantity identities,
// never an erased carrier-only copy (semantic_ir.md § 20(4)-(6)).
// Rules: rules/corrections/applied/semantic-ir-units-correction-20260818.md — Erasure boundary;
// rules/compiler/semantic_ir.md — § 20(4)-(6).
func TestFloatingUnitConversionsLowerToUnitConvert(t *testing.T) {
	source := `module main
unit FloatSource physical
unit FloatTarget physical
impl <FloatSource> {
 Dimension: [length^1]
 Kind: length
 Scale: 2
}
impl <FloatTarget> {
 Dimension: [length^1]
 Kind: length
 Scale: 1
}
fn Guarded(value: float64<FloatSource>) float64<FloatTarget> {
 if value >= -1g && value <= 1g {
  return value
 }
 return 0
}
fn Constant() float32<FloatTarget> {
 let value: float32<FloatSource> := 1g
 return value
}
fn Take(value: float32<FloatTarget>) float32<FloatTarget> {
 return value
}
fn Argument(value: float32<FloatSource>) float32<FloatTarget> {
 if value > -1g && 1g >= value {
  return Take(value)
 }
 return 0
}
fn main() int {
 return 0
}
`
	module, err := buildPackage15Source(t, source, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Guarded", "Constant", "Argument"} {
		var out strings.Builder
		formatFunction(&out, loopFunction(t, module, name))
		text := out.String()
		if strings.Count(text, "unit.convert") != 1 || !strings.Contains(text, "factor=2 offset=0 proof=floating-value-range") ||
			!strings.Contains(text, `source="unit::`) || !strings.Contains(text, "<FloatSource>") || !strings.Contains(text, "<FloatTarget>") {
			t.Fatalf("%s: want one explicit floating unit.convert:\n%s", name, text)
		}
	}
}
