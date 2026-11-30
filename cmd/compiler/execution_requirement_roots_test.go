package main

import (
	"testing"

	"sec/internal/diagnostics"
)

// TestExecutionRequirementRootsCLI preserves mandatory indirect invocation
// checks and permits transport without running the callable.
// Rules: rules/concurrency/cancellation.md — §24A(6),(9); MD-138 T22–T25,T39.
func TestExecutionRequirementRootsCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/execution_requirement_roots/valid/main.sec", "--diagnostic-format=json")
	if code != 0 {
		t.Fatal(code, output)
	}
	stdout, output, code := runCLIForDiagnostics(t, "emit-ir", "../../testdata/sema/execution_requirement_roots/invalid/main.sec", "--diagnostic-format=json", "-o", "-")
	if code != 3 || stdout != "" {
		t.Fatal(code, stdout, output)
	}
	doc := decodeOccurrenceDocument(t, output)
	count := 0
	for _, occurrence := range doc.Occurrences {
		if occurrence.ID != nil && *occurrence.ID == diagnostics.LogicalTaskContextRequired {
			count++
			if len(occurrence.Help) == 0 {
				t.Fatal(occurrence)
			}
		}
	}
	if count != 2 {
		t.Fatal(output)
	}
}
