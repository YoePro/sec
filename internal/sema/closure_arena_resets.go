// A closure that borrows an Arena mutably may end its epoch when it is called.
// Rules: rules/memory/arena.md — §§ 36, 38, 44; rules/declarations/lambda-functions.md — §§ 23-24;
// rules/analysis/closure_analysis.md — §§ 18-19, 35.
package sema

import (
	"sec/internal/ast"
)

// noteCallableArenaReset records that the body being analysed ends an epoch.
// Rules: rules/memory/arena.md — §§ 38, 44; rules/analysis/closure_analysis.md — § 35.
func (a *Analyzer) noteCallableArenaReset() {
	if a.arenaResetCallables == nil {
		a.arenaResetCallables = map[CallableID]bool{}
	}
	a.arenaResetCallables[a.currentCallable] = true
}

// mayResetLentArena reports whether a function value inside the value of expr
// may be a body that ends an epoch. A body that is not known may be one.
// Rules: rules/analysis/closure_analysis.md — §§ 18-19, 35, 44; rules/memory/arena.md — § 44.
func (a *Analyzer) mayResetLentArena(expr ast.Expression) bool {
	contents := a.callableContentsOf(expr)
	if contents.Pending || len(contents.Parts) == 0 {
		return true
	}
	for _, flow := range a.resolveLocalCallables(contents).Parts {
		if flow.Unknown || len(flow.Sources) != 0 {
			return true
		}
		for _, body := range flow.Bodies {
			if callable, known := a.callGraph.bodyNodes[body]; !known || a.arenaResetCallables[callable] {
				return true
			}
		}
	}
	return false
}

// applyClosureArenaResets applies what the closures among values may do to the
// Arenas their environments borrow: the callee runs them, or may.
// Rules: rules/memory/arena.md — §§ 36(1)-(4), 38, 44(1); rules/declarations/lambda-functions.md — §§ 23-24.
func (a *Analyzer) applyClosureArenaResets(callee string, values ...ast.Expression) bool {
	for _, value := range values {
		if value == nil {
			continue
		}
		value = explicitMoveSource(value)
		if reference, lends := value.(*ast.RefExpression); lends {
			value = reference.Value
		}
		typ, known := a.expressionTypes[value]
		if name, named := value.(*ast.Identifier); named && !known {
			symbol, _ := a.symbols.lookup(name.Value)
			typ = symbol.Type
		}
		if !typeContainsFunction(typ, map[string]bool{}) {
			continue
		}
		contents := a.containedReferenceOrigins(value)
		if !lendsArena(contents) || !a.mayResetLentArena(value) {
			continue
		}
		if !a.resetArenasIn(callee, contents, expressionToken(value)) {
			return false
		}
	}
	return true
}

// lendsArena reports a mutable borrow of an Arena among contents.
// Rules: rules/memory/arena.md — §§ 44, 68(3)-(4).
func lendsArena(contents map[string]localReferenceOrigin) bool {
	for _, origin := range contents {
		if lendsArena(origin.Contained) {
			return true
		}
		for _, place := range localOriginPlaces(origin) {
			if origin.Mutable && place.Type.Name == "Arena" {
				return true
			}
		}
	}
	return false
}
