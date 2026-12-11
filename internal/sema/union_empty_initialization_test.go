package sema

import (
	"strings"
	"testing"
)

// unions.md §§ 7.1–7.3, 26: a mutable NonDefaultable union binding declared
// without an initializer starts in the compiler-known empty initialization
// state. Sema publishes that state on the binding fact, and every read,
// pass, return, store, borrow or capture where a union value is required
// names the empty state instead of a generic unassigned variable. A
// Defaultable union receives its default, and Option keeps its own rules.
// Rules: rules/declarations/unions.md — §§ 7.1–7.3, 12, 26.
func TestUnionEmptyInitializationState(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `module main

type State union {
    Idle(int),
    Busy(string),
}

type Mode union {
    Off default,
    On,
}

type Holder struct {
    s: State,
}

fn Consume(s: State) int {
    discard s
    return 0
}

fn Pass() int {
    let mut state: State
    return Consume(state)
}

fn Return() State {
    let mut state: State
    return state
}

fn Store() int {
    let mut state: State
    let holder := Holder { s: state }
    discard holder
    return 0
}

fn Borrow() int {
    let mut state: State
    let view := ref state
    discard view
    return 0
}

fn Capture() int {
    let mut state: State
    let read := capture(state) fn() bool {
        return state is Idle
    }
    discard read
    return 0
}

fn Refined() int {
    let mut state: State
    if state is empty {
        state = State.Idle(1)
    }
    return Consume(state)
}

fn Defaulted() int {
    let mut mode: Mode
    discard mode
    return 0
}

fn Optional() int {
    let mut option: Option[State]
    discard option
    return 0
}
`)
	var empty, generic []Error
	for _, err := range errs {
		switch {
		case strings.Contains(err.Message, "union binding state may still be empty here; empty is initialization state, not a State value"):
			if err.ID != "S1286" || err.RelatedLabel != "declared here empty, without a union value" || !strings.Contains(err.Help, "`if state is empty { ... }`") {
				t.Fatalf("empty-state diagnostic = %+v", err)
			}
			empty = append(empty, err)
		case strings.Contains(err.Message, "variable option is unassigned"):
			generic = append(generic, err)
		case strings.Contains(err.Message, "lambda cannot access outer variable state"):
			// Follow-on of the rejected capture inside the lambda body.
		default:
			t.Fatalf("unexpected diagnostic %+v", err)
		}
	}
	if len(empty) != 5 || len(generic) != 1 {
		t.Fatalf("empty-state uses = %d, Option uses = %d: %v", len(empty), len(generic), errs)
	}
	marked := map[string]int{}
	for _, declaration := range analyzer.ResolvedBindingDeclarations() {
		if declaration.Binding.EmptyInitialization {
			marked[declaration.Binding.Name]++
		}
	}
	if marked["state"] != 6 || marked["mode"] != 0 || marked["option"] != 0 {
		t.Fatalf("empty initialization facts = %v", marked)
	}
}
