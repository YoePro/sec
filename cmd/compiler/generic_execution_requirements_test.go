package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Generic contracts are mandatory compiler checks: valid typed storage and
// invocation pass; erasure and each concrete context violation publish no IR.
// Rules: rules/concurrency/cancellation.md — §24A(7),(9);
// rules/compiler/monomorphization.md — §8.3.
func TestGenericExecutionRequirementsCLI(t *testing.T) {
	_, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/generic_execution_requirements/valid", "--diagnostic-format=json")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", "../../testdata/sema/generic_execution_requirements/invalid/main.sec", "--diagnostic-format=json", "-o", "-")
	if code != 3 || stdout != "" {
		t.Fatal(code, stdout, stderr)
	}
	roots := 0
	for _, item := range decodeOccurrenceDocument(t, stderr).Occurrences {
		if item.ID != nil && *item.ID == diagnostics.LogicalTaskContextRequired {
			roots++
		}
	}
	if roots != 4 || !strings.Contains(stderr, "cannot use NeedsTask") || !strings.Contains(stderr, "WrongContract declares require(cancellable)") {
		t.Fatal(roots, stderr)
	}
}
