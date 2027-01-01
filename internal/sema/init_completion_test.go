package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const initializerPrelude = `module main

type State union { Off, On(int) }
type Handle struct { id: int }
impl Handle { free { } }
enum E error { Bad }
fn Take(-> h: Handle) void { discard h }
`

// impl.md § 15.5: a successful init has given every field without a default
// value a value on every path; a failing exit has no such requirement, and
// an unset field cannot be read.
// Rules: rules/declarations/impl.md — §§ 15.5, 18; rules/types/default_values.md — § 2.
func TestInitializerSetsEveryFieldWithoutADefault(t *testing.T) {
	for _, tc := range []struct {
		name, fields, body string
		rejected           bool
	}{
		{"all set", "s: State, n: int", "init() { self.s = State.Off }", false},
		{"implicit member", "s: State", "init() { s = State.Off }", false},
		{"never set", "s: State", "init() { }", true},
		{"one branch", "s: State", "init(b: bool) { if b { self.s = State.Off } }", true},
		{"both branches", "s: State", "init(b: bool) { if b { self.s = State.Off } else { self.s = State.On(1) } }", false},
		{"early return", "s: State", "init(b: bool) { if b { return } self.s = State.Off }", true},
		{"failing exit", "s: State", "init(b: bool) E { if b { return Err(E.Bad) } self.s = State.Off }", false},
		{"only in a loop", "s: State", "init(n: int) { for i in 0..<n { self.s = State.On(i) } }", true},
		{"read before set", "s: State, n: int", "init() { if self.s is Off { self.n = 1 } self.s = State.Off }", true},
		// A custom free and a default value are independent.
		{"field with a free", "h: Handle", "init() { }", false},
		{"field with a free on one branch", "h: Handle", "init(b: bool) { if b { self.h = Handle { id: 1 } } }", false},
		{"field with a free read first", "h: Handle, n: int", "init() { self.n = self.h.id\n self.h = Handle { id: 1 } }", false},
		{"two fields with a free, used as a whole", "h: Handle, g: Handle", "init() { self.Look() }\n fn Look() void { }", false},
		{"resource field set", "h: Handle", "init() { self.h = Handle { id: 1 } }", false},
		{"defaulted fields", "a: int, b: string", "init() { }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := analyzeSourceWithAnalyzerRaw(t, initializerPrelude+
				"type T struct { "+tc.fields+" }\nimpl T { "+tc.body+" }\n")
			if !tc.rejected {
				if len(errs) != 0 {
					t.Fatalf("errors = %v", errs)
				}
				return
			}
			if len(errs) != 1 || errs[0].ID != diagnostics.InitializerFieldNotSet {
				t.Fatalf("errors = %v, want one %s", errs, diagnostics.InitializerFieldNotSet)
			}
		})
	}
}

// A register is initialized like a struct: a field whose type has a default
// starts with it, a field without one must be set, reserved bits need nothing.
// Rules: rules/declarations/impl.md — §§ 15.5, 18; rules/declarations/registers.md — § 5.
func TestRegisterInitializerSetsEveryFieldWithoutADefault(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		rejected   int
	}{
		{"all set", "init(x: byte) { self.X = x % 8\n self.N = Inner(3) }", 0},
		{"implicit members", "init() { X = 1\n N = Inner(3) }", 0},
		{"only defaulted field left out", "init() { self.N = Inner(3) }", 0},
		{"nested register never set", "init() { self.X = 1 }", 1},
		{"nested register on one branch", "init(b: bool) { if b { self.N = Inner(3) } }", 1},
		{"nested register read first", "init() { let n := self.N\n discard n\n self.N = Inner(3) }", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errs := analyzeSourceWithAnalyzerRaw(t, "module main\ntype Inner register[4] {\n A: bit[4],\n}\n"+
				"type T register[8] {\n X: bit[3],\n _: bit,\n N: Inner,\n}\nimpl T { "+tc.body+" }\n")
			if len(errs) != tc.rejected {
				t.Fatalf("errors = %v, want %d", errs, tc.rejected)
			}
			for _, err := range errs {
				if err.ID != diagnostics.InitializerFieldNotSet {
					t.Fatalf("error = %v, want %s", err, diagnostics.InitializerFieldNotSet)
				}
			}
		})
	}
}

// destruction.md § 13.3: an assignment in a loop to a Place that held nothing
// on entry meets the value of an earlier iteration, so what it replaces is
// decided at runtime; before the loop it is known to be empty.
// Rules: rules/memory/destruction.md — §§ 13.3(5), 20(1)–(3).
func TestLoopReassignmentReplacesConditionally(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, initializerPrelude+`
fn F(n: int) void {
    let mut h := Handle { id: 1 }
    Take(<-h)
    h = Handle { id: 2 }
    Take(<-h)
    for i in 0..<n {
        h = Handle { id: i }
    }
}
`)
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	var seen []string
	for _, assignment := range analyzer.ownedCleanupAssignments {
		seen = append(seen, string(assignment.Previous))
	}
	counts := strings.Join(seen, ",")
	if len(seen) != 2 || strings.Count(counts, string(CleanupPreviousUnavailable)) != 1 || strings.Count(counts, string(CleanupPreviousConditional)) != 1 {
		t.Fatalf("previous states = %q", counts)
	}
}
