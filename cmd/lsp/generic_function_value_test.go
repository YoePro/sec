package main

import (
	"strings"
	"testing"
)

// A specialized function value shows its concrete arguments, and its name and
// type arguments lead to their declarations.
// Rules: rules/declarations/generics.md — § 28;
// rules/compiler/monomorphization.md — § 20.7; rules/tooling/lsp.md — §§ 12.1(3), 18(2).
func TestGenericFunctionValueTooling(t *testing.T) {
	const uri = "file:///tmp/generic-function-value/main.sec"
	const text = `module main

type Point struct {
    x: int
}

fn First[A, B](a: A, b: B) A {
    discard b
    return <-a
}

fn main() void {
    let f := First[Point, int[]]
    discard f
}
`
	use := strings.Index(text, "First[Point")
	hover, ok := hoverForSource(uri, text, offsetPosition(text, use))
	if !ok || !strings.Contains(hover.Contents.Value, "Type arguments: `A = Point, B = int[]`") {
		t.Errorf("hover = %+v (%v)", hover, ok)
	}
	for name, declaration := range map[string]string{"First[Point": "First[A, B]", "Point, int": "Point struct"} {
		locations := definitionsForSource(uri, text, offsetPosition(text, strings.Index(text, name)))
		want := offsetPosition(text, strings.Index(text, declaration))
		if len(locations) != 1 || locations[0].Range.Start != want {
			t.Errorf("definition of %s = %+v, want %+v", name, locations, want)
		}
	}
}
