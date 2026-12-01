package main

import (
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestOwnerRecursiveUnionLSP shares the compiler's finite owning boundary
// for unsaved declarations and offers owning-indirection help on inline cycles.
// Rules: rules/declarations/unions.md — §18; rules/memory/layout.md — §25(6);
// rules/tooling/lsp.md — Diagnostics.
func TestOwnerRecursiveUnionLSP(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	valid := "module main\ntype List[T] union { Node { value: T, next: Owner[List[T]], }, End }\ntype Concrete List[int]\n"
	for _, source := range []string{
		valid,
		"module main\ntype Node[T] struct { next: Option[PreparedOwner[Node[T]]], }\ntype Concrete Node[int]\n",
		"module main\ntype Link[T] PreparedOwner[T]\ntype Left[T] struct { next: Right[T], }\ntype Right[T] struct { next: Link[Left[T]], }\ntype Concrete Left[int]\n",
	} {
		for _, d := range analyze(uri, source) {
			if d.Severity == 1 {
				t.Fatal(d)
			}
		}
	}
	invalid := "module main\ntype Box[T] struct { value: T, }\ntype List[T] union { Node(Box[List[T]]), End }\n"
	for _, source := range []string{
		invalid,
		"module main\ntype Node struct { next: Node, owned: Owner[int], }\n",
		"module main\ntype Node struct { next: Node[2], prepared: PreparedOwner[Node], }\n",
	} {
		found := false
		for _, d := range analyze(uri, source) {
			if (d.Code == diagnostics.RecursiveStructLayout || d.Code == diagnostics.RecursiveUnionLayout) && strings.Contains(d.Message, "infinite size") {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing recursive layout diagnostic: %s", source)
		}
	}
}
