package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A nested write through an implicit impl member (`_single.Value`,
// `_entries[i].Value`) makes the method a mutating receiver exactly like the
// `self.`-qualified write does; the requirement is then enforced at call
// sites.
// Rules: rules/memory/ownership.md — § 8 "Field mutability and receiver authority";
// rules/declarations/impl.md — § 8; rules/foundations/names_scopes_visibility.md — § 17.
func TestImplicitMemberNestedWriteInfersMutatingReceiver(t *testing.T) {
	source := `
module main

type Entry struct {
	Value: int,
}

type Env struct {
	_entries: list[Entry],
	_single: Entry,
}

impl Env {
	fn SetIndexed(index: uint, value: int) void {
		_entries[index].Value = value
	}

	fn SetField(value: int) void {
		_single.Value = value
	}

	fn SetInArm(found: Option[uint], value: int) void {
		match found {
			Some(index) => {
				_entries[index].Value = value
			}
			None => {
			}
		}
	}
}

fn Update(env: ref mut Env) void {
	env.SetField(1)
	env.SetIndexed(0, 2)
}
`
	if errors := analyzeSourceRaw(t, source); len(errors) != 0 {
		t.Fatalf("implicit member writes rejected: %+v", errors)
	}

	readOnly := source + `
fn Read(env: ref Env) void {
	env.SetField(1)
}
`
	if errors := analyzeSourceRaw(t, readOnly); len(errors) == 0 {
		t.Fatal("a mutating method was callable through a shared reference")
	}
}

// Assignments to immutable places and variables report registered IDs with
// guidance.
// Rules: rules/memory/ownership.md — § 8; rules/tooling/diagnostics.md — § 12.
func TestImmutableAssignmentDiagnosticsHaveRegisteredIDs(t *testing.T) {
	source := `
module main

type Header struct {
	Version: int,
}

fn Place(header: ref Header) void {
	header.Version = 2
}

fn Variable() int {
	let count := 1
	count = 2
	return count
}
`
	found := map[string]Error{}
	for _, err := range analyzeSourceRaw(t, source) {
		found[err.ID] = err
	}
	place, ok := found[diagnostics.ImmutablePlaceAssignment]
	if !ok || !strings.HasPrefix(place.Message, "cannot assign to immutable place header") || !strings.Contains(place.Help, "ref mut") {
		t.Errorf("immutable place: %+v (all %+v)", place, found)
	}
	variable, ok := found[diagnostics.ImmutableVariableAssignment]
	if !ok || variable.Message != "cannot assign to immutable variable count" || !strings.Contains(variable.Help, "let mut") {
		t.Errorf("immutable variable: %+v (all %+v)", variable, found)
	}
	for _, id := range []string{diagnostics.ImmutablePlaceAssignment, diagnostics.ImmutableVariableAssignment} {
		if definition, ok := diagnostics.Lookup(id); !ok || definition.Family != "variables" || !definition.Mandatory {
			t.Errorf("%s not registered: %+v", id, definition)
		}
	}
}
