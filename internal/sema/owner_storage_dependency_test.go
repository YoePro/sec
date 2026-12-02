package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const ownerDependencyPrelude = `module main

type Node struct {
    value: int,
}

type Holder struct {
    owner: Owner[Node],
}

fn ResetIt(arena: ref mut Arena) void {
    arena.Reset()
}

`

// A live Owner or PreparedOwner keeps the storage of its ArenaDomain valid:
// an Owner inherits the domain of the reservation it was committed from, and
// Reset/Release (directly or through a helper that may Reset) are legal once
// the carrier was taken, abandoned or moved away, or when it belongs to a
// different Arena; a caller-owned Owner parameter is checked at the caller
// (OC-T13 positive).
//
// Rules:
//   - rules/memory/owner.md — §§4(1)–(4)
//   - rules/memory/arena.md — §133(2)
func TestOwnerStorageDependencies(t *testing.T) {
	valid := ownerDependencyPrelude + `fn AfterTake(arena: ref mut Arena, -> node: Node) Result[int, AllocationError] {
    let prepared := try arena.PrepareOwner[Node]()
    let owner := Owner[Node].Commit(<-prepared, <-node)
    let back := Owner[Node].Take(<-owner)
    arena.Reset()
    return Ok(back.value)
}

fn AfterAbandon(arena: ref mut Arena) Result[void, AllocationError] {
    let prepared := try arena.PrepareOwner[Node]()
    arena.AbandonPrepared(<-prepared)
    arena.Reset()
    return Ok()
}

fn OtherArena(a: ref mut Arena, b: ref mut Arena) Result[void, AllocationError] {
    let prepared := try a.PrepareOwner[Node]()
    b.Reset()
    discard prepared
    return Ok()
}

fn CallerOwned(arena: ref mut Arena, -> owner: Owner[Node]) void {
    arena.Reset()
    discard owner
}

fn main() int {
    return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		for _, err := range errors {
			if err.Severity == diagnostics.SeverityError {
				t.Fatalf("legal Arena operations rejected: %v", errors)
			}
		}
	}
}

// Reset or Release while a carrier from that domain is live is the existing
// live-dependency error, proven (Invalid) for a known domain and Unproven
// when the carrier's domain cannot be established (an Owner returned by a
// helper); a helper that may Reset is rejected at the caller (OC-T13 negative).
//
// Rules:
//   - rules/memory/owner.md — §§4(1)–(4)
//   - rules/memory/arena.md — §§36, 44, 133(2)
func TestOwnerStorageDependencyRejections(t *testing.T) {
	for name, check := range map[string]struct {
		body, id, want string
		state          diagnostics.ProofState
	}{
		"live reservation":      {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let prepared := try arena.PrepareOwner[Node]()\n    arena.Reset()\n    discard prepared\n    return Ok()\n}\n", diagnostics.ArenaResetLiveDependency, "while dependency prepared remains live", diagnostics.ProofInvalid},
		"live owner":            {"fn F(arena: ref mut Arena, -> node: Node) Result[void, AllocationError] {\n    let prepared := try arena.PrepareOwner[Node]()\n    let owner := Owner[Node].Commit(<-prepared, <-node)\n    arena.Reset()\n    discard owner\n    return Ok()\n}\n", diagnostics.ArenaResetLiveDependency, "while dependency owner remains live", diagnostics.ProofInvalid},
		"unproved helper owner": {"fn Make(arena: ref mut Arena, -> node: Node) Result[Owner[Node], AllocationError] {\n    let prepared := try arena.PrepareOwner[Node]()\n    return Ok(Owner[Node].Commit(<-prepared, <-node))\n}\n\nfn F(arena: ref mut Arena, -> node: Node) Result[void, AllocationError] {\n    let owner := try Make(arena, <-node)\n    arena.Reset()\n    discard owner\n    return Ok()\n}\n", diagnostics.ArenaResetLiveDependency, "while dependency owner remains live", diagnostics.ProofUnproven},
		"release":               {"fn F(buffer: ref mut byte[]) Result[void, AllocationError] {\n    let mut arena := Arena.FromBuffer(buffer)\n    let prepared := try arena.PrepareOwner[Node]()\n    arena.Release()\n    discard prepared\n    return Ok()\n}\n", diagnostics.ArenaReleaseLiveDependency, "cannot call Arena.Release on arena while dependency prepared remains live", diagnostics.ProofInvalid},
		"helper reset":          {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let prepared := try arena.PrepareOwner[Node]()\n    ResetIt(arena)\n    discard prepared\n    return Ok()\n}\n", diagnostics.ArenaResetLiveDependency, "which may Reset it, while dependency prepared remains live", diagnostics.ProofInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, ownerDependencyPrelude+check.body+"\nfn main() int {\n    return 0\n}\n")
			for _, err := range errors {
				if err.ID == check.id && strings.Contains(err.Message, check.want) {
					if err.ProofState != check.state {
						t.Fatalf("proof state = %s, want %s", err.ProofState, check.state)
					}
					return
				}
			}
			t.Fatalf("missing %s %q in %v", check.id, check.want, errors)
		})
	}
}
