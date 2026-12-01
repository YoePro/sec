package sema

import (
	"os"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestReferenceStoreLifetimes distinguishes a proven common referent lifetime
// from two independent borrowed authorities; no source lifetime names are used.
// Rules: rules/memory/references.md §§7,10; rules/memory/lifetime_analysis.md §§12-15,29.
func TestReferenceStoreLifetimes(t *testing.T) {
	for _, file := range []string{"valid.sec", "invalid.sec"} {
		data, err := os.ReadFile("../../testdata/sema/reference_stores/" + file)
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(string(data), file)).Parse()
		if p.HasErrors {
			t.Fatal(p.Diagnostics)
		}
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			a := NewAnalyzerWithDepth(depth)
			errors := a.Analyze(p.Program)
			if file == "valid.sec" && len(errors) != 0 {
				t.Fatal(file, depth, errors)
			}
			for _, problem := range errors {
				if problem.ID != diagnostics.EscapeOuterPlace || problem.ProofState != diagnostics.ProofUnproven || problem.Help == "" || problem.PreviousLine == 0 {
					t.Fatal("missing canonical diagnostic/help/origin", problem)
				}
			}
			if file == "invalid.sec" && len(errors) != 11 {
				t.Fatalf("%s/%s: expected eleven unproven stores, got %v", file, depth, errors)
			}
		}
	}
}
