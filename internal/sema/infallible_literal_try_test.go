package sema

import (
	"strings"
	"testing"
)

// MD-137 protected-literal exception: try is a legal operand on array
// literals, the empty list literal and an empty set literal even without a
// failure state. It keeps the inferred or contextual type, needs no Result
// return channel, and fallible elements keep their own channel. try on other
// infallible expressions stays invalid, try [] still needs context, extent
// errors are unchanged, and a handler cannot match a fabricated failure
// (MD137 T38-T46).
//
// Rules:
//   - rules/errors/errorhandling.md — §9 Amendment MD-137
//   - rules/collections/collections.md — §5.6b
func TestInfallibleLiteralTry(t *testing.T) {
	valid := `module main

fn Literals() void {
	let a := try [1, 2, 3]
	let b: byte[3] := try [1, 2, 3]
	let c: int[0] := try []
	let d := try list[int] {}
	let e := try set[int] {}
	let f := try ([4, 5])
	let g := try [1..3]
	discard g
	discard a
	discard b
	discard c
	discard d
	discard e
	discard f
}

fn Divided(divisor: int) Result[int, ArithmeticError] {
	let values := try [10 / divisor, 2]
	return Ok(values[1])
}

fn main() int {
	return 0
}
`
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, valid)
	if len(errors) != 0 {
		t.Fatalf("protected literals rejected: %v", errors)
	}
	successTypes := map[string]string{}
	for expr, resolved := range analyzer.resolvedTries {
		if resolved.Kind == ResolvedTryInfallibleLiteral {
			successTypes[expr.Expression.String()] = typeDisplayName(resolved.SuccessType)
		}
	}
	for literal, want := range map[string]string{"[1, 2, 3]": "", "[4, 5]": "int[2]", "[]": "int[0]"} {
		got, found := successTypes[literal]
		if !found || want != "" && got != want {
			t.Errorf("%s resolved as %q (found %v), want infallible literal %s in %v", literal, got, found, want, successTypes)
		}
	}
	infallible := 0
	for _, resolved := range analyzer.resolvedTries {
		if resolved.Kind == ResolvedTryInfallibleLiteral {
			infallible++
		}
	}
	if infallible != 7 {
		t.Errorf("infallible literal tries = %d, want 7", infallible)
	}

	for _, check := range []struct{ body, want string }{
		{"let a := try 42", "try requires Result expression"},
		{"let a := try Plain()", "try requires Result expression"},
		{"let a := try []", "cannot infer element type of empty array literal"},
		{"let a: int[2] := try [1, 2, 3]", "array literal has 3 elements, expected 2"},
		{"let a := try [1, 2] {\n\t\tErr(error) => {\n\t\t\tdiscard error\n\t\t}\n\t}", "try handler can never run"},
		{"let a := try [10 / divisor]", "bodyless try propagates ArithmeticError"},
	} {
		source := "module main\n\nfn Plain() int {\n\treturn 1\n}\n\nfn F(divisor: int) void {\n\t" + check.body + "\n\tdiscard a\n}\n"
		joined := ""
		for _, err := range analyzeSourceRaw(t, source) {
			joined += err.Error() + "\n"
		}
		if !strings.Contains(joined, check.want) {
			t.Errorf("%q: missing %q in:\n%s", check.body, check.want, joined)
		}
	}
}
