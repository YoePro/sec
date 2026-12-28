package main

import (
	"strings"
	"testing"
)

// The editor resolves a type nested in a generic implementation through the
// instance that names it: hover shows it, references and rename reach every
// spelling.
// Rules: rules/declarations/generics.md — § 23A; rules/declarations/impl.md — § 10.
func TestNestedGenericTypeTooling(t *testing.T) {
	const source = `module main

type Box[T] struct { item: T }

impl Box[T] {
    type Mark struct { item: T }

    fn Marked() Mark { return Mark { item: self.item } }
}

fn Use(box: Box[int]) int {
    let mark: Box[int].Mark := box.Marked()
    return mark.item
}
`
	at := offsetPosition(source, strings.Index(source, "].Mark :=")+3)
	hover, ok := hoverForSource("", source, at)
	if !ok || !strings.Contains(hover.Contents.Value, "Box[int].Mark") {
		t.Errorf("hover = %+v, %v", hover, ok)
	}
	const uri = "file:///nested.sec"
	if found := referencesForSource(uri, source, at, true); len(found) != 4 {
		t.Errorf("references = %+v, want 4", found)
	}
	edit, err := renameForSource(uri, source, at, "Label", sourceOverlay{})
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if count := len(edit.Changes[uri]); count != 4 {
		t.Errorf("rename changes %d places, want 4: %+v", count, edit)
	}
}
