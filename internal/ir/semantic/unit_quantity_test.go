package semantic

import (
	"strings"
	"testing"
)

const unitQuantitySource = roundedConversionPrelude + `
unit Meter physical
unit Milli physical
impl <Meter> {
    Dimension: [length^1]
    Kind: length
    Scale: 1
}
impl <Milli> {
    Dimension: [length^1]
    Kind: length
    Scale: 1 / 1000
}
unit rpm physical
impl <rpm> {
    Kind: frequency
    Dimension: [time^-1]
    Scale: 1 / 60
}
unit Hz physical
impl <Hz> {
    Kind: frequency
    Dimension: [time^-1]
    Scale: 1
}

fn Guarded(a: int64<Meter>) int64<Milli> {
    if a >= -5 && a <= 5 {
        let b: int64<Milli> := a
        return b
    }
    return 0
}

fn ToMeter(x: decimal<Milli>) decimal<Meter> {
    return x
}

fn Rounded(speed: decimal<rpm>) Result[uint16<Hz>, ConversionError] {
    return Ok(try uint16<Hz>(speed, RoundingMode.Ceil))
}

fn Proven(speed: uint8<rpm>) uint16<Hz> {
    return uint16<Hz>(speed, RoundingMode.Floor)
}

fn Negative() decimal<rpm> {
    let a: decimal<rpm> := -90
    let b: decimal<rpm> := -1.5
    return a + b
}

fn main() int {
    return 0
}
`

// Unit quantities are represented in Semantic IR (semantic_ir.md § 20(2)):
// a quantity is a named type over its numeric carrier whose identity is the
// carrier and unit, carrying unit, factors, dimension, Kind, transform,
// scale and role; implicit exact conversions are unit.convert and rounded
// conversions with a unit scale are unit.to-integer, each with the explicit
// plan (factor, offset, proof or rounding, source and target quantities).
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 20(1)-(6)
//   - rules/types/units.md — §§ 28-30
func TestUnitQuantitiesInSemanticIR(t *testing.T) {
	module, err := buildPackage15Source(t, unitQuantitySource, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	var types strings.Builder
	for _, typ := range module.Types.types {
		types.WriteString(formatType(typ) + "\n")
	}
	for _, want := range []string{
		`named "unit::int64<Meter>"`,
		"quantity(unit=Meter identity=named named=Meter factors=Meter^1 dimension=length^1 categories=physical kind=UnitKind.Length transform=linear scale=1 role=vector)",
		"quantity(unit=Milli",
		"scale=1/1000",
	} {
		if !strings.Contains(types.String(), want) {
			t.Fatalf("missing %q in types:\n%s", want, types.String())
		}
	}
	for name, want := range map[string][]string{
		"Guarded":  {"unit.convert", "factor=1000 offset=0 proof=integer-value-range range=-5000..5000", `source="unit::int64<Meter>" target="unit::int64<Milli>"`},
		"ToMeter":  {"unit.convert", "factor=1/1000 offset=0 proof=exact-decimal", "fail.arithmetic"},
		"Rounded":  {"unit.to-integer", "factor=1/60 offset=0", "rounding=ceiling failures=OutOfRange", "union.construct"},
		"Proven":   {"unit.to-integer", "range=0..4", "rounding=floor"},
		"Negative": {`const.decimal "(-90)" coefficient=-90 scale=0`, `const.decimal "(-1.5)" coefficient=-15 scale=1`, "decimal.binary-checked add"},
	} {
		var out strings.Builder
		formatFunction(&out, loopFunction(t, module, name))
		for _, fragment := range want {
			if !strings.Contains(out.String(), fragment) {
				t.Fatalf("%s: missing %q:\n%s", name, fragment, out.String())
			}
		}
		if name == "Proven" && strings.Contains(out.String(), "conditional-branch") {
			t.Fatalf("Proven: a proven rounded conversion has no failure edge:\n%s", out.String())
		}
	}
}

// The verifier rejects tampered quantity types and conversion plans.
func TestUnitQuantityVerifierRejectsTampering(t *testing.T) {
	find := func(module *Module, name string, kind OpKind) *Operation {
		for _, block := range loopFunction(t, module, name).Blocks {
			for index := range block.Operations {
				if block.Operations[index].Kind == kind {
					return &block.Operations[index]
				}
			}
		}
		t.Fatalf("%s: no %s", name, kind)
		return nil
	}
	for _, test := range []struct {
		name, want string
		mutate     func(*Module)
	}{
		{"identity", "does not match carrier and unit", func(m *Module) {
			for i := range m.Types.types {
				if m.Types.types[i].Quantity != nil {
					m.Types.types[i].Quantity = &QuantityFacts{Unit: "Other", IdentityKind: "named"}
					return
				}
			}
		}},
		{"proof", "proof", func(m *Module) { find(m, "Guarded", OpUnitConvert).UnitConversion.Proof = "exact-decimal" }},
		{"range", "proven interval", func(m *Module) { find(m, "Guarded", OpUnitConvert).UnitConversion.Minimum = "" }},
		{"factor", "invalid factor", func(m *Module) { find(m, "ToMeter", OpUnitConvert).UnitConversion.Factor = "0" }},
		{"same", "distinct source and target", func(m *Module) {
			op := find(m, "ToMeter", OpUnitConvert)
			op.UnitConversion.Target = op.UnitConversion.Source
		}},
		{"quantity", "unknown quantity", func(m *Module) { find(m, "ToMeter", OpUnitConvert).UnitConversion.Source = "unit::decimal<Nowhere>" }},
		{"decimal-results", "yields value, failed and reason", func(m *Module) {
			op := find(m, "ToMeter", OpUnitConvert)
			op.Results = op.Results[:1]
		}},
		{"rounding", "unknown rounding", func(m *Module) { find(m, "Rounded", OpUnitToInteger).RoundingMode = "up" }},
		{"failures", "reports OutOfRange", func(m *Module) {
			find(m, "Rounded", OpUnitToInteger).ConversionFailures = []string{"PrecisionLoss"}
		}},
		{"offset", "invalid offset", func(m *Module) { find(m, "Rounded", OpUnitToInteger).UnitConversion.Offset = "x" }},
		// PrecisionLoss belongs only to an exact (duration) conversion and
		// needs its own reason flag.
		{"rounded-precision", "PrecisionLoss only after it", func(m *Module) {
			find(m, "Rounded", OpUnitToInteger).ConversionFailures = []string{"OutOfRange", "PrecisionLoss"}
		}},
		{"exact-reasons", "one flag per reason", func(m *Module) {
			op := find(m, "Rounded", OpUnitToInteger)
			op.RoundingMode, op.ConversionFailures = unitExactMode, []string{"OutOfRange", "PrecisionLoss"}
		}},
	} {
		module, err := buildPackage15Source(t, unitQuantitySource, "")
		if err != nil {
			t.Fatal(err)
		}
		test.mutate(module)
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: want %q, got %v", test.name, test.want, err)
		}
	}
}

// A signed integer literal shaped to a plain decimal parameter is the exact
// decimal value (types.md "Context shaping"); before 2026-12-14 it stayed a
// const.int and the call argument type did not match.
func TestSignedIntegerLiteralShapesToDecimal(t *testing.T) {
	module, err := buildPackage15Source(t, "module main\nfn G(x: decimal) decimal { return x }\nfn F() decimal {\n    return G(-90)\n}\nfn main() int { return 0 }\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	formatFunction(&out, loopFunction(t, module, "F"))
	if !strings.Contains(out.String(), `const.decimal "(-90)" coefficient=-90 scale=0`) {
		t.Fatalf("want a decimal constant argument:\n%s", out.String())
	}
}
