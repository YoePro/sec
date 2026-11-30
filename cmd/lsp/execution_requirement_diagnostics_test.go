package main

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestExecutionRequirementDiagnosticsLSP exposes canonical IDs, repairing help
// and the terminal witness of an inferred requirement chain to the editor.
// Rules: rules/tooling/diagnostics.md §29(7); cancellation.md §60(5); MD-138 §10(7).
func TestExecutionRequirementDiagnosticsLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/execution_requirement_diagnostics/invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{diagnostics.ExecutionRequirementErasure: 14, diagnostics.ExecutionRequirementContractMismatch: 1, diagnostics.LogicalTaskContextRequired: 1, diagnostics.CancellableExecutionContextRequired: 1, diagnostics.SpawnExecutionRequirementMismatch: 1}
	for _, d := range analyze("file:///requirement-diagnostics/main.sec", string(data)) {
		if d.Severity != 1 {
			continue
		}
		id := d.Code
		if _, ok := want[id]; !ok {
			t.Fatal(d)
		}
		want[id]--
		if !strings.Contains(d.Message, "help:") {
			t.Fatal(d)
		}
		if id == diagnostics.ExecutionRequirementContractMismatch {
			if len(d.RelatedInformation) != 1 || d.RelatedInformation[0].Location.Range.Start.Line != 5 || !strings.Contains(d.Message, "Wrapper -> UsesTask") {
				t.Fatal(d)
			}
		}
	}
	for id, left := range want {
		if left != 0 {
			t.Fatal(id, left)
		}
	}
}

// TestExecutionRequirementSyntaxDiagnosticsLSP keeps parser-owned IDs/help in
// unsaved editor text. Rules: rules/tooling/diagnostics.md §29(7); MD-138 T04-T05.
func TestExecutionRequirementSyntaxDiagnosticsLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/execution_requirement_syntax_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{diagnostics.ParserExecutionRequirementEmpty: true, diagnostics.ParserExecutionRequirementRepeatedEntry: true, diagnostics.ParserExecutionRequirementRepeatedClause: true, diagnostics.ParserExecutionRequirementEntry: true, diagnostics.ParserExecutionRequirementMalformed: true}
	for _, d := range analyze("file:///requirement-syntax/main.sec", string(data)) {
		if d.Severity != 1 {
			continue
		}
		id := d.Code
		if !strings.HasPrefix(id, "P") {
			continue
		}
		if !want[id] || !strings.Contains(d.Message, "help:") {
			t.Fatal(d)
		}
		delete(want, id)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
}
