package sema

import (
	"os"
	"sec/internal/diagnostics"
	"testing"
)

// TestExplicitMoveSuggestionProducer retains intent advice without fabricated edits.
// Rules: rules/memory/ownership.md §§10–14,18; rules/tooling/diagnostics.md §11.
func TestExplicitMoveSuggestionProducer(t *testing.T) {
	data, err := os.ReadFile("../../testdata/diagnostics/explicit_move_fix_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errs := analyzeSourceWithAnalyzer(t, string(data))
	found := false
	for _, e := range errs {
		if e.ID != diagnostics.InvalidExplicitMove {
			continue
		}
		found = true
		if len(e.Fixes) != 1 || e.Fixes[0].Applicability != diagnostics.FixSuggestion || len(e.Fixes[0].Edits) != 0 || e.Fixes[0].Validate() != nil {
			t.Fatal(e)
		}
	}
	if !found {
		t.Fatal(errs)
	}
	first := errs
	for i := range first {
		if len(first[i].Fixes) > 0 {
			first[i].Fixes[0].Title.Text = "mutated"
		}
	}
	for _, e := range a.errors {
		if len(e.Fixes) > 0 && e.Fixes[0].Title.Text == "mutated" {
			t.Fatal("shared fix snapshot")
		}
	}
}
