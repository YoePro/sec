package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// The remaining must-use, discard and borrow diagnostics carry registered IDs
// and help; unassigned uses also link the declaration.
// Rules: rules/compiler/compiler_analysis.md — § 32; rules/control-flow/discard.md — §§ 14–18;
// rules/memory/borrowing.md — § 5.3; rules/tooling/diagnostics.md — §§ 9, 12.
func TestMustUseAndBorrowDiagnosticsHaveRegisteredIDs(t *testing.T) {
	cases := []struct {
		name, source, message, id string
		related                   bool
	}{
		{"unassigned read", `
module main

type State union {
    Idle
    Running
}

fn Use(s: State) void {
}

fn F(flag: bool) void {
    let mut state: State
    if flag {
        state = State.Idle
    }
    Use(state)
}
`, "union binding state may still be empty here", diagnostics.UnassignedUse, true},
		{"unassigned borrow", `
module main

type Resource union { Ready(int), Failed }

fn Check() void {
    let mut resource: Resource
    let borrowed := ref resource
}
`, "union binding resource may still be empty here", diagnostics.UnassignedUse, true},
		{"unassigned capture", `
module main

type State union {
    Idle
    Running
}

fn F() void {
    let mut state: State
    let read := capture(state) fn() bool {
        return state is Idle
    }
}
`, "union binding state may still be empty here", diagnostics.UnassignedUse, true},
		{"detach without discard", `
module main

fn Calculate() int {
    return 1
}

fn Invalid() void {
    let taskHandle := try spawn Calculate() { Err(_) => { return } }
    detach taskHandle
}
`, "detaching Task[int] with non-void result requires explicit discard", diagnostics.UnhandledMustUseResult, false},
		{"discard unresolved thread", `
module main

fn Invalid(worker: Thread[int]) void {
    discard worker
}
`, "cannot discard unresolved Thread[int]", diagnostics.NonDiscardableValue, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			found := false
			for _, err := range analyzeSourceRaw(t, tc.source) {
				if !strings.Contains(err.Message, tc.message) {
					continue
				}
				found = true
				if err.ID != tc.id || err.Help == "" {
					t.Fatalf("diagnostic %q: ID %q help %q, want %s with help", err.Message, err.ID, err.Help, tc.id)
				}
				if tc.related && (err.PreviousLine == 0 || err.RelatedLabel != "declared here empty, without a union value") {
					t.Fatalf("diagnostic %q lacks the declaration link: %+v", err.Message, err)
				}
			}
			if !found {
				t.Fatalf("missing %q", tc.message)
			}
		})
	}
	for _, id := range []string{diagnostics.UnassignedUse, diagnostics.DiscardWithoutValue} {
		if entry, ok := diagnostics.Lookup(id); !ok || !entry.Mandatory || entry.DefaultSeverity != diagnostics.SeverityError {
			t.Fatalf("registry entry %s: %+v %v", id, entry, ok)
		}
	}
}

// Borrowing a payload from a temporary match subject or a temporary Result
// reports the registered non-addressable borrow ID with help.
// Rules: rules/memory/borrowing.md — § 5.3; rules/tooling/diagnostics.md — § 12.
func TestTemporaryPayloadBorrowHasRegisteredID(t *testing.T) {
	errs := analyzeSourceRaw(t, `
module main

type LoadError union error {
    Busy(int)
    Bad {
        Code: int,
    }
}

fn Load(flag: bool) Result[int, LoadError] {
    return Ok(1)
}

fn Field(flag: bool) int {
    let value := try Load(flag) {
        Err(.Bad { Code: ref code }) => 1
        Err(_) => 0
    }
    return value
}

fn Payload(flag: bool) int {
    let value := try Load(flag) {
        Err(.Busy(ref busy)) => 1
        Err(_) => 0
    }
    return value
}
`)
	seen := 0
	for _, err := range errs {
		if strings.Contains(err.Message, "from temporary match subject") || strings.Contains(err.Message, "from a temporary Result") {
			seen++
			if err.ID != diagnostics.BorrowNonAddressable || err.Help == "" {
				t.Fatalf("temporary payload borrow: %+v", err)
			}
		}
	}
	if seen == 0 {
		t.Fatalf("no temporary payload borrow diagnostic: %+v", errs)
	}
}
