package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const ownerAbandonPrelude = `module main

type Node struct {
    value: int,
}

`

// Arena.AbandonPrepared(<-token) is valid when the token's reservation is
// proven to come from the receiver's own ArenaDomain: a direct preparation,
// a token moved between immutable bindings, a try whose handler leaves the
// function, and a moved Arena controller (which keeps its domain). The call
// consumes the token and records the common domain (SEC-0.1.1-T18 positive).
//
// Rules:
//   - rules/memory/owner.md — §§6(7), 6(9), 9.2
func TestArenaAbandonPrepared(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, ownerAbandonPrelude+`fn Same(arena: ref mut Arena) Result[void, AllocationError] {
    let unused := try arena.PrepareOwner[Node]()
    arena.AbandonPrepared(<-unused)
    return Ok()
}

fn Moved(arena: ref mut Arena) Result[void, AllocationError] {
    let first := try arena.PrepareOwner[Node]()
    let second :<- first
    arena.AbandonPrepared[Node](<-second)
    return Ok()
}

fn Handled(arena: ref mut Arena) Result[void, AllocationError] {
    let unused := try arena.PrepareOwner[Node]() {
        Err(error) => {
            return Err(error)
        }
    }
    arena.AbandonPrepared(<-unused)
    return Ok()
}

fn MovedArena(buffer: ref mut byte[]) Result[void, AllocationError] {
    let mut arena := Arena.FromBuffer(buffer)
    let unused := try arena.PrepareOwner[Node]()
    let mut moved :<- arena
    moved.AbandonPrepared(<-unused)
    return Ok()
}

fn main() int {
    return 0
}
`)
	if len(errors) != 0 {
		t.Fatalf("proven same-domain abandonment rejected: %v", errors)
	}
	abandoned := 0
	for _, production := range analyzer.resolvedOwnerProductions {
		if production.Kind == OwnerProductionAbandon {
			abandoned++
			if production.Domain == "" || typeDisplayName(production.Carrier) != "PreparedOwner[Node]" {
				t.Errorf("abandon fact = %+v", production)
			}
		}
	}
	if abandoned != 4 {
		t.Fatalf("abandon facts = %d", abandoned)
	}
}

// A different domain and every unproved relation are S1278 compile errors:
// independent Arena parameters, a helper's token parameter, a mutable
// binding, a match join and a try handler that may substitute a recovery
// value; ordinary rules still require <-, mutable receiver authority and a
// single consumption (SEC-0.1.1-T18 negative).
//
// Rules:
//   - rules/memory/owner.md — §§6(7), 6(9)
func TestArenaAbandonPreparedRejections(t *testing.T) {
	for name, check := range map[string]struct{ body, id, want string }{
		"different domain":   {"fn F(a: ref mut Arena, b: ref mut Arena) Result[void, AllocationError] {\n    let unused := try a.PrepareOwner[Node]()\n    b.AbandonPrepared(<-unused)\n    return Ok()\n}\n", diagnostics.PreparedOwnerDomainUnproved, "unused was prepared by a different ArenaDomain than b"},
		"helper parameter":   {"fn F(arena: ref mut Arena, -> token: PreparedOwner[Node]) void {\n    arena.AbandonPrepared(<-token)\n}\n", diagnostics.PreparedOwnerDomainUnproved, "cannot prove that token belongs to the ArenaDomain of arena"},
		"mutable binding":    {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let mut unused := try arena.PrepareOwner[Node]()\n    arena.AbandonPrepared(<-unused)\n    return Ok()\n}\n", diagnostics.PreparedOwnerDomainUnproved, "cannot prove that unused belongs"},
		"match join":         {"type Side enum {\n    Left,\n    Right,\n}\n\nfn F(a: ref mut Arena, b: ref mut Arena, side: Side) Result[void, AllocationError] {\n    let unused := match side {\n        Side.Left => try a.PrepareOwner[Node]()\n        Side.Right => try b.PrepareOwner[Node]()\n    }\n    a.AbandonPrepared(<-unused)\n    return Ok()\n}\n", diagnostics.PreparedOwnerDomainUnproved, "cannot prove that unused belongs"},
		"recovery handler":   {"fn F(a: ref mut Arena, -> spare: PreparedOwner[Node]) void {\n    let unused := try a.PrepareOwner[Node]() {\n        Err(error) => {\n            discard error\n            <-spare\n        }\n    }\n    a.AbandonPrepared(<-unused)\n}\n", diagnostics.PreparedOwnerDomainUnproved, "cannot prove that unused belongs"},
		"missing move":       {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let unused := try arena.PrepareOwner[Node]()\n    arena.AbandonPrepared(unused)\n    return Ok()\n}\n", "", "must use explicit <- ownership transfer"},
		"shared receiver":    {"fn F(arena: ref Arena, -> token: PreparedOwner[Node]) void {\n    arena.AbandonPrepared(<-token)\n}\n", "", "Arena.AbandonPrepared requires mutable arena arena"},
		"abandoned twice":    {"fn F(arena: ref mut Arena) Result[void, AllocationError] {\n    let unused := try arena.PrepareOwner[Node]()\n    arena.AbandonPrepared(<-unused)\n    arena.AbandonPrepared(<-unused)\n    return Ok()\n}\n", "", "use of moved value unused"},
		"owner not prepared": {"fn F(arena: ref mut Arena, -> owner: Owner[Node]) void {\n    arena.AbandonPrepared(<-owner)\n}\n", "", "Arena.AbandonPrepared requires a PreparedOwner, got Owner[Node]"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, ownerAbandonPrelude+check.body+"\nfn main() int {\n    return 0\n}\n")
			for _, err := range errors {
				if (check.id == "" || err.ID == check.id) && strings.Contains(err.Error(), check.want) {
					return
				}
			}
			t.Fatalf("missing %s %q in %v", check.id, check.want, errors)
		})
	}
}
