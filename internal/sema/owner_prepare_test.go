package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
)

const ownerPreparePrelude = `module main

type Node struct {
    value: int,
}

impl Node {
    free {
    }
}

`

// Arena.PrepareOwner[T]() reserves storage for one T without consuming any
// value: a failed preparation leaves the source owned (its handler may still
// use it), a successful one yields PreparedOwner[T] that Commit consumes, the
// token holds no persistent controller loan (the Arena stays usable), and the
// producer fact records the receiver's ArenaDomain (OC-T08, OC-T09).
//
// Rules:
//   - rules/memory/owner.md — §§4(5)–(6), 5(3)–(4), 9.2
func TestArenaPrepareOwner(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, ownerPreparePrelude+`fn Build(arena: ref mut Arena, -> node: Node) Result[Owner[Node], AllocationError] {
    let prepared := try arena.PrepareOwner[Node]() {
        Err(error) => {
            let kept := node.value
            discard kept
            return Err(error)
        }
    }
    let more := try arena.New[int]()
    discard more
    return Ok(Owner[Node].Commit(<-prepared, <-node))
}

fn Owned(buffer: ref mut byte[], -> node: Node) Result[int, AllocationError] {
    let mut arena := Arena.FromBuffer(buffer)
    let prepared := try arena.PrepareOwner[Node]()
    let owner := Owner[Node].Commit(<-prepared, <-node)
    let back := Owner[Node].Take(<-owner)
    return Ok(back.value)
}

fn main() int {
    return 0
}
`)
	if len(errors) != 0 {
		t.Fatalf("valid PrepareOwner rejected: %v", errors)
	}
	productions := 0
	for call, production := range analyzer.resolvedOwnerProductions {
		productions++
		fact, ok := analyzer.ResolvedOwnerProductionOf(call)
		if !ok || fact.Kind != OwnerProductionPrepare || typeDisplayName(fact.Carrier) != "PreparedOwner[Node]" || typeDisplayName(fact.Payload) != "Node" || fact.Domain == "" || production.Domain != fact.Domain {
			t.Errorf("production %s = %+v", call.String(), fact)
		}
	}
	if productions != 2 {
		t.Fatalf("PrepareOwner productions = %d", productions)
	}
	if _, ok := analyzer.ResolvedOwnerProductionOf(&ast.CallExpression{}); ok {
		t.Fatal("unrelated call has a production fact")
	}
}

// PrepareOwner needs exclusive mutable receiver authority, exactly one type
// argument and no value argument, a sized payload that is not an immediate
// reference, and it allocates, so @noAlloc rejects it.
//
// Rules:
//   - rules/memory/owner.md — §§3(4)–(5), 5(4), 9.2
func TestArenaPrepareOwnerRejections(t *testing.T) {
	for name, check := range map[string]struct{ body, want string }{
		"shared receiver":   {"fn F(arena: ref Arena) Result[void, AllocationError] {\n    let p := try arena.PrepareOwner[Node]()\n    discard p\n    return Ok()\n}\n", "Arena.PrepareOwner requires mutable arena arena"},
		"value argument":    {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let p := try arena.PrepareOwner[Node](1)\n    discard p\n    return Ok()\n}\n", "Arena.PrepareOwner expects 0 arguments, got 1"},
		"reference payload": {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let p := try arena.PrepareOwner[ref int]()\n    discard p\n    return Ok()\n}\n", "PreparedOwner cannot own the immediate safe-reference type ref int"},
		"allocates":         {"@noAlloc\nfn F(arena: ref mut Arena) void {\n    let p := arena.PrepareOwner[Node]()\n    discard p\n}\n", "does not satisfy @noAlloc"},
	} {
		t.Run(name, func(t *testing.T) {
			joined := ""
			for _, err := range analyzeSourceRaw(t, ownerPreparePrelude+check.body+"\nfn main() int {\n    return 0\n}\n") {
				joined += err.Error() + "\n"
			}
			if !strings.Contains(joined, check.want) {
				t.Fatalf("missing %q in:\n%s", check.want, joined)
			}
		})
	}
}
