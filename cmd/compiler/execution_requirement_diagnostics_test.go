package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestExecutionRequirementDiagnosticsCLI preserves registry identities/help
// through JSON check and refuses an IR artifact for invalid contracts.
// Rules: rules/tooling/diagnostics.md §29(7); MD-138 §10(7).
func TestExecutionRequirementDiagnosticsCLI(t *testing.T) {
	artifact := filepath.Join(t.TempDir(), "invalid.ir")
	_, out, code := runCLIForDiagnostics(t, "emit-ir", "../../testdata/sema/execution_requirement_diagnostics/invalid.sec", "--diagnostic-format=json", "-o", artifact)
	if code != 3 {
		t.Fatal(code, out)
	}
	want := map[string]int{diagnostics.ExecutionRequirementErasure: 14, diagnostics.ExecutionRequirementContractMismatch: 1, diagnostics.LogicalTaskContextRequired: 1, diagnostics.CancellableExecutionContextRequired: 1, diagnostics.SpawnExecutionRequirementMismatch: 1}
	for _, d := range decodeOccurrenceDocument(t, out).Occurrences {
		if d.ID == nil {
			t.Fatal(d)
		}
		id := *d.ID
		if _, ok := want[id]; !ok {
			t.Fatal(d)
		}
		want[id]--
		if len(d.Help) == 0 {
			t.Fatal(d)
		}
	}
	for id, left := range want {
		if left != 0 {
			t.Fatal(id, left, out)
		}
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatal("invalid contract emitted IR", err)
	}
	out, _, code = runCLIForDiagnostics(t, "diagnostics", diagnostics.SpawnExecutionRequirementMismatch)
	if code != 0 || !strings.Contains(out, "concurrency.spawn-execution-requirement-mismatch") {
		t.Fatal(code, out)
	}
}

// TestExecutionRequirementSyntaxDiagnosticsCLI transports parser identities and
// supported vocabulary help without reclassifying by message text.
// Rules: rules/tooling/diagnostics.md §29(7); MD-138 T04-T05.
func TestExecutionRequirementSyntaxDiagnosticsCLI(t *testing.T) {
	_, out, code := runCLIForDiagnostics(t, "check", "../../testdata/tooling/execution_requirement_syntax_invalid.sec", "--diagnostic-format=json")
	if code != 2 {
		t.Fatal(code, out)
	}
	want := map[string]bool{diagnostics.ParserExecutionRequirementEmpty: true, diagnostics.ParserExecutionRequirementRepeatedEntry: true, diagnostics.ParserExecutionRequirementRepeatedClause: true, diagnostics.ParserExecutionRequirementEntry: true, diagnostics.ParserExecutionRequirementMalformed: true}
	for _, d := range decodeOccurrenceDocument(t, out).Occurrences {
		if d.ID == nil || !want[*d.ID] || len(d.Help) == 0 {
			t.Fatal(d)
		}
		delete(want, *d.ID)
	}
	if len(want) != 0 {
		t.Fatal(want, out)
	}
}
