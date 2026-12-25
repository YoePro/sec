package sema

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// Static storage gets its type and value from its initializer, whatever
// stands first in the source; a wrong initializer is reported once, at its own
// declaration.
// Rules: rules/declarations/static.md — §§ 6, 14-16.
func TestStaticInitializersIgnoreSourceOrder(t *testing.T) {
	for _, test := range []struct {
		name, source string
		want         []string
	}{
		{"a later function", "let A := B + 1\nlet B := f()\nfn f() int { return 2 }", nil},
		{"a member and a function", "type G struct { v: int }\nimpl G { static let P := G.Q + 1\nstatic let Q := f() }\nfn f() int { return 2 }\nlet M := G.P", nil},
		{"a member and a module value", "type G struct { v: int }\nimpl G { static let P := M + 1 }\nlet M := f()\nfn f() int { return 2 }", nil},
		{"its own static method", "type G struct { v: int }\nimpl G { static let P := G.F()\nstatic fn F() int { return 1 } }", nil},
		{"a typed generic member", "type G[T] struct { v: T }\nimpl G[T] { static let P: int := f() }\nfn f() int { return 2 }", nil},
		{"an untyped generic member", "type G[T] struct { v: T }\nimpl G[T] { static let P := f(T.SizeOf) }\nfn f(n: uint) uint { return n }\nlet M := G[int].P", nil},
		{"module value with an unknown function", "let A := B\nlet B := nofn()", []string{"unknown function or type nofn"}},
		{"member with an unknown function", "type G struct { v: int }\nimpl G { static let P := G.Q\nstatic let Q := nofn() }\nlet M := G.P", []string{"unknown function or type nofn"}},
		{"module cycle", "let A := B\nlet B := A", []string{"cyclic static initialization"}},
		{"member cycle", "type G struct { v: int }\nimpl G { static let P := G.Q\nstatic let Q := G.P }\nlet M := G.P", []string{"cyclic static initialization"}},
		{"a wrong typed value", "type G[T] struct { v: T }\nimpl G[T] { static let P: int := f() }\nfn f() bool { return true }", []string{"cannot initialize int with bool"}},
		{"a duplicate member", "type G struct { v: int }\nimpl G { static let P := f()\nstatic let P := f() }\nfn f() int { return 1 }", []string{"already declared"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := parser.New(lexer.New("module main\n" + test.source + "\n")).Parse()
			if result.HasErrors {
				t.Fatal("the case does not parse")
			}
			errs := NewAnalyzer().Analyze(result.Program)
			if len(errs) != len(test.want) {
				t.Fatalf("errors = %v, want %v", errs, test.want)
			}
			for index, want := range test.want {
				if !strings.Contains(errs[index].Message, want) {
					t.Errorf("error = %s, want %s", errs[index].Message, want)
				}
			}
		})
	}
}

// A type that holds a later declaration inside Option, an array or another type
// has the same facts as with the declarations the other way round.
// Rules: rules/foundations/names_scopes_visibility.md — source-order independence;
// rules/memory/copy_move.md — §§ 3-4.
func TestStoredTypesIgnoreDeclarationOrder(t *testing.T) {
	const use = `
fn Take(c: ref C, u: ref U) void {
    let a := c.S
    let b := c.S
    let d := *u
    let e := *u
    let f := c.A
    let g := c.A
    discard a
    discard b
    discard d
    discard e
    discard f
    discard g
}
`
	declarations := []string{
		"type C struct { S: Option[P], A: P[2] }",
		"type U union { X(Option[P]), Y }",
		"type P struct { n: St, m: En }",
		"type St register[8] { A: bit[8] }",
		"type En enum { One, Two }",
		"type L struct { v: int, next: Option[Owner[L]] }",
	}
	forward, backward := "", ""
	for index := range declarations {
		forward += declarations[index] + "\n"
		backward += declarations[len(declarations)-1-index] + "\n"
	}
	for name, source := range map[string]string{"users first": forward, "users last": backward} {
		if errors := analyzeSourceRaw(t, "module main\n"+source+use); len(errors) != 0 {
			t.Errorf("%s: %v", name, errors)
		}
	}
}
