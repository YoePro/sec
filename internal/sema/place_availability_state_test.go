package sema

import (
	"testing"

	"sec/internal/lexer"
)

// Reasons are provenance, not a hidden lattice encoding. An empty reason must
// not erase conditional certainty; prefix-like text cannot create uncertainty.
// Rules: rules/memory/ownership.md §§5–6,20–21.
func TestPlaceAvailabilityIndependentOfReason(t *testing.T) {
	token := lexer.Token{Line: 1, Column: 1}
	for _, tc := range []struct {
		name  string
		state unavailablePlaceState
		known bool
	}{
		{"ordinary definite", unavailableState("moved", token), true},
		{"prefix is just provenance", unavailableState("conditional:moved", token), true},
		{"conditional without reason", unavailablePlaceState{Availability: availabilityConditional}, false},
		{"conditional with reason", unavailablePlaceState{Availability: availabilityConditional, Reasons: "discarded"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewAnalyzer()
			a.availabilityStates = placeAvailabilityStates{"value": tc.state}
			known, available := a.currentPlaceAvailability(Place{Root: "value"})
			if known != tc.known || available {
				t.Fatalf("known=%t available=%t state=%+v", known, available, tc.state)
			}
		})
	}
}

// Continuing-path joins distinguish certainty from the union of ownership end
// reasons, including nested conditionals, dead paths and absent reason metadata.
// Rules: rules/memory/ownership.md §§5.6,6,20–21.
func TestPlaceAvailabilityJoins(t *testing.T) {
	token := lexer.Token{Line: 1, Column: 1}
	branch := func(state unavailablePlaceState) branchAnalysis {
		return branchAnalysis{continues: true, availabilityStates: placeAvailabilityStates{"value": state}}
	}
	moved := branch(unavailableState("moved", token))
	discarded := branch(unavailableState("discarded", token))
	conditional := branch(unavailablePlaceState{Source: token, Availability: availabilityConditional, Reasons: "returned"})
	missingReason := branch(unavailablePlaceState{Source: token})
	available := branchAnalysis{continues: true}
	dead := branch(unavailableState("released", token))
	dead.continues = false
	for _, tc := range []struct {
		name      string
		branches  []branchAnalysis
		certainty placeAvailability
		reasons   string
	}{
		{"different causes every path", []branchAnalysis{moved, discarded}, availabilityUnavailable, "discarded|moved"},
		{"one available path", []branchAnalysis{moved, available}, availabilityConditional, "moved"},
		{"nested uncertainty", []branchAnalysis{conditional, discarded}, availabilityConditional, "discarded|returned"},
		{"dead path irrelevant", []branchAnalysis{moved, dead}, availabilityUnavailable, "moved"},
		{"reasonless conditional", []branchAnalysis{missingReason, available}, availabilityConditional, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			states := mergeContinuingMoveState(nil, tc.branches...)
			if len(states) != 1 || states["value"].Source != token || states["value"].Availability != tc.certainty || states["value"].Reasons != tc.reasons {
				t.Fatalf("states=%+v", states)
			}
		})
	}
}

// Negative refinement changes certainty while preserving causes; positive
// refinement repairs only the related conditional masks, including children.
// Snapshot copies cannot mutate one another's availability or provenance.
// Rules: rules/memory/ownership.md §§20–21; ownership v2 negative refinement.
func TestPlaceAvailabilityRefinementAndSnapshots(t *testing.T) {
	a := NewAnalyzer()
	a.assigned = map[string]bool{}
	a.availabilityStates = placeAvailabilityStates{
		"value.field": {Source: lexer.Token{Line: 1}, Availability: availabilityConditional, Reasons: "discarded|moved"},
		"other.field": {Source: lexer.Token{Line: 2}, Availability: availabilityConditional, Reasons: "returned"},
	}
	before := copyAvailabilityStates(a.availabilityStates)
	a.applyAvailabilityRefinement(Place{Root: "value"}, false)
	if a.availabilityStates["value.field"].Availability != availabilityUnavailable || a.availabilityStates["value.field"].Reasons != "discarded|moved" || !isConditionallyUnavailable(a.availabilityStates["other.field"]) {
		t.Fatal(a.availabilityStates)
	}
	if !isConditionallyUnavailable(before["value.field"]) {
		t.Fatal("snapshot mutated")
	}
	a.availabilityStates = copyAvailabilityStates(before)
	a.applyAvailabilityRefinement(Place{Root: "value"}, true)
	if _, found := a.availabilityStates["value.field"]; found {
		t.Fatal("conditional child state survived positive refinement")
	}
	if !isConditionallyUnavailable(a.availabilityStates["other.field"]) {
		t.Fatal("unrelated state removed")
	}
}
