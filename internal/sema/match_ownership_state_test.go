package sema

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// TestMatchContinuingOwnership preserves whole/field coverage, sibling access,
// terminating-arm exclusion and replacement, with every ownership-end source.
// Rules: rules/control-flow/flowcontrol_match.md — §18(1–10);
// rules/memory/ownership.md — §§5–6,14,20–21.
func TestMatchContinuingOwnership(t *testing.T) {
	for _, mode := range []string{"valid", "invalid"} {
		data, err := os.ReadFile("../../testdata/control_flow/match_ownership/" + mode + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		a, errors := analyzeSourceWithAnalyzerRaw(t, string(data))
		if mode == "valid" {
			if len(errors) != 0 {
				t.Fatal(errors)
			}
			found := false
			for _, fact := range a.resolvedAvailabilityTests {
				if fact.Place.String() == "pair.A" {
					found = true
					if !fact.StaticallyKnown || fact.Value {
						t.Fatal("whole/field join lost definite child unavailability", fact)
					}
				}
			}
			if !found {
				t.Fatal("missing post-match availability observation")
			}
			before := a.ResolvedPartialPlaceUses()
			detached := a.ResolvedPartialPlaceUses()
			for i := range detached {
				for j := range detached[i].UnavailableParts {
					for k := range detached[i].UnavailableParts[j].Origins {
						detached[i].UnavailableParts[j].Origins[k].Source.Line = -1
					}
				}
			}
			if !reflect.DeepEqual(before, a.ResolvedPartialPlaceUses()) {
				t.Fatal("partial Place query leaked origin mutation")
			}
			continue
		}
		if len(errors) != 3 {
			t.Fatal(errors)
		}
		want := []string{diagnostics.UseAfterMove, diagnostics.ConditionallyUnavailableUse, diagnostics.PartiallyUnavailableUse}
		for i, e := range errors {
			if e.ID != want[i] {
				t.Fatal(errors)
			}
			if i != 1 && len(e.Related) != 2 {
				t.Fatal("lost continuing ownership source", e)
			}
		}
		if !strings.Contains(errors[0].Message, "discarded or moved") {
			t.Fatal(errors[0])
		}
	}
}

// TestMatchAvailabilityWitnesses covers nested joins, root/child/subscript
// overlap, terminated predecessors, deterministic selection and detached causes.
// Rules: rules/control-flow/flowcontrol_match.md — §18(6–10);
// rules/memory/ownership.md — §§5–6,14,20–21.
func TestMatchAvailabilityWitnesses(t *testing.T) {
	whole := branchAnalysis{continues: true, moved: map[string]lexer.Token{"pair": {Line: 3}}, availabilityStates: placeAvailabilityStates{"pair": unavailableState("discarded")}}
	field := branchAnalysis{continues: true, moved: map[string]lexer.Token{"pair.A": {Line: 5}}, availabilityStates: placeAvailabilityStates{"pair.A": unavailableState("moved")}}
	ended := branchAnalysis{continues: false, moved: map[string]lexer.Token{"pair": {Line: 9}}, availabilityStates: placeAvailabilityStates{"pair": unavailableState("returned")}}
	moved, states := mergeContinuingMoveState(nil, nil, whole, field, ended)
	if states["pair"].Availability != availabilityConditional || states["pair.A"].Availability != availabilityUnavailable || states["pair.A"].Reasons != "discarded|moved" || len(states["pair.A"].Origins) != 2 {
		t.Fatal(states)
	}
	a := NewAnalyzer()
	a.moved, a.availabilityStates = moved, states
	for i := 0; i < 30; i++ {
		_, key, partial, known := a.unavailablePlace(Place{Root: "pair"})
		if !known || key != "pair.A" || !partial {
			t.Fatal("unstable or imprecise parent witness", key, partial)
		}
	}
	nestedMoved, nestedStates := mergeContinuingMoveState(nil, nil, branchAnalysis{continues: true, moved: moved, availabilityStates: states}, field)
	if !reflect.DeepEqual(nestedStates["pair.A"], states["pair.A"]) || nestedMoved["pair.A"] != moved["pair.A"] {
		t.Fatal("nested merge lost or duplicated provenance", nestedStates)
	}
	copy := copyAvailabilityStates(states)
	s := copy["pair.A"]
	s.Origins[0].Source.Line = -1
	if states["pair.A"].Origins[0].Source.Line != 3 {
		t.Fatal("snapshot origin alias")
	}
}
