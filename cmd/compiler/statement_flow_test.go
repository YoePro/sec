package main

import (
	"sec/internal/diagnostics"
	"testing"
)

// TestResolvedStatementFlowCLI shares the select/match fixture with Sema and
// verifies that its noncontinuation reaches canonical JSON diagnostics.
// Rules: rules/control-flow/flowcontrol_match.md — §23;
// rules/tooling/diagnostics.md — §21.
func TestResolvedStatementFlowCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/control_flow/statement_flow/valid.sec")
	if code != 0 {
		t.Fatal(code, output)
	}
	_, output, code = runCLIForDiagnostics(t, "check", "../../testdata/control_flow/statement_flow/unreachable_invalid.sec", "--diagnostic-format=json")
	document := decodeOccurrenceDocument(t, output)
	errors := 0
	for _, occurrence := range document.Occurrences {
		if occurrence.Severity != "error" {
			continue
		}
		errors++
		if occurrence.ID == nil || *occurrence.ID != diagnostics.UnreachableStatement || occurrence.Primary == nil || occurrence.Primary.Span.Start.Line == 0 || len(occurrence.Help) == 0 {
			t.Fatal(occurrence)
		}
	}
	if code != 3 || errors != 1 {
		t.Fatal(code, output)
	}
}
