package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A capture(...) entry the lambda body never uses is the mandatory S3105
// (owner decision 2026-12-09): copy, borrow and plain move captures alike. A
// use in a nested lambda's capture counts. A move capture of an owner with observable destruction
// is exempt (§ 22(3)).
// Rules: rules/tooling/diagnostics.md — §§ 22(2)-(5a); rules/declarations/lambda-functions.md — § 15.
func TestUnusedCaptureIsMandatoryError(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
type Res struct { id: int }
impl Res {
    free {
    }
}
type Plain struct { id: int }
fn Use(view: ref int) int {
    let copied := 1
    let plain := Plain { id: 2 }
    let owned := Res { id: 3 }
    let nested := 4
    let unusedCopy := capture(copied) fn() int { return 0 }
    let unusedBorrow := capture(view) fn() int { return 0 }
    let unusedMove := capture(<-plain) fn() int { return 0 }
    let keptAlive := capture(<-owned) fn() int { return 0 }
    let outer := capture(nested) fn() int {
        let inner := capture(nested) fn() int { return nested }
        return inner()
    }
    return unusedCopy() + unusedBorrow() + unusedMove() + keptAlive() + outer()
}
`)
	var got []string
	for _, err := range errors {
		if err.ID != diagnostics.UnusedCapture || err.Severity != diagnostics.SeverityError || err.Help == "" {
			t.Fatalf("unexpected error: %+v", err)
		}
		got = append(got, fmt.Sprintf("%s %d", strings.Fields(err.Message)[1], err.Line))
	}
	want := []string{"copied 13", "view 14", "plain 15"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("findings = %v, want %v", got, want)
	}
}
