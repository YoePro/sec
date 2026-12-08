package sema

import "sec/internal/ast"

// inferSpawnExpression validates the child callable/result and execution-bound
// guard dependencies before committing ownership across the execution boundary.
// Rules: rules/concurrency/spawn.md — "Result type", "Ownership transfer", "Captures and callable values";
// rules/concurrency/tasks.md — §4(1–7); rules/concurrency/mutex.md — §§39–40;
// rules/memory/transferability.md — §§15,17–18.
func (a *Analyzer) inferSpawnExpression(expr *ast.SpawnExpression) (result Type, value expressionValue) {
	errorsBefore := len(a.errors)
	child := expr.Value
	defer func() {
		// Only successful semantic creation typing can explain a child handle.
		// This applies uniformly when another creation kind is implemented.
		if result.Kind == ResultType && len(result.TypeArgs) == 2 && len(result.TypeArgs[0].TypeArgs) == 1 {
			a.explainVoidSpawnDiscard(expr, result.TypeArgs[0].TypeArgs[0], errorsBefore)
			a.recordSpawnResult(expr, result)
			a.recordSpawnArenaRetention(expr)
			a.recordSpawnBorrows(expr)
			if len(a.errors) == errorsBefore {
				a.recordSpawnTransferFacts(expr, child)
			}
		}
	}()
	if expr.Body != nil {
		taskOrThread := expr.Kind == "" || expr.Kind == "task" || expr.Kind == "thread"
		if !spawnBlockHasValueReturn(expr.Body) && taskOrThread {
			// Reuse the independent lambda scope/control-flow boundary without
			// mutating the source AST or treating a final call as a return.
			child = voidSpawnCallable(expr)
		} else if taskOrThread {
			// MD-133: infer T from the body's own explicit returns, then
			// analyze the child as a callable returning T.
			valueChild, inferred := a.valueSpawnCallable(expr)
			if !inferred {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			child = valueChild
		} else {
			// rules/concurrency/spawn.md §2(2–3), grammar.md §89: block syntax
			// is canonical even while its capture/child-body lowering is absent.
			a.reportCapabilityUnavailable(expr.Token,
				"This block is valid spawn syntax. Void task/thread blocks are supported; value-returning block inference and process creation are not implemented yet. Use an explicitly typed callable for a value-returning task/thread.",
				"compiler capability unavailable: spawned block body for %s", expr.Kind)
			a.withCancellableContext(func() {
				a.analyzeBlockStatements(expr.Body)
			})
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
	}
	if child == nil {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	// rules/foundations/grammar.md §89; rules/tooling/diagnostics.md —
	// recovery: the parser already diagnosed a missing operand. In an LSP
	// recovery tree it must not become a second callable-shape diagnostic.
	if _, invalid := child.(*ast.InvalidExpression); invalid {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	switch child.(type) {
	case *ast.CallExpression, *ast.LambdaExpression:
	default:
		a.addErrorAtToken(expressionToken(child), "spawn requires a callable expression")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	execution, graphSpawn := spawnExecutionRelation(expr.Kind)
	previousMoved, previousReasons := copyMoved(a.moved), copyAvailabilityStates(a.availabilityStates)
	previousBorrows := copyBorrows(a.borrows)
	configurationCommitted := false
	if expr.Configuration != nil {
		// threads.md §20: invalid source preparation must not leave either
		// the configuration or child arguments spuriously consumed.
		defer func() {
			if !configurationCommitted {
				a.moved, a.availabilityStates, a.borrows = previousMoved, previousReasons, previousBorrows
			}
		}()
	}
	configurationFunction, configurationValid := a.prepareThreadConfiguration(expr)
	if !configurationValid {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	spawnedType, _ := a.inferSpawnValue(child, execution, graphSpawn)
	if spawnedType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	returnType := spawnedType
	if _, lambda := child.(*ast.LambdaExpression); lambda {
		// A lambda is the child callable; a call returning a function instead
		// has that function value as its child result (spawn.md, "Result type").
		if spawnedType.Kind != FunctionType || spawnedType.FunctionReturnType == nil {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		returnType = *spawnedType.FunctionReturnType
	}
	if a.checkMutexGuardSpawn(expr, returnType) {
		a.moved, a.availabilityStates, a.borrows = previousMoved, previousReasons, previousBorrows
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	switch expr.Kind {
	case "", "task":
		return a.taskSpawnResultType(returnType), expressionValue{Display: expr.String()}
	case "thread":
		if !a.consumeThreadConfiguration(expr, configurationFunction) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		configurationCommitted = true
		// rules/concurrency/threads.md §§3,26,53: inferred owners retain
		// the same canonical identity as declared Thread[T] parameters.
		return a.threadSpawnResultType(returnType), expressionValue{Display: expr.String()}
	case "process":
		a.reportCapabilityUnavailable(expr.Token, "Processes are launched through the process library facility until spawn process is implemented.", "spawn process is not implemented yet")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	default:
		a.addErrorAtToken(expr.Token, "unknown spawn kind %s", expr.Kind)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
}

// inferSpawnValue records the child execution relation while resolving the
// callable in its cancellable execution context, preserving its complete result.
// Rules: rules/concurrency/spawn.md — §§3,16; rules/concurrency/cancellation.md — §§19–23.
func (a *Analyzer) inferSpawnValue(expr ast.Expression, execution CallExecutionRelation, graphSpawn bool) (Type, expressionValue) {
	call, isCall := expr.(*ast.CallExpression)
	if !isCall {
		typ, value := a.inferExpressionInCancellableContext(expr)
		if typ.Kind != InvalidType {
			a.recordSpawnExecutionRequirements(typ, expressionToken(expr), execution)
		}
		if graphSpawn && typ.Kind != InvalidType && !a.summaryPass && a.callGraphPathReachable {
			if identity, known := a.callableIdentityForExpression(expr); known {
				dispatch := CallDispatchFunctionValue
				if identity.HasEnvironment {
					dispatch = CallDispatchClosure
				}
				a.callGraph.addTargetSetCall(a.currentCallable, identity.Targets, expressionToken(expr), dispatch, execution)
			}
		}
		return typ, value
	}
	previousCall := a.spawnCallExpression
	previousExecution := a.spawnCallExecution
	a.spawnCallExpression = call
	a.spawnCallExecution = execution
	defer func() {
		a.spawnCallExpression = previousCall
		a.spawnCallExecution = previousExecution
	}()
	return a.inferExpressionInCancellableContext(expr)
}

// taskSpawnResultType preserves creation failure outside the complete child
// return type, using the same canonical generic identities as declarations.
// TaskSpawnError is independent of the child TaskOutcome and application E.
// Rules: rules/concurrency/tasks.md — §4(1–7);
// rules/concurrency/spawn.md — §3(1–10).
func (a *Analyzer) taskSpawnResultType(result Type) Type {
	owner := a.intrinsicGenericType("Task", result)
	return a.intrinsicGenericType("Result", owner, a.types["TaskSpawnError"])
}

// threadSpawnResultType preserves the independent creation-failure layer
// around the complete child result, including an application Result payload.
// Rules: rules/concurrency/threads.md — §2(1–6), §19;
// rules/concurrency/spawn.md — §3(1–10).
func (a *Analyzer) threadSpawnResultType(result Type) Type {
	owner := a.intrinsicGenericType("Thread", result)
	return a.intrinsicGenericType("Result", owner, a.types["ThreadSpawnError"])
}
