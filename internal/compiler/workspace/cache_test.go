package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

// A warm query must reuse the compiler inventory, not merely return equivalent
// facts after reparsing. Retained backing storage is observable inside the owner
// package while the public API always returns detached slices.
func TestDeclarationIndexReusesUnchangedSource(t *testing.T) {
	path := filepath.Join("../../../testdata/lsp/workspace_symbols/declarations.sec")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	var index DeclarationIndex
	first := index.Summarize(path, source)
	cached := index.files[path]
	for i := 0; i < 3; i++ {
		got := index.Summarize(path, source)
		if &index.files[path].Entries[0] != &cached.Entries[0] || &index.files[path].Outline[0] != &cached.Outline[0] {
			t.Fatal("unchanged source inventory was rebuilt")
		}
		if &got.Entries[0] == &cached.Entries[0] || &first.Outline[0] == &cached.Outline[0] {
			t.Fatal("cached storage escaped")
		}
	}
}
