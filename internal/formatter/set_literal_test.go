package formatter

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD-137: set literals keep their explicit or contextual spelling and an
// explicit try, get ", " between elements, no single-line trailing comma
// (§ 11(1)), one space inside nonempty
// braces, keep an explicitly typed empty literal as `set[T] {}`, and are
// stable on a second pass (MD137 T64 formatting part).
// Rules: rules/foundations/grammar.md — § 72A; rules/tooling/formatter.md — §§ 11, 16.
func TestSetLiteralFormatting(t *testing.T) {
	source := "module main\n\nfn F() void {\n    let a := {1,2,3}\n    let b := set[int]{1,  2,}\n    let c: set[int] := {}\n    let d := set[int, 4]{}\n    let e := try {1}\n}\n"
	got := Format(Source{Text: source}, Options{IndentationWidth: 4}).Text
	p := parser.New(lexer.New(got))
	p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse: %v\n%s", p.Errors(), got)
	}
	for _, want := range []string{
		"let a := { 1, 2, 3 }",
		"let b := set[int] { 1, 2 }", // § 11(1): no trailing comma on one line
		"let c: set[int] := {}",
		"let d := set[int, 4] {}",
		"let e := try { 1 }",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q\n%s", want, got)
		}
	}
	if twice := Format(Source{Text: got}, Options{IndentationWidth: 4}).Text; twice != got {
		t.Fatalf("not idempotent\n%s\n%s", got, twice)
	}

	multiline := "module main\n\nfn F() void {\n    let t := {\n  1,\n  2\n}\n}\n"
	got = Format(Source{Text: multiline}, Options{IndentationWidth: 4}).Text
	if want := "    let t := {\n        1,\n        2,\n    }\n"; !strings.Contains(got, want) {
		t.Fatalf("multiline set literal layout:\n%s", got)
	}
	if twice := Format(Source{Text: got}, Options{IndentationWidth: 4}).Text; twice != got {
		t.Fatalf("multiline not idempotent\n%s\n%s", got, twice)
	}
}
