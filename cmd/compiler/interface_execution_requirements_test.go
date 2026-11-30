package main

import (
	"testing"

	"sec/internal/diagnostics"
)

// CLI checks accept compatible interface contracts and reject both declared
// and inferred stronger implementation requirements before any IR is emitted.
// Rules: rules/declarations/interfaces.md — §§6,12;
// rules/concurrency/cancellation.md — §24A(7),(9).
func TestInterfaceExecutionRequirementsCLI(t *testing.T) {
	_, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/interface_execution_requirements/valid", "--diagnostic-format=json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", "../../testdata/sema/interface_execution_requirements/invalid/main.sec", "--diagnostic-format=json", "-o", "-")
	if code != 3 || stdout != "" {
		t.Fatal(code, stdout, stderr)
	}
	document := decodeOccurrenceDocument(t, stderr)
	conformance := 0
	roots := 0
	for _, occurrence := range document.Occurrences {
		if occurrence.ID == nil {
			continue
		}
		switch *occurrence.ID {
		case diagnostics.InterfaceMemberIncompatible:
			conformance++
			if len(occurrence.Related) == 0 || len(occurrence.Help) == 0 {
				t.Fatal(occurrence)
			}
		case diagnostics.LogicalTaskContextRequired:
			roots++
		}
	}
	if conformance != 3 || roots != 2 {
		t.Fatalf("conformance=%d roots=%d:\n%s", conformance, roots, stderr)
	}
}
