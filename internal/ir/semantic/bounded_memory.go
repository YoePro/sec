package semantic

import (
	"fmt"

	"sec/internal/sema"
)

// VerifyZeroAllocationDemand admits the zero-demand case of strict bounded
// memory after ordinary IR verification. It consumes resolved callable
// effects, requires every emitted body to be covered, and limits the current
// proof to closed local calls and modules without Arena or context state.
// Rules: rules/memory/arena.md §114A(1)-(2), (5), (11);
// rules/platform/target_profiles.md §41B; rules/memory/allocation.md §24.
func VerifyZeroAllocationDemand(module *Module) error {
	for _, typ := range module.Types.All() {
		if typ.Kind == TypeArena || typ.Kind == TypeAllocationContext {
			return fmt.Errorf("Arena or allocation-context state requires a capacity proof")
		}
	}
	local := make(map[FunctionID]bool, len(module.Functions))
	for _, fn := range module.Functions {
		if !fn.Extern && !fn.Imported {
			local[fn.ID] = true
		}
	}
	for _, fn := range module.Functions {
		if !local[fn.ID] {
			continue
		}
		if fn.RequiresAllocationContext || len(fn.ArenaDemand) != 0 {
			return fmt.Errorf("function %s has Arena or allocation-context demand", fn.ID)
		}
		if fn.MayAllocate != string(sema.AllocationFree) {
			return fmt.Errorf("function %s lacks a resolved allocation-free effect (got %q)", fn.ID, fn.MayAllocate)
		}
		if err := verifyLocalAllocationCalls(fn.ID, fn.Blocks, local); err != nil {
			return err
		}
	}
	return nil
}

// verifyLocalAllocationCalls checks call targets in both ordinary blocks and
// deferred cleanup bodies. Separate compilation and foreign effects need their
// own verified allocation contracts (arena.md §114A(5); P19 §131).
func verifyLocalAllocationCalls(caller FunctionID, blocks []*Block, local map[FunctionID]bool) error {
	for _, block := range blocks {
		for _, op := range block.Operations {
			if op.Kind == OpForeignCall || (op.Kind == OpDirectCall && !local[op.Callee]) {
				return fmt.Errorf("function %s calls %s across an unverified module or foreign boundary", caller, op.Callee)
			}
			if op.Region != nil {
				if err := verifyLocalAllocationCalls(caller, op.Region.Blocks, local); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
