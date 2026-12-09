package semantic

import (
	"strings"
	"testing"
)

const roundedConversionPrelude = `
module main

// The test harness loads no core library; these mirror sec/core.
enum RoundingMode {
    NearestEven
    NearestAwayFromZero
    TowardZero
    AwayFromZero
    Ceil
    Floor
}

type ConversionError union error {
    OutOfRange,
    InvalidScalar,
    PrecisionLoss,
    ScaleOverflow,
    NonFinite,
}
`

// MD-047 (units.md § 30): a rounded conversion of a constant is the rounded
// const.int; an integer source under an identity transform is the ordinary
// integer conversion — numeric.convert-exact with a value-interval proof when
// Sema proved the interval, numeric.convert-checked under try routing
// ConversionError.OutOfRange otherwise — and the rounding is never applied to
// an intermediate value.
//
// Rules:
//   - rules/types/units.md — § 30
//   - rules/library/core-library.md — § 10.3
func TestRoundedConversionLowering(t *testing.T) {
	module, err := buildPackage15Source(t, roundedConversionPrelude+`
fn Constant() int8 {
    return int8(-2.5, RoundingMode.Floor)
}

fn Bounded(x: int8) int16 {
    return int16(x, RoundingMode.Ceil)
}

fn Checked(x: int32) Result[int8, ConversionError] {
    let v := try int8(x, RoundingMode.NearestEven)
    return Ok(v)
}

fn main() int {
    return 0
}
`, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, fn := range module.Functions {
		var kinds []string
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				kinds = append(kinds, string(op.Kind))
				if fn.Name == "Constant" && op.Kind == OpConstInt && op.Integer.Int64() != -3 {
					t.Fatalf("int8(-2.5, Floor) = %v, want -3", op.Integer)
				}
			}
		}
		joined := strings.Join(kinds, " ")
		switch fn.Name {
		case "Constant":
			if strings.Contains(joined, "numeric.convert") {
				t.Fatalf("constant rounded conversion converts at run time:\n%s", text)
			}
		case "Bounded":
			if !strings.Contains(joined, "numeric.convert-exact") || strings.Contains(joined, "numeric.convert-checked") {
				t.Fatalf("bounded rounded conversion is not exact:\n%s", text)
			}
		case "Checked":
			if !strings.Contains(joined, "numeric.convert-checked") || !strings.Contains(joined, "result.err") {
				t.Fatalf("checked rounded conversion does not route ConversionError:\n%s", text)
			}
		}
	}
	if !strings.Contains(text, "value-interval") || !strings.Contains(text, "failure=OutOfRange") {
		t.Fatalf("missing proof or failure reason:\n%s", text)
	}

	// A binary-float source rounds once in its own format by the mode's
	// float.round kind, and the integral value converts checked with
	// NonFinite before OutOfRange; every RoundingMode case has a kind.
	floats, err := buildPackage15Source(t, roundedConversionPrelude+`
fn FromFloat(x: float64) Result[int8, ConversionError] {
    let a := try int8(x, RoundingMode.NearestEven)
    let b := try int8(x, RoundingMode.NearestAwayFromZero)
    discard b
    let c := try int8(x, RoundingMode.TowardZero)
    discard c
    let d := try int8(x, RoundingMode.AwayFromZero)
    discard d
    let e := try int8(x, RoundingMode.Ceil)
    discard e
    let f := try int8(x, RoundingMode.Floor)
    discard f
    return Ok(a)
}

fn main() int {
    return 0
}
`, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(floats); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, fn := range floats.Functions {
		for _, block := range fn.Blocks {
			for index, op := range block.Operations {
				if op.Kind != OpFloatRound {
					continue
				}
				kinds = append(kinds, op.FloatCore)
				next := block.Operations[index+1]
				if next.Kind != OpNumericConvertChecked || next.Operands[0] != op.Results[0].ID || strings.Join(next.ConversionFailures, ",") != "NonFinite,OutOfRange" {
					t.Fatalf("float.round is not followed by the checked conversion of its result:\n%s", Format(floats))
				}
			}
		}
	}
	if strings.Join(kinds, ",") != "nearest-even,nearest-away,truncate,away-from-zero,ceiling,floor" {
		t.Fatalf("float.round kinds = %v", kinds)
	}

	// A decimal runtime source stays a named boundary.
	_, err = buildPackage15Source(t, roundedConversionPrelude+`
fn FromDecimal(x: decimal) Result[int8, ConversionError] {
    let v := try int8(x, RoundingMode.Floor)
    return Ok(v)
}

fn main() int {
    return 0
}
`, "")
	if err == nil || !strings.Contains(err.Error(), "rounded conversion from decimal") {
		t.Fatalf("decimal source = %v, want the named boundary", err)
	}
}
