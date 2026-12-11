package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// struct.md § 15A, grammar.md § 19(1): hover on a layout modifier name shows
// the value Sema validated and what the modifier constrains.
func TestStructLayoutModifierHover(t *testing.T) {
	text := "module main\n\ntype Message struct pack(1) {\n    kind: byte,\n    value: uint32 minAlign(2 * 2),\n    checksum: uint16 byteOffset(16),\n}\n\nfn main() int {\n    return 0\n}\n"
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, step := range []struct{ anchor, want string }{
		{"pack(", "`pack(1)` on struct Message"},
		{"minAlign(", "`minAlign(4)` on field Message.value"},
		{"byteOffset(", "places the field exactly 16 byte(s)"},
	} {
		hover, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, step.anchor)+1))
		if !ok || !strings.Contains(hover.Contents.Value, step.want) {
			t.Fatalf("hover on %s = %q (found %v), want %q", step.anchor, hover.Contents.Value, ok, step.want)
		}
	}
}

// compile_time_evaluation.md § 4(6): hover on a generic-dependent modifier
// lists the value evaluated for each concrete specialization.
func TestGenericDependentLayoutModifierHover(t *testing.T) {
	text := "module main\n\ntype Box[T] struct minAlign(T.SizeOf * 2) {\n    v: T,\n}\n\nfn main() void {\n    let b: Box[int32] := Box[int32]{v: 1}\n    discard b\n}\n"
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	hover, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, "minAlign(")+1))
	if !ok {
		t.Fatal("no hover on a generic-dependent modifier")
	}
	for _, want := range []string{"`minAlign(T.SizeOf * 2)` on struct Box", "evaluated for each concrete specialization", "- `Box[int32]: "} {
		if !strings.Contains(hover.Contents.Value, want) {
			t.Fatalf("hover = %q, want %q", hover.Contents.Value, want)
		}
	}
}
