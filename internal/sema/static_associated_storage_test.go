package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
)

// A typed `static let` of an impl is visible to every initializer whatever
// the source order, may call any function, is found on enums and unions after
// their cases, and names one static binding per declaration.
// Rules: rules/declarations/static.md — §§ 6, 8, 13-16; rules/types/default_values.md — "Diagnostics".
func TestAssociatedStaticStorage(t *testing.T) {
	const valid = `module main

type Log struct { n: int }

let Outer: int := Log.Double + 1

impl Log {
    static let Double: int := Log.Single * 2
    static let Single: int := Plus(1)
    static let mut Unset: int
}

enum Color int { Red = 1, Blue = 2 }
impl Color { static let Default: Color := Color.Blue }

type Figure union { Dot  Line(int) }
impl Figure { static let Start: Figure := Figure.Line(3) }

fn Plus(n: int) int { return n + 1 }

fn main() int {
    Log.Unset += Log.Double
    if Color.Default == Color.Red { return Outer }
    return match Figure.Start { Dot => 0  Line(v) => v }
}
`
	program := parseTestingRunProgram(t, valid)
	analyzer := NewAnalyzer()
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatalf("valid associated statics rejected: %v", errs)
	}
	values := map[string]string{}
	for _, static := range analyzer.ResolvedStaticDeclarations() {
		if static.Initializer.Integer != nil {
			values[static.Name] = static.Initializer.Integer.String()
		}
	}
	for name, want := range map[string]string{"Log.Double": "4", "Log.Single": "2", "Log.Unset": "0", "Outer": "5"} {
		if values[name] != want {
			t.Errorf("%s = %q, want %s", name, values[name], want)
		}
	}
	for name, test := range map[string]struct{ members, body, want string }{
		"cycle":     {"static let A: int := Log.B\n static let B: int := Log.A", "return Log.A", "cyclic static initialization: Log.A -> Log.B -> Log.A"},
		"immutable": {"static let A: int := 1", "Log.A = 2\n return 0", "cannot assign to immutable static storage Log.A"},
		"mismatch":  {"static let A: int := true", "return Log.A", "cannot initialize int with bool"},
		"duplicate": {"static let A: int := 1\n static let A: int := 2", "return Log.A", "Log.A already declared"},
		"unknown":   {"static let A: int := Log.C", "return Log.A", "undefined variable Log"},
	} {
		source := "module main\n type Log struct { n: int }\n impl Log {\n " + test.members + "\n }\n fn main() int {\n " + test.body + "\n }\n"
		errs := NewAnalyzer().Analyze(parseTestingRunProgram(t, source))
		found := false
		for _, err := range errs {
			found = found || strings.Contains(err.Error(), test.want)
		}
		if !found {
			t.Errorf("%s: want %q, got %v", name, test.want, errs)
		}
	}
}

// Each use of a generic type's static names the instance it was written with.
// Rules: rules/declarations/static.md — § 14.
func TestStaticMemberOwner(t *testing.T) {
	program := parseTestingRunProgram(t, `module main
type Box[T] struct { value: T }
impl Box[T] { static let mut Made: int := 0 }
fn main() int {
    Box[bool].Made += 1
    return Box[int].Made
}
`)
	analyzer := NewAnalyzer()
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	main := program.Statements[len(program.Statements)-1].(*ast.FunctionDeclaration)
	written := main.Body.Statements[0].(*ast.AssignmentStatement).Target.(*ast.MemberExpression)
	read := main.Body.Statements[1].(*ast.ReturnStatement).Value.(*ast.MemberExpression)
	for member, want := range map[*ast.MemberExpression]string{written: "Box[bool]", read: "Box[int]"} {
		if owner, ok := analyzer.StaticMemberOwner(member.Property); !ok || TypeDisplayName(owner) != want {
			t.Errorf("owner of %s = %s, %t; want %s", member, TypeDisplayName(owner), ok, want)
		}
	}
}
