package sema

import (
	"reflect"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// letValueTypes analyzes source and returns the resolved type of every let
// initializer by binding name.
func letValueTypes(t *testing.T, source string) (map[string]Type, []Error) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	errors := a.Analyze(program)
	types := map[string]Type{}
	walkASTValue(reflect.ValueOf(program), func(node any) {
		if let, ok := node.(*ast.LetStatement); ok && let.Name != nil && let.Value != nil {
			if typ, typed := a.ResolvedTypeOf(let.Value); typed {
				types[let.Name.Value] = typ
			}
		}
	})
	return types, errors
}

// MD-150: named, chained and unit-bearing floats inherit the member family
// with their exact type as success type; classification returns bool; the
// coordinate stays in its declared unit; T.Unit names the declared unit.
// Rules: rules/library/core-library.md — § 9.4(1)-(3), (7).
func TestFloatMembersOnNamedAndUnitFloats(t *testing.T) {
	types, errors := letValueTypes(t, `
module main

unit km physical
unit g physical

type Measurement float64
type Reading Measurement
type Distance float64<km>
type Weight float64<g>

fn Use(value: Measurement, chained: Reading, distance: Distance, raw: float64<km>) bool {
    let absolute := value.Abs
    let floor := chained.Floor
    let rounded := distance.Floor
    let rawRounded := raw.Round
    let low := distance.Min(distance)
    let literal := distance.Max(2.5)
    let weightUnit := Weight.Unit
    let measurementUnit := Measurement.Unit
    let primitiveUnit := float64.Unit
    let intUnit := int32.Unit
    let largest := Measurement.Max
    discard absolute
    discard floor
    discard rounded
    discard rawRounded
    discard low
    discard literal
    discard weightUnit
    discard measurementUnit
    discard primitiveUnit
    discard intUnit
    discard largest
    return value.IsNaN || distance.IsFinite
}
`)
	assertSemaErrors(t, errors, nil)
	for name, want := range map[string]string{
		"absolute": "Measurement", "floor": "Reading", "rounded": "Distance", "low": "Distance", "literal": "Distance", "largest": "Measurement",
		"weightUnit": "Option[string]", "measurementUnit": "Option[string]", "primitiveUnit": "Option[string]", "intUnit": "Option[string]",
	} {
		if typ, ok := types[name]; !ok || typeDisplayName(typ) != want {
			t.Fatalf("%s has type %s, want %s", name, typeDisplayName(typ), want)
		}
	}
	if raw := types["rawRounded"]; raw.Kind != FloatType || raw.Unit != "km" {
		t.Fatalf("raw km rounding must keep the unit: %+v", raw)
	}
}

// Exact argument types: a different unit, a different named type over the
// same carrier and a different carrier are rejected for Min/Max/Clamp, while
// an explicitly converted argument is accepted (§ 9.4(5)).
// Rules: rules/library/core-library.md — § 9.4(5).
func TestFloatMethodArgumentsMustHaveExactType(t *testing.T) {
	errors := analyzeSourceRaw(t, `
module main

unit km physical
unit m physical

type Price float64
type Cost float64

fn Bad(distance: float64<km>, limit: float64<m>, price: Price, cost: Cost, wide: float64, narrow: float32) void {
    let a := distance.Min(limit)
    let b := price.Max(cost)
    let c := wide.Min(narrow)
    let d := price.Clamp(cost, cost)
    discard a
    discard b
    discard c
    discard d
}
`)
	joined := ""
	for _, err := range errors {
		joined += err.Error() + "\n"
	}
	for _, want := range []string{"Min argument must be float64<km>", "Price.Max argument must be Price, got Cost", "float64.Min argument must be float64, got float32", "Price.Clamp argument must be Price, got Cost"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
	if errs := analyzeSourceRaw(t, "module main\n\ntype Price float64\n\nfn Good(price: Price, raw: float64) Price {\n    return price.Min(Price(raw))\n}\n"); len(errs) != 0 {
		t.Fatalf("explicit conversion must be accepted: %v", errs)
	}
}

// Constrained floats: a value-producing getter never yields an unchecked T
// (named boundary until the checked getter exists), classification stays a
// bool, the explicit carrier conversion is the unconstrained path, and
// non-finite constants are unavailable under range and finite contracts
// (§ 9.4(4), (6)); the superseded call spelling is diagnosed (§ 9.3).
// Rules: rules/library/core-library.md — §§ 9.3, 9.4(4), 9.4(6).
func TestFloatMembersOnConstrainedFloatsAndMigration(t *testing.T) {
	valid := analyzeSourceRaw(t, "module main\n\ntype Offset float64 range -100..50\n\nfn Use(value: Offset) float64 {\n    let nan := value.IsNaN\n    discard nan\n    return float64(value).Abs\n}\n")
	if len(valid) != 0 {
		t.Fatalf("classification and the explicit carrier path must be valid: %v", valid)
	}
	errors := analyzeSourceRaw(t, `
module main

type Offset float64 range -100..50
type Finite float64 finite

fn Bad(value: Offset, x: float64) void {
    let a := value.Abs
    let b := Offset.Infinity
    let c := Finite.NaN
    let d := x.IsNaN()
    let e := Offset.Max
    discard a
    discard b
    discard c
    discard d
    discard e
}
`)
	joined := ""
	for _, err := range errors {
		joined += err.Error() + "\n"
	}
	for _, want := range []string{
		"Offset.Abs on the constrained type Offset needs contract validation",
		"Offset.Infinity is unavailable: the contracts of Offset exclude it",
		"Finite.NaN is unavailable: the contracts of Finite exclude it",
		"float64.IsNaN is a property and cannot be called",
		"Offset.Max on the constrained type Offset needs contract-derived validation",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
}
