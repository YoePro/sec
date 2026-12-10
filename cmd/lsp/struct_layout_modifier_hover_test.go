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
