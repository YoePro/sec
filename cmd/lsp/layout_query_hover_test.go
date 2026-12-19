package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// P24 § 45: hover on a static `T.SizeOf` presents the canonical layout
// answer of the shared Sema fact (the value Semantic IR folds), labelled
// with plan and stability, and string's descriptor size is kept apart from
// its value payload size.
func TestLayoutQueryHover(t *testing.T) {
	text := "module main\n\ntype Pair struct {\n    a: uint8,\n    b: int64,\n}\n\nfn main() int {\n    let s: uint := Pair.SizeOf\n    let d: uint := string.SizeOf\n    if s + d == 0 {\n        return 1\n    }\n    return 0\n}\n"
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, step := range []struct{ anchor, want string }{
		{"Pair.SizeOf", "Layout query `Pair.SizeOf` = 16 bytes (alignment 8, stride 16; fields a@0, b@8) on linux-amd64, native-unstable"},
		{"string.SizeOf", "descriptor size, a value's SizeOf is its UTF-8 byte count"},
	} {
		at := strings.Index(text, step.anchor) + strings.Index(step.anchor, "SizeOf") + 1
		hover, ok := hoverForSource(uri, text, offsetPosition(text, at))
		if !ok || !strings.Contains(hover.Contents.Value, step.want) {
			t.Fatalf("hover on %s = %q (found %v), want %q", step.anchor, hover.Contents.Value, ok, step.want)
		}
	}
}
