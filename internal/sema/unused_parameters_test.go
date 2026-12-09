package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A parameter no use reaches is the mandatory S3103 (owner decision
// 2026-12-09) in ordinary functions, inherent methods and directly called
// local lambdas; `discard name` is a use. Contract-fixed parameters are exempt
// (§ 22(7)): implemented interface methods, callables converted to function
// values, lambdas passed as arguments, and `main`.
// Rules: rules/tooling/diagnostics.md — §§ 22(5a), 22(6)-(8).
func TestUnusedParameterIsMandatoryError(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
interface Sized { fn Area(scale: int) int }
type Square struct { side: int }
impl Square implements Sized {
    fn Area(scale: int) int { return self.side }
}
impl extends Square {
    fn Grow(by: int, unused: int) int { return self.side + by }
}
fn Scale(value: int, factor: int) int { return value * 2 }
fn Kept(value: int, factor: int) int { discard factor
    return value
}
fn Callback(value: int, extra: int) int { return value }
fn Apply(operation: fn(int, int) int) int { return operation(1, 2) }
fn Use() int {
    let direct := fn(left: int, right: int) int { return left }
    return direct(1, 2) + Apply(Callback) + Apply(fn(a: int, b: int) int { return a })
}
fn main() int {
    let square := Square { side: 2 }
    return Scale(1, 2) + Kept(1, 2) + square.Grow(1, 2) + Use()
}
`)
	var got []string
	for _, err := range errors {
		if err.ID != diagnostics.UnusedParameter || err.Severity != diagnostics.SeverityError || err.Help == "" {
			t.Fatalf("unexpected error: %+v", err)
		}
		fields := strings.Fields(err.Message)
		got = append(got, fmt.Sprintf("%s %d", fields[1], err.Line))
	}
	want := []string{"unused 8", "factor 10", "right 17"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("findings = %v, want %v", got, want)
	}
}
