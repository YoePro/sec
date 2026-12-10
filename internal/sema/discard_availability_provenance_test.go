package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// TestDiscardAvailabilityProvenance keeps a definite post-discard state
// independent of every retained incoming-path cause and repeated no-op discard.
// Rules: rules/control-flow/discard.md — §5(2)-(5);
// rules/memory/ownership.md — §§5-6,20-21.
func TestDiscardAvailabilityProvenance(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/discard_availability_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzer(t, string(data))
	if len(errors) != 1 {
		t.Fatal(errors)
	}
	d := errors[0]
	if d.ID != diagnostics.UseAfterMove || !strings.Contains(d.Message, "discarded or moved") || !strings.Contains(d.Help, "Every continuing path") || d.PreviousLine != 9 {
		t.Fatal(d)
	}
	counts := map[DiscardSourceState]int{}
	for _, plan := range a.discardConvergence {
		counts[plan.Before]++
	}
	if counts[DiscardSourceAvailable] != 1 || counts[DiscardSourceConditional] != 1 || counts[DiscardSourceUnavailable] != 1 {
		t.Fatal(counts)
	}
}

// TestDiscardAvailabilityJoinCauses retains every continuing-path cause while
// certainty depends only on the canonical Availability field, including detach.
// Rules: rules/memory/ownership.md — §§5-6,20-21; discard.md — §5(5).
func TestDiscardAvailabilityJoinCauses(t *testing.T) {
	token := lexer.Token{Line: 1, Column: 1}
	var branches []branchAnalysis
	for _, reason := range []string{"moved", "discarded", "detached"} {
		branches = append(branches, branchAnalysis{continues: true, moved: map[string]lexer.Token{"value": token}, availabilityStates: placeAvailabilityStates{"value": unavailableState(reason)}})
	}
	_, states := mergeContinuingMoveState(nil, nil, branches...)
	if state := states["value"]; state.Availability != availabilityUnavailable || state.Reasons != "detached|discarded|moved" {
		t.Fatal(states)
	}
}

// TestDiscardAvailabilityProjectedAndReinitialized checks that convergence
// retains causes for fields/borrows but reinitialization starts fresh ownership.
// Rules: rules/control-flow/discard.md — §§5-6,26;
// rules/memory/ownership.md — §§5-6,18,20-21.
func TestDiscardAvailabilityProjectedAndReinitialized(t *testing.T) {
	for _, use := range []string{"let again := holder.value", "let view := ref holder.value"} {
		errors := analyzeSourceRaw(t, `module main
type Holder struct { value: int, sibling: int, }
fn Check(condition: bool) void {
    let holder := Holder { value: 42, sibling: 7 }
    if condition {
        let next :<- holder.value
        discard next
    }
    discard holder.value
    `+use+`
}`)
		if len(errors) != 1 || errors[0].ID != diagnostics.UseAfterMove || !strings.Contains(errors[0].Message, "discarded or moved") {
			t.Fatal(errors)
		}
	}
	errors := analyzeSourceRaw(t, `module main
fn Check(condition: bool) void {
    let mut value := 42
    if condition {
        let next :<- value
        discard next
    }
    discard value
    value = 7
    let again := value
    discard again
}`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
}
