package semantic

import (
	"strings"
	"testing"
)

// decimalCorePrelude mirrors the sec/core types the decimal members name.
const decimalCorePrelude = roundedConversionPrelude + `
enum OverflowError error {
    Overflow,
}
`

// Decimal core members lower from Sema's member plans to decimal.compare,
// decimal.abs, decimal.integral, decimal.normalize, decimal.round-to and
// decimal.rescale with their declared Result error cases (core-library.md
// §§ 10.2, 10.5).
func TestDecimalCoreMembersLower(t *testing.T) {
	source := decimalCorePrelude + `
fn Props(v: decimal) bool {
    return v.IsZero || v.IsPositive || v.IsNegative || v.IsInteger
}

fn SignOf(v: decimal) int {
    return v.Sign
}

fn Whole(v: decimal) decimal {
    return v.Floor().Max(v.Ceiling()).Min(v.Truncate()).Min(v.Round()).Normalize()
}

fn AbsOf(v: decimal128) Result[decimal128, OverflowError] {
    return v.Abs()
}

fn ClampOf(v: decimal, low: decimal, high: decimal) Result[decimal, RangeError] {
    return v.Clamp(low, high)
}

fn RoundUp(v: decimal) Result[decimal, PrecisionError] {
    return v.RoundTo(2, RoundingMode.Ceil)
}

fn Exact(v: decimal) Result[decimal, PrecisionError] {
    return v.Rescale(1)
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
	for want, count := range map[string]int{
		"decimal.abs ":                  1,
		"decimal.integral floor ":       1,
		"decimal.integral ceiling ":     1,
		"decimal.integral truncate ":    2, // Truncate and IsInteger
		"decimal.integral nearest-even": 1,
		"decimal.normalize ":            1,
		"decimal.round-to ceiling ":     1,
		"decimal.rescale ":              1,
	} {
		if got := strings.Count(text, want); got != count {
			t.Fatalf("%q count = %d, want %d:\n%s", want, got, count, text)
		}
	}
	for _, op := range []OpKind{OpDecimalIntegral} {
		mutated := false
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if !mutated && block.Operations[index].Kind == op {
						block.Operations[index].RoundingMode = "up"
						mutated = true
					}
				}
			}
		}
		if err := Verify(module); err == nil || !strings.Contains(err.Error(), "rounding") {
			t.Fatalf("an unknown %s rounding must fail verification, got %v", op, err)
		}
	}
}

// Binary-float conversions (P21-29, core-library.md § 10.6, types.md § 25):
// float(d) is the exact decimal.to-float (OutOfRange then PrecisionLoss,
// nearest-even candidate); ToFloat* rounds once by nearest-even or its mode
// with only OutOfRange, a runtime mode dispatching over the cases; and
// decimal(f) is decimal.convert from the float with NonFinite then
// PrecisionLoss. A plain decimal never passes through a host float.
func TestDecimalBinaryFloatConversions(t *testing.T) {
	source := decimalCorePrelude + `
fn Exact(v: decimal) Result[float64, ConversionError] {
    return Ok(try float64(v))
}

fn Nearest(v: decimal128) Result[float32, ConversionError] {
    return v.ToFloat32()
}

fn ByMode(v: decimal, mode: RoundingMode) Result[float, ConversionError] {
    return v.ToFloat(mode)
}

fn FromFloat(v: float64) Result[decimal128, ConversionError] {
    return Ok(try decimal128(v))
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
		"rounding=nearest-even failures=OutOfRange,PrecisionLoss",
		"rounding=nearest-even failures=OutOfRange :",
		"rounding=floor failures=OutOfRange :",
		"rounding=away-from-zero failures=OutOfRange :",
		"failures=NonFinite,PrecisionLoss",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	// A rounded decimal.to-float cannot claim PrecisionLoss, and an exact
	// one rounds nearest-even.
	for _, mutate := range []func(*Operation){
		func(op *Operation) { op.RoundingMode = "floor" },
		func(op *Operation) { op.ConversionFailures = []string{"PrecisionLoss", "OutOfRange"} },
	} {
		copy, err := analyzedModule(t, source, 21)
		if err != nil {
			t.Fatal(err)
		}
		mutated := false
		for _, fn := range copy.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					op := &block.Operations[index]
					if !mutated && op.Kind == OpDecimalToFloat && len(op.ConversionFailures) == 2 {
						mutate(op)
						mutated = true
					}
				}
			}
		}
		if !mutated {
			t.Fatal("no exact decimal.to-float to mutate")
		}
		if err := Verify(copy); err == nil || !strings.Contains(err.Error(), "decimal.to-float") {
			t.Fatalf("mutated decimal.to-float verified: %v", err)
		}
	}
}

// A runtime RoundingMode argument dispatches over the enum cases to one
// fixed-mode rounding each; ToInt* converts exactly (truncate with
// OutOfRange then PrecisionLoss) or by its mode.
func TestDecimalRuntimeModeAndToInt(t *testing.T) {
	module, err := analyzedModule(t, decimalCorePrelude+`
fn RoundBy(v: decimal, mode: RoundingMode) Result[decimal, PrecisionError] {
    return v.RoundTo(2, mode)
}

fn Exact(v: decimal) Result[int, ConversionError] {
    return v.ToInt()
}

fn Floor(v: decimal128) Result[int64, ConversionError] {
    return v.ToInt64(RoundingMode.Floor)
}
`, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for want, count := range map[string]int{
		"decimal.round-to ": 6,
		"enum.compare":      5,
		"rounding=truncate failures=OutOfRange,PrecisionLoss": 1,
		"rounding=floor failures=OutOfRange":                  1,
	} {
		if got := strings.Count(text, want); got != count {
			t.Fatalf("%q count = %d, want %d:\n%s", want, got, count, text)
		}
	}
}

// Fixed-scale T members follow their MD-049 § 12(7) plans: selections keep a
// T operand, an integral rounding is placed on T's grid (decimal.rescale with
// a precision-exhausted failure endpoint) and checked against T's range when
// the plan does not prove it; carrier members return the carrier.
func TestDecimalFixedScaleMembers(t *testing.T) {
	module, err := analyzedModule(t, decimalCorePrelude+`
type Cents decimal scale 2
type Band decimal scale 2 range 0.50m..9.50m

fn Pick(a: Cents, b: Cents) Cents {
    return a.Max(b)
}

fn Down(v: Band) Band {
    return v.Floor()
}

fn Plain(v: Cents) decimal {
    return v.Normalize()
}
`, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{"decimal.integral floor", "decimal.rescale", "precision-exhausted", "decimal.normalize", "named.convert"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "panic") {
		t.Fatalf("an unproven Band.Floor must check the range contract:\n%s", text)
	}
}

// Exact explicit conversions: integer and decimal sources become
// decimal.convert (proven exact or checked with PrecisionLoss) and an
// unrounded decimal-to-integer conversion truncates with OutOfRange then
// PrecisionLoss.
func TestDecimalExplicitConversions(t *testing.T) {
	module, err := analyzedModule(t, decimalCorePrelude+`
fn Up(v: int) decimal {
    return decimal(v)
}

fn Wide(v: decimal) decimal128 {
    return decimal128(v)
}

fn Narrow(v: decimal128) Result[decimal, ConversionError] {
    return Ok(try decimal(v))
}

fn Whole(v: decimal) Result[int32, ConversionError] {
    return Ok(try int32(v))
}

fn Truth(v: decimal) bool {
    return bool(v)
}
`, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for want, count := range map[string]int{
		"decimal.convert %":                                   3,
		"failures=PrecisionLoss":                              1,
		"rounding=truncate failures=OutOfRange,PrecisionLoss": 1,
	} {
		if got := strings.Count(text, want); got != count {
			t.Fatalf("%q count = %d, want %d:\n%s", want, got, count, text)
		}
	}
}
