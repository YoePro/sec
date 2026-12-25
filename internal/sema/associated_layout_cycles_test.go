package sema

import (
	"strings"
	"testing"
)

// struct.md § 16 / impl.md "Associated declarations" / layout.md § 25:
// associated type declarations take part in the same by-value layout graph
// as module-level types. A cycle through an associated type (directly,
// between siblings named by their short names, or through a deeper owner)
// is S1055 with its full path; finite indirection and mixed struct/union
// containment keep their ordinary results, and a short name inside an impl
// resolves to the owner's associated type before a module-level type.
// Rules: rules/declarations/struct.md — §§ 16, 20; rules/memory/layout.md — § 25(1)–(6).
func TestAssociatedDeclarationsJoinLayoutCycles(t *testing.T) {
	errs := analyzeSourceRaw(t, `module main

type Tree struct {
    root: Tree.Node,
}

impl Tree {
    type Node struct {
        value: int,
        parent: Tree,
    }

    type Left struct {
        right: Right,
    }

    type Right struct {
        left: Left,
    }

    type Fine struct {
        next: Owner[Fine],
        other: Tree.Leafy,
        shadow: Plain,
    }

    type Leafy struct {
        value: int,
    }

    type Plain struct {
        value: int,
    }
}

type Outside struct {
    fine: Tree.Fine,
}

type Forest struct {
    deep: Forest.Branch,
}

impl Forest {
    type Branch struct {
        twig: Forest.Branch.Twig,
    }
}

impl Forest.Branch {
    type Twig struct {
        back: Forest,
    }
}

type Holder struct {
    choice: Holder.Choice,
}

impl Holder {
    type Choice union {
        Empty,
        Full(Holder),
    }
}
`)
	want := []string{
		"Tree.root -> Tree.Node.parent -> Tree",
		"Tree.Left.right -> Tree.Right.left -> Tree.Left",
		"Forest.deep -> Forest.Branch.twig -> Forest.Branch.Twig.back -> Forest",
		"Holder.choice -> Holder.Choice.Full -> Holder",
	}
	if len(errs) != len(want) {
		t.Fatalf("errors = %v", errs)
	}
	for _, path := range want {
		found := false
		for _, err := range errs {
			if strings.Contains(err.Message, path) && (err.ID == "S1055" || err.ID == "S1071") {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing cycle %q in %v", path, errs)
		}
	}
}
