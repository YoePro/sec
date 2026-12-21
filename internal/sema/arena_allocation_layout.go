package sema

import (
	"math/big"

	"sec/internal/layout"
)

// ArenaElementLayout is the resolved layout of an Arena New/Alloc element
// under the active CompilationPlan, taken from the one canonical layout
// resolver (MD-141/MD-142): size and alignment in bytes and the plan key.
// Rules: rules/memory/arena.md — §§ 16–17, 19(1); rules/memory/layout.md — § 47.5.
type ArenaElementLayout struct {
	TypeIdentity string
	PlanKey      string
	SizeBytes    *big.Int
	AlignBytes   *big.Int
}

// arenaElementLayout resolves T through the canonical resolver of the
// analyzer's plan. A plan without verified scalar alignments, or an
// incomplete layout, yields the named missing fact instead of a guess.
// Rules: rules/memory/arena.md — §§ 17(1)–17(2), 19(1); rules/memory/layout.md — §§ 47.1–47.5.
func (a *Analyzer) arenaElementLayout(element Type, operation string) (*ArenaElementLayout, string) {
	plan := a.targetCapabilityPlan
	requirement := a.LayoutRequirementOf(element)
	failure := func(state layout.LayoutCompleteness, missing ...string) string {
		return layout.DescribeLayoutFailure(plan, requirement, typeDisplayName(element), state, missing, operation)
	}
	if plan.PointerWidthBits == 0 || plan.Alignments == nil {
		return nil, failure(layout.LayoutIncomplete, "the selected target has no verified data layout")
	}
	if a.arenaLayoutResolver == nil {
		resolver, err := layout.NewResolver(plan, plan.Alignments)
		if err != nil {
			return nil, failure(layout.LayoutInvalid, err.Error())
		}
		a.arenaLayoutResolver = resolver
	}
	resolved := a.arenaLayoutResolver.Resolve(requirement)
	if resolved.Completeness != layout.LayoutComplete || resolved.SizeBytes == nil || resolved.AlignBytes == nil {
		return nil, failure(resolved.Completeness, resolved.Missing...)
	}
	return &ArenaElementLayout{
		TypeIdentity: resolved.TypeIdentity,
		PlanKey:      a.arenaLayoutResolver.Key().String(),
		SizeBytes:    new(big.Int).Set(resolved.SizeBytes),
		AlignBytes:   new(big.Int).Set(resolved.AlignBytes),
	}, ""
}

// IsLowerableArenaAllocation reports an Arena New/Alloc allocation site whose
// plan is complete on a borrowed fixed FromBuffer Arena, a caller-supplied
// `ref mut Arena`, an owned Arena with its resolved provider, a received
// Arena under its run-time policy or a growable default: Semantic IR
// represents it as a checked arena.new/arena.alloc carrying the selected
// domain, epoch, layout, default and capacity plans, so the allocation
// readiness gate may admit exactly that operation (P19-20).
// Rules: rules/memory/allocation.md — §§ 25(1)–(5), 26(1)–(3);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 113–114.
func (a *Analyzer) IsLowerableArenaAllocation(fact AllocationContextFact) bool {
	if a == nil || fact.Kind != ArenaEffectAllocate {
		return false
	}
	for call, plan := range a.arenaOperationPlans {
		if call == nil || (plan.Operation != ArenaOperationNew && plan.Operation != ArenaOperationAlloc) {
			continue
		}
		if plan.Source.File == fact.Source.File && plan.Source.Line == fact.Source.Line && plan.Source.Column == fact.Source.Column {
			return len(plan.Unresolved) == 0 && (plan.BackingKind == "borrowed" || plan.BackingKind == ArenaBackingCallerSupplied || plan.BackingKind == "owned" && plan.ProviderPlan != "" || plan.CapacityPlan == ArenaBackingReceived || plan.CapacityPlan == "default-growable-chunks") && plan.HasResolvedAllocationChecks() && plan.Reference != nil
		}
	}
	return false
}

// IsLowerableArenaNew is IsLowerableArenaAllocation restricted to New[T],
// the only typed allocation the native build represents below package 19:
// Alloc yields a dynamic-epoch slice whose descriptor waits for MD-167, so
// it keeps this readiness boundary there.
// Rules: rules/memory/arena.md — §§ 18, 20; rules/memory/allocation.md — §§ 25(1)–(5), 26(1)–(3).
func (a *Analyzer) IsLowerableArenaNew(fact AllocationContextFact) bool {
	if !a.IsLowerableArenaAllocation(fact) {
		return false
	}
	for call, plan := range a.arenaOperationPlans {
		if call != nil && plan.Operation == ArenaOperationNew && plan.Source.File == fact.Source.File && plan.Source.Line == fact.Source.Line && plan.Source.Column == fact.Source.Column {
			return true
		}
	}
	return false
}

// IsLowerableArenaCreation reports whether an owned Arena.WithCapacity or
// Arena.Growable creation fact has a complete plan: an owned domain whose
// backing comes from the resolved provider of the active context and is
// reclaimed by the Arena value (arena.md §§ 12, 13; MD-151). FromBuffer has
// no context fact and the default Arena allocates nothing.
// Rules: rules/memory/arena.md — §§ 12(3)–(10), 13(1)–(7); rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 111–112.
func (a *Analyzer) IsLowerableArenaCreation(fact AllocationContextFact) bool {
	if a == nil || fact.Kind != ArenaEffectCreateOwned && fact.Kind != ArenaEffectCreateGrowable {
		return false
	}
	for call, plan := range a.arenaOperationPlans {
		if call == nil || plan.Operation != ArenaOperationCreate || plan.BackingKind != "owned" {
			continue
		}
		if plan.Source.File == fact.Source.File && plan.Source.Line == fact.Source.Line && plan.Source.Column == fact.Source.Column {
			return len(plan.Unresolved) == 0 && plan.ProviderPlan != "" && plan.ReclamationAuthority == ReclamationOwningValue && plan.Fallible
		}
	}
	return false
}
