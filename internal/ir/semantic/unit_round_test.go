package semantic

import (
	"strings"
	"testing"
)

// Every rounded or exact conversion between carriers is one verified unit.round,
// and a changed plan is rejected.
// Rules: rules/types/units.md — § 30(4)–(5); rules/compiler/semantic_ir.md — §§ 17, 20(5)-(6).
func TestUnitRoundIsVerified(t *testing.T) {
	source := `module main

unit m physical
impl <m> {
    Kind: length
    Dimension: [length^1]
    Scale: 1
}

unit yard physical
impl <yard> {
    Kind: length
    Dimension: [length^1]
    Scale: 9144 / 10000
}

fn Convert(v: float64<yard>, w: decimal<m>) Result[int, ConversionError] {
    let exact := try decimal<m>(v)
    let single := try float32<m>(v, RoundingMode.Floor)
    let whole := try int32<m>(v, RoundingMode.Ceil)
    let yards := try decimal<yard>(w)
    if exact == w && single == 1.0<m> && whole == 1<m> && yards == 1<yard> {
        return Ok(1)
    }
    return Ok(0)
}

fn main() int { return 0 }
`
	for _, test := range []struct {
		name, want string
		change     func(op *Operation)
	}{
		{"unchanged", "", func(*Operation) {}},
		{"mode", "unknown rounding", func(op *Operation) { op.RoundingMode = "sideways" }},
		{"factor", "invalid factor", func(op *Operation) { op.UnitConversion.Factor = "0" }},
		{"plan", "no conversion plan", func(op *Operation) { op.UnitConversion = nil }},
		{"failures", "unit.round", func(op *Operation) { op.ConversionFailures = []string{"Contract"} }},
	} {
		module, err := buildPackage15Source(t, explicitUnitSource([]byte(source)), "")
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for f := range module.Functions {
			for b := range module.Functions[f].Blocks {
				operations := module.Functions[f].Blocks[b].Operations
				for o := range operations {
					if operations[o].Kind == OpUnitRound {
						if found == 0 {
							test.change(&operations[o])
						}
						found++
					}
				}
			}
		}
		if found != 4 {
			t.Fatalf("%s: %d unit.round operations, want 4", test.name, found)
		}
		err = Verify(module)
		if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s: Verify = %v, want %q", test.name, err, test.want)
		}
	}
}
