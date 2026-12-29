package sema

import (
	"fmt"
	"maps"
	"slices"

	"sec/internal/ast"
)

// inferFunctionValueCall validates a canonical callable signature with the
// ordinary argument typing, ownership, borrow and spread pipeline, then commits
// argument and environment consumption after successful preparation. It records
// invocation/escape facts without inventing a named declaration or runtime target.
// Rules: rules/declarations/lambda-functions.md — §§4,7,8,11,30;
// rules/declarations/functions.md — §§9,13,28,37;
// rules/memory/borrowing.md — §15.4; copy_move.md — §8.2;
// rules/concurrency/cancellation.md — §24A(6)–(10).
func (a *Analyzer) inferFunctionValueCall(expr *ast.CallExpression, calleeType Type) (Type, expressionValue) {
	if calleeType.Kind == InvalidType {
		calleeType, _ = a.inferExpression(expr.Callee)
	}
	if calleeType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if calleeType.Kind != FunctionType || calleeType.FunctionReturnType == nil {
		a.addErrorAtToken(expr.Token, "cannot call %s", typeDisplayName(calleeType))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if callee, named := expr.Callee.(*ast.Identifier); named {
		if symbol, bound := a.symbols.lookup(callee.Value); bound && a.checkStaleArenaReference(symbol, callee.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
	}
	// MD-138 § 6(5): invoking through a declared callable type requires its
	// declared contract in the current context.
	a.recordCallableInvocationRequirements(calleeType, expr)
	function := callableParameterFunction(calleeType, expr)
	releaseNullContexts := a.bindNullArgumentContexts([]Function{function}, expr.Arguments)
	releaseDeferred := a.deferContextualArguments(expr.Arguments)
	defer releaseDeferred()
	argTypes, sourceArgs, prepared, runtimeSpreads, ok := a.callArgumentTypes(expr.Arguments, calleeType.FunctionVariadic)
	releaseNullContexts()
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !functionAcceptsCallArguments(function, len(argTypes), runtimeSpreads) {
		expected := fmt.Sprintf("%d", len(calleeType.FunctionParameterTypes))
		if calleeType.FunctionVariadic {
			expected = fmt.Sprintf("at least %d", len(calleeType.FunctionParameterTypes)-1)
		}
		a.addErrorAtToken(expr.Token, "function value expects %s arguments, got %d", expected, len(expr.Arguments))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !a.typeDeferredContextualArguments(function, sourceArgs, argTypes) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	for i, arg := range sourceArgs {
		argType := argTypes[i]
		if argType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		expected, parameterOK := functionTypeParameterForArgument(calleeType, i)
		if !parameterOK {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		// A call through a value passes arguments as a call of a declaration
		// does: interface views and shared reborrows (interfaces.md § 7.1;
		// borrowing.md § 15.3(2)).
		argType = a.contextualCallArgumentType(arg, argType, expected)
		if !sharedReferenceCallReborrow(expected, argType) && !a.canInitialize(expected, argType, arg) {
			a.addTypeMismatchError(expressionToken(arg), expected, argType, arg, "argument %d must be %s, got %s", i+1, typeDisplayName(expected), typeDisplayName(argType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
	}
	if !a.validateConsumingPackSpreads(function, expr) ||
		!a.validateCallArgumentOwnership(function, sourceArgs, prepared, expr) ||
		!a.validateCallArgumentBorrows(function, sourceArgs, prepared, expr) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !a.applyCallableInvocationAuthority(expr, calleeType) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if name, named := expr.Callee.(*ast.Identifier); named {
		if symbol, known := a.symbols.lookup(name.Value); known {
			a.recordDeferCapture(name.Value, symbol, name.Token)
		}
	}
	a.recordFunctionValueCall(expr, calleeType)
	a.recordFunctionValueCallEscapeFacts(expr, calleeType, sourceArgs, prepared)
	a.recordCallReferencePlans(function, sourceArgs, prepared)
	a.setFunctionValueReturnOrigin(expr, function, sourceArgs)
	a.recordStructuralCall(function, nil, sourceArgs, true, expr.Token)
	retaining := function
	retaining.Static = true
	retaining.EnvironmentStores = opaqueEnvironmentStores(retaining)
	if a.applyEnvironmentStores(expr, retaining, nil, sourceArgs) || a.keepInCalledEnvironment(expr.Callee, function, sourceArgs) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !a.applyClosureArenaResets(expr.Callee.String(), expr.Callee) || !a.applyCalleeArenaParameterResets(a.functionValueArenaResets(expr, function), nil, sourceArgs, prepared) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.markMovedCallArguments(function, sourceArgs, prepared, false)
	a.markConsumedPackSpreads(expr)

	return *calleeType.FunctionReturnType, expressionValue{Display: expr.String()}
}

// setFunctionValueReturnOrigin records what a reference returned by a function
// value may depend on: every argument that carries a reference and every
// borrow the called closure holds in its environment.
// Rules: rules/memory/borrowing.md — § 28(4); rules/memory/lifetime_analysis.md — § 14.7;
// rules/declarations/lambda-functions.md — § 23.
func (a *Analyzer) setFunctionValueReturnOrigin(expr *ast.CallExpression, function Function, args []ast.Expression) {
	delete(a.expressionReferenceOrigins, expr)
	function.Static = true
	setOpaqueReturnOrigin(&function)
	var origins []localReferenceOrigin
	if function.HasReturnOrigin {
		origins = append(origins, a.instantiateFunctionReturnOrigin(function.ReturnOrigin, args, nil, expr))
	}
	if mayHoldBorrow(function.ReturnType) {
		captured := a.referenceContentsForBinding(expr.Callee)
		for _, path := range slices.Sorted(maps.Keys(captured)) {
			origins = append(origins, captured[path])
		}
	}
	if len(origins) == 0 {
		return
	}
	origin := mergeLocalReferenceOrigins(origins, false)
	a.expressionReferenceOrigins[expr] = origin
	function.HasReturnOrigin, function.ReturnOrigin = true, origin
	a.recordCallReferenceFacts(expr, function, origin)
}
