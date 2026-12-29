package semantic

import "fmt"

// verifyAllocationEffectContract validates an effective @noAlloc guarantee
// against saved allocation knowledge and all represented synchronous bodies.
// Calls need positive allocation-free evidence; recursive SCCs are checked once.
// Already acquired backing does not make Arena.New/Alloc allocation-free.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§51–62,130;
// rules/memory/allocation.md — §§6,24; rules/foundations/attributes.md —
// "Sec code versus foreign declarations".
func verifyAllocationEffectContract(fn *Function, functions map[FunctionID]*Function, plans map[string]DestructionPlanRecord, seen map[FunctionID]bool) error {
	if seen[fn.ID] {
		return nil
	}
	if fn.MayAllocate != "allocation-free" || fn.RequiresAllocationContext {
		return fmt.Errorf("@noAlloc requires an allocation-free contract without a hidden allocation context for %s (got %q)", fn.ID, fn.MayAllocate)
	}
	seen[fn.ID] = true
	return verifyAllocationEffectBlocks(fn.Blocks, fn.Entry, functions, plans, seen)
}

// verifyAllocationEffectBlocks checks ordinary and deferred bodies under the
// same guarantee. Foreign/imported declarations are trusted only with their
// positive saved contract; an empty effect is not a proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§57,62,130;
// rules/memory/allocation.md — §§6,24.
func verifyAllocationEffectBlocks(blocks []*Block, entry BlockID, functions map[FunctionID]*Function, plans map[string]DestructionPlanRecord, seen map[FunctionID]bool) error {
	byID := map[BlockID]*Block{}
	for _, block := range blocks {
		byID[block.ID] = block
	}
	visited := map[BlockID]bool{}
	work := []BlockID{entry}
	for len(work) != 0 {
		id := work[len(work)-1]
		work = work[:len(work)-1]
		block := byID[id]
		if block == nil || visited[id] {
			continue
		}
		visited[id] = true
		for _, op := range block.Operations {
			if arenaCheckedOperation(op.Kind) || op.Kind == OpDynamicArrayAllocate || op.Kind == OpDynamicArrayGrowBacking || op.Kind == OpStringMaterialize {
				return fmt.Errorf("@noAlloc function contains allocation effect %s at %s", op.Kind, formatLocation(op.Location))
			}
			switch op.Kind {
			case OpDirectCall, OpForeignCall, OpArrayDefaultEach:
				callee := functions[op.Callee]
				if callee == nil {
					return fmt.Errorf("@noAlloc call to %s has no allocation-free contract", op.Callee)
				}
				if callee.CallableSlot != 0 && op.AllocationContext != nil && op.AllocationContext.Origin == ContextAbsent {
					continue // Sema proved every target of the value allocation-free (§ 6(4a))
				}
				if err := verifyAllocationEffectContract(callee, functions, plans, seen); err != nil {
					return err
				}
			}
			planID := ""
			if op.Ownership != nil {
				planID = op.Ownership.DestructionPlan
			}
			if op.Cleanup != nil && op.Cleanup.DestructionPlan != "" {
				planID = op.Cleanup.DestructionPlan
			}
			if err := verifyAllocationDestruction(planID, plans, functions, seen, map[string]bool{}); err != nil {
				return err
			}
			for _, successor := range op.Successors {
				work = append(work, successor.Block)
			}

			if op.Region != nil {
				if err := verifyAllocationEffectBlocks(op.Region.Blocks, op.Region.Entry, functions, plans, seen); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// verifyAllocationDestruction follows the canonical destruction graph, so
// automatic cleanup and nested field/variant/element free bodies cannot hide
// allocation from a source guarantee. Empty arrays execute no element free.
// Rules: rules/foundations/attributes.md — §58; rules/memory/destruction.md —
// §§10.3,15.4; rules/mlir/packages/sec-mlir-dialect_package19.md — §62.
func verifyAllocationDestruction(id string, plans map[string]DestructionPlanRecord, functions map[FunctionID]*Function, seen map[FunctionID]bool, visited map[string]bool) error {
	if id == "" || visited[id] {
		return nil
	}
	plan, ok := plans[id]
	if !ok {
		return fmt.Errorf("@noAlloc destruction has no plan %q", id)
	}
	visited[id] = true
	if plan.CustomFree {
		callee := functions[plan.FreeFunction]
		if callee == nil {
			return fmt.Errorf("@noAlloc destruction has no free contract %s", plan.FreeFunction)
		}
		if err := verifyAllocationEffectContract(callee, functions, plans, seen); err != nil {
			return err
		}
	}
	children := []string{}
	if plan.ElementCount != "0" {
		children = append(children, plan.Element)
	}
	for _, field := range plan.Fields {
		children = append(children, field.Plan)
	}
	for _, variant := range plan.Variants {
		children = append(children, variant.Plan)
	}
	for _, child := range children {
		if err := verifyAllocationDestruction(child, plans, functions, seen, visited); err != nil {
			return err
		}
	}
	return nil
}
