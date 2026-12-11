package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestDeferResourceLifecycleCLI retains mandatory leak errors on paths without
// registered cleanup, while safe defers satisfy the ordinary exit obligation.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–26,29;
// rules/tooling/diagnostics.md — §§8–9,14.
func TestDeferResourceLifecycleCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/control_flow/defer_lifecycle/valid.sec")
	if code != 0 {
		t.Fatal(code, output)
	}
	_, output, code = runCLIForDiagnostics(t, "check", "../../testdata/control_flow/defer_lifecycle/invalid.sec", "--diagnostic-format=json")
	doc := decodeOccurrenceDocument(t, output)
	if code != 3 || doc.Summary.Errors != 5 || len(doc.Occurrences) != 6 || doc.Summary.Warnings != 1 {
		t.Fatal(code, output)
	}
	for _, d := range doc.Occurrences {
		if d.Severity != "error" {
			continue
		}
		if d.ID == nil || *d.ID != diagnostics.ResourceOpenAtScopeExit || d.Primary == nil || !strings.Contains(d.Message.Text, "still open at scope exit") {
			t.Fatal(d)
		}
	}
}
