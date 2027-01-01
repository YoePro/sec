package sema

import (
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Rules:
//   - rules/analysis/closure_analysis.md — §§ 29-33, 35-36, 40, 53
//   - rules/analysis/call_graph.md — "Function values", "Open callable contract"

// recordReturnedCallables joins one returned value into what the current
// function returns.
// Rules: rules/analysis/closure_analysis.md — §§ 30-33.
func (a *Analyzer) recordReturnedCallables(expr ast.Expression, channel string) {
	if a.inLambda || expr == nil || !typeHoldsCallable(producedType(a.currentFunctionMetadata)) {
		return
	}
	contents := callableContents{Parts: map[string]callableFlow{}}
	if channel == "" || a.holdsCallable(expr) {
		contents.addAll(channel, a.callableContentsOf(expr))
	}
	if contents.Pending {
		return
	}
	if a.currentReturnedCallables == nil {
		a.currentReturnedCallables = &callableContents{Parts: map[string]callableFlow{}}
	}
	a.currentReturnedCallables.addAll("", contents)
}

// returnedCallables finishes the summary of the current function. A function
// that returns nothing yet stays without one.
// Rules: rules/analysis/closure_analysis.md — §§ 36, 40.
func (a *Analyzer) returnedCallables() *callableContents {
	if a.currentReturnedCallables == nil {
		return nil
	}
	contents := a.resolveLocalCallables(*a.currentReturnedCallables)
	if contents.Pending {
		return nil
	}
	return &contents
}

// recordCalledCallables applies what function returns to the arguments of one
// call.
// Rules: rules/analysis/closure_analysis.md — §§ 30(4)-(5), 31(3), 33.
func (a *Analyzer) recordCalledCallables(call *ast.CallExpression, function Function, args []ast.Expression) {
	delete(a.callableExpressions, call)
	if !typeHoldsCallable(producedType(function)) {
		return
	}
	contents := unknownCallable()
	summary := function.returnedCallables
	if a.summaryPass {
		if input, local := a.referenceSummaryRound[sourceTokenLocation(function.Token)]; local {
			summary = input.returnedCallables
			if summary == nil {
				summary = &callableContents{Pending: true}
			}
		}
	}
	if summary != nil {
		contents = a.instantiateCallables(*summary, args)
	}
	a.keepCallables(call, contents)
}

// keepCallables publishes what the value of a compound expression may be.
// Rules: rules/analysis/closure_analysis.md — §§ 16, 36.
func (a *Analyzer) keepCallables(expr ast.Expression, contents callableContents) {
	if a.callableExpressions == nil {
		a.callableExpressions = map[ast.Expression]callableContents{}
	}
	a.callableExpressions[expr] = contents
}

// instantiateCallables replaces the parameters of a summary by the arguments
// of a call.
// Rules: rules/analysis/closure_analysis.md — §§ 30(4), 31(3).
func (a *Analyzer) instantiateCallables(summary callableContents, args []ast.Expression) callableContents {
	out := callableContents{Pending: summary.Pending, Parts: map[string]callableFlow{}}
	for path, flow := range summary.Parts {
		out.add(path, callableFlow{Unknown: flow.Unknown, Bodies: flow.Bodies})
		for _, source := range flow.Sources {
			position, below := strings.TrimPrefix(source, callableParameter), ""
			if cut := strings.IndexAny(position, ".["); cut >= 0 {
				position, below = position[:cut], position[cut:]
			}
			index, err := strconv.Atoi(position)
			if err != nil || index < 0 || index >= len(args) {
				out.add(path, callableFlow{Unknown: true})
				continue
			}
			out.addAll(path, a.callableContentsOf(args[index]).part(below))
		}
	}
	return out
}

// bindPayloadCallables gives a payload binding what the matched value holds in
// that payload.
// Rules: rules/analysis/closure_analysis.md — § 28.
func (a *Analyzer) bindPayloadCallables(name string, subject ast.Expression, path string) {
	symbol, found := a.symbols.lookup(name)
	if name == "" || !found || !typeHoldsCallable(symbol.Type) {
		return
	}
	contents := a.callableContentsOf(subject).part(path)
	symbol.callables = &contents
	a.symbols.set(name, symbol)
}

// recordTryCallables joins the payload a try unwraps with the values of its
// handlers.
// Rules: rules/analysis/closure_analysis.md — §§ 25, 28; rules/errors/errorhandling.md — §§ 9, 21-22.
func (a *Analyzer) recordTryCallables(expr *ast.TryExpression, success Type) {
	delete(a.callableExpressions, expr)
	if a.statementTries[expr] || !typeHoldsCallable(success) {
		return
	}
	path := ".Ok"
	switch protected := a.expressionTypes[expr.Expression]; {
	case protected.Kind == UnionType && protected.Name == "Option":
		path = ".Some"
	case protected.Kind != ResultType:
		path = ""
	}
	contents := callableContents{Parts: map[string]callableFlow{}}
	contents.addAll("", a.callableContentsOf(expr.Expression).part(path))
	for _, handler := range a.resolvedTryPlans[expr].Handlers {
		if handler.Flow != TryHandlerProducesValue {
			continue
		}
		source := expr.Handlers[handler.SourceIndex]
		value := source.Body
		if source.BlockBody != nil {
			value, _ = tryHandlerBlockValue(source.BlockBody)
		}
		if value == nil {
			contents = unknownCallable()
			break
		}
		contents.addAll("", a.callableContentsOf(value))
	}
	a.keepCallables(expr, contents)
}

// recordArmCallables keeps what the value of a match arm may be while the
// bindings of the arm are in scope.
// Rules: rules/analysis/closure_analysis.md — §§ 25, 28.
func (a *Analyzer) recordArmCallables(arm *ast.MatchArm, value ast.Expression, typ Type) {
	delete(a.callableArms, arm)
	if !typeHoldsCallable(typ) {
		return
	}
	if a.callableArms == nil {
		a.callableArms = map[*ast.MatchArm]callableContents{}
	}
	a.callableArms[arm] = a.callableContentsOf(value)
}

// recordMatchCallables joins the values of the arms. An arm that yields no
// recorded value leaves the result unknown.
// Rules: rules/analysis/closure_analysis.md — § 25.
func (a *Analyzer) recordMatchCallables(expr *ast.MatchExpression, result Type) {
	delete(a.callableExpressions, expr)
	if !typeHoldsCallable(result) {
		return
	}
	contents := callableContents{Parts: map[string]callableFlow{}}
	for _, arm := range expr.Arms {
		value, known := a.callableArms[arm]
		if !known {
			value = unknownCallable()
		}
		contents.addAll("", value)
	}
	a.keepCallables(expr, contents)
}

// pendingFunctionValueCall is a call through a value whose bodies are known
// once the calling function, or every function, has been seen.
type pendingFunctionValueCall struct {
	caller    CallableID
	call      *ast.CallExpression
	callee    Type
	flow      callableFlow
	open      CallableTargetSet
	execution CallExecutionRelation
}

// deferFunctionValueCall queues a call whose callee may only be bodies of this
// program. It declines a callee the caller of this function supplies.
// Rules: rules/analysis/closure_analysis.md — §§ 35, 39; rules/analysis/call_graph.md — "Function values".
func (a *Analyzer) deferFunctionValueCall(call *ast.CallExpression, calleeType Type, open CallableTargetSet, execution CallExecutionRelation) bool {
	contents := a.callableContentsOf(call.Callee)
	flow, known := contents.Parts[""]
	if !known || contents.Pending || flow.Unknown || len(flow.Bodies)+len(flow.Sources) == 0 ||
		slices.ContainsFunc(flow.Sources, func(source string) bool { return !strings.HasPrefix(source, callableLocal) }) {
		return false
	}
	a.pendingFunctionValueCalls = append(a.pendingFunctionValueCalls, pendingFunctionValueCall{
		caller: a.currentCallable, call: call, callee: calleeType, flow: flow, open: open, execution: execution,
	})
	return true
}

// resolvePendingLocalCalls replaces the bindings of the function that ends
// here in the calls it queued since start.
// Rules: rules/analysis/closure_analysis.md — § 39.
func (a *Analyzer) resolvePendingLocalCalls(start int) {
	for index := start; index < len(a.pendingFunctionValueCalls); index++ {
		pending := &a.pendingFunctionValueCalls[index]
		if len(pending.flow.Sources) != 0 {
			resolved := a.resolveLocalCallables(callableContents{Parts: map[string]callableFlow{"": pending.flow}})
			pending.flow = resolved.Parts[""]
			pending.flow.Unknown = pending.flow.Unknown || resolved.Pending
		}
	}
}

// linkFunctionValueCalls connects the queued calls when every body has its
// node in the call graph.
// Rules: rules/analysis/closure_analysis.md — §§ 18-19, 35, 67.
func (a *Analyzer) linkFunctionValueCalls() {
	caller, reachable := a.currentCallable, a.callGraphPathReachable
	defer func() { a.currentCallable, a.callGraphPathReachable = caller, reachable }()
	a.callGraphPathReachable = true
	for _, pending := range a.pendingFunctionValueCalls {
		a.currentCallable = pending.caller
		if targets, closed := a.closedCallableTargets(pending.flow); closed {
			a.callGraph.addTargetSetCall(pending.caller, targets, pending.call.Token, CallDispatchFunctionValue, pending.execution)
			a.publishCallableTargets(pending.call.Callee, targets)
			continue
		}
		for _, body := range pending.flow.Bodies {
			if _, exists := a.callGraph.bodyNodes[body]; exists && !slices.Contains(pending.open.KnownTargets, body) {
				pending.open.KnownTargets = append(pending.open.KnownTargets, body)
			}
		}
		slices.Sort(pending.open.KnownTargets)
		a.recordOpenFunctionValueCall(pending.call.Token, pending.callee, pending.open, pending.execution)
	}
	a.pendingFunctionValueCalls = nil
}

// closedCallableTargets is the closed set of a flow that names every
// alternative by a body of this program.
// Rules: rules/analysis/closure_analysis.md — §§ 18.1-18.2, 19.
func (a *Analyzer) closedCallableTargets(flow callableFlow) (CallableTargetSet, bool) {
	if flow.Unknown || len(flow.Sources) != 0 || len(flow.Bodies) == 0 {
		return CallableTargetSet{}, false
	}
	for _, body := range flow.Bodies {
		if _, exists := a.callGraph.bodyNodes[body]; !exists {
			return CallableTargetSet{}, false
		}
	}
	return CallableTargetSet{KnownTargets: slices.Clone(flow.Bodies), IsClosed: true}, true
}

// publishCallableTargets refines the recorded targets of a called value.
// Rules: rules/analysis/closure_analysis.md — §§ 18-19, 35.
func (a *Analyzer) publishCallableTargets(callee ast.Expression, targets CallableTargetSet) {
	fact, recorded := a.resolvedCallableTargets[callee]
	if !recorded || fact.ambiguous {
		return
	}
	fact.targets = cloneCallableTargetSet(targets)
	a.resolvedCallableTargets[callee] = fact
}

// recordOpenFunctionValueCall records an invocation whose targets are not all
// known.
// Rules: rules/analysis/call_graph.md — "Open callable contract"; rules/analysis/closure_analysis.md — § 52.
func (a *Analyzer) recordOpenFunctionValueCall(source lexer.Token, calleeType Type, targets CallableTargetSet, execution CallExecutionRelation) {
	a.callGraph.addTargetSetCall(a.currentCallable, targets, source, CallDispatchFunctionValue, execution)
	// rules/foundations/attributes.md § 68(8): a named function type's
	// declared effect guarantees describe invocation through it; every
	// introduced value proved them (validateNamedFunctionTypeIntroductions).
	if sameStackExecution(execution) && len(calleeType.FunctionEffectGuarantees) > 0 {
		a.recordInterfaceInvocationEffects(a.currentCallable, calleeType.FunctionEffectGuarantees, source)
		return
	}
	// rules/errors/panic.md § 21(3)–(4): an unknown target's panic
	// behavior is unknown, which is never positive @noPanic proof.
	if sameStackExecution(execution) {
		a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicUnknownCallee, Source: source})
		// rules/memory/allocation.md § 24(6): its allocation behavior is
		// unknown as well. A C function pointer has the C ABI, which cannot
		// carry a Sec allocation context (P19 § 64).
		a.callGraph.addArenaEffect(a.currentCallable, ArenaEffectSite{Kind: ArenaEffectUnknownCallee, Source: source, UnknownAllocation: true,
			OpenDispatch: calleeType.Kind != ForeignFunctionType})
		// rules/concurrency/blocking.md "Call graph analysis": and its
		// blocking behavior.
		a.recordUnknownBlockingCallee(source)
	}
}
