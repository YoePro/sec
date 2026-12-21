package sema

import (
	"strings"
	"testing"
)

// types.md "Explicit conversions" and MD-056: a Sec-only scalar conversion
// that may fail requires try; bit[N](value) is the deliberate low-bit
// extraction, and a conversion proven exact (constant, source domain, plan
// width) needs nothing.
func TestSecScalarConversionsThatMayFailRequireTry(t *testing.T) {
	errors := analyzeSourceRaw(t, `
module main

fn Bad(wide: int, count: uint, scalar: uint) int8 {
    let a := uint(wide)
    let b := int(count)
    let c := rune(scalar)
    discard a
    discard b
    discard c
    return int8(wide)
}

fn Good(small: int8, wide: int64, count: uint, scalar: uint) uint64 {
    let a := int(small)
    let b := int8(100)
    let c := bit[64](wide)
    let d := try int(count) {
        Err(_) => 0
    }
    let e := try rune(scalar) {
        Err(_) => 65533r
    }
    discard a
    discard b
    discard d
    discard e
    return c
}
`)
	joined := ""
	for _, err := range errors {
		joined += err.Error() + "\n"
	}
	for _, want := range []string{
		"converting int to uint may fail with ConversionError.OutOfRange and requires try",
		"converting uint to int may fail with ConversionError.OutOfRange and requires try",
		"converting uint to rune may fail with ConversionError.InvalidScalar and requires try",
		"converting int to int8 may fail with ConversionError.OutOfRange and requires try",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
	if len(errors) != 4 {
		t.Fatalf("only the four unprotected conversions in Bad are errors, got:\n%s", joined)
	}
}

// The three conversion layers stay distinct: no relation is a compile-time
// error, an intrinsic failure of an unconstrained target requires try, and a
// declared contract may be left untried, for strings as for numbers.
// Rules: rules/types/contracts.md — §§ 12(2)–(3), 13(1); rules/types/types.md — §§ 25(5), 45A(3).
func TestConversionFailureLayersStayDistinct(t *testing.T) {
	const source = "module main\ntype Percent int8 range 0..100\ntype Label string minLen 2\ntype Point struct {\n    X: int\n}\n"
	for _, test := range []struct{ body, want string }{
		{"fn F(v: Point) void { discard Percent(v) }\n", "cannot convert Point to Percent"},
		{"fn F(v: int64) void { discard int8(v) }\n", "ConversionError.OutOfRange and requires try"},
		{"fn F(v: int8) void { discard Percent(v) }\n", ""},
		{"fn F(v: string) void { discard Label(v) }\n", ""},
	} {
		_, errs := analyzeSourceWithAnalyzerRaw(t, source+test.body)
		if test.want == "" && len(errs) != 0 || test.want != "" && (len(errs) != 1 || !strings.Contains(errs[0].Error(), test.want)) {
			t.Errorf("%s: %v, want %q", test.body, errs, test.want)
		}
	}
}
