package main

import (
	"sec/internal/diagnostics"
	"testing"
)

// TestDiscardConvergenceCLI preserves accepted continuing-path convergence and
// rejects uninitialized discard without turning a later use into use-after-discard.
// Rules: rules/control-flow/discard.md §§5,35; rules/tooling/diagnostics.md §21.
func TestDiscardConvergenceCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/control_flow/discard_convergence/valid.sec")
	if code != 0 {
		t.Fatal(code, output)
	}
	_, output, code = runCLIForDiagnostics(t, "check", "../../testdata/control_flow/discard_convergence/unassigned_invalid.sec", "--diagnostic-format=json")
	document := decodeOccurrenceDocument(t, output)
	errors := 0
	for _, occurrence := range document.Occurrences {
		if occurrence.Severity != "error" {
			continue
		}
		errors++
		if occurrence.ID == nil || *occurrence.ID != diagnostics.UnassignedUse || occurrence.Primary == nil || len(occurrence.Help) == 0 {
			t.Fatal(occurrence)
		}
	}
	if code != 3 || errors != 2 {
		t.Fatal(code, output)
	}
}
