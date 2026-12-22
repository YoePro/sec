package sema

import (
	"maps"
	"sec/internal/lexer"
)

// AllocationContextRequirement is the P19 callable summary of § 77: whether
// the callable needs an ambient allocation context. It is distinct from
// MayAllocate (§ 52): allocation through an explicit Arena allocates without
// requiring ambient context.
type AllocationContextRequirement string

const (
	AllocationContextNone     AllocationContextRequirement = "none"
	AllocationContextRequired AllocationContextRequirement = "required"
)

// ambientAllocationEffect reports the allocation effects that take the
// ambient context: collection/backing growth (T[] Append, core array
// materialization), string materialization, escaping closure environments
// and owned Arena creation. Arena New/Alloc allocate in the
// explicitly selected Arena; FromBuffer, Reset and Release allocate nothing.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 52-54, 59.
func ambientAllocationEffect(kind ArenaEffectKind) bool {
	switch kind {
	case ArenaEffectCollectionGrowth, ArenaEffectCreateOwned, ArenaEffectCreateGrowable, ArenaEffectStringMaterialization, ArenaEffectClosureEnvironment:
		return true
	}
	return false
}

// propagatesAllocationContext reports call relations that run in the
// caller's execution and so receive its context; a spawned task, thread or
// process is a new execution context that does not inherit it (§ 63).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56, 58, 63.
func propagatesAllocationContext(site CallSite) bool {
	return site.Execution == CallExecutionSynchronous || site.Execution == CallExecutionDeferred || site.Execution == ""
}

// AllocationContextRequirements computes the § 77 summary for every callable
// of the last analysis as a detached map: a callable requires ambient context when it contains
// an ambient allocation site, makes an open Sec dispatch (conservatively,
// owner decision 2026-12-08), or synchronously calls a callable that
// requires it (a least fixed point over the call graph). Foreign callees
// never require a Sec context (§ 64).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 52-58, 63-64, 77, 81;
// rules/memory/allocation.md — §§ 6(4), 6(4a).
func (a *Analyzer) AllocationContextRequirements() map[CallableID]AllocationContextRequirement {
	if a == nil || a.callGraph == nil {
		return nil
	}
	if a.allocationContextRequirements != nil {
		return maps.Clone(a.allocationContextRequirements)
	}
	required := a.requiredContextClosure(func(site ArenaEffectSite) bool {
		return (site.MayAllocate || site.UnknownAllocation) && ambientAllocationEffect(site.Kind) || site.OpenDispatch
	})
	result := map[CallableID]AllocationContextRequirement{}
	for _, node := range a.callGraph.Nodes() {
		result[node.ID] = AllocationContextNone
		if required[node.ID] {
			result[node.ID] = AllocationContextRequired
		}
	}
	a.allocationContextRequirements = result
	return maps.Clone(result)
}

// requiredContextClosure is the least fixed point of § 77 seeded by the
// callables with an arena-effect site that seed accepts, propagated to
// every synchronous or deferred caller.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56-58, 63-64, 77.
func (a *Analyzer) requiredContextClosure(seed func(ArenaEffectSite) bool) map[CallableID]bool {
	required := map[CallableID]bool{}
	for _, node := range a.callGraph.Nodes() {
		if node.Extern {
			continue
		}
		for _, site := range a.callGraph.arenaEffects[node.ID] {
			if seed(site) {
				required[node.ID] = true
				break
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, node := range a.callGraph.Nodes() {
			if required[node.ID] || node.Extern {
				continue
			}
			for _, site := range a.callGraph.Outgoing(node.ID) {
				if !propagatesAllocationContext(site) {
					continue
				}
				for _, target := range site.Targets {
					if required[target] {
						required[node.ID], changed = true, true
						break
					}
				}
				if required[node.ID] {
					break
				}
			}
		}
	}
	return required
}

// RequiresStringContextOf reports that function needs the ambient context
// for runtime string materialization (concatenation, interpolation, string
// += or a materializing compiler-known ToString), itself or through a
// synchronous callee. Below package 19 the native track gives exactly these
// callables the hidden context, so every other ambient allocation keeps its
// earlier package shape (allocation.md § 28A(4)).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 52-58, 77;
// rules/memory/allocation.md — § 28A(4).
func (a *Analyzer) RequiresStringContextOf(function Function) bool {
	if a == nil || a.callGraph == nil {
		return false
	}
	if a.stringContextRequirements == nil {
		a.stringContextRequirements = a.requiredContextClosure(func(site ArenaEffectSite) bool {
			return (site.MayAllocate || site.UnknownAllocation) && site.Kind == ArenaEffectStringMaterialization
		})
	}
	return a.requiresContextIn(a.stringContextRequirements, function)
}

// requiresContextIn looks function up in a seeded context summary: its own
// call-graph node, or any node of its declaration when it has none.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 77, 81.
func (a *Analyzer) requiresContextIn(required map[CallableID]bool, function Function) bool {
	if _, exists := a.callGraph.Node(callableID(function)); exists {
		return required[callableID(function)]
	}
	for _, node := range a.callGraph.NodesForDeclaration(function.Token) {
		if required[node.ID] {
			return true
		}
	}
	return false
}

// RequiresDynamicArrayContextOf reports that function needs the ambient
// context to establish or grow the backing of an owning dynamic array,
// itself or through a synchronous callee. Below package 18 the native
// dynamic-array admission gives exactly these callables the hidden context.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 52-58, 77;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 21-27.
func (a *Analyzer) RequiresDynamicArrayContextOf(function Function) bool {
	if a == nil || a.callGraph == nil {
		return false
	}
	if a.dynamicArrayContextRequirements == nil {
		a.dynamicArrayContextRequirements = a.requiredContextClosure(func(site ArenaEffectSite) bool {
			return (site.MayAllocate || site.UnknownAllocation) && site.Kind == ArenaEffectCollectionGrowth
		})
	}
	return a.requiresContextIn(a.dynamicArrayContextRequirements, function)
}

// RequiresOwnedArenaContextOf reports that function needs the ambient
// context to create an owned Arena (Arena.WithCapacity or Arena.Growable
// obtain backing from the provider of the active context), itself or through
// a synchronous callee. Below package 19 the native owned-Arena admission
// gives exactly these callables the hidden context (arena.md § 12(10)).
// Rules: rules/memory/arena.md — §§ 12(4), 12(10), 13(7);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 52-58, 77, 111-112.
func (a *Analyzer) RequiresOwnedArenaContextOf(function Function) bool {
	if a == nil || a.callGraph == nil {
		return false
	}
	if a.ownedArenaContextRequirements == nil {
		a.ownedArenaContextRequirements = a.requiredContextClosure(func(site ArenaEffectSite) bool {
			return (site.MayAllocate || site.UnknownAllocation) && (site.Kind == ArenaEffectCreateOwned || site.Kind == ArenaEffectCreateGrowable)
		})
	}
	return a.requiresContextIn(a.ownedArenaContextRequirements, function)
}

// RequiresAllocationContextAt reports the summary of the callable declared
// at token; any specialization requiring context makes it required.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — § 77.
func (a *Analyzer) RequiresAllocationContextAt(declaration lexer.Token) bool {
	requirements := a.AllocationContextRequirements()
	for _, node := range a.callGraph.NodesForDeclaration(declaration) {
		if requirements[node.ID] == AllocationContextRequired {
			return true
		}
	}
	return false
}

// RequiresAllocationContextOf reports the summary of exactly the callable
// function denotes: a concrete specialization answers for itself, so an open
// constraint dispatch in its generic template (which never executes) does not
// make it require context. A callable without its own node falls back to
// RequiresAllocationContextAt.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 77, 81; rules/compiler/monomorphization.md — §§ 5.4, 12.5.
func (a *Analyzer) RequiresAllocationContextOf(function Function) bool {
	if a == nil || a.callGraph == nil {
		return false
	}
	id := callableID(function)
	if _, exists := a.callGraph.Node(id); exists {
		return a.AllocationContextRequirements()[id] == AllocationContextRequired
	}
	return a.RequiresAllocationContextAt(function.Token)
}

// CallRootKindAt reports the entry-root kind of the callable declared at
// token (program, test, task or thread entry), or "" when it is not a root.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 60, 63.
func (a *Analyzer) CallRootKindAt(declaration lexer.Token) CallRootKind {
	if a == nil || a.callGraph == nil {
		return ""
	}
	nodes := map[CallableID]bool{}
	for _, node := range a.callGraph.NodesForDeclaration(declaration) {
		nodes[node.ID] = true
	}
	for _, root := range a.callGraph.Roots() {
		if nodes[root.Node] {
			return root.Kind
		}
	}
	return ""
}
