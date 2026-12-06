package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Ownership diagnostics carry registered IDs and mentor help naming a
// practical correction; overlapping call transfers link the earlier argument.
// Rules: rules/memory/ownership.md — §§ 9–14; rules/declarations/functions.md — §§ 9, 28, 36;
// rules/memory/destruction.md — §§ 4, 5; rules/tooling/diagnostics.md — §§ 9, 12.
func TestOwnershipDiagnosticsHaveRegisteredIDsAndHelp(t *testing.T) {
	cases := []struct {
		name, source, message, id string
		related                   string
	}{
		{"self move", `
module main

fn Test() void {
    let mut value := 1
    value <- value
}
`, "cannot move value value into itself", diagnostics.OverlappingTransfer, ""},
		{"overlapping call transfer", `
module main

@noCopy
type Resource struct { Raw: int }

fn Take(->first: Resource, ->second: Resource) void {
    discard first
    discard second
}

fn Test() void {
    let source := Resource { Raw: 1 }
    Take(<-source, <-source)
}
`, "argument 2 moves source while overlapping storage is already selected for transfer by argument 1", diagnostics.OverlappingTransfer, "overlapping storage already selected for transfer here"},
		{"partial move through reference", `
module main

@noCopy
type Session struct {
    value: int,
}

type Pair struct {
    first: Session,
}

fn Test() void {
    let mut pair := Pair { first: Session { value: 1 } }
    let alias := ref mut pair
    let first :<- alias.first
}
`, "partial move requires independently tracked local struct storage", diagnostics.InvalidExplicitMove, ""},
		{"consuming ref parameter", `
module main

fn Take(->value: ref int) void {
}
`, "consuming parameter cannot use ref type", diagnostics.InvalidParameterMode, ""},
		{"overload by consuming mode", `
module main

@noCopy
type Resource struct { Raw: int }

fn Take(value: Resource) void {
    discard value
}

fn Take(->value: Resource) void {
    discard value
}
`, "function overloads cannot differ only by consuming parameter mode", diagnostics.InvalidParameterMode, ""},
		{"open resource at scope exit", `
module io

type File struct {
    is_closed: bool,
}

fn MakeFile() File {
    return File { is_closed: false }
}

fn LeakFile() void {
    let file := MakeFile()
}
`, "owned file file is still open at scope exit", diagnostics.ResourceOpenAtScopeExit, ""},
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
					t.Fatalf("%q: ID %q help %q, want %s with help", err.Message, err.ID, err.Help, tc.id)
				}
				if tc.related != "" && (err.PreviousLine == 0 || err.RelatedLabel != tc.related) {
					t.Fatalf("%q lacks the earlier operation: %+v", err.Message, err)
				}
			}
			if !found {
				t.Fatalf("missing %q", tc.message)
			}
		})
	}
	for _, id := range []string{diagnostics.InvalidExplicitMove, diagnostics.OverlappingTransfer, diagnostics.InvalidParameterMode, diagnostics.ResourceOpenAtScopeExit} {
		if entry, ok := diagnostics.Lookup(id); !ok || !entry.Mandatory || entry.DefaultSeverity != diagnostics.SeverityError {
			t.Fatalf("registry entry %s: %+v %v", id, entry, ok)
		}
	}
}

// Ownership mentor diagnostics name the Place and the reason in the message,
// link the earlier operation that made the Place unavailable or selected it,
// and give a practical correction as help.
// Rules: rules/memory/ownership.md — §§ 5, 10–14, 20; rules/memory/copy_move.md — § 28;
// rules/tooling/diagnostics.md — §§ 9, 15.
func TestOwnershipMentorDiagnosticsNamePlaceEarlierOperationAndCorrection(t *testing.T) {
	cases := []struct {
		name, source, place, reason string
	}{
		{"use after move", `
module main

@noCopy
type Resource struct { Raw: int }

fn Test() void {
    let source := Resource { Raw: 1 }
    let moved :<- source
    let again := source
    discard moved
}
`, "source", "moved"},
		{"conditionally moved", `
module main

@noCopy
type Resource struct { Raw: int }

fn Test(flag: bool) void {
    let source := Resource { Raw: 1 }
    if flag {
        let moved :<- source
        discard moved
    }
    let again := source
}
`, "source", "may"},
		{"missing call-site move", `
module main

@noCopy
type Resource struct { Raw: int }

fn Take(->value: Resource) void {
    discard value
}

fn Test() void {
    let source := Resource { Raw: 1 }
    Take(source)
}
`, "source", "explicit <- ownership transfer"},
		{"overlapping transfer", `
module main

@noCopy
type Resource struct { Raw: int }

fn Take(->first: Resource, ->second: Resource) void {
    discard first
    discard second
}

fn Test() void {
    let source := Resource { Raw: 1 }
    Take(<-source, <-source)
}
`, "source", "overlapping storage"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := analyzeSourceRaw(t, tc.source)
			if len(errs) == 0 {
				t.Fatal("no diagnostic")
			}
			err := errs[0]
			if err.ID == "" || err.Help == "" {
				t.Fatalf("no ID or correction: %+v", err)
			}
			if !strings.Contains(err.Message, tc.place) || !strings.Contains(err.Message, tc.reason) {
				t.Fatalf("message lacks Place %q or reason %q: %q", tc.place, tc.reason, err.Message)
			}
			if err.PreviousLine == 0 && len(err.Related) == 0 {
				t.Fatalf("no earlier operation linked: %+v", err)
			}
		})
	}
}
