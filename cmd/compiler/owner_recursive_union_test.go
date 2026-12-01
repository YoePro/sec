package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"testing"
)

// TestOwnerRecursiveUnionCLI accepts canonical owning recursion and keeps
// source-declared inline Box recursion a source-mapped layout diagnostic.
// Rules: rules/declarations/unions.md — §18; rules/memory/layout.md — §25(6).
func TestOwnerRecursiveUnionCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sec")
	for _, test := range []struct {
		source string
		valid  bool
	}{
		{"type List[T] union { Node { value: T, next: Owner[List[T]], }, End }\ntype Concrete List[int]", true},
		{"type Node[T] struct { next: Option[PreparedOwner[Node[T]]], }\ntype Concrete Node[int]", true},
		{"type Link[T] PreparedOwner[T]\ntype Left[T] struct { next: Right[T], }\ntype Right[T] struct { next: Link[Left[T]], }\ntype Concrete Left[int]", true},
		{"type Node struct { next: Node, owned: Owner[int], }", false},
		{"type Node struct { next: Node[2], prepared: PreparedOwner[Node], }", false},
		{"type Box[T] struct { value: T, }\ntype List[T] union { Node(Box[List[T]]), End }", false},
	} {
		if err := os.WriteFile(path, []byte("module main\n"+test.source), 0600); err != nil {
			t.Fatal(err)
		}
		_, stderr, code := runCLIForDiagnostics(t, "check", path, "--diagnostic-format=json")
		if test.valid {
			if code != 0 {
				t.Fatal(code, stderr)
			}
			continue
		}
		if code != 3 {
			t.Fatal(code, stderr)
		}
		found := false
		for _, d := range decodeOccurrenceDocument(t, stderr).Occurrences {
			if d.ID != nil && (*d.ID == diagnostics.RecursiveUnionLayout || *d.ID == diagnostics.RecursiveStructLayout) && !d.Unregistered && d.Primary != nil && len(d.Help) > 0 {
				found = true
			}
		}
		if !found {
			t.Fatal(stderr)
		}
	}
}
