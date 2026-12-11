package sema

import "testing"

// unions.md §§ 7.1, 8.1, 8.3 and flowcontrol_match.md § 5: Sema publishes
// the union state at binding uses — a possibly-empty binding inspected by an
// `is empty` test or a match subject, an active variant proven by
// construction or by a dominating `is` test, and an initialized binding
// whose variant is not proven.
// Rules: rules/declarations/unions.md — §§ 7.1, 8.1, 8.3.
func TestResolvedUnionStateAtUses(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `module main

type State union {
    Idle(int),
    Busy(bool),
}

fn Probe(flag: bool) int {
    let mut state: State
    if state is empty {
        state = State.Idle(1)
    }
    let fixed := State.Busy(true)
    discard fixed
    let picked := Pick(flag)
    if picked is Idle {
        discard picked
    }
    discard picked
    return 0
}

fn Pick(flag: bool) State {
    if flag {
        return State.Idle(0)
    }
    return State.Busy(false)
}

fn Empty() int {
    let mut state: State
    return match state {
        empty => { 0 }
        Idle(n) => { n }
        Busy(_) => { 1 }
    }
}
`)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	stateAt := func(line, column int) ResolvedUnionState {
		t.Helper()
		state, ok := analyzer.ResolvedUnionStateAt("", line, column)
		if !ok {
			t.Fatalf("no union state at %d:%d", line, column)
		}
		return state
	}
	if state := stateAt(10, 8); !state.MayBeEmpty || state.Active != nil || state.Binding != "state" || state.Declaration.Line != 9 {
		t.Fatalf("is-empty subject = %+v, want may-be-empty state declared at line 9", state)
	}
	if state := stateAt(14, 13); state.MayBeEmpty || state.Active == nil || state.Active.Variant != "Busy" || state.Active.Basis != VariantProofConstruction {
		t.Fatalf("constructed binding = %+v, want Busy by construction", state)
	}
	if state := stateAt(17, 17); state.Active == nil || state.Active.Variant != "Idle" || state.Active.Basis != VariantProofStateTest || state.Active.Source.Line != 16 {
		t.Fatalf("tested binding = %+v, want Idle from the line-16 test", state)
	}
	if state := stateAt(16, 8); state.MayBeEmpty || state.Active != nil {
		t.Fatalf("tested subject = %+v, want initialized without a proven variant", state)
	}
	if state := stateAt(32, 18); !state.MayBeEmpty || state.Active != nil {
		t.Fatalf("match subject = %+v, want may-be-empty", state)
	}
	if _, ok := analyzer.ResolvedUnionStateAt("", 22, 4); ok {
		t.Fatal("no union state may be recorded at a non-union position")
	}
}
