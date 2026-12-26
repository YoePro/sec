package sema

import (
	"reflect"
	"slices"

	"sec/internal/ast"
)

// inferFunctionReferenceSummaries solves recursive reference-return origins in
// bounded deterministic rounds, publishing Unknown if refinement is exhausted.
// Rules: rules/compiler/compiler_analysis.md — §14(1–3), §15(3–5);
// rules/memory/lifetime_analysis.md — §28 "Separate compilation and summaries", §28.3 "Recursive calls".
func (a *Analyzer) inferFunctionReferenceSummaries(program *ast.Program) analysisStepResult {
	functionCount := 0
	for _, overloads := range a.functions {
		functionCount += len(overloads)
	}
	getters := a.referenceGetters(program)
	functionCount += len(getters)
	if functionCount == 0 {
		return analysisStepResult{Converged: true}
	}
	a.summaryPass = true
	a.referenceSummaryGrowth = nil
	defer func() {
		a.summaryPass = false
		a.referenceSummaryRound = nil
		a.referenceSummaryPending = nil
	}()
	// One round per callable of a chain, and the rounds that let a recursion
	// grow, widen and prove itself stable.
	iterationLimit := functionCount + 1 + referenceSummaryGrowthLimit
	if configured := a.analysisBudget.MaxSummaryIterations; configured > 0 && configured < iterationLimit {
		iterationLimit = configured
	}
	result := runAnalysisFixedPoint(iterationLimit, func() bool {
		before := copyFunctionReferenceSummaries(a.functions)
		gettersBefore := getterSummaries(getters)
		a.referenceSummaryRound = a.referenceSummaryRoundInputs(program, before)
		a.referenceSummaryPending = map[ast.Expression]bool{}
		a.analyzeFunctionBodies(program)
		a.analyzeImplBodies(program)
		return !functionReferenceSummariesEqual(before, a.functions) ||
			!functionReferenceSummariesEqual(map[string][]Function{"": gettersBefore}, map[string][]Function{"": getterSummaries(getters)})
	}, func() {
		a.widenFunctionReferenceSummaries()
		finishGetterSummaries(getters, true)
	})

	a.finishPendingReferenceSummaries()
	finishGetterSummaries(getters, false)
	return result
}

// widenFunctionReferenceSummaries preserves soundness when an interactive
// resource limit is reached: unresolved reference-returning calls become
// unknown rather than retaining a potentially incomplete proof.
// Rules: rules/compiler/compiler_analysis.md — §14(2–3), §15(3–5).
func (a *Analyzer) widenFunctionReferenceSummaries() {
	for name, overloads := range a.functions {
		for index := range overloads {
			// An unresolved Arena parameter summary may Reset every Arena
			// parameter it receives.
			overloads[index].ArenaParameterResets = arenaReferenceParameterIndexes(overloads[index])
			overloads[index].ArenaPlaceResets = a.arenaHolderRoots(overloads[index])
			overloads[index].rawAddress = nil
			unknown := unknownCallable()
			overloads[index].returnedCallables = &unknown
			overloads[index].EnvironmentStores = opaqueEnvironmentStores(overloads[index])
			if !mayHoldBorrow(producedType(overloads[index])) {
				continue
			}
			overloads[index].HasReturnOrigin = true
			overloads[index].ReturnOrigin = localReferenceOrigin{Unknown: true, Ambiguous: true}
		}
		a.functions[name] = overloads
	}
}

// copyFunctionReferenceSummaries detaches return origins for round comparison.
// Rules: rules/compiler/compiler_analysis.md — §14(2); rules/memory/lifetime_analysis.md — §28 "Separate compilation and summaries", §28.3 "Recursive calls".
func copyFunctionReferenceSummaries(functions map[string][]Function) map[string][]Function {
	out := make(map[string][]Function, len(functions))
	for name, overloads := range functions {
		out[name] = make([]Function, len(overloads))
		for index, function := range overloads {
			function.ReturnOrigin = cloneLocalReferenceOrigin(function.ReturnOrigin)
			function.ArenaParameterResets = append([]int(nil), function.ArenaParameterResets...)
			function.EnvironmentStores = slices.Clone(function.EnvironmentStores)
			function.ArenaPlaceResets = slices.Clone(function.ArenaPlaceResets)
			out[name][index] = function
		}
	}
	return out
}

// functionReferenceSummariesEqual compares semantic origin facts, not pass progress.
// Rules: rules/compiler/compiler_analysis.md — §14(2); rules/memory/lifetime_analysis.md — §28 "Separate compilation and summaries", §28.3 "Recursive calls".
func functionReferenceSummariesEqual(left, right map[string][]Function) bool {
	if len(left) != len(right) {
		return false
	}
	for name, leftOverloads := range left {
		rightOverloads, ok := right[name]
		if !ok || len(leftOverloads) != len(rightOverloads) {
			return false
		}
		for index, leftFunction := range leftOverloads {
			rightFunction := rightOverloads[index]
			if leftFunction.HasReturnOrigin != rightFunction.HasReturnOrigin {
				return false
			}
			if leftFunction.HasReturnOrigin && !sameReferenceOrigin(leftFunction.ReturnOrigin, rightFunction.ReturnOrigin) {
				return false
			}
			if !reflect.DeepEqual(leftFunction.returnedCallables, rightFunction.returnedCallables) {
				return false
			}
			if !leftFunction.rawAddress.equal(rightFunction.rawAddress) {
				return false
			}
			if !slices.Equal(leftFunction.EnvironmentStores, rightFunction.EnvironmentStores) {
				return false
			}
			if !slices.Equal(leftFunction.ArenaPlaceResets, rightFunction.ArenaPlaceResets) {
				return false
			}
			if !equalIntSlices(leftFunction.ArenaParameterResets, rightFunction.ArenaParameterResets) {
				return false
			}
		}
	}
	return true
}
