package sema

import (
	"fmt"
	"math/big"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// TryFailureKind classifies one fallible point inside the expression a try
// protects.
type TryFailureKind string

const (
	// TryFailureCarrier is the protected Result carrier itself.
	TryFailureCarrier TryFailureKind = "carrier"
	// TryFailureArithmetic is a checked arithmetic operation (ArithmeticError).
	TryFailureArithmetic TryFailureKind = "arithmetic"
	// TryFailureBounds is a runtime-checked index (IndexError).
	TryFailureBounds TryFailureKind = "bounds"
	// TryFailureSliceRange is an explicit slice borrow range (RangeError).
	TryFailureSliceRange TryFailureKind = "slice-range"
	// TryFailureContract is a runtime conversion into a constrained named
	// type (canonical ConversionError for strings; other families still use the
	// legacy ContractError channel pending MD-012 runtime integration).
	TryFailureContract TryFailureKind = "contract"
	// TryFailureAllocation is a runtime string concatenation or interpolation
	// whose materialization may fail to allocate (StringError.Allocation; MD-004
	// as amended by the 2026-10-03 StringError decision).
	TryFailureAllocation TryFailureKind = "allocation"
	// TryFailureCollectionConstruction is a nonempty set literal whose
	// construction reports CollectionError under try (collections.md
	// §15.1A(5), MD-137).
	TryFailureCollectionConstruction TryFailureKind = "collection-construction"
)

// TryFailurePoint is one language-defined fallible point protected by a try.
// The ordered points form the compiler-internal failure set: analysis
// metadata only, never an inferred source union or public error type.
//
// Rules:
//   - rules/errors/errorhandling.md — §11 "Compiler-internal failure sets"
//   - rules/errors/runtime_checks.md — "What try converts", "Error typing"
type TryFailurePoint struct {
	Kind       TryFailureKind
	ErrorType  Type
	Expression ast.Expression
	Token      lexer.Token
	// CarrierType is the Result type of a carrier point; an intermediate
	// receiver of a call chain is typed by its unwrapped success elsewhere.
	CarrierType Type
}

// tryFailureSetContext is active while analyzing the handlers of a try whose
// failure set has more than one error type.
type tryFailureSetContext struct {
	members []Type
	// commonChannel is the explicitly declared channel every member already
	// shares (the open error root of a Result[T, error] carrier), or nil.
	commonChannel *Type
}

// collectTryFailurePoints walks the protected expression in evaluation order
// (operands before their operation) and returns every language-defined
// runtime check that try converts into fallible control flow. Nested try,
// lambda bodies, and match arms are separate boundaries.
//
// Rules:
//   - rules/errors/runtime_checks.md — "What try converts": "Within its expression subtree, try converts language-defined checks"
//   - rules/errors/errorhandling.md — §9 "Operands accepted by try", §13 "try expression boundaries"
func (a *Analyzer) collectTryFailurePoints(expr ast.Expression) []TryFailurePoint {
	root := expr
	points := []TryFailurePoint{}
	var visit func(ast.Expression)
	visit = func(expr ast.Expression) {
		switch node := expr.(type) {
		case nil:
			return
		case *ast.TryExpression, *ast.LambdaExpression, *ast.MatchExpression:
			return
		case *ast.InfixExpression:
			visit(node.Left)
			visit(node.Right)
			if operator, ok := a.ResolvedOperatorOf(node); ok && operator.RuntimeCheck {
				if operator.ArithmeticProvenSafe {
					// An impossible check contributes no failure channel. Its
					// operands were still visited, so their real failures remain.
					a.resolveArithmeticFailureEffect(node)
				} else {
					points = append(points, TryFailurePoint{Kind: TryFailureArithmetic, ErrorType: a.types["ArithmeticError"], Expression: node, Token: node.Token})
				}
				points = a.appendFixedScaleContractPoint(points, node, operator)
			}
			points = a.appendConstrainedOperatorPoint(points, node)
			points = a.appendStringMaterializationPoint(points, node, node.Token)
		case *ast.PrefixExpression:
			visit(node.Right)
			if operator, ok := a.ResolvedOperatorOf(node); ok && operator.RuntimeCheck {
				points = append(points, TryFailurePoint{Kind: TryFailureArithmetic, ErrorType: a.types["ArithmeticError"], Expression: node, Token: node.Token})
				points = a.appendFixedScaleContractPoint(points, node, operator)
			}
			points = a.appendConstrainedOperatorPoint(points, node)
		case *ast.IndexExpression:
			visit(node.Left)
			visit(node.Index)
			if a.runtimeCheckedIndex(node) {
				points = append(points, TryFailurePoint{Kind: TryFailureBounds, ErrorType: a.indexErrorType(), Expression: node, Token: node.Token})
			}
		case *ast.SliceExpression:
			visit(node.Left)
			visit(node.Start)
			visit(node.End)
			if _, ok := a.stringRanges[node]; ok {
				points = append(points, TryFailurePoint{Kind: TryFailureSliceRange, ErrorType: a.types["RangeError"], Expression: node, Token: node.Token})
			}
		case *ast.MemberExpression:
			visit(node.Object)
			points = a.appendTryChainCarrierPoint(points, node.Object)
			points = a.appendConstructionPoint(points, node)
		case *ast.CallExpression:
			if member, ok := node.Callee.(*ast.MemberExpression); ok {
				visit(member.Object)
				points = a.appendTryChainCarrierPoint(points, member.Object)
			}
			for _, argument := range node.Arguments {
				visit(argument)
				points = a.appendTryChainCarrierPoint(points, argument)
			}
			if a.runtimeContractConversion(node) {
				// A runtime-checked conversion into a constrained named type
				// fails through the one public channel ConversionError; the
				// violated contract is its Contract payload (contracts.md
				// § 13.1, MD-012).
				errorType := a.types["ConversionError"]
				points = append(points, TryFailurePoint{Kind: TryFailureContract, ErrorType: errorType, Expression: node, Token: node.Token})
			}
			points = a.appendCheckedConversionPoint(points, node, ast.Expression(node) == root)
			points = a.appendConstructionPoint(points, node)
		case *ast.BitExtractionExpression:
			visit(node.Value)
		case *ast.ConversionExpression:
			visit(node.Value)
			points = a.appendTryChainCarrierPoint(points, node.Value)
			points = a.appendCheckedConversionPoint(points, node, ast.Expression(node) == root)
		case *ast.NewExpression:
			for _, argument := range node.Arguments {
				visit(argument)
			}
			points = a.appendConstructionPoint(points, node)
		case *ast.RefExpression:
			visit(node.Value)
			if plan, ok := a.resolvedSliceCreationPlans[node]; ok && plan.CheckKind == SliceRangeRuntimeCheck {
				points = append(points, TryFailurePoint{Kind: TryFailureSliceRange, ErrorType: plan.ErrorType, Expression: node, Token: node.Token})
			}
		case *ast.ArrayLiteral:
			for _, element := range node.Elements {
				visit(element)
			}
			points = a.appendConstructionPoint(points, node)
		case *ast.SetLiteral:
			for _, element := range node.Elements {
				visit(element)
			}
			if _, constructed := a.setLiteralSites[node]; constructed {
				a.protectedSetLiterals[node] = true
				points = append(points, TryFailurePoint{Kind: TryFailureCollectionConstruction, ErrorType: a.types["CollectionError"], Expression: node, Token: node.Token})
			}
		case *ast.StructLiteral:
			for _, field := range node.Fields {
				if field != nil {
					visit(field.Value)
				}
			}
			points = a.appendConstructionPoint(points, node)
		case *ast.OkExpression:
			visit(node.Value)
		case *ast.ErrExpression:
			visit(node.Value)
		case *ast.SpreadExpression:
			visit(node.Value)
		case *ast.InterpolatedStringLiteral:
			for _, part := range node.Parts {
				visit(part.Expression)
			}
			points = a.appendStringMaterializationPoint(points, node, node.Token)
		}
	}
	visit(expr)
	return points
}

// runtimeCheckedIndex reports an index whose bounds are checked at run time:
// a fixed-array access without a static proof, any dynamic-array or slice
// access, and any list access.
func (a *Analyzer) runtimeCheckedIndex(index *ast.IndexExpression) bool {
	if plan, ok := a.resolvedSliceIndexPlans[index]; ok {
		return plan.CheckKind == ArrayIndexRuntimeCheck
	}
	if plan, ok := a.resolvedArrayIndexPlans[index]; ok {
		return plan.CheckKind == ArrayIndexRuntimeCheck
	}
	if plan, ok := a.resolvedListIndexPlans[index]; ok {
		return plan.CheckKind == ArrayIndexRuntimeCheck
	}
	if plan, ok := a.resolvedMapIndexPlans[index]; ok {
		return !plan.Upsert && plan.CheckKind == ArrayIndexRuntimeCheck
	}
	containerType, ok := a.expressionTypes[index.Left]
	if !ok {
		return false
	}
	container := dereferenceType(containerType)
	return container.Kind == SliceType || arrayShapeOf(container) == ArrayShapeDynamic
}

// runtimeContractConversion reports an explicit conversion into a named type
// with contracts whose argument is not a compile-time constant; constants are
// validated at compile time, so only run-time values can fail.
//
// Rules:
//   - rules/types/contracts.md — "Runtime conversion into a constrained named type is fallible"
//   - rules/errors/runtime_checks.md — "Type contracts": failure produces ContractError
func (a *Analyzer) runtimeContractConversion(call *ast.CallExpression) bool {
	if plan, rounded := a.roundedConversions[call]; rounded {
		return plan.Constant == nil && plan.Decimal == nil && plan.Value == nil && hasContracts(plan.Target)
	}
	if len(call.Arguments) != 1 {
		return false
	}
	if _, variant := a.resolvedUnionConstructions[call]; variant || a.fixedArrayFillCalls[call] {
		// A construction from parts has its own check.
		return false
	}
	name := callExpressionName(call)
	if name == "" || len(a.functions[name]) > 0 {
		return false
	}
	target, ok := a.expressionTypes[call]
	if !ok || !hasContracts(target) || fixedArrayContractsDecided(target) {
		return false
	}
	if _, known := a.constantAggregateConversion(target, call.Arguments[0]); known {
		return false
	}
	if _, constant := a.integerConstantValue(call.Arguments[0]); constant {
		return false
	}
	if a.constantEnumConversion(target, call.Arguments[0]) {
		return false
	}
	// MD-049 § 15(3): a decimal constant proven on the target's grid and
	// against its contracts (including a negated literal) is a constant.
	if _, constant := a.decimalConstantConversions[call]; constant {
		return false
	}
	// rules/types/types.md — "Explicit conversions": the empty list's
	// complete shape is known, so a proved contract needs no runtime check.
	if literal, ok := call.Arguments[0].(*ast.CollectionLiteral); ok &&
		!literal.Invalid && isDefaultableEmptyListType(target) &&
		collectionDefaultSatisfiesContracts(target, new(big.Int)) {
		return false
	}
	switch call.Arguments[0].(type) {
	case *ast.StringLiteral, *ast.FloatLiteral, *ast.BooleanLiteral, *ast.CharLiteral:
		return false
	}
	if source, ok := a.expressionTypes[call.Arguments[0]]; ok && sameConcreteType(source, target) {
		return false
	}
	return true
}

// tryFailureSetTypes returns the distinct error types of the failure set in
// first-occurrence order.
func tryFailureSetTypes(points []TryFailurePoint) []Type {
	types := []Type{}
	for _, point := range points {
		duplicate := false
		for _, existing := range types {
			if sameConcreteType(existing, point.ErrorType) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			types = append(types, point.ErrorType)
		}
	}
	return types
}

func tryFailureSetDisplay(types []Type) string {
	names := make([]string, 0, len(types))
	for _, typ := range types {
		names = append(names, typeDisplayName(typ))
	}
	return strings.Join(names, ", ")
}

// usesExistingTryPath reports failure sets the dedicated Result, checked
// arithmetic, and fixed-array bounds paths already represent exactly.
func (a *Analyzer) usesExistingTryPath(root ast.Expression, rootIsResult bool, points []TryFailurePoint) bool {
	if rootIsResult {
		return len(points) == 0
	}
	if len(points) == 0 {
		return true
	}
	if operator, ok := a.ResolvedOperatorOf(root); ok && operator.RuntimeCheck {
		// The dedicated arithmetic path protects exactly the root operator;
		// nested checked operands are further failure points of a failure
		// set (runtime_checks.md "What try converts").
		return len(points) == 1 && points[0].Expression == root && points[0].Kind == TryFailureArithmetic
	}
	if index, ok := root.(*ast.IndexExpression); ok {
		if _, fixed := a.resolvedArrayIndexPlans[index]; fixed {
			return len(points) == 1 && points[0].Expression == root
		}
	}
	return false
}

// inferFailureSetTryExpression implements try over a protected expression
// whose fallible points are not represented by a single dedicated path:
// several language-defined checks, checks nested inside a Result carrier,
// dynamic-array, slice, and list indexing, and constrained conversions.
//
// Rules:
//   - rules/errors/errorhandling.md — §9, §11 "Compiler-internal failure sets", §11.1, §12.1, §16
//   - rules/errors/runtime_checks.md — "What try converts", "Propagation rule", "Errorhandling revision-2 integration"
func (a *Analyzer) inferFailureSetTryExpression(expr *ast.TryExpression, successType Type, points []TryFailurePoint) (Type, expressionValue) {
	result := expressionValue{Display: expr.String()}
	members := tryFailureSetTypes(points)
	if len(expr.Handlers) == 0 {
		if !a.deferTryToBlockChannel(func() { a.propagateFailureSetTry(expr, successType, points) }) {
			a.propagateFailureSetTry(expr, successType, points)
		}
		return successType, result
	}

	errorType := failureSetErrorType(members)
	var context *tryFailureSetContext
	if len(members) > 1 {
		context = &tryFailureSetContext{members: members}
		for _, member := range members {
			if member.Kind == ErrorRootType {
				root := member
				context.commonChannel = &root
			}
		}
	}
	previous := a.tryFailureSet
	a.tryFailureSet = context
	plan, valid := a.analyzeTryHandlers(expr, Type{Name: "Result", Kind: ResultType, TypeArgs: []Type{successType, errorType}})
	a.tryFailureSet = previous
	if valid {
		successType = a.joinStringViewTryOrigins(expr, successType, plan)
		plan.SuccessType = successType
	}
	a.resolvedTries[expr] = ResolvedTry{
		Kind: ResolvedTryHandledFailureSet, SuccessType: successType, ErrorType: errorType,
		Failures: append([]TryFailurePoint(nil), points...),
	}
	if valid {
		plan.Failures = append([]TryFailurePoint(nil), points...)
		a.resolvedTryPlans[expr] = plan
		a.commitTryFailurePoints(points)
	}
	return successType, result
}

// propagateFailureSetTry validates a bodyless failure-set try against the
// current propagation channel and records the propagation decision.
//
// Rules:
//   - rules/errors/errorhandling.md — §11, §12.1, § 12 amendment (block expressions)
func (a *Analyzer) propagateFailureSetTry(expr *ast.TryExpression, successType Type, points []TryFailurePoint) {
	if !a.checkFailureSetPropagation(expr, points) {
		return
	}
	boundary := a.tryPropagatesToTestBoundary()
	enclosing := a.currentFunctionReturn
	if boundary {
		enclosing = Type{}
	}
	a.resolvedTries[expr] = ResolvedTry{
		Kind: ResolvedTryFailureSetPropagation, SuccessType: successType, ErrorType: failureSetErrorType(tryFailureSetTypes(points)),
		EnclosingResultType: enclosing, Failures: append([]TryFailurePoint(nil), points...), TestBoundary: boundary,
	}
	a.commitTryFailurePoints(points)
}

// failureSetErrorType is the single error type of a homogeneous failure set,
// or the open error root used only to analyze handler patterns of a
// heterogeneous set; it is never presented as an inferred public type.
func failureSetErrorType(members []Type) Type {
	if len(members) == 1 {
		return members[0]
	}
	return Type{Name: "error", Kind: ErrorRootType}
}

// checkFailureSetPropagation requires every failure of a naked try to be
// assignable to the enclosing Result error channel, naming the source
// operation of each failure that is not.
func (a *Analyzer) checkFailureSetPropagation(expr *ast.TryExpression, points []TryFailurePoint) bool {
	switch {
	case a.tryPropagationLeavesDefer():
		a.addBodylessTryError(expr.Token, "bodyless try cannot propagate from inside defer; add a local try handler")
		return false
	case !a.inFunctionBody:
		a.addBodylessTryError(expr.Token, "bodyless try cannot propagate outside a function; add a local try handler")
		return false
	case a.tryPropagatesToTestBoundary():
		// Every failure, of any error type, fails the test invocation.
		return true
	case a.currentFunctionReturn.Kind != ResultType || len(a.currentFunctionReturn.TypeArgs) != 2:
		members := tryFailureSetTypes(points)
		a.addBodylessTryError(expr.Token, "bodyless try propagates %s with return Err, but this function returns %s; add a local try handler or return a Result whose error channel accepts them",
			tryFailureSetDisplay(members), typeDisplayName(a.currentFunctionReturn))
		return false
	}
	channel := a.currentFunctionReturn.TypeArgs[1]
	valid := true
	reported := []Type{}
	for _, point := range points {
		if a.canInitialize(channel, point.ErrorType, expr.Expression) {
			continue
		}
		already := false
		for _, typ := range reported {
			if sameConcreteType(typ, point.ErrorType) {
				already = true
			}
		}
		if already {
			continue
		}
		reported = append(reported, point.ErrorType)
		a.addErrorAtTokenWithMetadataAndPrevious(expr.Token, point.Token, diagnostics.TryPropagationIncompatible,
			"Each failure a bodyless try protects must fit the function's error channel; handle the others locally or split the expression.",
			"bodyless try propagates %s from %s with return Err, but this function returns %s; handle it locally with Err(_) or map %s to %s",
			typeDisplayName(point.ErrorType), point.Expression.String(), typeDisplayName(a.currentFunctionReturn),
			typeDisplayName(point.ErrorType), typeDisplayName(channel))
		valid = false
	}
	return valid
}

// commitTryFailurePoints removes the ordinary panic effect of every protected
// check and marks indexed plans as fallible once the try construct is valid.
func (a *Analyzer) commitTryFailurePoints(points []TryFailurePoint) {
	for _, point := range points {
		switch point.Kind {
		case TryFailureArithmetic:
			a.resolveArithmeticFailureEffect(point.Expression)
		case TryFailureContract:
			if call, isCall := point.Expression.(*ast.CallExpression); isCall {
				a.resolveContractFailureEffect(call)
			} else if !a.summaryPass {
				// A fixed-scale T op T: the protected contract check fails
				// with ConversionError.Contract instead of panicking.
				a.callGraph.removeEffect(a.currentCallable, EffectMayPanicContract, expressionToken(point.Expression))
			}
		case TryFailureSliceRange:
			a.callGraph.removeEffect(a.currentCallable, EffectMayPanicBounds, point.Token)
		case TryFailureBounds:
			index := point.Expression.(*ast.IndexExpression)
			a.callGraph.removeEffect(a.currentCallable, EffectMayPanicBounds, expressionToken(index))
			a.commitFallibleIndexPlans(index, point.ErrorType)
		}
	}
}

// failureSetMember returns the member of the active heterogeneous failure
// set that a narrowing pattern names.
func (c *tryFailureSetContext) member(typ Type) (Type, bool) {
	for _, member := range c.members {
		if sameConcreteType(member, typ) {
			return member, true
		}
	}
	return Type{}, false
}

// rejectHeterogeneousErrorBinding enforces §11.1: Err(name) needs one
// compiler-resolved binding type, which a heterogeneous failure set provides
// only through an explicitly declared common channel.
func (a *Analyzer) rejectHeterogeneousErrorBinding(token lexer.Token, name string) bool {
	if a.tryFailureSet == nil || a.tryFailureSet.commonChannel != nil {
		return false
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.HeterogeneousTryErrorBinding,
		"Use Err(_) to handle every failure without binding it, split the expression into separate try expressions, or map the failures explicitly.",
		"Err(%s) cannot bind the failures of this try because they have different types (%s) and no common declared error channel",
		name, tryFailureSetDisplay(a.tryFailureSet.members))
	return true
}

// failureSetResidualPropagates checks, member by member, that the failures
// left unhandled by partial handlers of a heterogeneous try can propagate.
func (a *Analyzer) failureSetResidualPropagates(expr *ast.TryExpression, matched map[string]lexer.Token) bool {
	valid := true
	for _, member := range a.tryFailureSet.members {
		missing := []string{}
		if member.Kind == EnumType && len(member.EnumValues) > 0 {
			for _, variant := range member.EnumValues {
				if _, covered := matched[typeDisplayName(member)+"."+variant]; !covered {
					missing = append(missing, typeDisplayName(member)+"."+variant)
				}
			}
			if len(missing) == 0 {
				continue
			}
		}
		if !a.checkTryResidualPropagation(expr, member, missing) {
			valid = false
		}
	}
	return valid
}

// addBodylessTryError reports a bodyless try that cannot propagate. Inside a
// handler body or guard of another try it also explains that the enclosing
// try does not catch these failures.
//
// Rules:
//   - rules/errors/errorhandling.md — §22 "Handler failures are outside the protected set", §30 "Diagnostics must act as a mentor"
func (a *Analyzer) addBodylessTryError(token lexer.Token, format string, args ...any) {
	if a.insideBlockExpressionBody() {
		// grammar.md § 67A(5): the failure goes to the block result only.
		message := strings.ReplaceAll(fmt.Sprintf(format, args...), "this function returns", "this block expression returns")
		message = strings.ReplaceAll(message, "the function return type", "the block expression's result type")
		help := "A bodyless try inside a block expression returns the failure as the block's result, so the block must produce a compatible Result (or Option for None); it never returns from the enclosing function. Handle the failure locally or give the block a compatible result type."
		if a.currentFunctionReturn.Kind == InvalidType {
			message = "bodyless try inside a block expression needs a Result or Option result type, but neither the block's binding nor its returns establish one"
			help = "Give the block's binding an explicit Result or Option type, or return a value of that type from the block, so the failure has a channel; otherwise handle it with try handlers."
		}
		a.addErrorAtTokenWithMetadata(token, diagnostics.TryPropagationIncompatible, help, "%s", message)
		return
	}
	if a.inDeferBlock {
		a.addErrorAtTokenWithMetadata(token, diagnostics.TryPropagationIncompatible, deferredPropagationHelp(), format, args...)
		return
	}
	if a.tryHandlerDepth == 0 {
		a.addErrorAtTokenWithMetadata(token, diagnostics.TryPropagationIncompatible,
			"A bodyless try returns the failure from this function, so the function must return a compatible Result (or Option for None). Otherwise handle the failure locally with try handlers.",
			format, args...)
		return
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.TryPropagationIncompatible,
		"This try is inside a handler or guard of another try. The outer try protects only its own expression, so its handlers do not catch failures raised here; handle them with this try's own handlers or let them propagate.",
		format, args...)
}

// appendStringMaterializationPoint adds the allocation failure of a runtime
// string materialization plan rooted at expr and marks it as protected by the
// enclosing try.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 5.1–5.6, 5.15
func (a *Analyzer) appendStringMaterializationPoint(points []TryFailurePoint, expr ast.Expression, token lexer.Token) []TryFailurePoint {
	// A folded plan's try is legal with an unreachable failure path, so both
	// spellings stay valid (MD-039 § 2(5)).
	plan, known := a.stringConcatPlans[expr]
	if !known {
		return points
	}
	if plan.Runtime {
		a.protectedStringMaterializations[expr] = true
	}
	return append(points, TryFailurePoint{Kind: TryFailureAllocation, ErrorType: a.types["StringError"], Expression: expr, Token: token})
}

// commitFallibleIndexPlans marks the resolved index plan of a protected read
// or a fallible element replacement as taking the typed IndexError edge.
// Rules: rules/errors/runtime_checks.md — § 24; rules/compiler/semantic_ir.md — § 126.17.
func (a *Analyzer) commitFallibleIndexPlans(index *ast.IndexExpression, errorType Type) {
	if plan, ok := a.resolvedArrayIndexPlans[index]; ok {
		a.commitFallibleBoundsIndex(index, plan, errorType)
	}
	if plan, ok := a.resolvedSliceIndexPlans[index]; ok {
		plan.FailureMode = ArrayIndexFailureFallible
		plan.ErrorType = errorType
		a.resolvedSliceIndexPlans[index] = cloneSliceIndexPlan(plan)
	}
	a.commitFallibleDynamicArrayIndex(index, errorType)
	a.commitFallibleMapIndex(index, errorType)
	if plan, ok := a.resolvedListIndexPlans[index]; ok {
		plan.FailureMode = ArrayIndexFailureFallible
		plan.ErrorType = errorType
		a.recordResolvedListIndexPlan(index, plan)
	}
}

// appendConstrainedOperatorPoint adds the contract failure of an operator that
// produces a new value of a constrained named integer or float, after the
// operation's own ArithmeticError point.
// Rules: rules/types/contracts.md — § 13.1; rules/foundations/operators.md — § 99(5).
func (a *Analyzer) appendConstrainedOperatorPoint(points []TryFailurePoint, node ast.Expression) []TryFailurePoint {
	if plan, ok := a.constrainedOperators[node]; !ok || !plan.contractsMayFail() {
		return points
	}
	return append(points, TryFailurePoint{Kind: TryFailureContract, ErrorType: a.types["ConversionError"], Expression: node, Token: expressionToken(node)})
}

// appendFixedScaleContractPoint adds the contract failure of a fixed-scale
// T op T (or -T) whose result type carries value contracts: after the
// operation's own ArithmeticError point, a range or membership violation of
// the exact on-grid result is ConversionError.Contract through try (MD-049
// § 15(4)); intrinsic failures precede it, so one event is never both.
//
// Rules:
//   - rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(4), 15(4)
//   - rules/types/contracts.md — § 13.1
func (a *Analyzer) appendFixedScaleContractPoint(points []TryFailurePoint, node ast.Expression, operator ResolvedOperator) []TryFailurePoint {
	if operator.Decimal == nil || operator.Decimal.FixedScale == nil || !operator.Decimal.ContractChecked {
		return points
	}
	return append(points, TryFailurePoint{Kind: TryFailureContract, ErrorType: a.types["ConversionError"], Expression: node, Token: expressionToken(node)})
}
