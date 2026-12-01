package sema

import (
	"sort"

	"sec/internal/ast"
)

// resolvedCallableTargets keeps specialization ambiguity separate from a valid
// open contract. A final source query never picks an arbitrary specialization.
// Rules: rules/analysis/closure_analysis.md §§18-20; generics.md §30.
type resolvedCallableTargets struct {
	targets   CallableTargetSet
	contract  CallableContractID
	ambiguous bool
}

// callableTargetsForExpression projects the canonical may-target domain from
// current lexical flow and the validated function type. Incomplete identity,
// unknown writes and loop widening retain known alternatives under a covering
// contract, without claiming a known environment or optional effect guarantee.
// Rules: rules/analysis/closure_analysis.md §§18-20,24; call_graph.md — Open callable contract.
func (a *Analyzer) callableTargetsForExpression(expr ast.Expression, typ Type) CallableTargetSet {
	contract := functionTypeGraphContract(typ)
	if contract == nil {
		return CallableTargetSet{}
	}
	if identity, known := a.callableIdentityForExpression(expr); known {
		return cloneCallableTargetSet(identity.Targets)
	}
	result := CallableTargetSet{HasOpenContract: true, OpenContract: contract.ID, Contract: contract}
	known := map[CallableBodyID]bool{}
	add := func(targets CallableTargetSet) {
		for _, body := range targets.KnownTargets {
			if _, present := a.callGraph.bodyNodes[body]; present {
				known[body] = true
			}
		}
	}
	if identifier, ok := expr.(*ast.Identifier); ok {
		if symbol, found := a.symbols.lookup(identifier.Value); found {
			add(symbol.callableTargets)
			if symbol.HasCallableIdentity {
				add(symbol.CallableIdentity.Targets)
			}
			for _, write := range a.nestedCallableWrites[sourceTokenLocation(symbol.Token)] {
				add(write.Targets)
				if write.Known {
					add(write.Identity.Targets)
				}
			}
		}
	} else if fact, present := a.resolvedCallableTargets[expr]; present && !fact.ambiguous && fact.contract == contract.ID {
		add(fact.targets)
	}
	for body := range known {
		result.KnownTargets = append(result.KnownTargets, body)
	}
	sort.Slice(result.KnownTargets, func(i, j int) bool { return result.KnownTargets[i] < result.KnownTargets[j] })
	return result
}

// recordCallableTargets publishes occurrence facts after ordinary expression
// validation; it does not resolve source names for downstream consumers. One
// source expression with incompatible specialization contracts stays unknown.
// Rules: rules/analysis/closure_analysis.md §§18-20,35; rules/declarations/generics.md §30.
func (a *Analyzer) recordCallableTargets(expr ast.Expression, typ Type) {
	if expr == nil || a.summaryPass || a.resolvedCallableTargets == nil {
		return
	}
	contract := functionTypeGraphContract(typ)
	if contract == nil {
		delete(a.resolvedCallableTargets, expr)
		return
	}
	if previous, found := a.resolvedCallableTargets[expr]; found && (previous.ambiguous || previous.contract != contract.ID) {
		a.resolvedCallableTargets[expr] = resolvedCallableTargets{ambiguous: true}
		return
	}
	a.resolvedCallableTargets[expr] = resolvedCallableTargets{contract: contract.ID, targets: a.callableTargetsForExpression(expr, typ)}
}

// ResolvedCallableTargetsOf returns detached Exact/ClosedSet/OpenContract/
// KnownSetPlusOpenContract facts using the call graph's single representation.
// Absence means unknown or unresolved, never an empty closed set. These targets
// do not prove environment lifetime, no-allocation, no-panic or no-retention.
// Rules: rules/analysis/closure_analysis.md §§18-20; rules/compiler/compiler_analysis.md — immutable analysis results.
func (a *Analyzer) ResolvedCallableTargetsOf(expr ast.Expression) (CallableTargetSet, bool) {
	if a == nil || expr == nil {
		return CallableTargetSet{}, false
	}
	fact, found := a.resolvedCallableTargets[expr]
	if !found || fact.ambiguous {
		return CallableTargetSet{}, false
	}
	return cloneCallableTargetSet(fact.targets), true
}
