package main

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// MD-137 tooling: hover on a set literal's first token shows its resolved set
// type and construction contract (empty, ordinary or protected, element count,
// dynamic or bounded capacity); a binding initialized from a literal shows the
// resolved set type and completes set members; set literal diagnostics reach
// the editor with their registered identities (MD137 T07, T30, T35).
//
// Rules:
//   - rules/collections/collections.md — §15.1A
//   - rules/tooling/lsp.md — "Hover", "Completion"
func TestSetLiteralTooling(t *testing.T) {
	text := `module main

fn F() Result[void, CollectionError] {
    let s := { 1, 2 }
    let b: set[byte] := try set[byte, 4] { 3 }
    let e := set[int] {}
    discard s
    discard b
    discard e
    return Ok()
}

fn main() int {
    return 0
}
`
	for _, check := range []struct {
		line, character int
		want            []string
	}{
		{3, 13, []string{"set literal: set[int]", "ordinary; construction failure panics with CollectionConstructionFailure", "Elements: 2", "Capacity: dynamic"}},
		{4, 28, []string{"set literal: set[byte, 4]", "protected by try; construction failure is CollectionError", "bounded to 4 distinct members"}},
		{5, 13, []string{"set literal: set[int]", "empty set; no elements, no allocation"}},
		{3, 8, []string{"s: set[int]"}},
	} {
		result, ok := hoverForSource("file:///set_literal.sec", text, position{Line: check.line, Character: check.character})
		if !ok {
			t.Fatalf("no hover at %d:%d", check.line, check.character)
		}
		for _, want := range check.want {
			if !strings.Contains(result.Contents.Value, want) {
				t.Errorf("hover at %d:%d is missing %q:\n%s", check.line, check.character, want, result.Contents.Value)
			}
		}
	}

	completionText := "module main\n\nfn F() void {\n    let s := { 1, 2 }\n    discard s.\n}\n"
	offset := strings.Index(completionText, "s.\n") + 2
	labels := completionLabels(completeSource("file:///set_completion.sec", completionText, offset))
	for _, want := range []string{"Contains", "Add"} {
		if !strings.Contains(","+labels+",", ","+want+",") {
			t.Errorf("set member completion is missing %s: %s", want, labels)
		}
	}

	for source, id := range map[string]string{
		"module main\n\nfn F() void {\n    let s := {}\n    discard s\n}\n":           diagnostics.SetLiteralElementTypeUnknown,
		"module main\n\nfn F() void {\n    let s := { 1, \"a\" }\n    discard s\n}\n": diagnostics.SetLiteralElementTypeMismatch,
		"module main\n\nfn F() void {\n    let s := { 1 2 }\n    discard s\n}\n":      diagnostics.ParserSetLiteralSeparator,
	} {
		found := false
		for _, reported := range analyze("file:///set_diagnostics.sec", source) {
			found = found || reported.Code == id
		}
		if !found {
			t.Errorf("%q: diagnostic %s did not reach the editor", source, id)
		}
	}
}

// TestLanguageVersionAttribution names Sec 0.1.1 for the set literal and for
// try on a literal that cannot fail, and for no older literal or try form.
// Rules: rules/foundations/grammar.md — §3(2); rules/errors/errorhandling.md — §9
// Amendment MD-137 (MD137 T65).
func TestLanguageVersionAttribution(t *testing.T) {
	text := `module main

fn F() Result[void, CollectionError] {
    let s := { 1, 2 }
    let e := set[int] {}
    let a := try [1, 2]
    let l := try list[int] {}
    let b := [1, 2]
    let c: set[byte] := try { 3 }
    discard s
    discard e
    discard a
    discard l
    discard b
    discard c
    return Ok()
}
`
	for _, check := range []struct {
		name            string
		line, character int
		attributed      bool
	}{
		{"set literal", 3, 13, true},
		{"empty set literal", 4, 13, true},
		{"try on an array literal", 5, 13, true},
		{"try on an empty list literal", 6, 13, true},
		{"array literal binding", 7, 8, false},
		{"try on a fallible set literal", 8, 24, false},
	} {
		result, ok := hoverForSource("file:///version.sec", text, position{Line: check.line, Character: check.character})
		if !ok {
			t.Errorf("%s: no hover", check.name)
			continue
		}
		if got := strings.Contains(result.Contents.Value, "since Sec 0.1.1"); got != check.attributed {
			t.Errorf("%s: attributed %v, want %v:\n%s", check.name, got, check.attributed, result.Contents.Value)
		}
	}
	for _, id := range []string{diagnostics.SetLiteralElementTypeUnknown, diagnostics.SetLiteralElementTypeMismatch, diagnostics.ParserSetLiteralSeparator} {
		if explanation, ok := diagnostics.Explain(id); !ok || explanation.Since != "Sec 0.1.1" {
			t.Errorf("%s is attributed to %q", id, explanation.Since)
		}
	}
}
