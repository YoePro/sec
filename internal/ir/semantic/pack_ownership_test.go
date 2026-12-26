package semantic

import (
	"strings"
	"testing"
)

const ownedPackSource = `module main
type H struct { id: int }
impl H { free { } }
fn Take[...T](values: ...T) uint { return values.Len }
fn Move[...T](values: ...T) uint { return Take(<-values...) }
fn Each[...T](values: ...T) uint { let mut n: uint := 0
for ref v in values { let own := H { id: 1 }
discard v
n += 1 }
return n }
fn main() int { discard Move(H { id: 1 }, 2, H { id: 3 })
discard Each(H { id: 1 }, H { id: 2 })
return 0 }
`

func ownedPackModule(t *testing.T) *Module {
	t.Helper()
	module, err := analyzedModule(t, ownedPackSource, 19)
	if err != nil {
		t.Fatal(err)
	}
	return module
}

func cleanupActions(fn *Function, kind OpKind) []uint32 {
	var actions []uint32
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == kind {
				actions = append(actions, op.Cleanup.Action)
			}
		}
	}
	return actions
}

// Each owned position that needs destruction is registered once; a consuming
// forward moves exactly those and ends their registrations when it commits;
// a loop body copied per position registers its own locals per copy.
// Rules: rules/declarations/functions.md — § 38A(5)(7), (6), (7)(3);
// rules/compiler/monomorphization.md — §§ 11.2, 11.4.
func TestOwnedTypePackCleanup(t *testing.T) {
	module := ownedPackModule(t)
	seen := 0
	for _, fn := range module.Functions {
		if fn.TypePack == nil {
			continue
		}
		seen++
		tracked, cancelled := cleanupActions(fn, OpCleanupTrackOwned), cleanupActions(fn, OpCleanupCancel)
		unique := map[uint32]bool{}
		for _, action := range tracked {
			unique[action] = true
		}
		wantTracked, wantCancelled := 2, 0
		switch {
		case strings.Contains(string(fn.ID), "::Move["):
			wantCancelled = 2
		case strings.Contains(string(fn.ID), "::Each["):
			wantTracked = 4
		}
		if len(tracked) != wantTracked || len(unique) != wantTracked || len(cancelled) != wantCancelled {
			t.Errorf("%s: tracked %v, cancelled %v", fn.ID, tracked, cancelled)
		}
	}
	if seen != 3 {
		t.Fatalf("%d pack specializations", seen)
	}
}

// A consuming forward must take the positions it names from this pack.
// Rules: rules/compiler/semantic_ir.md — § 27A(2), (7).
func TestOwnedTypePackForwardVerified(t *testing.T) {
	module := ownedPackModule(t)
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for index := range block.Operations {
				op := &block.Operations[index]
				if op.PackForward == nil || !op.PackForward.Consuming {
					continue
				}
				op.PackForward.Positions[0], op.PackForward.Positions[2] = op.PackForward.Positions[2], op.PackForward.Positions[0]
				if err := Verify(module); err == nil || !strings.Contains(err.Error(), "which it does not own") {
					t.Fatal(err)
				}
				return
			}
		}
	}
	t.Fatal("no consuming forward")
}
