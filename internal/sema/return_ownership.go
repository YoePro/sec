package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// analyzeReturnStatement validates an ordinary return and commits its terminal
// ownership transfer. Compatible Result and Option carriers may cross the return
// boundary unchanged; this never implicitly constructs Ok or Some around a
// plain payload.
//
// Rules:
//   - rules/errors/errorhandling.md — §5 "Ok and Err"
//   - rules/errors/errorhandling.md — §5.1 "Direct Option carrier returns"
//   - rules/memory/ownership.md — §17 "Function return boundary"
//   - rules/memory/copy_move.md — §9 "Return boundaries"
//   - rules/declarations/functions.md — §§14 "Return ownership", 32 "Variadic pack cannot escape"
func (a *Analyzer) analyzeReturnStatement(functionName string, returnType Type, stmt *ast.ReturnStatement) {
	if stmt.BlockTarget.Type != "" {
		// grammar.md § 67A(4): this return completes its block expression.
		a.analyzeBlockExpressionReturn(stmt)
		return
	}
	if a.recordSpawnReturnCandidate(stmt) {
		return
	}
	defer a.checkChildLifecyclesAtReturn()
	// A return is terminal even when reached through a match/try arm. Keeping
	// this as analyzer context lets aggregate and union inference apply the same
	// rule recursively without teaching each constructor about ReturnStatement.
	a.terminalReturnDepth++
	defer func() { a.terminalReturnDepth-- }()
	defer a.recordReferenceReturnUse(stmt.Value, returnType)
	previousLambda, previousReturned := a.returnedLambda, a.returnedValue
	a.returnedValue = stmt.Value
	a.returnedLambda, _ = stmt.Value.(*ast.LambdaExpression)
	defer func() { a.returnedLambda, a.returnedValue = previousLambda, previousReturned }()

	if a.currentFunctionMetadata.Initializer && functionName != "lambda" {
		if stmt.Value == nil {
			a.checkInitializerComplete(stmt.Token)
			return
		}
		if _, ok := stmt.Value.(*ast.ErrExpression); ok && a.currentFunctionMetadata.ConstructionError != nil {
			a.analyzeResultReturnStatement("init", returnType, stmt)
			a.noteInitializerFieldsLeft(nil)
			return
		}
		a.addErrorAtToken(expressionToken(stmt.Value), "initializer cannot return a success value; complete the init body to construct self or return Err(error)")
		return
	}
	if a.fallibleSetterBody && functionName != "lambda" {
		a.analyzeFallibleSetterReturn(functionName, returnType, stmt)
		return
	}
	if a.currentFunctionMetadata.CustomFree && functionName != "lambda" && stmt.Value != nil {
		// MD-025.6 (destruction.md § 15.7): free has no result; a bare
		// return is an early exit that still runs field cleanup.
		a.addErrorAtTokenWithMetadata(expressionToken(stmt.Value), "",
			"Use bare `return` to leave free early; the remaining field destruction still runs.",
			"'return' in 'free' cannot return a value")
		return
	}
	if stmt.Value == nil {
		if returnType.Kind != VoidType {
			if functionName == "lambda" {
				a.addErrorAtToken(stmt.Token, "%s must return %s", a.lambdaReturnSubject(), typeDisplayName(returnType))
				return
			}
			a.addErrorAtToken(stmt.Token, "function %s must return %s", functionName, typeDisplayName(returnType))
		}
		return
	}

	if a.rejectExplicitReturnStorageMove(stmt) {
		return
	}
	// owner.md §4(2): checked after the value's inference on every return
	// path (including Result returns), against the declared result type.
	defer a.rejectOwnerCarrierEscape(stmt.Value, returnType, "the returned value", nil, stmt.Token)
	// lambda-functions.md § 25: returning a closure escapes its environment's
	// frame, after the value's inference on every return path.
	defer a.recordCallableEnvironmentEscape(stmt.Value, stmt.Token)

	if returnType.Kind == ResultType {
		a.analyzeResultReturnStatement(functionName, returnType, stmt)
		return
	}

	if returnType.Kind == FunctionType {
		if a.checkReturningLambdaCapturingLocalReference(functionName, stmt.Value) {
			return
		}
	}

	valueType, _ := a.inferExpressionWithExpected(stmt.Value, returnType)
	if valueType.Kind == InvalidType {
		return
	}
	if valueType.Name == "Arena" && a.rejectBorrowedArenaReturn(stmt.Value) {
		return
	}
	if variadicPackValue(valueType) {
		// rules/declarations/functions.md section 32: a pack may not escape
		// the invocation through the function result.
		a.reportEscapeExpressionDiagnostic(stmt.Value, lexer.Token{}, diagnostics.EscapeVariadicPack, "variadic parameter pack cannot escape this call")
		return
	}
	if a.validateTerminalReturnConstruction(stmt.Value) {
		return
	}

	if returnType.Kind == VoidType {
		if functionName == "lambda" {
			a.addErrorAtToken(expressionToken(stmt.Value), "%s must return void, got %s", a.lambdaReturnSubject(), typeDisplayName(valueType))
			return
		}
		a.addErrorAtToken(expressionToken(stmt.Value), "return value is not permitted from void function %s", functionName)
		return
	}

	if a.rejectImplicitBorrow(returnType, valueType, stmt.Value) {
		return
	}
	if !a.canInitialize(returnType, valueType, stmt.Value) && !a.isExplicitUnitConversionReturn(returnType, valueType) {
		if functionName == "lambda" {
			a.addErrorAtToken(expressionToken(stmt.Value), "%s must return %s, got %s", a.lambdaReturnSubject(), typeDisplayName(returnType), typeDisplayName(valueType))
			return
		}
		a.addTypeMismatchError(expressionToken(stmt.Value), returnType, valueType, stmt.Value, "function %s must return %s, got %s", functionName, typeDisplayName(returnType), typeDisplayName(valueType))
		return
	}
	if a.checkDeclaredContractExpression(returnType, stmt.Value) {
		return
	}
	a.recordFunctionReturnOrigin(returnType, stmt.Value, "")
	captured := functionName == "lambda" && a.returnsCapturedReference(stmt.Value)
	if !captured && a.checkReturningReferenceToLocal(functionName, returnType, valueType, stmt.Value) {
		return
	}
	if a.checkExpressionEscapesMatchPayload(functionName, stmt.Value) {
		return
	}
	if !captured && a.checkExpressionEscapesLocalReference(functionName, stmt.Value) {
		return
	}
	a.markResourceTransfer(stmt.Value)
	a.markMoveSource(stmt.Value)
}

// rejectImplicitIndexedReturnExtraction prevents the intrinsically transferring
// return context from turning ordinary collection indexing into an implicit
// move of an element that is not copyable. The collection must instead expose
// an owning extraction operation, or the program must move the containing value
// or return an appropriate borrow.
//
// Rules:
//   - rules/collections/collections.md — "Move-only indexed reads"
//   - rules/memory/copy_move.md — §5.3 "Copy of a copyable field or element"
//   - rules/memory/copy_move.md — §9.1 "Return is intrinsically transferring"
func (a *Analyzer) rejectImplicitIndexedReturnExtraction(expr ast.Expression, elementType Type) bool {
	index, indexed := expr.(*ast.IndexExpression)
	if !indexed || !requiresOwnershipTransfer(elementType) {
		return false
	}
	source := index.String()
	if place, resolved := a.resolvePlace(index); resolved {
		source = place.String()
	}
	a.addErrorAtTokenWithMetadata(
		index.Token,
		diagnostics.ImplicitMoveDisallowed,
		"move the containing collection or return a reference to the element",
		"cannot return %s element %s by ordinary indexing because it is not implicitly copyable",
		typeDisplayName(elementType),
		source,
	)
	return true
}

// validateTerminalReturnConstruction recursively validates only structural
// ownership edges that directly form the returned value. Ordinary calls remain
// governed by their declared parameter modes and are deliberately opaque here.
//
// Rules:
//   - rules/memory/ownership.md — section 17 "Function return boundary"
//   - rules/memory/copy_move.md — sections 9-10
func (a *Analyzer) validateTerminalReturnConstruction(expr ast.Expression) bool {
	if expr == nil {
		return false
	}
	if invalid, known := a.visitUnionOwnershipOperands(expr, a.validateTerminalReturnConstruction); known {
		return invalid
	}

	switch expr := expr.(type) {
	case *ast.StructLiteral:
		invalid := false
		for _, field := range expr.Fields {
			if field != nil && a.validateTerminalReturnConstruction(field.Value) {
				invalid = true
			}
		}
		return invalid
	case *ast.ArrayLiteral:
		invalid := false
		for _, element := range expr.Elements {
			if a.validateTerminalReturnConstruction(element) {
				invalid = true
			}
		}
		return invalid
	case *ast.OkExpression:
		return a.validateTerminalReturnConstruction(expr.Value)
	case *ast.ErrExpression:
		return a.validateTerminalReturnConstruction(expr.Value)
	case *ast.SpreadExpression:
		return a.validateTerminalReturnConstruction(expr.Value)
	case *ast.BitExtractionExpression:
		return a.validateTerminalReturnConstruction(expr.Value)
	case *ast.ConversionExpression:
		return a.validateTerminalReturnConstruction(expr.Value)
	case *ast.PrefixExpression:
		if expr.Operator == "<-" {
			return false // inferPrefixExpression already validated the explicit move.
		}
	case *ast.CallExpression:
		return false // Ordinary calls are not structural ownership edges.
	case *ast.MatchExpression:
		// Match arms are checked in their branch-local ownership state. Doing
		// so again after the merge would lose the relevant Place context.
		return false
	}
	if plan, ok := a.resolvedTransferPlans[expr]; ok && plan.Site == TransferSiteConstruction && plan.Action == TransferMove {
		// Array element construction has already validated and committed this
		// transfer before evaluating the next element (destruction.md §14.2).
		return false
	}
	typ, ok := a.expressionTypes[expr]
	if !ok || typ.Kind == InvalidType {
		return false
	}
	if a.rejectVariadicPackElementReturn(expr, typ) || a.rejectImplicitIndexedReturnExtraction(expr, typ) {
		return true
	}
	place, reusable := a.resolvePlace(expr)
	if !reusable {
		return false
	}
	if !requiresOwnershipTransfer(place.Type) {
		// An accepted copy into the return slot (P17-13).
		a.recordAcceptedCopy(expr, place, TransferSiteReturn)
		return false
	}
	return !a.validateNamedOwnershipSource(ast.OwnershipMove, expr, expressionToken(expr), false, false, TransferSiteReturn)
}

// rejectVariadicPackElementReturn preserves the invocation-lifetime pack
// boundary before applying the more general move-only collection-read rule.
// A pack element may be observed but cannot be transferred out by a return,
// including a terminal Ok or Err payload return.
//
// Rules:
//   - rules/declarations/functions.md — section 34 "Ownership and lifetime"
//   - rules/collections/collections.md — §8.5 "Move-only indexed reads"
func (a *Analyzer) rejectVariadicPackElementReturn(expr ast.Expression, elementType Type) bool {
	if !a.variadicPackElementExpression(expr) || !requiresOwnershipTransfer(elementType) {
		return false
	}
	a.reportInvalidExplicitMove(expressionToken(expr), moveOutOfPackHelp, "cannot move element out of variadic parameter pack")
	return true
}

// isExplicitUnitConversionReturn recognizes the declaration form described by
// rules/types/units.md, "Conversions": a same-named one-argument unit function
// is an explicit conversion boundary and may cross named identity or Kind after
// declaration validation has established compatible dimensions.
func (a *Analyzer) isExplicitUnitConversionReturn(target, source Type) bool {
	fn := a.currentFunctionMetadata
	if a.currentFunctionName != target.Name || fn.ImplTarget != target.Name || target.Unit != target.Name || len(fn.Parameters) != 1 ||
		!hasUnitSemantics(source) || !target.Dimension.Equal(source.Dimension) {
		return false
	}
	return isLinearRatioSemantics(target.UnitSemantics) && isLinearRatioSemantics(source.UnitSemantics)
}

// rejectExplicitReturnStorageMove preserves explicit move restrictions for a
// reusable source while allowing the optional marker on fresh terminal values.
// Copyable self and MMIO observations remain legal ordinary copies, but an
// explicit move must not claim consumption of those special storage roots.
// Rules:
//   - rules/memory/ownership.md — §§9,17,30
//   - rules/memory/copy_move.md — §§18,19.1–19.2
//   - rules/declarations/functions.md — §14
func (a *Analyzer) rejectExplicitReturnStorageMove(stmt *ast.ReturnStatement) bool {
	if stmt.MoveToken.Type != lexer.MOVE_ASSIGN || stmt.Value == nil {
		return false
	}
	place, ok := a.resolvePlace(stmt.Value)
	return ok && (a.rejectOrdinaryMethodWholeSelfConsumption(place, stmt.MoveToken) ||
		a.rejectPhysicalStorageMove(place, stmt.MoveToken))
}
