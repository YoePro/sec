package sema

import "math/big"

// ArenaStateTransition describes an operation's state semantics, independently
// of its validity epoch and the IR's block-local version numbering. A successor
// is committed only on success; FailureAtomic retains the input on failure.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md §§7,35,70–75,121;
// rules/memory/arena.md §§16,31,39,44.
type ArenaStateTransition string

const (
	ArenaStateEstablish ArenaStateTransition = "establish"
	ArenaStateAdvance   ArenaStateTransition = "advance-on-success"
	ArenaStateEnd       ArenaStateTransition = "end-domain"
)

// ArenaStateTransitionOf determines the already-checked operation's semantic
// transition. This is not a counter: loops, branches, cleanup execution and
// allocation failures must not be assigned runtime versions by AST visit order.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md §§7,35,70–75,121.
func ArenaStateTransitionOf(operation ArenaOperationKind) ArenaStateTransition {
	switch operation {
	case ArenaOperationCreate:
		return ArenaStateEstablish
	case ArenaOperationNew, ArenaOperationAlloc, ArenaOperationReset:
		return ArenaStateAdvance
	case ArenaOperationRelease:
		return ArenaStateEnd
	}
	return ""
}

// ArenaAllocationCheckPlan freezes the required checked offset arithmetic and
// publication order. ExactPayloadBytes is count * size, using arbitrary precision;
// it is neither an in-range certificate nor evidence of remaining capacity.
// Checks remain required even with constant inputs. Zero count bypasses storage,
// alignment and growth at execution, while preserving the public Result contract.
// Rules: rules/memory/arena.md §§16(3)–(6),17,22,24,31;
// rules/mlir/packages/sec-mlir-dialect_package19.md §§20–35,73,90–93.
type ArenaAllocationCheckPlan struct {
	OffsetBits                                                   uint16
	CheckedMultiply, CheckedAlignUp, CheckedEndOffset            bool
	CheckCapacity, InitializeBeforeCommit, ZeroCountSkipsStorage bool
	ExactPayloadBytes                                            *big.Int
}

// arenaAllocationChecks resolves the arithmetic contract from the frozen target
// and canonical element layout. Missing layout/offset width stays missing; no
// host-width arithmetic, guessed alignment, or provider guarantee is introduced.
// Rules: rules/memory/arena.md §§16–17,22,31; P19 §73.
func (a *Analyzer) arenaAllocationChecks(plan ResolvedArenaOperationPlan) *ArenaAllocationCheckPlan {
	if plan.ElementLayout == nil || a.targetCapabilityPlan.PointerWidthBits == 0 {
		return nil
	}
	checks := &ArenaAllocationCheckPlan{
		OffsetBits:      a.targetCapabilityPlan.PointerWidthBits,
		CheckedMultiply: true, CheckedAlignUp: true, CheckedEndOffset: true,
		CheckCapacity: true, InitializeBeforeCommit: true, ZeroCountSkipsStorage: true,
	}
	if plan.Count != nil {
		checks.ExactPayloadBytes = new(big.Int).Mul(plan.Count, plan.ElementLayout.SizeBytes)
	}
	return checks
}

// HasResolvedAllocationChecks checks that the saved arithmetic contract still
// agrees with its count and layout. Consumers may encode these required checks,
// but cannot infer or silently replace missing Sema decisions.
// Rules: rules/memory/arena.md §§16–17,22,31; P19 §§71,73,90–93.
func (plan ResolvedArenaOperationPlan) HasResolvedAllocationChecks() bool {
	checks, element := plan.AllocationChecks, plan.ElementLayout
	if checks == nil || element == nil || checks.OffsetBits == 0 ||
		element.SizeBytes == nil || element.AlignBytes == nil ||
		element.SizeBytes.Sign() < 0 || element.AlignBytes.Sign() <= 0 ||
		!checks.CheckedMultiply || !checks.CheckedAlignUp || !checks.CheckedEndOffset ||
		!checks.CheckCapacity || !checks.InitializeBeforeCommit || !checks.ZeroCountSkipsStorage {
		return false
	}
	if plan.Count == nil {
		return checks.ExactPayloadBytes == nil
	}
	return plan.Count.Sign() >= 0 && checks.ExactPayloadBytes != nil &&
		checks.ExactPayloadBytes.Cmp(new(big.Int).Mul(plan.Count, element.SizeBytes)) == 0
}
