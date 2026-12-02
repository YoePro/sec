package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const ownerEscapePrelude = `module main

type Node struct {
    value: int,
}

impl Node {
    init(value: int) {
        self.value = value
    }
}

type Holder struct {
    owner: Owner[Node],
}

`

// An Owner or PreparedOwner backed by a local owned Arena cannot outlive it:
// returning it (also inside Result or a struct) or storing it into a binding
// declared before the Arena is S1128 local-storage escape; an Owner from a
// caller-provided Arena, a Taken payload and a caller-owned Owner parameter
// may leave; an aggregate whose carrier fields share one proven domain has
// that domain, so Reset of it is a proven (Invalid) dependency (OC-T13 escape
// part).
//
// Rules:
//   - rules/memory/owner.md — §§2(3), 4(2), 6(3)
//   - rules/memory/arena.md — §§43–46, 133(2)
func TestOwnerEscapePastLocalArena(t *testing.T) {
	valid := ownerEscapePrelude + `fn FromParameterArena(arena: ref mut Arena) Result[Owner[Node], AllocationError] {
    let owner := try arena.NewOwner[Node](1)
    return Ok(<-owner)
}

fn Taken(buffer: ref mut byte[]) Result[Node, AllocationError] {
    let mut arena := Arena.FromBuffer(buffer)
    let owner := try arena.NewOwner[Node](1)
    return Ok(Owner[Node].Take(<-owner))
}

fn CallerOwned(buffer: ref mut byte[], -> owner: Owner[Node]) Owner[Node] {
    let mut arena := Arena.FromBuffer(buffer)
    discard arena
    return <-owner
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		for _, err := range errors {
			if err.Severity == diagnostics.SeverityError {
				t.Fatalf("legal Owner transfers rejected: %v", errors)
			}
		}
	}

	for name, check := range map[string]struct {
		body, id, want string
		state          diagnostics.ProofState
	}{
		"return in Result":  {"fn F(buffer: ref mut byte[]) Result[Owner[Node], AllocationError] {\n    let mut arena := Arena.FromBuffer(buffer)\n    let owner := try arena.NewOwner[Node](1)\n    return Ok(<-owner)\n}\n", diagnostics.EscapeLocalStorage, "the returned value cannot outlive the local Arena", diagnostics.ProofInvalid},
		"return holder":     {"fn F(buffer: ref mut byte[]) Result[Holder, AllocationError] {\n    let mut arena := Arena.FromBuffer(buffer)\n    let holder := Holder { owner: try arena.NewOwner[Node](1) }\n    return Ok(<-holder)\n}\n", diagnostics.EscapeLocalStorage, "the returned value cannot outlive the local Arena", diagnostics.ProofInvalid},
		"store outer":       {"fn F(buffer: ref mut byte[], -> spare: Owner[Node]) Result[void, AllocationError] {\n    let mut outer :<- spare\n    let mut arena := Arena.FromBuffer(buffer)\n    let owner := try arena.NewOwner[Node](1)\n    outer <- owner\n    discard outer\n    return Ok()\n}\n", diagnostics.EscapeLocalStorage, "the value stored into outer cannot outlive the local Arena", diagnostics.ProofInvalid},
		"holder dependency": {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let holder := Holder { owner: try arena.NewOwner[Node](1) }\n    arena.Reset()\n    discard holder\n    return Ok()\n}\n", diagnostics.ArenaResetLiveDependency, "while dependency holder remains live", diagnostics.ProofInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, ownerEscapePrelude+check.body+"\nfn main() int {\n    return 0\n}\n")
			for _, err := range errors {
				if err.ID == check.id && strings.Contains(err.Message, check.want) {
					if check.state != "" && err.ProofState != "" && err.ProofState != check.state {
						t.Fatalf("proof state = %s, want %s", err.ProofState, check.state)
					}
					return
				}
			}
			t.Fatalf("missing %s %q in %v", check.id, check.want, errors)
		})
	}
}
