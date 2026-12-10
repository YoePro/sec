package sema

import (
	"strings"
	"testing"
)

const referenceUnits = `module main
unit W physical
impl <W> {
    Dimension: [mass^1, length^2, time^-3]
    Kind: UnitKind.Power
}
unit mW physical
impl <mW> {
    Dimension: [mass^1, length^2, time^-3]
    Kind: UnitKind.Power
    Scale: 1 / 1000
}
unit s physical
impl <s> {
    Dimension: [time^1]
    Kind: UnitKind.Time
}
unit K physical
impl <K> {
    Dimension: [thermodynamic_temperature^1]
    Origin: UnitOrigin.AbsoluteZero
}
`

func logarithmicUnit(name, reference string) string {
	text := "unit " + name + " ratio\nimpl <" + name + "> {\n    Dimension: []\n    Kind: UnitKind.Ratio\n    Transform: UnitTransform.Logarithmic\n    LogBase: 10\n    LogFactor: 10\n"
	if reference != "" {
		text += "    Reference: " + reference + "\n"
	}
	return text + "}\n"
}

// MD-048 typed Reference (L03–L05, L07–L08): a Reference is an ordinary typed
// compile-time quantity whose initializer carrier, unit, linear dimension,
// Kind and exact canonical value are retained apart from the dimensionless
// coordinate unit; a reference-free logarithmic ratio is valid, fabricates no
// Reference and fails only when the absent Reference is read.
//
// Rules:
//   - rules/types/units.md — §§ 22.1(1)–(4), 22.2(1)–(6)
//   - rules/corrections/applied/MD-048-units-normative-correction-2026-11-19-20261119.md — conformance L03–L08
func TestTypedUnitReference(t *testing.T) {
	t.Run("L05 carrier-qualified constructor", func(t *testing.T) {
		analyzer, errors := analyzeSourceWithAnalyzer(t, referenceUnits+logarithmicUnit("dBm", "decimal128<W>(0.001)"))
		assertSemaErrors(t, errors, nil)
		unit := analyzer.units["dBm"]
		if unit.ReferenceCarrier != "decimal128" || unit.ReferenceUnit != "W" || unit.ReferenceValue.RatString() != "1/1000" ||
			unit.ReferenceKind != "UnitKind.Power" || !unit.ReferenceDimension.Equal(analyzer.units["W"].Dimension) ||
			unit.ReferenceCanonical.RatString() != "1/1000" {
			t.Fatalf("reference facts = carrier %q unit %q value %v kind %q dimension %v canonical %v", unit.ReferenceCarrier, unit.ReferenceUnit,
				unit.ReferenceValue, unit.ReferenceKind, unit.ReferenceDimension, unit.ReferenceCanonical)
		}
		if unit.Dimension.Equal(unit.ReferenceDimension) {
			t.Fatal("the coordinate unit's dimensionless metadata erased the reference domain or vice versa")
		}
	})
	t.Run("quantity literal uses the default carrier and canonical scale", func(t *testing.T) {
		analyzer, errors := analyzeSourceWithAnalyzer(t, referenceUnits+logarithmicUnit("dBmW", "1<mW>"))
		assertSemaErrors(t, errors, nil)
		unit := analyzer.units["dBmW"]
		if unit.ReferenceCarrier != "decimal" || unit.ReferenceValue.RatString() != "1" || unit.ReferenceCanonical.RatString() != "1/1000" {
			t.Fatalf("carrier %q value %v canonical %v", unit.ReferenceCarrier, unit.ReferenceValue, unit.ReferenceCanonical)
		}
	})
	t.Run("L03 L04 reference-free ratio", func(t *testing.T) {
		analyzer, errors := analyzeSourceWithAnalyzer(t, referenceUnits+logarithmicUnit("dB", ""))
		assertSemaErrors(t, errors, nil)
		if unit := analyzer.units["dB"]; unit.Declared["reference"] || unit.ReferenceValue != nil || unit.Reference != "" {
			t.Fatalf("reference fabricated for a ratio: %+v", unit)
		}
		errors = analyzeSource(t, referenceUnits+logarithmicUnit("dB", "")+"fn Read() decimal {\n    return <dB>.Reference\n}\n")
		if len(errors) != 1 || !strings.Contains(errors[0].Message, "Reference") {
			t.Fatalf("want one metadata read error, got %+v", errors)
		}
	})
	t.Run("public read that cannot represent the exact reference", func(t *testing.T) {
		source := referenceUnits + logarithmicUnit("fine", "decimal128<W>(0.12345678901234567890123456789)")
		assertSemaErrors(t, analyzeSource(t, source), nil)
		errors := analyzeSource(t, source+"fn Read() decimal<W> {\n    return <fine>.Reference\n}\n")
		if len(errors) != 1 || !strings.Contains(errors[0].Message, "cannot be represented as decimal") {
			t.Fatalf("want one projection error on the read only, got %+v", errors)
		}
	})
	t.Run("L07 referenced level to unrelated reference domain", func(t *testing.T) {
		errors := analyzeSource(t, referenceUnits+logarithmicUnit("dBm", "0.001<W>")+logarithmicUnit("dBs", "1<s>")+
			"fn Use(level: decimal<dBm>) decimal<dBs> {\n    let other: decimal<dBs> := level\n    return other\n}\n")
		if len(errors) == 0 {
			t.Fatal("a power level converted to a time-referenced level")
		}
	})
	for _, tc := range []struct{ name, metadata, want string }{
		{"L08 base one", "LogBase: 1\n    LogFactor: 10", "invalid LogBase metadata"},
		{"L08 zero base", "LogBase: 0\n    LogFactor: 10", "invalid LogBase metadata"},
		{"L08 negative base", "LogBase: -10\n    LogFactor: 10", "invalid LogBase metadata"},
		{"L08 zero factor", "LogBase: 10\n    LogFactor: 0", "invalid LogFactor metadata"},
		{"L08 zero reference", "LogBase: 10\n    LogFactor: 10\n    Reference: 0<W>", "Reference must be positive"},
		{"L08 negative reference", "LogBase: 10\n    LogFactor: 10\n    Reference: decimal<W>(-1)", "Reference must be positive"},
		{"inexact integer carrier", "LogBase: 10\n    LogFactor: 10\n    Reference: int32<W>(0.5)", "invalid Reference metadata"},
		{"point reference domain", "LogBase: 10\n    LogFactor: 10\n    Reference: 1<K>", "is not a linear non-point unit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errors := analyzeSource(t, referenceUnits+"unit bad ratio\nimpl <bad> {\n    Dimension: []\n    Transform: UnitTransform.Logarithmic\n    "+tc.metadata+"\n}\n")
			if len(errors) != 1 || !strings.Contains(errors[0].Message, tc.want) {
				t.Fatalf("want exactly one %q, got %+v", tc.want, errors)
			}
		})
	}
}
