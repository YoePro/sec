package sema

import (
	"maps"

	"sec/internal/ast"
)

// A binding that every branch of an if statement leaves with a known value
// holds the union of those values after it, and no older one.
//
// Rules:
//   - rules/analysis/closure_analysis.md — §§ 23(4), 25, 38
//   - rules/control-flow/flowcontrol_if.md — § 27

// callableExit is what a function value of the enclosing scope may be where a
// branch ends.
// Rules: rules/analysis/closure_analysis.md — § 25.
type callableExit struct {
	identity  ResolvedCallableIdentity
	known     bool
	targets   CallableTargetSet
	callables callableContents
}

// callableBranchStart is the state of the enclosing bindings before an if
// statement.
// Rules: rules/analysis/closure_analysis.md — § 25.
type callableBranchStart struct {
	writes map[sourceTokenKey]int
	nested map[string]bool
	stores map[string]int
}

// startCallableBranches remembers which stores the branches add.
// Rules: rules/analysis/closure_analysis.md — § 25.
func (a *Analyzer) startCallableBranches() callableBranchStart {
	start := callableBranchStart{writes: map[sourceTokenKey]int{}}
	for key, writes := range a.nestedCallableWrites {
		start.writes[key] = len(writes)
	}
	if a.callableWrites != nil {
		start.nested, start.stores = maps.Clone(a.callableWrites.nested), map[string]int{}
		for name, stores := range a.callableWrites.seen {
			start.stores[name] = len(stores)
		}
	}
	return start
}

// callableExitOf reads the value of a binding at the current point.
// Rules: rules/analysis/closure_analysis.md — §§ 23, 25.
func (a *Analyzer) callableExitOf(name string, symbol Symbol) callableExit {
	exit := callableExit{callables: a.boundCallables(name)}
	if symbol.Type.Kind == FunctionType {
		exit.identity, exit.known = a.effectiveCallableIdentity(name, symbol)
		exit.targets = a.callableTargetsForExpression(&ast.Identifier{Token: symbol.Token, Value: name}, symbol.Type)
	}
	return exit
}

// recordBlockExitCallables keeps the function values a branch leaves in the
// bindings that outlive it.
// Rules: rules/analysis/closure_analysis.md — § 25.
func (a *Analyzer) recordBlockExitCallables(block *ast.BlockStatement) {
	exits := map[string]callableExit{}
	for name, symbol := range a.symbols.all() {
		if symbol.Mutable && symbol.Local && symbol.ScopeDepth < a.scopeDepth && !a.currentStableBindings[name] && typeHoldsCallable(symbol.Type) {
			exits[name] = a.callableExitOf(name, symbol)
		}
	}
	if a.blockExitCallables == nil {
		a.blockExitCallables = map[*ast.BlockStatement]map[string]callableExit{}
	}
	a.blockExitCallables[block] = exits
}

// joinBranchCallables gives every binding the branches assign the union of
// what the continuing branches leave in it. A nil block is the path that
// enters no branch.
// Rules: rules/analysis/closure_analysis.md — §§ 23(4), 25.
func (a *Analyzer) joinBranchCallables(start callableBranchStart, blocks ...*ast.BlockStatement) {
	defer func() {
		for _, block := range blocks {
			delete(a.blockExitCallables, block)
		}
	}()
	if len(blocks) == 0 {
		return
	}
	for name, symbol := range a.symbols.all() {
		if !symbol.Mutable || !symbol.Local || a.currentStableBindings[name] || !typeHoldsCallable(symbol.Type) {
			continue
		}
		key := sourceTokenLocation(symbol.Token)
		before := start.writes[key]
		log := a.callableWrites
		if len(a.nestedCallableWrites[key]) == before && (log == nil || len(log.seen[name]) == start.stores[name]) {
			continue
		}
		if len(a.nestedCallableWrites[key]) > before {
			a.nestedCallableWrites[key] = a.nestedCallableWrites[key][:before:before]
		}
		if log != nil {
			log.nested[name] = start.nested[name]
		}
		var joined callableExit
		for index, block := range blocks {
			exit, recorded := callableExit{}, true
			if block == nil {
				exit = a.callableExitOf(name, symbol)
			} else {
				exit, recorded = a.blockExitCallables[block][name]
			}
			if !recorded {
				exit = callableExit{callables: unknownCallable()}
			}
			if index == 0 {
				joined = exit
				continue
			}
			if joined.known && exit.known {
				joined.identity, joined.known = joinCallableIdentities(joined.identity, exit.identity)
			} else {
				joined.known = false
			}
			joined.targets = joinCallableTargetSets(joined.targets, exit.targets)
			contents := callableContents{}
			contents.addAll("", joined.callables)
			contents.addAll("", exit.callables)
			joined.callables = contents
		}
		symbol.CallableIdentity, symbol.HasCallableIdentity = joined.identity, joined.known
		if !joined.known {
			symbol.CallableIdentity = ResolvedCallableIdentity{}
		}
		symbol.callableTargets = joined.targets
		symbol.hasCallableTargets = symbol.Type.Kind == FunctionType && (joined.targets.Contract != nil || joined.targets.IsClosed)
		symbol.callables = &joined.callables
		if symbol.ScopeDepth < a.scopeDepth {
			// The if statement is itself nested: the enclosing construct still
			// has to join what it leaves.
			a.symbols.set(name, symbol)
			a.logNestedCallableWrite(name)
			if log != nil {
				log.depth[name] = a.scopeDepth
			}
			continue
		}
		a.symbols.set(name, symbol)
	}
}

// joinCallableTargetSets unites two may-target sets; an open contract covers
// the union.
// Rules: rules/analysis/closure_analysis.md — §§ 18.4, 25(4)-(6).
func joinCallableTargetSets(left, right CallableTargetSet) CallableTargetSet {
	joined := cloneCallableTargetSet(left)
	seen := map[CallableBodyID]bool{}
	for _, body := range joined.KnownTargets {
		seen[body] = true
	}
	for _, body := range right.KnownTargets {
		if !seen[body] {
			joined.KnownTargets = append(joined.KnownTargets, body)
		}
	}
	if right.HasOpenContract && !joined.HasOpenContract {
		joined.HasOpenContract, joined.OpenContract, joined.Contract = true, right.OpenContract, cloneOpenCallableContract(right.Contract)
	}
	joined.IsClosed = left.IsClosed && right.IsClosed
	return joined
}
