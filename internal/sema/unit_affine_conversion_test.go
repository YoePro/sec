package sema

import (
	"strings"
	"testing"
)

const affineConversionUnits = `module main
unit K physical
impl <K> {
    Dimension: [thermodynamic_temperature^1]
    Kind: UnitKind.ThermodynamicTemperature
    Origin: UnitOrigin.AbsoluteZero
}
unit C physical
impl <C> {
    Dimension: [thermodynamic_temperature^1]
    Kind: UnitKind.ThermodynamicTemperature
    Transform: UnitTransform.Affine
    Scale: 1
    Offset: 273.15
    Origin: UnitOrigin.AbsoluteZero
}
unit R physical
impl <R> {
    Dimension: [thermodynamic_temperature^1]
    Kind: UnitKind.ThermodynamicTemperature
    Transform: UnitTransform.Affine
    Scale: -2
    Offset: 400
    Origin: UnitOrigin.AbsoluteZero
}
unit Z physical
impl <Z> {
    Dimension: [thermodynamic_temperature^1]
    Kind: UnitKind.ThermodynamicTemperature
    Transform: UnitTransform.Affine
    Scale: 1
    Offset: 273.15
    Origin: UnitOrigin.Zero
}
unit KD physical
impl <KD> {
    Dimension: [thermodynamic_temperature^1]
    Kind: UnitKind.ThermodynamicTemperature
}
`

// MD-048 affine conversion conformance A01–A05: the exact point mapping
// (a*S_s + O_s - O_t)/S_t, a signed non-zero affine Scale whose reversed
// direction round-trips with reversed interval endpoints, the difference path
// that applies the scale but never the point offset, and point-origin
// compatibility established from declared Origin data only.
//
// Rules:
//   - rules/types/units.md — §§ 21, 21.1(1)–(5), 23.2(2)
//   - rules/corrections/applied/MD-048-units-normative-correction-2026-11-19-20261119.md — conformance A01–A05
func TestAffineUnitConversionConformance(t *testing.T) {
	t.Run("A01 affine point to compatible linear point", func(t *testing.T) {
		analyzer, errors := analyzeSourceWithAnalyzer(t, affineConversionUnits+`fn Use(value: decimal<C>) decimal<K> {
    let kelvin: decimal<K> := value
    return kelvin
}
`)
		assertSemaErrors(t, errors, nil)
		plan := onlyUnitConversionPlan(t, analyzer)
		if plan.Factor.RatString() != "1" || plan.Offset.RatString() != "5463/20" {
			t.Fatalf("C -> K plan factor=%s offset=%s, want 1 and 273.15", plan.Factor.RatString(), plan.Offset.RatString())
		}
	})
	t.Run("A02 negative affine scale round-trips", func(t *testing.T) {
		analyzer, errors := analyzeSourceWithAnalyzer(t, affineConversionUnits+`fn Forward(value: decimal<R>) decimal<K> {
    let kelvin: decimal<K> := value
    return kelvin
}
fn Back(value: decimal<K>) decimal<R> {
    let reversed: decimal<R> := value
    return reversed
}
`)
		assertSemaErrors(t, errors, nil)
		var forward, back *UnitConversionPlan
		for _, plan := range analyzer.unitConversionPlans {
			plan := plan
			switch {
			case plan.Source.Named == "R" && plan.Target.Named == "K":
				forward = &plan
			case plan.Source.Named == "K" && plan.Target.Named == "R":
				back = &plan
			}
		}
		if forward == nil || back == nil {
			t.Fatalf("missing plans: %+v", analyzer.unitConversionPlans)
		}
		// K = R*(-2) + 400 and R = (K - 400)/(-2): the composition is identity.
		if forward.Factor.RatString() != "-2" || forward.Offset.RatString() != "400" || back.Factor.RatString() != "-1/2" || back.Offset.RatString() != "200" {
			t.Fatalf("forward %s,%s back %s,%s", forward.Factor.RatString(), forward.Offset.RatString(), back.Factor.RatString(), back.Offset.RatString())
		}
	})
	t.Run("A02 reversed interval endpoints in integer carriers", func(t *testing.T) {
		for _, tc := range []struct {
			name, body string
			valid      bool
		}{
			// R = (K - 400)/(-2): the factor -1/2 is exact in an integer carrier only for one known value.
			{"non-integral reversed factor over a range", "if value >= 0 && value <= 400 && value % 2 == 0 {\n        let r: int16<R> := value\n        discard r\n    }", false},
			{"single exact value", "let k: int16<K> := 100\n    let r: int16<R> := k\n    discard r\n    discard value", true},
			{"forward reversed interval overflows", "let r: int8<R> := 100\n    let k: int8<K> := r\n    discard k\n    discard value", false},
			{"forward reversed interval fits", "let r: int16<R> := 100\n    let k: int16<K> := r\n    discard k\n    discard value", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				errors := analyzeSource(t, affineConversionUnits+"fn Use(value: int16<K>) void {\n    "+tc.body+"\n}\n")
				if tc.valid && len(errors) != 0 || !tc.valid && len(errors) == 0 {
					t.Fatalf("valid=%v, got %+v", tc.valid, errors)
				}
			})
		}
	})
	t.Run("A03 difference uses scale but never offset", func(t *testing.T) {
		analyzer, errors := analyzeSourceWithAnalyzer(t, affineConversionUnits+`fn Use(first: decimal<R>, second: decimal<R>) decimal<KD> {
    let difference: decimal<KD> := first - second
    return difference
}
`)
		assertSemaErrors(t, errors, nil)
		plan := onlyUnitConversionPlan(t, analyzer)
		if plan.Factor.RatString() != "-2" || plan.Offset.Sign() != 0 {
			t.Fatalf("difference plan factor=%s offset=%s, want -2 and 0", plan.Factor.RatString(), plan.Offset.RatString())
		}
	})
	t.Run("A04 incompatible declared origins", func(t *testing.T) {
		errors := analyzeSource(t, affineConversionUnits+`fn Use(value: decimal<Z>) decimal<C> {
    let celsius: decimal<C> := value
    return celsius
}
`)
		if len(errors) == 0 {
			t.Fatal("conversion between point units with different declared origins was accepted")
		}
	})
	t.Run("A05 zero affine scale", func(t *testing.T) {
		errors := analyzeSource(t, "module main\nunit bad physical\nimpl <bad> {\n    Dimension: [thermodynamic_temperature^1]\n    Transform: UnitTransform.Affine\n    Scale: 0\n    Offset: 1\n    Origin: UnitOrigin.AbsoluteZero\n}\n")
		if len(errors) != 1 || !strings.Contains(errors[0].Message, "Scale must be non-zero") {
			t.Fatalf("want one zero-scale declaration error, got %+v", errors)
		}
	})
}

func onlyUnitConversionPlan(t *testing.T, analyzer *Analyzer) UnitConversionPlan {
	t.Helper()
	if len(analyzer.unitConversionPlans) != 1 {
		t.Fatalf("want one unit conversion plan, got %+v", analyzer.unitConversionPlans)
	}
	for _, plan := range analyzer.unitConversionPlans {
		return plan
	}
	return UnitConversionPlan{}
}
