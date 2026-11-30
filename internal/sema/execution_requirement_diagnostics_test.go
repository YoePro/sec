package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestExecutionRequirementDiagnostics verifies every semantic failure class,
// direct/inferred conversion sites, a transitive witness and viable repairs.
// Rules: rules/tooling/diagnostics.md §29(7); cancellation.md §60(5); MD-138 T17-T21,T31-T36.
func TestExecutionRequirementDiagnostics(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/execution_requirement_diagnostics/invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		p := parser.New(lexer.NewWithFile(string(data), "requirements.sec")).Parse()
		if p.HasErrors {
			t.Fatal(p.Diagnostics)
		}
		a := NewAnalyzerWithDepth(depth)
		errors := a.Analyze(p.Program)
		want := map[string]int{diagnostics.ExecutionRequirementErasure: 14, diagnostics.ExecutionRequirementContractMismatch: 1, diagnostics.LogicalTaskContextRequired: 1, diagnostics.CancellableExecutionContextRequired: 1, diagnostics.SpawnExecutionRequirementMismatch: 1}
		counts := map[string]int{}
		for _, e := range errors {
			counts[e.ID]++
			if _, known := want[e.ID]; !known {
				t.Fatal("unclassified requirement failure", e)
			}
			if e.Help == "" {
				t.Fatal("missing repair", e)
			}
			if e.ID == diagnostics.ExecutionRequirementContractMismatch {
				if e.PreviousLine != 6 || !strings.Contains(e.Message, "Wrapper -> UsesTask") || !strings.Contains(e.Help, "require(task, thread)") {
					t.Fatal("lost origin or weakened repair", e)
				}
			}
			if (e.ID == diagnostics.ExecutionRequirementErasure || e.ID == diagnostics.CancellableExecutionContextRequired) && e.PreviousLine == 0 {
				t.Fatal("lost callable origin", e)
			}
		}
		for id, n := range want {
			if counts[id] != n {
				t.Fatalf("%s: got %d want %d: %v", id, counts[id], n, errors)
			}
		}
	}
}
