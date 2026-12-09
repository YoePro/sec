package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A for-loop, match payload, named-field, `is` or try-handler binding whose
// value is never used is the mandatory S3101 (owner decision 2026-12-09);
// `_` or `discard name` documents intentional non-use, and a binding that
// owns a value with observable destruction is exempt (§ 22(3)).
// Rules: rules/tooling/diagnostics.md — §§ 22(1)-(3), 22(5a); rules/control-flow/discard.md — § 28.
func TestUnusedPatternBindingIsMandatoryError(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
type Res struct { id: int }
impl Res {
    free {
    }
}
type Figure union {
    Dot(int),
    Box { w: int, h: int },
    Held(Res),
}
enum Fault error { Failed }
fn Load() Result[int, Fault] { return Ok(1) }
fn Use(values: ref int[], shape: Figure, option: Option[int]) int {
    let mut total := 0
    for index, value in values {
        total = total + value
    }
    for _, ref kept in values {
        discard kept
    }
    match shape {
        Dot(size) => { total = total + 1 }
        Box { w: width, h: height } => { total = total + height }
        Held(owner) => { total = total + 2 }
    }
    if option is Some(found) {
        total = total + 1
    }
    let loaded := try Load() { Err(problem) => 0 }
    return total + loaded
}
`)
	var got []string
	for _, err := range errors {
		if err.ID != diagnostics.UnusedLocalVariable || err.Severity != diagnostics.SeverityError || err.Help == "" {
			t.Fatalf("unexpected error: %+v", err)
		}
		got = append(got, fmt.Sprintf("%s %d", strings.Fields(err.Message)[2], err.Line))
	}
	want := []string{"index 16", "size 23", "width 24", "found 27", "problem 30"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("findings = %v, want %v", got, want)
	}
}
