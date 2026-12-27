package sema

import (
	"strings"
	"testing"
)

const functionValueTemplates = `
type Box[T] struct {
    value: T,
}
interface Shown {
    fn Show() int
}
fn Same[T](n: T) T {
    return <-n
}
fn First[A, B](n: A, m: B) A {
    discard m
    return <-n
}
fn Shows[T: Shown](v: T) int {
    return v.Show()
}
fn Bare(n: int) int {
    return n
}
`

// A generic function names a value only with all its type arguments, and is
// then one concrete function type.
// Rules: rules/declarations/generics.md — §§ 14, 28;
// rules/declarations/functions.md — § 25;
// rules/compiler/monomorphization.md — § 16.6.
func TestSpecializedFunctionValues(t *testing.T) {
	for _, test := range []struct{ name, value, want string }{
		{"one argument", "let f: fn(int) int := Same[int]", ""},
		{"several arguments", "let f: fn(int, bool) int := First[int, bool]", ""},
		{"inferred binding", "let f := Same[int]\n    let g := f(3)\n    discard g", ""},
		{"generic argument", "let f: fn(Box[int]) Box[int] := Same[Box[int]]", ""},
		{"sequence argument", "let f: fn(string[]) string[] := Same[string[]]", ""},
		{"fixed array argument", "let f: fn(int[4]) int[4] := Same[int[4]]", ""},
		{"mixed list", "let f := First[int[4], Box[string]]", ""},
		{"no arguments", "let f := Same", "generic function Same is not one value"},
		{"as an argument", "discard Same(First)", "generic function First is not one value"},
		{"as an element", "discard [Same]", "generic function Same is not one value"},
		{"callback", "let f := c::callback(Same[c::int])", ""},
		{"callback through a binding", "let g := Same[c::int]\n    let f := c::callback(g)", ""},
		{"callback of an ordinary struct", "let f := c::callback(Same[Box[int]])", "parameter 1 has type Box[int], which cannot cross the C ABI boundary"},
		{"callback of a template", "let f := c::callback(Same)", "generic function Same is not one value"},
		{"reference argument", "let f := Same[ref int]", ""},
		{"wrong type", "let f: fn(int) int := Same[bool]", "cannot initialize fn(int) int with fn(bool) bool"},
		{"too many arguments", "let f := Same[int, bool]", "function value Same needs 1 type argument, got 2"},
		{"too few arguments", "let f := First[int]", "function value First needs 2 type arguments, got 1"},
		{"not generic", "let f := Bare[int]", "function Bare is not generic and takes no type arguments"},
		{"constraint", "let f := Shows[int]", "type int does not satisfy constraint Shown for T"},
		{"not a type", "let f := Same[4]", "function Same takes type arguments in brackets, and 4 is not a type"},
		{"unknown type", "let f := Same[Missing]", "unknown type Missing"},
		{"value with a type list", "let n := 3\n    let f := n[int, bool]", "n is not a generic function and takes no type arguments"},
	} {
		t.Run(test.name, func(t *testing.T) {
			use := ""
			if test.want == "" {
				use = "\n    discard f"
			}
			errors := analyzeForeignDeclaration(t, functionValueTemplates+"fn main() void {\n    "+test.value+use+"\n}\n")
			if test.want == "" {
				if len(errors) != 0 {
					t.Fatalf("unexpected errors: %v", errors)
				}
				return
			}
			if len(errors) != 1 || !strings.Contains(errors[0].Message, test.want) {
				t.Fatalf("want one error with %q, got %v", test.want, errors)
			}
		})
	}
}

// A specialization that allocates is no more a C callback than an ordinary
// allocating function.
// Rules: rules/platform/ffi.md — § 25; rules/memory/allocation.md — § 6.
func TestAllocatingSpecializationIsNoCallback(t *testing.T) {
	errors := analyzeForeignDeclaration(t, `
fn Text[T](n: T) T {
    discard "a" + 1.ToString()
    return <-n
}
fn main() void {
    let f := c::callback(Text[c::int])
    discard f
}
`)
	for _, err := range errors {
		if strings.Contains(err.Message, "cannot adapt Text[c::int]: it needs an allocation context") {
			return
		}
	}
	t.Fatalf("the callback was accepted: %v", errors)
}
