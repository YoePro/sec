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
		analyzer = NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: map[uint16]string{32: "386", 64: "amd64"}[width], Profile: "hosted", Allocation: layout.AssumedAllocation("hosted"), PointerWidthBits: width})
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

// An untyped integer literal takes the type of the other operand before mixed
// widths widen, so it never changes the result type, and a literal outside
// that type is diagnosed instead of widening the operator.
// Rules: rules/foundations/operators.md — §§ 17(2)–(4), 17(7), 97.
func TestIntegerLiteralOperandKeepsTypedOperand(t *testing.T) {
	for _, width := range []uint16{0, 32, 64} {
		for _, typ := range []string{"int", "int8", "int16", "int32", "int64", "int128", "int256", "uint", "uint8", "uint16", "uint32", "uint64", "uint256"} {
			for _, expression := range []string{"v + 1", "1 + v", "v * 2", "v - 1", "7 % v", "v / 3"} {
				body := fmt.Sprintf("fn F(v: %s) %s {\n    return %s\n}\n", typ, typ, expression)
				if errors := analyzeOnPlan(t, width, body); len(errors) != 0 {
					t.Errorf("%s with %s on %d-bit: %v", expression, typ, width, errors)
				}
			}
		}
	}
	if errors := analyzeOnPlan(t, 64, "fn F(v: int8) int8 {\n    return v + 1000\n}\n"); len(errors) == 0 {
		t.Error("a literal outside int8 widened the operator")
	}
}

// A named integer converts by its carrier: a carrier that always fits needs
// no try, and one that may not fit does, whatever its declared contracts say.
// Rules: rules/types/types.md — §§ 22.1, 25; rules/types/contracts.md — §§ 12, 13.
func TestNamedIntegerConversionUsesCarrierDomain(t *testing.T) {
	const types = "type Percent int8 range 0..100\ntype Large int64\ntype Offset int16\n"
	for _, body := range []string{
		"fn F(p: Percent) int {\n    return int(p)\n}\n",
		"fn F(p: Percent) Offset {\n    return Offset(p)\n}\n",
	} {
		if errors := analyzeOnPlan(t, 64, types+body); len(errors) != 0 {
			t.Errorf("%s: %v", body, errors)
		}
	}
	for _, body := range []string{
		"fn F(v: Large) int8 {\n    return int8(v)\n}\n",
		"fn F(v: Large) Offset {\n    return Offset(v)\n}\n",
	} {
		if errors := analyzeOnPlan(t, 64, types+body); len(errors) == 0 {
			t.Errorf("accepted a conversion that can fail without try: %s", body)
		}
	}
}
