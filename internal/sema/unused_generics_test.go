package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A generic parameter of a function or method that occurs nowhere in its
// declaration is the mandatory S3106 (owner decision 2026-12-09). A use in a
// parameter or result type, another parameter's constraint or the body
// counts. Nominal type parameters (phantoms) and a generic `main` are never
// reported.
// Rules: rules/tooling/diagnostics.md — §§ 22(2), 22(5a); rules/declarations/generics.md — phantom parameters.
func TestUnusedGenericParameterIsMandatoryError(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
type Phantom[T] struct { id: int }
type Counter struct { value: int }
impl Counter {
    fn Scaled[U](factor: int) int { return self.value * factor }
    fn Kept[U](factor: U) U { return factor }
}
fn Unused[T](value: int) int { return value }
fn InParameter[T](value: T) int { discard value
    return 0 }
fn InResult[T](value: int) Option[T] { discard value
    return Option[T].None }
fn InBody[T](value: int) int {
    let items: T[] := []
    discard items
    return value
}
fn Second[A, B](value: A) A { return value }
`)
	var got []string
	for _, err := range errors {
		if err.ID != diagnostics.UnusedGenericParameter || err.Severity != diagnostics.SeverityError || err.Help == "" {
			t.Fatalf("unexpected error: %+v", err)
		}
		fields := strings.Fields(err.Message)
		got = append(got, fmt.Sprintf("%s.%s %d", fields[len(fields)-4], fields[2], err.Line))
	}
	want := []string{"Scaled.U 5", "Unused.T 8", "Second.B 18"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("findings = %v, want %v", got, want)
	}
}
