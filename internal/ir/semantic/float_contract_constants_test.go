package semantic

import (
	"testing"
)

// MD-150 § 7(2): Min/Max of a constrained float lower to the contract-derived
// constant Sema resolved, never to the carrier's float.property; Epsilon and
// unconstrained reads keep float.property.
// Rules: rules/library/core-library.md — § 9.4(6).
func TestContractDerivedFloatConstantsLowerAsConstants(t *testing.T) {
	module, err := analyzedModule(t, `module main

type Offset float64 range -100..50

fn Bounds() Offset {
    let low := Offset.Min
    let high := Offset.Max
    let step := Offset.Epsilon
    let carrier := float64.Max
    discard carrier
    discard step
    discard high
    return low
}

fn main() int {
    discard Bounds()
    return 0
}
`, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	constants, properties := map[string]bool{}, map[string]bool{}
	for _, fn := range module.Functions {
		if fn.Name != "Bounds" {
			continue
		}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				switch op.Kind {
				case OpConstFloat:
					constants[op.FloatLexeme] = op.Float != nil && op.Float.Canonical
				case OpFloatProperty:
					properties[op.FloatCore] = true
				}
			}
		}
	}
	if !constants["-100"] || !constants["50"] {
		t.Fatalf("derived extrema were not canonical constants: %v (properties %v)", constants, properties)
	}
	if properties["min"] || !properties["max"] || !properties["epsilon"] {
		t.Fatalf("properties = %v; only float64.Max and Offset.Epsilon keep float.property", properties)
	}
}
