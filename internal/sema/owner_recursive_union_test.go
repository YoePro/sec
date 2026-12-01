package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestOwnerRecursiveUnion checks the finite owning boundary independently of
// target representation and runtime construction. Optionality is explicit.
// Rules: rules/declarations/unions.md — §18 Amendment Owner;
// rules/memory/layout.md — §25(6); rules/memory/owner.md — §§3,7.
func TestOwnerRecursiveUnion(t *testing.T) {
	for _, source := range []string{
		`type List[T] union { Node { value: T, next: Owner[List[T]], }, End }
		 type Concrete List[int]`,
		`type Node[T] struct { value: T, next: Option[Owner[Node[T]]], }
		 type List[T] union { Node(Owner[Node[T]]), End }
		 type Concrete List[int]`,
		`type Link[T] Owner[T]
		 type List[T] union { Node { next: Link[List[T]], }, End }
		 type Concrete List[int]`,
		`type List union { Node(Owner[List]), End }`,
	} {
		a, errors := analyzeSourceWithAnalyzer(t, "module main\n"+source)
		if len(errors) != 0 {
			t.Fatalf("%s: %v", source, errors)
		}
		if typ := a.Types()["List"]; !MoveOnly(typ) {
			t.Fatalf("owning recursive union must be MoveOnly: %s", source)
		}
		if concrete, ok := a.Types()["Concrete"]; ok {
			if !MoveOnly(concrete) || typeMentionsGenericParameter(concrete) {
				t.Fatalf("concrete owning union lost substitution or ownership: %+v", concrete)
			}
		}
	}
}

// TestOwnerRecursiveUnionRejectsInlineStorage keeps ordinary named wrappers
// and generic structs by-value: naming one Box cannot confer indirection.
// Rules: rules/declarations/unions.md — §18; rules/memory/layout.md — §25(1)-(6).
func TestOwnerRecursiveUnionRejectsInlineStorage(t *testing.T) {
	for _, source := range []string{
		`type List[T] union { Node { next: List[T], }, End }`,
		`type Box[T] struct { value: T, }
		 type List[T] union { Node { next: Box[List[T]], }, End }`,
		`type OwnerLike[T] struct { value: T, }
		 type List[T] union { Node(OwnerLike[List[T]]), End }`,
	} {
		errors := analyzeSourceRaw(t, "module main\n"+source)
		found := false
		for _, e := range errors {
			if (e.ID == diagnostics.RecursiveUnionLayout || e.ID == diagnostics.RecursiveStructLayout) && strings.Contains(e.Message, "infinite size") && e.Help != "" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing recursive layout diagnostic for %s: %v", source, errors)
		}
	}
}
