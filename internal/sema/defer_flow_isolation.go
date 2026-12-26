package sema

import (
	"maps"

	"sec/internal/ast"
)

// isolateDeferredFlowState isolates auxiliary proof, provenance, child-retention
// and loop domains while the core ownership/borrow maps are copied by its caller.
// Registration-time branch facts do not dominate cleanup: later writes may
// replace captured values. Body-local facts still work normally, and source-keyed
// resolved facts/effects remain published. The caller restores lexical symbols
// and integer constants after invoking the returned restoration function.
// Rules: rules/control-flow/defer.md — §§9,24,26,29;
// rules/errors/panic.md — §§15.6,15.8;
// rules/analysis/closure_analysis.md — "Callable value flow".
func (a *Analyzer) isolateDeferredFlowState() func() {
	facts, versions := a.activeConditionFacts, a.conditionBindingVersions
	callBarrier := a.conditionCallBarrier
	proofBarrier, indexEpoch, headroomBarrier := a.conditionProofBarrier, a.arrayIndexMutationEpoch, a.arenaHeadroomBarrier
	first, firstDepth := a.firstIterationConsts, a.firstIterationDepth
	writes, incoming := a.nestedCallableWrites, a.incomingMoves
	factBase := a.deferFactBase
	spawn := a.spawnArena
	iterations, dependencies := a.activeCollectionIterations, a.activeIterationDependencies
	frames, backedges, starts := a.loopBreakFrames, a.loopBackedgePlaces, a.loopStarts
	a.spawnArena = cloneDeferredSpawnArenaState(spawn)
	a.activeCollectionIterations, a.activeIterationDependencies = nil, nil
	a.loopBreakFrames, a.loopBackedgePlaces, a.loopStarts = nil, nil, nil

	a.activeConditionFacts = nil
	a.deferFactBase = 0
	a.conditionBindingVersions = maps.Clone(versions)
	a.firstIterationConsts, a.firstIterationDepth = nil, 0
	// Existing write records can affect values at cleanup, but a future write
	// analyzed here must not change targets/provenance before registration.
	a.nestedCallableWrites = maps.Clone(writes)
	for key, entries := range writes {
		a.nestedCallableWrites[key] = append([]nestedCallableWrite(nil), entries...)
	}
	a.incomingMoves = maps.Clone(incoming)
	// Mutable values are read at execution, not registration. Immutable
	// constants remain available; the ordinary const map is already copied.
	for name := range a.constInts {
		if symbol, ok := a.symbols.lookup(name); ok && symbol.Mutable {
			delete(a.constInts, name)
		}
	}
	for name, symbol := range a.symbols.all() {
		if symbol.Mutable && symbol.callables != nil && !a.currentStableBindings[name] {
			symbol.callables = nil
			a.symbols.set(name, symbol)
		}
		if symbol.Mutable && symbol.Type.Kind == FunctionType && !a.currentStableBindings[name] {
			symbol.CallableIdentity, symbol.HasCallableIdentity = ResolvedCallableIdentity{}, false
			symbol.callableTargets, symbol.hasCallableTargets = CallableTargetSet{}, false
			a.symbols.set(name, symbol)
		}
	}
	return func() {
		a.activeConditionFacts, a.conditionBindingVersions = facts, versions
		a.conditionCallBarrier = callBarrier
		a.conditionProofBarrier, a.arrayIndexMutationEpoch, a.arenaHeadroomBarrier = proofBarrier, indexEpoch, headroomBarrier
		a.firstIterationConsts, a.firstIterationDepth = first, firstDepth
		a.nestedCallableWrites, a.incomingMoves = writes, incoming
		a.deferFactBase = factBase
		a.spawnArena = spawn
		a.activeCollectionIterations, a.activeIterationDependencies = iterations, dependencies
		a.loopBreakFrames, a.loopBackedgePlaces, a.loopStarts = frames, backedges, starts
	}
}

// cloneDeferredSpawnArenaState keeps future handle moves/completions local to
// the cleanup checker while preserving existing child dependencies in its entry
// state. Retention aliases in the ordered list and spawn index stay coherent.
// Rules: rules/control-flow/defer.md — §§10,24,29;
// rules/concurrency/spawn.md — §§12–13.
func cloneDeferredSpawnArenaState(source *spawnArenaState) *spawnArenaState {
	if source == nil {
		return nil
	}
	out := *source
	out.completions = maps.Clone(source.completions)
	out.handles = maps.Clone(source.handles)
	out.bound = maps.Clone(source.bound)
	out.pending = append([]*ast.SpawnExpression(nil), source.pending...)
	copies := map[*spawnArenaRetention]*spawnArenaRetention{}
	clone := func(retention *spawnArenaRetention) *spawnArenaRetention {
		if retention == nil {
			return nil
		}
		if copied, ok := copies[retention]; ok {
			return copied
		}
		copied := *retention
		copied.Dependencies = append([]spawnArenaDependency(nil), retention.Dependencies...)
		copies[retention] = &copied
		return &copied
	}
	out.retentions = make([]*spawnArenaRetention, len(source.retentions))
	for index, retention := range source.retentions {
		out.retentions[index] = clone(retention)
	}
	out.bySpawn = make(map[*ast.SpawnExpression]*spawnArenaRetention, len(source.bySpawn))
	for expression, retention := range source.bySpawn {
		out.bySpawn[expression] = clone(retention)
	}
	return &out
}
