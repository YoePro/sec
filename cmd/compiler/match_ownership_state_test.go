package main

import (
	"testing"

	"sec/internal/diagnostics"
)

// TestMatchContinuingOwnershipCLI preserves mandatory availability categories
// and all continuing-arm source witnesses through the JSON occurrence boundary.
// Rules: rules/control-flow/flowcontrol_match.md — §18;
// rules/tooling/diagnostics.md — §§8–9,14.
func TestMatchContinuingOwnershipCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/control_flow/match_ownership/valid.sec")
	if code != 0 {
		t.Fatal(code, output)
	}
	_, output, code = runCLIForDiagnostics(t, "check", "../../testdata/control_flow/match_ownership/invalid.sec", "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, output)
	if code != 3 || len(doc.Occurrences) != 3 {
		t.Fatal(code, output)
	}
	for i, id := range []string{diagnostics.UseAfterMove, diagnostics.ConditionallyUnavailableUse, diagnostics.PartiallyUnavailableUse} {
		d := doc.Occurrences[i]
		wantRelated := 3
		if i == 1 {
			wantRelated = 2
		}
		if d.ID == nil || *d.ID != id || d.Primary == nil || len(d.Related) != wantRelated {
			t.Fatal(d)
		}
	}
}
