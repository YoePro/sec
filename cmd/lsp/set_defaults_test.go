package main

import (
	"path/filepath"
	"testing"
)

// MD137 T09-T12: an unsaved LSP document shares compiler defaultability for
// dynamic/bounded sets, including omitted aggregate fields and nondefaultable T.
// Rules: rules/types/default_values.md — §§20,31A; rules/tooling/lsp.md — Diagnostics.
func TestAnalyzeEmptySetDefaults(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	text := `module main
 type Holder struct { items: set[fn() void, 3], }
 @noAlloc
 @noPanic
 @noBlock
 fn Defaults() void {
   let mut dynamic: set[fn() void]
   discard dynamic
   let mut bounded: set[fn() void, 3]
   discard bounded
   let mut holder: Holder
   discard holder
   let omitted := Holder {}
   discard omitted
   let explicit := set[int] {}
   discard explicit
   let contextual: set[int] := {}
   discard contextual
 }
 `
	items := analyze(uri, text, sourceOverlay{Sources: map[string]string{pathFromURI(uri): text}})
	if len(items) != 0 {
		t.Fatalf("LSP diagnostics = %+v", items)
	}
}
