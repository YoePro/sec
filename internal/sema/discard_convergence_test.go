package sema

import (
	"os"
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// TestDiscardAvailabilityLattice exhausts the continuing-path join laws: cause
// provenance is not a lattice dimension and terminated predecessors do not join.
// Rules: rules/memory/ownership.md §§5–6,20–23; destruction.md §§11–12.
func TestDiscardAvailabilityLattice(t *testing.T) {
	states := []placeAvailability{availabilityAvailable, availabilityUnavailable, availabilityConditional}
	for _, a := range states {
		if joinPlaceAvailability(a, a) != a {
			t.Fatal("non-idempotent availability join")
		}
		for _, b := range states {
			want := availabilityConditional
			if a == b {
				want = a
			}
			if joinPlaceAvailability(a, b) != want || joinPlaceAvailability(a, b) != joinPlaceAvailability(b, a) {
				t.Fatal(a, b)
			}
			for _, c := range states {
				if joinPlaceAvailability(joinPlaceAvailability(a, b), c) != joinPlaceAvailability(a, joinPlaceAvailability(b, c)) {
					t.Fatal("non-associative join", a, b, c)
				}
			}
		}
	}
}

// TestResolvedDiscardConvergence checks actual source-produced ownership plans,
// including definite absence, conditional destruction, direct fields, non-
// continuing predecessors and reinitialization with new cleanup responsibility.
// Rules: rules/control-flow/discard.md §§5–6,26,32; destruction.md §§11–13.
func TestResolvedDiscardConvergence(t *testing.T) {
	source, err := os.ReadFile("../../testdata/control_flow/discard_convergence/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	assertSemaErrors(t, errors, nil)
	counts := map[DiscardConsumption]int{}
	for stmt, stored := range a.discardConvergence {
		plan, ok := a.ResolvedDiscardConvergenceOf(stmt)
		if !ok || plan.After != DiscardSourceUnavailable || plan.Place.RootID == 0 || plan.Source.Line == 0 {
			t.Fatal(plan)
		}
		if !reflect.DeepEqual(stored, plan) {
			t.Fatal("query changed plan")
		}
		counts[plan.Consumption]++
		if plan.Consumption == DiscardConsumeNever && len(plan.Cancellations) != 0 {
			t.Fatal("no-op cancelled responsibility twice", plan)
		}
		if plan.Consumption != DiscardConsumeNever && mayRequireDestruction(plan.Place.Type) {
			if len(plan.Cancellations) != 1 {
				t.Fatal("missing precise ownership end", plan)
			}
			end := plan.Cancellations[0]
			if !samePlaceIdentity(end.Place, plan.Place) || end.Reason != "discarded" {
				t.Fatal("discard ended another Place", plan)
			}
		}
		plan.Place.Root = "mutated"
		if len(plan.Place.Projections) > 0 {
			plan.Place.Projections[0].Name = "changed"
		}
		for i := range plan.Cancellations {
			plan.Cancellations[i].Place.Root = "changed"
		}
		again, _ := a.ResolvedDiscardConvergenceOf(stmt)
		if !reflect.DeepEqual(stored, again) {
			t.Fatal("query aliases canonical plan")
		}
		legacy, ok := a.ResolvedDiscardSourceStateOf(stmt)
		if !ok || legacy != stored.Before {
			t.Fatal("legacy projection diverged")
		}
	}
	if counts[DiscardConsumeIfAvailable] != 10 || counts[DiscardConsumeNever] != 4 {
		t.Fatal(counts)
	}
	if _, ok := a.ResolvedDiscardConvergenceOf(&ast.DiscardStatement{}); ok {
		t.Fatal("unknown discard acquired plan")
	}
	var nilAnalyzer *Analyzer
	if _, ok := nilAnalyzer.ResolvedDiscardConvergenceOf(nil); ok {
		t.Fatal("nil query acquired plan")
	}
}

// TestRejectedDiscardDoesNotCommitAvailability protects failed validation from
// turning an uninitialized value into a supposedly discarded value or plan.
// Rules: rules/control-flow/discard.md §35; ownership.md §§5,23.
func TestRejectedDiscardDoesNotCommitAvailability(t *testing.T) {
	source, err := os.ReadFile("../../testdata/control_flow/discard_convergence/unassigned_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errors) != 2 {
		t.Fatal(errors)
	}
	for _, diagnostic := range errors {
		if diagnostic.ID != diagnostics.UnassignedUse {
			t.Fatal(diagnostic)
		}
	}
	if len(a.discardConvergence) != 0 {
		t.Fatal("rejected discard published convergence", a.discardConvergence)
	}
}
