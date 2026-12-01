package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// TestOwnerLayoutBoundary checks both opaque carriers throughout the canonical
// by-value dependency graph, including generic forwarding and mutual recursion.
// Rules: rules/memory/layout.md §25(1)-(6); rules/memory/owner.md §§2(2),7(1).
func TestOwnerLayoutBoundary(t *testing.T) {
	for _, carrier := range []string{"Owner", "PreparedOwner"} {
		for name, body := range map[string]string{
			"direct": `type Node struct { next: CARRIER[Node], }`,
			"optional": `type Node[T] struct { value: T, next: Option[CARRIER[Node[T]]], }
    type Concrete Node[int]`,
			"array":         `type Node struct { next: CARRIER[Node][2], }`,
			"payload-array": `type Node struct { next: CARRIER[Node[2]], }`,
			"alias-forwarding": `type Link[T] CARRIER[T]
    type Forward[T] Link[T]
    type Box[T] struct { value: T, }
    type Node[T] struct { next: Box[Forward[Node[T]]], }
    type Concrete Node[int]`,
			"mutual": `type Left[T] struct { next: Right[T], }
    type Right[T] struct { next: CARRIER[Left[T]], }
    type Concrete Left[int]`,
			"union": `type Node[T] union { Next(CARRIER[Node[T]]), End }
    type Concrete Node[int]`,
		} {
			t.Run(carrier+"/"+name, func(t *testing.T) {
				source := "module main\n" + strings.ReplaceAll(body, "CARRIER", carrier)
				a, errors := analyzeSourceWithAnalyzer(t, source)
				if len(errors) != 0 {
					t.Fatalf("%s: %v", source, errors)
				}
				if concrete, ok := a.Types()["Concrete"]; ok && typeMentionsGenericParameter(concrete) {
					t.Fatalf("concrete layout retains a symbolic argument: %+v", concrete)
				}
			})
		}
	}
}

// TestOwnerLayoutBoundaryDoesNotHideInlineCycles ensures only paths crossing
// an actual opaque carrier stop: unrelated fields and user wrappers stay inline.
// Rules: rules/memory/layout.md §25(1)-(6); rules/memory/owner.md §3(5).
func TestOwnerLayoutBoundaryDoesNotHideInlineCycles(t *testing.T) {
	for _, body := range []string{
		`type Node struct { next: Node, owned: Owner[int], }`,
		`type Node struct { next: Node[2], prepared: PreparedOwner[Node], }`,
		`type Box[T] struct { value: T, }
   type Node[T] struct { next: Box[Node[T]], owned: Owner[T], }`,
		`type Left struct { next: Right, }
   type Right struct { next: Left, owned: Owner[Left], }`,
		`type Node struct { next: Owner[Bad], }
   type Bad struct { next: Bad, }`,
	} {
		errors := analyzeSourceRaw(t, "module main\n"+body)
		found := false
		for _, e := range errors {
			if e.ID == diagnostics.RecursiveStructLayout && e.Help != "" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing registered inline-cycle diagnostic: %s: %v", body, errors)
		}
	}
}

// TestOwnerLayoutBoundaryRequirement keeps finite source layout separate from
// a physical descriptor: neither carrier may expand T or fabricate zero size.
// Rules: rules/memory/layout.md §§5,25(6); rules/memory/owner.md §2(2).
func TestOwnerLayoutBoundaryRequirement(t *testing.T) {
	for _, carrier := range []string{"Owner", "PreparedOwner"} {
		a, errors := analyzeSourceWithAnalyzer(t, "module main\ntype Node struct { next: "+carrier+"[Node], }\ntype Handle "+carrier+"[Node]")
		if len(errors) != 0 {
			t.Fatal(errors)
		}
		typ := a.Types()["Handle"]
		requirement := LayoutRequirementOf(typ)
		if requirement.Kind != layout.LayoutDescriptor || requirement.Carrier != nil || len(requirement.Fields) != 0 || requirement.Element != nil {
			t.Fatalf("carrier expanded the recursive payload: %+v", requirement)
		}
		if requirement.TypeIdentity != canonicalTypeIdentity(typ) {
			t.Fatal("lost nominal identity")
		}
	}
}
