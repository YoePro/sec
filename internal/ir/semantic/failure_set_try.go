package semantic

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// failureRouter is active while the protected expression of a failure-set try
// is built. Each Sema-recorded failure point that fails branches to the
// failure edge of its error type with the typed error value, so the first
// failing point in evaluation order leaves the protected expression and later
// points are never evaluated.
type failureRouter struct {
	points map[ast.Expression]sema.TryFailurePoint
	routed map[ast.Expression]bool
	// contracts are the ConversionError.Contract points of fixed-scale
	// T op T operators, which share their expression with the operator's
	// ArithmeticError point (MD-049 § 15(4)); routedContracts marks those
	// the lowering routed.
	contracts       map[ast.Expression]sema.TryFailurePoint
	routedContracts map[ast.Expression]bool
	targets         []*failureTarget
	// chain holds the intermediate Result receivers of a protected call chain;
	// buildExpr routes each one's Err and continues with its Ok value.
	chain map[ast.Expression]bool
	// temporaryBase is the number of full-expression temporaries that
	// predate the protected expression; younger ones are live only on the
	// path inside it and end on each failure edge that leaves it.
	temporaryBase int
	// update is the compound update of a constrained target whose contract
	// check is the only point of this router.
	update *ast.AssignmentStatement
}

// failureTarget is the failure edge of one member error type of the set.
type failureTarget struct {
	errorType TypeID
	block     *Block
	value     ValueID
}

// failurePoint reports whether expr is a failure point of the active
// failure-set try.
func (fb *functionBuilder) failurePoint(expr ast.Expression) (sema.TryFailurePoint, bool) {
	if fb.failures == nil || expr == nil {
		return sema.TryFailurePoint{}, false
	}
	point, ok := fb.failures.points[expr]
	return point, ok
}

// contractFailurePoint reports the ConversionError.Contract point of a
// fixed-scale operator expression in the active failure-set try.
// Rules: rules/errors/errorhandling.md — failure-set try; rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md §15(4); rules/compiler/semantic_ir.md — failure routing.
func (fb *functionBuilder) contractFailurePoint(expr ast.Expression) (sema.TryFailurePoint, bool) {
	if fb.failures == nil || expr == nil {
		return sema.TryFailurePoint{}, false
	}
	point, ok := fb.failures.contracts[expr]
	return point, ok
}

// routeContractFailure routes a fixed-scale contract violation of expr to
// the failure edge of its ConversionError value without marking the
// operator's own arithmetic point as routed.
// Rules: rules/errors/errorhandling.md — failure-set try; rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md §15(4); rules/compiler/semantic_ir.md — failure routing.
func (fb *functionBuilder) routeContractFailure(expr ast.Expression, errorValue builtValue, loc Location) {
	router := fb.failures
	arithmetic, had := router.routed[expr]
	fb.routeFailure(expr, errorValue, loc)
	if had {
		router.routed[expr] = arithmetic
	} else {
		delete(router.routed, expr)
	}
	router.routedContracts[expr] = true
}

// routeFailure branches from the current block to the failure edge of the
// error value's type and terminates the current block.
func (fb *functionBuilder) routeFailure(expr ast.Expression, errorValue builtValue, loc Location) {
	router := fb.failures
	var target *failureTarget
	for _, candidate := range router.targets {
		if candidate.errorType == errorValue.typ {
			target = candidate
		}
	}
	// The owned temporaries the protected expression created so far (an
	// intermediate receiver's Ok value) end on this failure edge, youngest
	// first; the shared failure target sees only the older ones
	// (destruction.md § 8(3), (7)).
	if inside := fb.temporaries[min(router.temporaryBase, len(fb.temporaries)):]; len(inside) != 0 {
		if err := fb.destroyTemporaries(inside); err != nil && fb.temporaryError == nil {
			fb.temporaryError = err
		}
	}
	if target == nil {
		block := fb.newBlock()
		parameter := fb.newValue(errorValue.typ, OwnershipImmediate, loc)
		block.Parameters = []Value{parameter}
		target = &failureTarget{errorType: errorValue.typ, block: block, value: parameter.ID}
		router.targets = append(router.targets, target)
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: target.block.ID, Arguments: []ValueID{errorValue.id}}}, Location: loc})
	fb.current = nil
	router.routed[expr] = true
}

// outOfBoundsError materializes IndexError.OutOfBounds of the resolved index
// error type.
func (fb *functionBuilder) outOfBoundsError(errorType sema.Type, token lexer.Token) (builtValue, error) {
	typ, err := fb.owner.internType(errorType)
	if err != nil {
		return builtValue{}, err
	}
	definition, ok := fb.owner.enumDefinition(typ)
	if !ok {
		return builtValue{}, fb.unsupported("IndexError enum definition", token)
	}
	caseID, ok := enumCaseIDByName(definition, "OutOfBounds")
	if !ok {
		return builtValue{}, fb.unsupported("IndexError.OutOfBounds", token)
	}
	return fb.result(Operation{Kind: OpEnumConstant, EnumCase: caseID, Location: location(token)}, typ), nil
}

// buildFailureSetTry lowers a try whose protected expression contains an
// ordered compiler-internal failure set. The expression is built once in
// evaluation order with every recorded checked operator, fixed-array index
// and slice range routed to a typed failure edge, and a Result carrier root tested last; the
// success value continues. Each failure edge then propagates through the
// enclosing Result or dispatches the local handlers. A point the builder
// cannot route (list indexing, unrepresented string formatting/materialization
// segments) is rejected rather than lowered as a panic. The handlers of a
// heterogeneous set receive its errors widened to one open error.
//
// Rules:
//   - rules/errors/errorhandling.md — §11 "Compiler-internal failure sets", §§15-16, §35
//   - rules/errors/runtime_checks.md — "What try converts", "Propagation rule"
//   - rules/mlir/packages/sec-mlir-dialect_package16.md — §§21–23,79–80
func (fb *functionBuilder) buildFailureSetTry(expr *ast.TryExpression, resolved sema.ResolvedTry) (builtValue, error) {
	var plan sema.ResolvedTryPlan
	if resolved.Kind == sema.ResolvedTryHandledFailureSet {
		var ok bool
		plan, ok = fb.owner.analyzer.ResolvedTryPlanOf(expr)
		if !ok || !lowerableTryPlan(plan) {
			return builtValue{}, fb.unsupported("unresolved failure-set try handler plan", expr.Token)
		}
	}
	router := &failureRouter{points: map[ast.Expression]sema.TryFailurePoint{}, routed: map[ast.Expression]bool{},
		contracts: map[ast.Expression]sema.TryFailurePoint{}, routedContracts: map[ast.Expression]bool{}, temporaryBase: len(fb.temporaries)}
	var carrier *sema.TryFailurePoint
	for index, point := range resolved.Failures {
		switch point.Kind {
		case sema.TryFailureArithmetic, sema.TryFailureBounds, sema.TryFailureSliceRange, sema.TryFailureConversion:
			router.points[point.Expression] = point
		case sema.TryFailureContract:
			// A checked conversion into a constrained named type routes its
			// ConversionError.Contract failures (named_contract_conversion.go);
			// a fixed-scale T op T routes them after its arithmetic point
			// (decimal_fixed_scale_ops.go).
			_, constructed := fb.owner.analyzer.ResolvedConstrainedConstructionOf(point.Expression)
			if fb.fallibleConstruction(point.Expression) {
				// The init's own Err state has the same expression.
				router.contracts[point.Expression] = point
				continue
			}
			if _, conversion := point.Expression.(*ast.CallExpression); conversion || constructed {
				router.points[point.Expression] = point
			} else {
				router.contracts[point.Expression] = point
			}
		case sema.TryFailureCarrier:
			if point.Expression != expr.Expression {
				// An intermediate Result receiver of a protected chain routes its
				// Err and passes its Ok value on as the next receiver
				// (errorhandling.md § 11). An owned Ok value is the next call's
				// receiver temporary: it ends with the full expression on success
				// and on every later failure edge (routeFailure).
				router.points[point.Expression] = point
				if router.chain == nil {
					router.chain = map[ast.Expression]bool{}
				}
				router.chain[point.Expression] = true
				continue
			}
			carrier = &resolved.Failures[index]
		case sema.TryFailureAllocation:
			// A try over a fully compile-time folded concatenation is legal and
			// its failure path is unreachable: the plan is static string data
			// with no allocation (operators.md § 29.5(2); MD-039 § 2(5)).
			if plan, known := fb.owner.analyzer.StringConcatPlanOf(point.Expression); known && !plan.Runtime {
				continue
			}
			if plan, known := fb.owner.analyzer.StringConcatPlanOf(point.Expression); known && plan.Runtime && fb.owner.lowersAllocationContexts() {
				router.points[point.Expression] = point
				continue
			}
			return builtValue{}, fb.unsupported("failure-set try over a runtime string materialization (P23 string allocation)", point.Token)
		default:
			return builtValue{}, fb.unsupported("failure-set try over a "+string(point.Kind)+" failure", point.Token)
		}
	}
	successType, err := fb.trySuccessType(resolved.SuccessType)
	if err != nil {
		return builtValue{}, err
	}
	previous := fb.failures
	fb.failures = router
	var success builtValue
	if carrier != nil {
		success, err = fb.buildRoutedCarrier(expr, *carrier)
		if err == nil && fb.fallibleConstruction(expr.Expression) {
			err = fb.checkFallibleConstruction(expr.Expression, success)
		}
	} else {
		success, err = fb.buildExpr(expr.Expression, successType)
	}
	fb.failures = previous
	if err != nil {
		return builtValue{}, err
	}
	for point := range router.points {
		if !router.routed[point] {
			return builtValue{}, fb.unsupported("failure-set try point that the protected expression lowering does not route", expressionToken(point))
		}
	}
	for point := range router.contracts {
		if !router.routedContracts[point] {
			return builtValue{}, fb.unsupported("failure-set try contract point that the protected expression lowering does not route", expressionToken(point))
		}
	}
	if fb.current == nil {
		return builtValue{}, fb.unsupported("failure-set try without a success continuation", expr.Token)
	}

	if resolved.Kind == sema.ResolvedTryHandledFailureSet && len(router.targets) == 0 && carrier == nil {
		// Every protected failure is statically unreachable (a fully folded
		// concatenation, or a conversion whose contracts are all proven), so
		// no handler can run (operators.md § 29.5(2); package22.md § 17).
		return success, nil
	}
	if resolved.Kind == sema.ResolvedTryHandledFailureSet {
		if len(router.targets) > 1 {
			continuation := fb.current
			if joined, ok := fb.joinDiscardedFailureTargets(plan, router.targets); ok {
				return fb.buildLocalTryHandlers(expr, plan, continuation, success, joined, builtValue{typ: router.targets[0].errorType})
			}
		}
		if len(router.targets) > 1 {
			continuation := fb.current
			joined, failure, err := fb.joinWidenedFailureTargets(resolved.ErrorType, router.targets, expr.Token)
			if err != nil {
				return builtValue{}, err
			}
			return fb.buildLocalTryHandlers(expr, plan, continuation, success, joined, failure)
		}
		if len(router.targets) != 1 {
			return builtValue{}, fb.unsupported("handlers over a failure set without a routed failure", expr.Token)
		}
		target := router.targets[0]
		return fb.buildLocalTryHandlers(expr, plan, fb.current, success, target.block, builtValue{id: target.value, typ: target.errorType})
	}
	if resolved.TestBoundary {
		// errorhandling.md § 41: every routed failure fails the test
		// invocation, whatever its error type (no widening is involved).
		continuation := fb.current
		temporaries := fb.temporaries
		fb.temporaries = temporaries[:min(router.temporaryBase, len(temporaries))]
		defer func() { fb.temporaries = temporaries }()
		for _, target := range router.targets {
			fb.current = target.block
			if err := fb.failAtTestBoundary(builtValue{id: target.value, typ: target.errorType}, Operation{Location: location(expr.Token)}); err != nil {
				return builtValue{}, err
			}
		}
		fb.current = continuation
		return success, nil
	}
	enclosing, err := fb.enclosingResult(resolved.EnclosingResultType)
	if err != nil {
		return builtValue{}, err
	}
	enclosingType, ok := fb.owner.module.Types.Lookup(enclosing)
	if !ok || enclosingType.Kind != TypeResult {
		return builtValue{}, fb.unsupported("failure-set propagation without an enclosing Result", expr.Token)
	}
	continuation := fb.current
	// The failure edges already ended the protected expression's own
	// temporaries; a propagation return ends only the older ones.
	temporaries := fb.temporaries
	fb.temporaries = temporaries[:min(router.temporaryBase, len(temporaries))]
	defer func() { fb.temporaries = temporaries }()
	for _, target := range router.targets {
		fb.current = target.block
		propagated, err := fb.propagatedErr(builtValue{id: target.value, typ: target.errorType}, enclosing, expr.Token)
		if err != nil {
			return builtValue{}, err
		}
		fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{propagated.id}, Location: location(expr.Token)})
	}
	fb.current = continuation
	return success, nil
}

// buildRoutedCarrier builds a Result carrier root whose operands may contain
// routed failure points, then routes its Err state as the last failure point.
func (fb *functionBuilder) buildRoutedCarrier(expr *ast.TryExpression, point sema.TryFailurePoint) (builtValue, error) {
	return fb.routeCarrier(expr.Expression, point, expr.Token)
}

// buildChainCarrier builds an intermediate Result receiver of a protected call
// chain once, routes its Err and yields its Ok value as the next receiver.
func (fb *functionBuilder) buildChainCarrier(operand ast.Expression) (builtValue, error) {
	delete(fb.failures.chain, operand)
	point := fb.failures.points[operand]
	call, ok := operand.(*ast.CallExpression)
	if !ok {
		return builtValue{}, fb.unsupported("intermediate Result receiver that is not a call", expressionToken(operand))
	}
	// The call itself, not the receiver borrow wrapped around its Ok value.
	resultValue, err := fb.buildCall(call)
	if err != nil {
		return builtValue{}, err
	}
	if carrier, err := fb.owner.internType(point.CarrierType); err != nil || carrier != resultValue.typ {
		return builtValue{}, fb.unsupported("intermediate Result receiver of a different type", expressionToken(operand))
	}
	return fb.routeCarrierValue(resultValue, point, expressionToken(operand))
}

// routeCarrier builds a Result carrier whose operands may contain routed
// failure points and routes its Err state as one more failure point.
func (fb *functionBuilder) routeCarrier(operand ast.Expression, point sema.TryFailurePoint, token lexer.Token) (builtValue, error) {
	resultValue, err := fb.buildTryOperand(operand)
	if err != nil {
		return builtValue{}, err
	}
	return fb.routeCarrierValue(resultValue, point, token)
}

// routeCarrierValue tests a built Result carrier, routes its Err as a failure
// point and continues with its Ok value.
func (fb *functionBuilder) routeCarrierValue(resultValue builtValue, point sema.TryFailurePoint, token lexer.Token) (builtValue, error) {
	resultType, ok := fb.owner.module.Types.Lookup(resultValue.typ)
	if !ok || resultType.Kind != TypeResult {
		return builtValue{}, fb.unsupported("failure-set carrier without Semantic IR Result type", token)
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return builtValue{}, err
	}
	isErr := fb.result(Operation{Kind: OpResultIsErr, Operands: []ValueID{resultValue.id}, Location: location(token)}, boolType)
	errorBlock, successBlock := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{isErr.id}, Successors: []BranchTarget{{Block: errorBlock.ID}, {Block: successBlock.ID}}, Location: location(token)})
	fb.current = errorBlock
	errorValue := fb.result(Operation{Kind: OpResultUnwrapErr, Operands: []ValueID{resultValue.id}, Location: location(token)}, resultType.Error)
	fb.failures.points[point.Expression] = point
	fb.routeFailure(point.Expression, errorValue, location(token))
	fb.current = successBlock
	if fb.owner.isVoidType(resultType.Success) {
		return builtValue{typ: resultType.Success}, nil
	}
	return fb.unwrapOk(resultValue, resultType.Success, location(token)), nil
}

// joinDiscardedFailureTargets lets a handled failure-set try whose first
// handler is an unguarded `Err(_)` (or `Err`) catch-all recover from a
// heterogeneous failure set without error widening: the handler never
// observes the error value, so every member error type's failure edge
// branches to one shared handler entry. Owned errors keep the widening
// boundary, since their cleanup depends on the concrete error type.
// The returned block has no error value; the catch-all binds none.
//
// Rules:
//   - rules/errors/errorhandling.md — §15 "Local try handlers", §17 "Err(_)"
func (fb *functionBuilder) joinDiscardedFailureTargets(plan sema.ResolvedTryPlan, targets []*failureTarget) (*Block, bool) {
	if len(plan.Handlers) == 0 {
		return nil, false
	}
	first := plan.Handlers[0]
	if first.PatternKind != sema.TryHandlerErrCatchAll || first.Guarded || first.FieldBindings ||
		(first.BindingName != "" && first.BindingName != "_") {
		return nil, false
	}
	for _, target := range targets {
		if !trivialDestruction(fb.owner.module, target.errorType) {
			return nil, false
		}
	}
	joined := fb.newBlock()
	for _, target := range targets {
		fb.current = target.block
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: joined.ID}}})
	}
	return joined, true
}

// joinWidenedFailureTargets gives the handlers of a heterogeneous failure set
// one error value: every member's failure edge widens its concrete error to
// the open root and enters the shared handler block.
// Rules: rules/errors/errorhandling.md — §§ 2.1, 11, 11.1.
func (fb *functionBuilder) joinWidenedFailureTargets(errorType sema.Type, targets []*failureTarget, token lexer.Token) (*Block, builtValue, error) {
	open, err := fb.owner.internType(errorType)
	if err != nil {
		return nil, builtValue{}, err
	}
	joined := fb.newBlock()
	parameter := fb.newValue(open, OwnershipOwned, location(token))
	joined.Parameters = []Value{parameter}
	for _, target := range targets {
		fb.current = target.block
		widened, err := fb.widenError(builtValue{id: target.value, typ: target.errorType}, open, token)
		if err != nil {
			return nil, builtValue{}, err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: joined.ID, Arguments: []ValueID{widened.id}}}, Location: location(token)})
	}
	return joined, builtValue{id: parameter.ID, typ: open}, nil
}
