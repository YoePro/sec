package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

func analyzeOnPlan(t *testing.T, width uint16, body string) []Error {
	t.Helper()
	source := "module main\n\n" + body + "\nfn main() int {\n    return 0\n}\n"
	parsed := parser.New(lexer.NewWithFile(source, "source.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	var analyzer *Analyzer
	if width == 0 {
		analyzer = NewAnalyzer()
	} else {
		analyzer = NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: map[uint16]string{32: "386", 64: "amd64"}[width], Profile: "hosted", PointerWidthBits: width})
	}
	return analyzer.Analyze(parsed.Program)
}

// MD-156: target-sized int, uint and float take part in same-family widening
// with their plan-resolved width. Identical types keep their identity;
// different identities use the explicit-width type at the greater width,
// symmetrically, even at equal width. The result type is checked by exact
// identity (a distinct equal-width type is not assignable, W28).
// Rules: rules/foundations/operators.md — § 17(7)–(11); rules/types/types.md — §§ 10.3, 11.
func TestTargetSizedOperandsWidenPerPlan(t *testing.T) {
	for _, tc := range []struct {
		id, left, op, right, want32, want64 string
	}{
		{"W01", "int", "+", "int", "int", "int"},
		{"W02", "uint", "*", "uint", "uint", "uint"},
		{"W03", "float", "+", "float", "float", "float"},
		{"W04", "int", "+", "int16", "int32", "int64"},
		{"W05", "int", "+", "int32", "int32", "int64"},
		{"W06", "int32", "+", "int", "int32", "int64"},
		{"W07", "int", "+", "int64", "int64", "int64"},
		{"W08", "int", "*", "int128", "int128", "int128"},
		{"W09", "uint", "+", "uint32", "uint32", "uint64"},
		{"W10", "uint256", "*", "uint", "uint256", "uint256"},
		{"W11", "float", "+", "float32", "float32", "float64"},
		{"W12", "float64", "*", "float", "float64", "float64"},
		{"W15a", "int", "-", "int16", "int32", "int64"},
		{"W15b", "int16", "/", "int", "int32", "int64"},
		{"W15c", "uint8", "%", "uint", "uint32", "uint64"},
	} {
		for _, plan := range []struct {
			width uint16
			want  string
		}{{32, tc.want32}, {64, tc.want64}} {
			body := fmt.Sprintf("fn F(a: %s, b: %s) %s {\n    let c := a %s b\n    return c\n}\n", tc.left, tc.right, plan.want, tc.op)
			if errors := analyzeOnPlan(t, plan.width, body); len(errors) != 0 {
				t.Errorf("%s on %d-bit: want %s, got %v", tc.id, plan.width, plan.want, errors)
			}
			wrong := map[string]string{"int32": "int", "int64": "int", "uint32": "uint", "uint64": "uint", "float32": "float", "float64": "float", "int": "int64", "uint": "uint64", "float": "float64", "int128": "int", "uint256": "uint"}[plan.want]
			body = fmt.Sprintf("fn F(a: %s, b: %s) %s {\n    let c := a %s b\n    return c\n}\n", tc.left, tc.right, wrong, tc.op)
			if errors := analyzeOnPlan(t, plan.width, body); len(errors) == 0 {
				t.Errorf("%s on %d-bit: result identity also accepted as %s", tc.id, plan.width, wrong)
			}
		}
	}
}

// Comparisons compare in the common type with a bool result (W16); families
// never mix (W22); a compound assignment and an ordinary assignment get no new
// conversion permission (W27, W28); a compile-time static initializer gets
// the same plan-specific type (W26); without a plan only a plan-independent
// selection is made, never a guessed width (W30).
// Rules: rules/foundations/operators.md — § 17(8)–(11); rules/types/types.md — § 41(5).
func TestTargetSizedWideningBoundaries(t *testing.T) {
	accepted := []struct {
		width uint16
		body  string
	}{
		{32, "fn F(a: int, b: int64, c: float, d: float32, e: uint, f: uint16) bool {\n    return a < b && c != d && e >= f && b == a\n}\n"},
		{64, "fn F(a: int, b: int64, c: float, d: float32, e: uint, f: uint16) bool {\n    return a < b && c != d && e >= f && b == a\n}\n"},
		{0, "fn F(a: int, b: int64) int64 {\n    return a + b\n}\n"},
		{0, "fn F(a: int128, b: int) int128 {\n    return b * a\n}\n"},
		{32, "static let A: int := 2\nstatic let B: int16 := 3\nstatic let C: int32 := A + B\n"},
		{64, "static let A: int := 2\nstatic let B: int16 := 3\nstatic let C: int64 := A + B\n"},
	}
	for _, tc := range accepted {
		if errors := analyzeOnPlan(t, tc.width, tc.body); len(errors) != 0 {
			t.Errorf("%d-bit %q: %v", tc.width, tc.body, errors)
		}
	}
	rejected := []struct {
		width      uint16
		body, want string
	}{
		{64, "fn F(a: int, b: uint64) uint64 {\n    return a + b\n}\n", "cannot"},
		{64, "fn F(a: int, b: float64) float64 {\n    return a + b\n}\n", "cannot"},
		{64, "fn F(a: float, b: decimal) bool {\n    return a + b > a\n}\n", "cannot"},
		{64, "fn F(a: int, b: int64) int {\n    let mut x := a\n    x += b\n    return x\n}\n", "int"},
		{64, "fn F(a: int64) int {\n    let x: int := a\n    return x\n}\n", "int"},
		{0, "fn F(a: int, b: int32) int64 {\n    return a + b\n}\n", "cannot"},
		{64, "fn F(a: int, b: int8) int8 {\n    return a & b\n}\n", "int"},
	}
	for _, tc := range rejected {
		errors := analyzeOnPlan(t, tc.width, tc.body)
		if len(errors) == 0 || !strings.Contains(errors[0].Message, tc.want) {
			t.Errorf("%d-bit %q: want %q, got %v", tc.width, tc.body, tc.want, errors)
		}
	}
}
