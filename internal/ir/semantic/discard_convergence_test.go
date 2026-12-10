package semantic

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/sema"
)

// TestDiscardConvergenceConsumesResolvedPolicy checks path-specific destruction
// and cancellation from Sema through IR, including absence, conditionally owned
// SSA/Places, field cleanup and fresh registrations after reinitialization.
// Rules: rules/control-flow/discard.md §§5–6,26,32; destruction.md §§11–13.
func TestDiscardConvergenceConsumesResolvedPolicy(t *testing.T) {
	program, analyzer := sliceBoundaryInput(t, "control_flow/discard_convergence/valid.sec")
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 17})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	// These are independent source expectations, not counts obtained from the
	// builder: every listed function has exactly one converging conditional end.
	for _, name := range []string{"Stored", "Immutable", "Field", "Incarnations", "LoopBreak", "BlockReturn"} {
		fn := functionNamed(t, module, name)
		conditional := 0
		for _, block := range fn.Blocks {
			for i, op := range block.Operations {
				if op.Ownership == nil || !op.Ownership.IfOwned || (op.Kind != OpOwnDiscard && op.Kind != OpOwnDestroyPlace) {
					continue
				}
				conditional++
				if name != "Field" {
					if i+1 >= len(block.Operations) || block.Operations[i+1].Kind != OpCleanupCancel || !block.Operations[i+1].Cleanup.IfActive {
						t.Fatalf("%s: conditional ownership end lacks conditional cancellation", name)
					}
				} else if i+1 < len(block.Operations) && block.Operations[i+1].Kind == OpCleanupCancel {
					t.Fatal("discarding one field cancelled its whole owner")
				}
			}
		}
		if conditional != 1 {
			t.Fatalf("%s: conditional ownership ends=%d, want 1", name, conditional)
		}
	}
	for _, name := range []string{"Repeated", "ForRepeated"} {
		conditional := 0
		for _, block := range functionNamed(t, module, name).Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpOwnDestroyPlace && op.Ownership.IfOwned {
					conditional++
				}
			}
		}
		if conditional != 2 {
			t.Fatalf("%s lost first-iteration or zero-iteration destruction: %d conditional ends", name, conditional)
		}
	}
	stored := functionNamed(t, module, "Stored")
	if countOperations(stored, OpOwnInitializePlace) != 2 || countOperations(stored, OpOwnReplacePlace) != 0 {
		t.Fatalf("post-discard reinitialization: initialize=%d replace=%d", countOperations(stored, OpOwnInitializePlace), countOperations(stored, OpOwnReplacePlace))
	}
	actions := map[uint32]bool{}
	for _, block := range stored.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpCleanupTrackOwned {
				actions[op.Cleanup.Action] = true
			}
		}
	}
	if len(actions) != 2 {
		t.Fatal("reinitialization reused the consumed cleanup incarnation", actions)
	}
	for _, name := range []string{"AllUnavailable", "Terminal", "LoopTerminal"} {
		for _, block := range functionNamed(t, module, name).Blocks {
			for _, op := range block.Operations {
				if op.Ownership != nil && op.Ownership.IfOwned {
					t.Fatalf("%s: non-continuing or fully unavailable path invented conditional destruction", name)
				}
			}
		}
	}
	// Every source discard is visited via the AST walker solely to compare
	// locations; policy comes from the immutable Sema result.
	var discards []*ast.DiscardStatement
	_ = walk.Inspect(program, func(node any) error {
		if stmt, ok := node.(*ast.DiscardStatement); ok {
			discards = append(discards, stmt)
		}
		return nil
	})
	for _, stmt := range discards {
		plan, ok := analyzer.ResolvedDiscardConvergenceOf(stmt)
		if !ok || plan.Consumption != sema.DiscardConsumeNever {
			continue
		}
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for _, op := range block.Operations {
					if op.Location.Line == plan.Source.Line && op.Location.File == plan.Source.File {
						if op.Kind == OpOwnDiscard || op.Kind == OpOwnDestroyPlace || op.Kind == OpOwnMoveFromPlace || op.Kind == OpCleanupCancel || op.Kind == OpStorageLoad {
							t.Fatalf("no-op discard emits a consuming/read action: %+v", op)
						}
					}
				}
			}
		}
	}
}
