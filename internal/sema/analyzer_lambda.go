package sema

import (
	"math/big"
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// inferLambdaExpression validates a lambda, constructs its capture environment
// in the enclosing callable, and analyzes its body under a distinct callable
// identity and lexical capture scope.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§13–21 explicit captures and lambda bodies
//   - rules/analysis/closure_analysis.md — "Callable creation"
//   - rules/analysis/call_graph.md — "Callable node" and "Call-site record"
//   - rules/control-flow/defer.md — §§3,16–18 independent invocation boundaries
func (a *Analyzer) inferLambdaExpression(expr *ast.LambdaExpression) (Type, expressionValue) {
	var returnType Type
	if inferred, spawnBlock := a.spawnBlockReturnTypes[expr]; spawnBlock {
		// MD-133: a value-returning spawn block's child callable has the T
		// inferred from its own explicit returns (spawn_block.go).
		returnType = inferred
	} else if a.spawnReturnProbe != nil && a.spawnReturnProbe.lambda == expr {
		// The return-candidate probe checks no return against a type.
		returnType = a.types["void"]
	} else {
		resolved, ok := a.resolveType(expr.ReturnType)
		if !ok {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		returnType = resolved
	}
	previousLambdaNode := a.currentLambdaNode
	a.currentLambdaNode = expr
	defer func() { a.currentLambdaNode = previousLambdaNode }()
	// A lambda is its own return and try boundary (grammar.md § 67A(4)).
	previousBlockFrames, previousBlockFrameBase := a.blockExpressionFrames, a.blockFrameBase
	a.blockExpressionFrames, a.blockFrameBase = nil, 0
	defer func() { a.blockExpressionFrames, a.blockFrameBase = previousBlockFrames, previousBlockFrameBase }()

	params := make([]Type, 0, len(expr.Parameters))
	modes := make([]bool, 0, len(expr.Parameters))
	variadic := false
	seenParams := map[string]lexer.Token{}
	for index, param := range expr.Parameters {
		if previous, exists := seenParams[param.Name.Value]; exists {
			a.addErrorAtTokenWithMetadataAndPrevious(param.Name.Token, previous, diagnostics.DuplicateLocalVariable,
				"Give each parameter a distinct name; a parameter list declares every name once (names_scopes_visibility.md).",
				"duplicate parameter %q", param.Name.Value)
			continue
		}
		a.checkConfusableInDomains(param.Name.Value, param.Name.Token, seenParams)
		seenParams[param.Name.Value] = param.Name.Token

		paramType, paramOK := a.resolveType(param.Type)
		if !paramOK {
			continue
		}
		// Lambda parameters obey the ordinary function parameter contracts.
		// Rules: rules/declarations/lambda-functions.md — §§4,30;
		// rules/declarations/functions.md — §§9,28,36.
		if paramType.Kind == VoidType || (param.Consuming && paramType.Kind == ReferenceType) ||
			(param.Variadic && (variadic || index != len(expr.Parameters)-1 || param.Consuming || paramType.Kind == ReferenceType)) {
			a.reportInvalidParameterMode(param.Name.Token, "invalid lambda parameter mode: consuming, reference and variadic modes must follow ordinary function rules")
			continue
		}
		a.rejectInterfaceByValueParameter(param.Name.Value, paramType, param.Type.Token)
		variadic = variadic || param.Variadic
		params = append(params, paramType)
		modes = append(modes, param.Consuming)
	}

	lambdaType := Type{
		Name:                       functionTypeName(params, returnType, CallableShared),
		Kind:                       FunctionType,
		FunctionParameterTypes:     params,
		FunctionReturnType:         &returnType,
		FunctionCapability:         CallableShared,
		FunctionParameterConsuming: modes,
		FunctionVariadic:           variadic,
		DeclarationToken:           expr.Token,
	}
	if len(params) != len(expr.Parameters) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	a.validateLambdaCaptureOwnership(expr)
	a.recordLambdaCaptureFacts(expr)
	a.noteClosureEnvironment(expr)
	a.recordLambdaCallableIdentity(expr)
	lambdaCallable := CallableID("")
	if identity, exists := a.resolvedCallableIdentities[expr]; exists {
		lambdaCallable = a.callGraph.addClosureCallable(identity, a.currentModule)
	}

	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousMoveReasons := a.availabilityStates
	previousFunctionName := a.currentFunctionName
	previousCallable := a.currentCallable
	previousFunctionReturn := a.currentFunctionReturn
	previousInFunctionBody := a.inFunctionBody
	previousInLambda := a.inLambda
	previousLambdaOuterSymbols := a.lambdaOuterSymbols
	previousLoopDepth := a.loopDepth
	previousTest := a.currentTest
	previousEnvironment := a.lambdaEnvironment
	previousParameters := a.lambdaParameters
	previousBorrows := a.borrows
	environment := &lambdaEnvironmentState{owned: map[string]bool{}}

	// rules/declarations/lambda-functions.md, capture eligibility; correction11.md
	// separates enclosing locals from ordinary module/type lookup. Non-local
	// declarations remain directly visible and cannot be captured.
	captureCandidates := map[string]Symbol{}
	// A child layer hides the enclosing locals instead of copying every
	// module-level symbol (symbolTable).
	a.symbols = previousSymbols.child()
	a.constInts = map[string]*big.Int{}
	a.assigned = map[string]bool{}
	a.availabilityStates = copyAvailabilityStates(previousMoveReasons)
	for _, capture := range expr.Captures {
		if capture.Name != nil {
			clearRootPlaceStateMaps(a.availabilityStates, capture.Name.Value)
		}
	}
	for name, symbol := range previousSymbols.all() {
		if symbol.Local {
			captureCandidates[name] = symbol
			a.symbols.del(name)
			continue
		}
		a.assigned[name] = previousAssigned[name]
		if value, ok := previousConstInts[name]; ok {
			a.constInts[name] = new(big.Int).Set(value)
		}
	}
	a.currentFunctionName = "lambda"
	a.currentFunctionReturn = returnType
	a.inFunctionBody = true
	previousTryHandlerDepth := a.tryHandlerDepth
	a.tryHandlerDepth = 0
	a.inLambda = true
	a.lambdaOuterSymbols = captureCandidates
	a.loopDepth = 0
	previousLoopStarts, previousLoopEntry := a.loopStarts, a.unavailableAtLoopEntry
	a.loopStarts, a.unavailableAtLoopEntry = nil, nil
	defer func() { a.loopStarts, a.unavailableAtLoopEntry = previousLoopStarts, previousLoopEntry }()
	// A lambda declared inside a test is its own callable boundary. Its return
	// statements follow the declared lambda return type, not test-return rules.
	// The body of testing.Run is a nested invocation of the same test: the
	// testing operations, try propagation and terminations inside it act on
	// the subtest (testing.md § 22.4).
	a.currentTest = a.subtestBodies[expr]
	defer func() {
		a.symbols = previousSymbols
		a.constInts = previousConstInts
		a.assigned = previousAssigned
		a.availabilityStates = previousMoveReasons
		a.currentFunctionName = previousFunctionName
		a.currentCallable = previousCallable
		a.currentFunctionReturn = previousFunctionReturn
		a.inFunctionBody = previousInFunctionBody
		a.tryHandlerDepth = previousTryHandlerDepth
		a.inLambda = previousInLambda
		a.lambdaOuterSymbols = previousLambdaOuterSymbols
		a.loopDepth = previousLoopDepth
		a.currentTest = previousTest
		a.lambdaEnvironment = previousEnvironment
		a.lambdaParameters = previousParameters
		a.borrows = previousBorrows
	}()

	a.lambdaEnvironment = environment
	// A capture name inside the body denotes the environment field or the
	// borrow taken at construction, not the outer Place: outer borrows of
	// that root were checked when the closure was built (§23).
	a.borrows = copyBorrows(previousBorrows)
	captured := map[string]bool{}
	for _, capture := range expr.Captures {
		if capture.Name != nil {
			delete(a.borrows, capture.Name.Value)
			captured[capture.Name.Value] = true
		}
	}
	a.closureVisibleBorrows(captured)
	a.defineLambdaCaptures(expr, captureCandidates, previousAssigned)
	defer a.enterIndependentDeferScope()()
	// Environment construction executes in the enclosing callable. Only the
	// lambda body itself changes the active call-graph caller.
	a.currentCallable = lambdaCallable
	a.lambdaParameters = nil

	for i, param := range expr.Parameters {
		mutableBinding := !param.Ref && !param.MutableRef && params[i].Kind != ReferenceType
		bindingType := params[i]
		if param.Variadic {
			bindingType, mutableBinding = NewVariadicPackType(bindingType), false
		}
		if capture, conflicting := lambdaCaptureNamed(expr, param.Name.Value); conflicting {
			a.addErrorAtTokenWithMetadataAndPrevious(capture.Name.Token, param.Name.Token, diagnostics.DuplicateLocalVariable,
				"Captures and parameters share the scope of the lambda body: rename the parameter, or remove the capture.",
				"capture %s conflicts with lambda parameter %s", param.Name.Value, param.Name.Value)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !a.defineSymbol(param.Name.Value, bindingType, mutableBinding, param.Name.Token) {
			continue
		}
		a.assigned[param.Name.Value] = true
		a.lambdaParameters = append(a.lambdaParameters, lambdaParameter(param, params[i]))
		if !param.Variadic {
			a.recordReferenceParameterFacts(lambdaParameter(param, params[i]))
		}
	}

	endExposure := a.exposeConstantWrites(expr.Parameters, expr.Body)
	a.analyzeBlockStatements(expr.Body)
	endExposure()

	if !a.blockDefinitelyReturns(expr.Body) && returnType.Kind != VoidType {
		a.addErrorAtToken(expr.Token, "%s must return %s", a.lambdaReturnSubject(), typeDisplayName(returnType))
	}

	// §§9, 20, 27–28: the callable capability and the closure's
	// move-only environment follow from how the body used its environment.
	capability := environment.inferredCapability()
	lambdaType.FunctionCapability = capability
	// MD-138 § 6: a declared clause is the lambda's requirement identity;
	// otherwise its body's inferred summary, resolved after inference.
	if declared := normalizedRequirementClause(expr.ExecutionRequirements); declared != nil {
		lambdaType.FunctionRequirements = declared
	} else if identity, exists := a.resolvedCallableIdentities[expr]; exists {
		lambdaType.FunctionRequirementBody = identity.Body
	}
	lambdaType.Name = typeDisplayName(lambdaType)
	lambdaType.FunctionEnvironmentMoveOnly = environment.environmentMoveOnly()
	return lambdaType, expressionValue{Display: expr.String()}
}

// lambdaCaptureNamed finds the capture that gives the lambda body a name.
// Rules: rules/declarations/lambda-functions.md — §§ 14, 34.
func lambdaCaptureNamed(expr *ast.LambdaExpression, name string) (ast.LambdaCapture, bool) {
	for _, capture := range expr.Captures {
		if capture.Name != nil && capture.Name.Value == name {
			return capture, true
		}
	}
	return ast.LambdaCapture{}, false
}
