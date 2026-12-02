package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

const setLiteralTypingPrelude = `module main

type Token struct {
	id: int,
}

impl Token {
	free {
	}
}

fn TakeBytes(values: set[byte]) void {
	discard values
}

fn O(values: set[int]) void {
	discard values
}

fn O(values: set[byte]) void {
	discard values
}

fn G[T](values: set[T]) void {
	discard values
}

`

// setLiteralTypes analyzes a body and returns the resolved type of every set
// literal in source order, plus all diagnostics.
func setLiteralTypes(t *testing.T, body string) ([]string, []Error) {
	t.Helper()
	p := parser.New(lexer.New(setLiteralTypingPrelude + "fn F() Result[void, CollectionError] {\n" + body + "\n\treturn Ok()\n}\n"))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	analyzer := NewAnalyzer()
	errors := analyzer.Analyze(program)
	var literals []*ast.SetLiteral
	ast.Visit(program, func(node any) bool {
		if literal, ok := node.(*ast.SetLiteral); ok {
			literals = append(literals, literal)
		}
		return true
	})
	var types []string
	for _, literal := range literals {
		types = append(types, typeDisplayName(analyzer.expressionTypes[literal]))
	}
	return types, errors
}

// MD-137 set literal typing: an explicit set[T] or set[T, N], a contextual
// set type (binding, argument, under try) or self-inference from homogeneous
// elements determines the identity; contextual element typing shapes integer
// literals to byte; a unique set parameter supplies context, an empty literal
// with competing set overloads is ambiguous until spelled explicitly, and a
// generic set[T] parameter infers T from a nonempty literal
// (MD137 T01-T03, T06, T29, T31-T33).
//
// Rules:
//   - rules/types/types.md — §17.5(MD-137)
//   - rules/collections/collections.md — §15.1A(1)
func TestSetLiteralTyping(t *testing.T) {
	for _, check := range []struct {
		body string
		want []string
	}{
		{"\tlet s := { 1, 2, 3 }\n\tdiscard s", []string{"set[int]"}},
		{"\tlet s: set[int] := { 1, 2, 3 }\n\tdiscard s", []string{"set[int]"}},
		{"\tlet s := set[int] { 1, 2, 3 }\n\tdiscard s", []string{"set[int]"}},
		{"\tlet s: set[byte] := { 1, 2 }\n\tdiscard s", []string{"set[byte]"}},
		{"\tlet s: set[int] := try { 1, 2 }\n\tdiscard s", []string{"set[int]"}},
		{"\tTakeBytes({ 1, 2 })", []string{"set[byte]"}},
		{"\tTakeBytes({})", []string{"set[byte]"}},
		{"\tO(set[int] {})", []string{"set[int]"}},
		{"\tG({ 1, 2 })", []string{"set[int]"}},
		{"\tlet s: set[int] := {}\n\tdiscard s", []string{"set[int]"}},
	} {
		types, errors := setLiteralTypes(t, check.body)
		if strings.Join(types, ",") != strings.Join(check.want, ",") {
			t.Errorf("%q: types %v, want %v (errors %v)", check.body, types, check.want, errors)
		}
		if len(errors) != 0 {
			t.Errorf("%q: unexpected diagnostics %v", check.body, errors)
		}
	}
}

// Missing, heterogeneous and incompatible element types, ambiguous
// contextual overloads and implicit copies of move-only elements are
// mandatory errors, also under try; an expected non-set type never turns
// braces into that type (MD137 T07, T08, T24, T28, T30, T32).
//
// Rules:
//   - rules/types/types.md — §17.5(MD-137)
//   - rules/collections/collections.md — §15.1A(1)–(2)
func TestSetLiteralTypingRejections(t *testing.T) {
	for _, check := range []struct{ body, want string }{
		{"\tlet s := {}\n\tdiscard s", "cannot infer the element type of an empty set literal"},
		{"\tlet s := try {}\n\tdiscard s", "cannot infer the element type of an empty set literal"},
		{"\tlet s := { 1, \"a\" }\n\tdiscard s", "set literal element has type string; expected int"},
		{"\tlet s: set[int] := { 1, \"a\" }\n\tdiscard s", "set literal element has type string; expected int"},
		{"\tlet s: set[int] := try { 1, \"a\" }\n\tdiscard s", "set literal element has type string; expected int"},
		{"\tO({})", "ambiguous call to O: {} could be set[int] or set[byte]"},
		{"\tlet t := Token { id: 1 }\n\tlet s := { t }\n\tdiscard s", "use explicit move syntax <-"},
		{"\tlet s: int[2] := { 1, 2 }\n\tdiscard s", "cannot initialize int[2] with set[int]"},
	} {
		_, errors := setLiteralTypes(t, check.body)
		joined := ""
		for _, err := range errors {
			joined += err.Error() + "\n"
		}
		if !strings.Contains(joined, check.want) {
			t.Errorf("%q: missing %q in:\n%s", check.body, check.want, joined)
		}
	}
	_, errors := setLiteralTypes(t, "\tlet s := {}\n\tdiscard s")
	if len(errors) == 0 || errors[0].ID != diagnostics.SetLiteralElementTypeUnknown {
		t.Fatalf("empty untyped literal must use %s: %v", diagnostics.SetLiteralElementTypeUnknown, errors)
	}
}
