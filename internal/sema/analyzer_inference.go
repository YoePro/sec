// Expression inference consumes resolved type/member and storage facts.
// Compiler-known Arena operations are owned by analyzer_arena.go, with their
// allocation, domain, dependency and epoch rules documented at each operation.
// Rules: rules/compiler/compiler_analysis.md — §2(3–8);
// rules/corrections/applied/correction25-20260823.md — Part II traceability.
package sema

import (
	"fmt"
	"math/big"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"slices"
)

// Move all infer functions to this file to rerduce the size of analyzer.go

// inferGenericArgumentSubstitution infers from one call argument. A ref or
// ref mut parameter also accepts an owned compatible Place through the
// call-bounded implicit borrow, so its referent pattern is matched against
// the argument's type; the instantiated call still checks borrow authority.
// A concrete parameter gives nothing to infer: that call also checks its
// argument, by value for a literal.
//
// Rules:
//   - rules/memory/borrowing.md — §15.2 "Call-site borrow creation"
//   - rules/declarations/generics.md — generic argument inference
func inferGenericArgumentSubstitution(parameter Type, argument Type, substitution map[string]Type) bool {
	if !typePackPatternNeedsInference(parameter) {
		return true
	}
	if parameter.Kind == ReferenceType && parameter.Element != nil && argument.Kind != ReferenceType {
		return inferGenericTypeSubstitution(*parameter.Element, argument, substitution)
	}
	return inferGenericTypeSubstitution(parameter, argument, substitution)
}

func inferGenericTypeSubstitution(pattern Type, concrete Type, substitution map[string]Type) bool {
	return inferGenericTypeSubstitutionWithFixed(pattern, concrete, substitution, nil)
}

// inferGenericTypeSubstitutionWithFixed infers only parameters not fixed by an
// explicit positional prefix. A fixed parameter is a wildcard during inference;
// the instantiated signature performs the ordinary compatibility check later.
func inferGenericTypeSubstitutionWithFixed(pattern Type, concrete Type, substitution map[string]Type, fixed map[string]struct{}) bool {
	if pattern.Kind == GenericType {
		if _, ok := fixed[pattern.Name]; ok {
			return true
		}
		if existing, ok := substitution[pattern.Name]; ok {
			return sameConcreteType(existing, concrete)
		}
		substitution[pattern.Name] = concrete
		return true
	}

	if pattern.Kind == FunctionType || concrete.Kind == FunctionType {
		if pattern.Kind != FunctionType || concrete.Kind != FunctionType {
			return false
		}
		if normalizedCallableCapability(pattern.FunctionCapability) != normalizedCallableCapability(concrete.FunctionCapability) {
			return false
		}
		if !sameCallableParameterModes(pattern, concrete) {
			return false
		}
		for i := range pattern.FunctionParameterTypes {
			if !inferGenericTypeSubstitutionWithFixed(pattern.FunctionParameterTypes[i], concrete.FunctionParameterTypes[i], substitution, fixed) {
				return false
			}
		}
		if pattern.FunctionReturnType == nil || concrete.FunctionReturnType == nil {
			return pattern.FunctionReturnType == nil && concrete.FunctionReturnType == nil
		}
		return inferGenericTypeSubstitutionWithFixed(*pattern.FunctionReturnType, *concrete.FunctionReturnType, substitution, fixed)
	}

	if pattern.Element != nil || concrete.Element != nil {
		if pattern.Element == nil || concrete.Element == nil || pattern.Kind != concrete.Kind ||
			(pattern.Kind == ArrayType && !sameArrayShape(pattern, concrete)) {
			return false
		}
		return inferGenericTypeSubstitutionWithFixed(*pattern.Element, *concrete.Element, substitution, fixed)
	}

	if len(pattern.TypeArgs) > 0 || len(concrete.TypeArgs) > 0 {
		if pattern.Name != concrete.Name || len(pattern.TypeArgs) != len(concrete.TypeArgs) {
			return false
		}
		for i := range pattern.TypeArgs {
			if !inferGenericTypeSubstitutionWithFixed(pattern.TypeArgs[i], concrete.TypeArgs[i], substitution, fixed) {
				return false
			}
		}
		return true
	}

	return canInitialize(pattern, concrete, nil)
}

// inferAvailabilityExpression resolves an ownership-state query without
// reading the tested Place. This permits querying an unavailable or
// uninitialized Place while keeping availability distinct from Option, null,
// borrow authority, and device state.
//
// Rules:
//   - rules/memory/ownership.md — §5 availability states and §21 availability tests
//   - rules/memory/copy_move.md — §24 "Availability tests and copy/move"
//   - rules/corrections/applied/correction30-20260828.md — §§1–3
func (a *Analyzer) inferAvailabilityExpression(expr *ast.AvailabilityExpression) (Type, expressionValue) {
	place, ok := a.resolvePlace(expr.Place)
	if !ok || !place.Addressable {
		a.reportInvalidExplicitMove(expr.Token, "`is available` tests the ownership state of a named Place: bind the value to a local and test the local.", "is available requires an addressable ownership Place")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.bindAvailabilityPlaceRoot(expr.Place)
	a.recordDiscardedPlaceFacts(expr.Place)
	known, available := a.currentPlaceAvailability(place)
	value := available
	if expr.Negated {
		value = !value
	}
	a.resolvedAvailabilityTests[expr] = ResolvedAvailabilityTest{
		Place: place, Negated: expr.Negated, StaticallyKnown: known, Value: value,
	}
	return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
}

func (a *Analyzer) inferExpression(expr ast.Expression) (Type, expressionValue) {
	a.checkAnalysisCancellation()
	if a.recoveryInvalid(expr, true) {
		a.recordRecoveredExpressionTypes(expr)
		return a.recoveredExpression(expr)
	}
	typ, value := a.inferExpressionUnrecorded(expr)
	typ = a.completePointer(typ)
	if expr != nil {
		a.expressionTypes[expr] = typ
		a.recordCallableTargets(expr, typ)
		a.recordRawPointerExpressionFact(expr, typ)
		a.recordEnumConstant(expr, typ)
		a.recordResolvedOperator(expr, typ)
		a.recordResolvedOperatorEffect(expr)
		a.recordReferenceExpressionUse(expr, typ)
		a.recordDecimalExpressionPlans(expr, typ)
		a.noteObservedTemporaries(expr)
		if success, unwrapped := a.unwrapTryChainReceiver(expr, typ); unwrapped {
			return success, value
		}
	}
	return typ, value
}

func (a *Analyzer) inferExpressionUnrecorded(expr ast.Expression) (Type, expressionValue) {
	if expr == nil {
		// Editor parsing may leave an incomplete expression while the user is
		// typing. Treat it as invalid so semantic features can still respond.
		return Type{Kind: InvalidType}, expressionValue{}
	}

	switch expr := expr.(type) {
	case *ast.InvalidExpression:
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	case *ast.InvalidPattern:
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	case *ast.IntegerLiteral:
		switch expr.Suffix() {
		case "u":
			return Type{Name: "uint", Kind: UintType}, expressionValue{Display: expr.String()}
		case "g":
			return a.types["float"], expressionValue{Display: expr.String()}
		case "m":
			return Type{Name: "decimal", Kind: DecimalType}, expressionValue{Display: expr.String()}
		case "t":
			if !a.validCharScalarLiteral(expr) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			return Type{Name: "char", Kind: CharType}, expressionValue{Display: expr.String()}
		case "r":
			if !a.validUnicodeScalarLiteral(expr) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			return Type{Name: "rune", Kind: RuneType}, expressionValue{Display: expr.String()}
		}
		return Type{Name: "int", Kind: IntType}, expressionValue{Display: expr.String()}
	case *ast.FloatLiteral:
		switch expr.Suffix() {
		case "g":
			return a.types["float"], expressionValue{Display: expr.String()}
		case "m":
			return Type{Name: "decimal", Kind: DecimalType}, expressionValue{Display: expr.String()}
		}
		return Type{Name: "decimal", Kind: DecimalType}, expressionValue{Display: expr.String()}
	case *ast.QuantityLiteral:
		return a.inferQuantityLiteral(expr)
	case *ast.UnitReferenceExpression:
		a.addErrorAtToken(expr.Token, "unit reference %s must be called as %s(value) or accessed as %s.Member", expr.String(), expr.String(), expr.String())
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	case *ast.StringLiteral:
		return Type{Name: "string", Kind: StringType}, expressionValue{Display: expr.String()}
	case *ast.InterpolatedStringLiteral:
		return a.inferInterpolatedStringLiteral(expr)
	case *ast.CharLiteral:
		if !validCharLiteral(expr.Token.Lexeme) {
			a.addErrorAtToken(expr.Token, "character literal must contain exactly one character")
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		// rules/types/types.md — "Character literal": rune by default,
		// independently of the scalar's value (MD-043).
		return Type{Name: "rune", Kind: RuneType}, expressionValue{Display: expr.String()}
	case *ast.BooleanLiteral:
		return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
	case *ast.Identifier:
		if typ, value, handled := a.inferCompilerKnownValue(expr); handled {
			return typ, value
		}
		if a.isNullSentinel(expr) {
			return a.inferNullSentinel(expr)
		}
		symbol, ok := a.symbols.lookup(expr.Value)
		if !ok {
			if typ, named := a.inferNamedFunctionValue(expr); named {
				return typ, expressionValue{Display: expr.String()}
			}
			if a.inLambda {
				if _, outer := a.lambdaOuterSymbols[expr.Value]; outer {
					a.addErrorAtToken(expr.Token, "lambda cannot access outer variable %s without explicit capture", expr.Value)
					return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
				}
			}
			if typ, handled := a.inferImplicitImplProperty(expr); handled {
				return typ, expressionValue{Display: expr.String()}
			}
			// A compiler-known lowercase type name such as list, map or set
			// in value position (for example list[byte].WithCapacity(...)) is a
			// type, not an undefined variable (rules/types/types.md — compiler-known
			// types; rules/collections/collections.md — §13.5 list surface).
			if lexer.ReservedDeclarationNameKindOf(expr.Value) == lexer.CompilerKnownTypeDeclarationName {
				a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.TypeNameUsedAsValue,
					"Collections are created with a literal such as list[T] {} or with their declared default; compiler-known collection types expose no static members unless their rulebook defines them.",
					"%s is a type, not a value", expr.Value)
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			if a.reportLambdaSelfReference(expr.Token, expr.Value) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			if a.reportStaticSelf(expr.Token, expr.Value) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			a.addErrorAtToken(expr.Token, "undefined variable %s", expr.Value)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		a.bindDefinition(expr.Token, symbol.Token)
		a.recordImplicitReceiverUse(expr, symbol)
		// rules/declarations/properties.md, Read access; correction12.md.
		// Implicit property symbols remain available for assignment lookup, but an
		// expression read must independently require a getter.
		if symbol.ImplicitMember {
			if property, propertyOK := a.lookupCurrentImplProperty(expr.Value); propertyOK {
				if !property.HasGetter {
					a.addErrorAtToken(expr.Token, "property %s has no getter", expr.Value)
					return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
				}
				if !a.recordResolvedPropertyRead(expr, a.types[a.currentImplTarget], property) {
					return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
				}
			}
			if symbol.RegisterAccess == RegisterWriteOnly {
				a.addErrorAtToken(expr.Token, "register field %s is write-only and cannot be read", expr.Value)
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
		}
		if assigned, ok := a.assigned[expr.Value]; ok && !assigned {
			a.reportUnassignedUse(expr.Token, expr.Value, nil, "variable %s is unassigned", expr.Value)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if place, placeOK := a.resolvePlace(expr); placeOK && a.checkPlaceAvailableForRead(place, expr.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if a.checkStaleArenaReference(symbol, expr.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if a.suppressPlaceRootRead == 0 && a.checkBorrowedRead(expr.Value, expr.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		a.recordDeferCapture(expr.Value, symbol, expr.Token)
		if identity, known := a.effectiveCallableIdentity(expr.Value, symbol); known {
			a.resolvedCallableIdentities[expr] = identity
		}
		return symbol.Type, expressionValue{Display: expr.String()}
	case *ast.PrefixExpression:
		return a.inferPrefixExpression(expr)
	case *ast.AvailabilityExpression:
		return a.inferAvailabilityExpression(expr)
	case *ast.StateTestExpression:
		return a.inferStateTestExpression(expr)
	case *ast.OptionBindingTestExpression:
		return a.inferOptionBindingTestExpression(expr)
	case *ast.NullTestExpression:
		return a.inferNullTestExpression(expr)
	case *ast.InfixExpression:
		return a.inferInfixExpression(expr)
	case *ast.ConversionExpression:
		return a.inferConversionExpression(expr)
	case *ast.BitExtractionExpression:
		return a.inferBitExtractionExpression(expr)
	case *ast.CallExpression:
		return a.inferCallExpression(expr)
	case *ast.NewExpression:
		return a.inferNewExpression(expr, false)
	case *ast.LambdaExpression:
		return a.inferLambdaExpression(expr)
	case *ast.RuntimeCallExpression:
		return a.inferRuntimeCallExpression(expr)
	case *ast.OkExpression:
		a.addErrorAtToken(expr.Token, "Ok can only be returned from Result-returning function")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	case *ast.ErrExpression:
		a.addErrorAtToken(expr.Token, "Err can only be returned from Result-returning function")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	case *ast.TryExpression:
		a.recordCleanupTrySite(expr)
		success, value := a.inferTryExpression(expr)
		if len(expr.Handlers) == 0 && !a.statementTries[expr] {
			success = a.trySuccessWithOrigin(expr, success)
		}
		a.recordTryAggregateOrigin(expr, success)
		return success, value
	case *ast.SpawnExpression:
		return a.inferSpawnExpression(expr)
	case *ast.AwaitExpression:
		return a.inferAwaitExpression(expr)
	case *ast.MatchExpression:
		return a.inferMatchExpression(expr)
	case *ast.SpreadExpression:
		a.addErrorAtToken(expr.Token, "spread operator is not valid as a standalone expression")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	case *ast.MemberExpression:
		if typ, named := a.inferNamedFunctionValue(expr); named {
			return typ, expressionValue{Display: expr.String()}
		}
		if root := compilerKnownReceiverRoot(expr.Object); root != nil && a.checkArenaBackingBorrowRead(root.Value, expr.Property.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		typ, ok := a.inferMemberExpression(expr)
		if !ok {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if place, ok := a.resolvePlace(expr); ok {
			if a.checkPlaceAvailableForRead(place, expr.Property.Token) || !a.isPlaceBase(expr) && a.checkBorrowedReadPlace(place, expr.Property.Token) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			a.recordDeferPlace(place, expr.Property.Token)
		} else {
			a.recordDeferPropertyBase(expr)
		}
		if typeCarriesReferenceOrigin(typ) && a.checkStaleHeldReference(expr, expr.Property.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return typ, expressionValue{Display: expr.String()}
	case *ast.ArrayLiteral:
		return a.inferArrayLiteral(expr)
	case *ast.IndexExpression:
		typ, value := a.inferIndexExpression(expr)
		if typ.Kind != InvalidType {
			if typeCarriesReferenceOrigin(typ) && a.checkStaleHeldReference(expr, expr.Token) {
				return Type{Kind: InvalidType}, value
			}
			if place, ok := a.resolvePlace(expr); ok {
				if !a.isPlaceBase(expr) && a.checkBorrowedReadPlace(place, expr.Token) {
					return Type{Kind: InvalidType}, value
				}
				a.recordDeferPlace(place, expr.Token)
			}
		}
		return typ, value
	case *ast.SliceExpression:
		typ, value := a.inferSliceExpression(expr)
		if typ.Kind != InvalidType {
			if place, ok := a.resolvePlace(expr); ok {
				if a.checkBorrowedReadPlace(place, expr.Token) {
					return Type{Kind: InvalidType}, value
				}
				a.recordDeferPlace(place, expr.Token)
			}
		}
		return typ, value
	case *ast.RefExpression:
		return a.inferRefExpression(expr)
	case *ast.StructLiteral:
		return a.inferStructLiteral(expr)
	case *ast.CollectionLiteral:
		return a.inferCollectionLiteral(expr)
	case *ast.SetLiteral:
		return a.inferSetLiteral(expr)
	case *ast.BlockExpression:
		return a.inferBlockExpression(expr)
	case *ast.RangeExpression:
		// Ranges are contextual: for, membership, slicing, switch cases,
		// array literal segments, and Append on an owning dynamic array
		// handle them before ordinary inference. Anywhere else a range would
		// be a first-class value, which Sec 0.1 does not have.
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.ArrayRangeSegmentInvalid,
			"Ranges appear only in for loops, membership tests, slicing, switch cases, array literals, and Append on an owning dynamic array.",
			"a range is not a value in Sec 0.1")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	default:
		return Type{Kind: InvalidType}, expressionValue{}
	}
}

// inferInterpolatedStringLiteral analyzes every embedded expression with the
// ordinary expression rules while retaining string as the type of the complete
// literal. This records definition, type, ownership, and effect facts at the
// parser-preserved nested source positions and lets ordinary diagnostics reach
// editor and compiler clients.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §14.3 "Interpolated strings"
//   - rules/tooling/lsp.md — "Incomplete-source handling"
func (a *Analyzer) inferInterpolatedStringLiteral(expr *ast.InterpolatedStringLiteral) (Type, expressionValue) {
	plan := ResolvedInterpolationPlan{}
	valid := true
	// rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md
	// § 6.12: a candidate retained after L1021 is not a string value; the
	// lexer diagnostic already explains it, so no cascading error is added.
	if expr.Malformed {
		for _, part := range expr.Parts {
			if part.Expression != nil {
				a.inferExpression(part.Expression)
			}
		}
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	for sourceIndex, part := range expr.Parts {
		if part.Expression == nil {
			continue
		}
		valueType, _ := a.inferExpression(part.Expression)
		if valueType.Kind == InvalidType {
			valid = false
			continue
		}
		hole, ok := a.resolveInterpolationFormatter(sourceIndex, valueType)
		if !ok {
			a.addErrorAtTokenWithMetadata(
				expressionToken(part.Expression),
				diagnostics.OperatorInvalidInterpolationValue,
				"Define an exact shared fn ToString() Result[string, StringError] method or interpolate a supported printable value.",
				"%s has no canonical interpolation formatting contract",
				typeDisplayName(valueType),
			)
			valid = false
			continue
		}
		plan.Holes = append(plan.Holes, hole)
		if hole.UserFunction != nil {
			// The hole is the shared receiver of its ToString call, borrowed
			// like the object of value.ToString() (operators.md § 29.4(2)).
			a.recordReceiverReferencePlan(*hole.UserFunction, part.Expression)
		}
		if hole.UserFunction != nil && !a.summaryPass && a.callGraphPathReachable {
			a.noteStaticWriteCall(hole.UserFunction.Name, part.Token)
			a.callGraph.addCall(a.currentCallable, *hole.UserFunction, part.Token, CallDispatchStaticMethod, CallExecutionSynchronous)
		}
	}
	if valid {
		a.resolvedInterpolationPlans[expr] = plan
		a.recordInterpolationStringConcatPlan(expr, plan)
	}
	return Type{Name: "string", Kind: StringType}, expressionValue{Display: expr.String()}
}

// inferExpressionWithExpected applies contextual literal shaping and records
// the resolved expression type consumed by Semantic IR and other clients.
//
// Rules:
//   - rules/types/types.md — "Context shaping" and "Character literal"
//   - rules/foundations/lexical_structure.md — §13 "Character literals"
//
// inferExpressionWithExpected applies declared/call/result contexts to literals
// and constructors, retaining source float family while selecting target width.
// Rules: rules/types/types.md — "Context shaping";
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§11–19.
func (a *Analyzer) inferExpressionWithExpected(expr ast.Expression, expected Type) (Type, expressionValue) {
	if a.recoveryInvalid(expr, true) {
		a.recordRecoveredExpressionTypes(expr)
		return a.recoveredExpression(expr)
	}
	if typ, compact := a.recordCompactArenaDefault(expr); compact {
		return typ, expressionValue{Display: expr.String()}
	}
	if tryExpr, ok := expr.(*ast.TryExpression); ok && tryExpr.Expression != nil {
		a.expectedExpressionTypes[tryExpr.Expression] = expected
		defer delete(a.expectedExpressionTypes, tryExpr.Expression)
	}
	if expr != nil {
		a.expectedExpressionTypes[expr] = expected
		defer delete(a.expectedExpressionTypes, expr)
	}
	if typ, shaped := a.shapeCharacterLiteral(expr, expected); shaped {
		return typ, expressionValue{Display: expr.String()}
	}
	if lit, ok := expr.(*ast.ArrayLiteral); ok {
		// Record the contextually typed literal like every other inferred
		// expression; later provenance and ownership passes read this fact
		// and must not re-infer an empty literal without its context.
		typ, value := a.inferArrayLiteralWithExpected(lit, expected)
		a.expressionTypes[expr] = typ
		return typ, value
	}
	if typ, selected := a.overloadedFunctionValue(expr, expected); selected {
		return typ, expressionValue{Display: expr.String()}
	}
	if expected.Kind == ResultType {
		if typ, resolved := a.resolveResultValueInitializer(expected, expr); resolved {
			a.expressionTypes[expr] = typ
			return typ, expressionValue{Display: expr.String()}
		}
	}
	if typ, value, ok := a.inferExpectedUnionVariantExpression(expr, expected); ok {
		a.expressionTypes[expr] = typ
		return typ, value
	}
	call, ok := expr.(*ast.CallExpression)
	if !ok || expected.Kind == InvalidType || expected.Kind == "" {
		typ, value := a.inferExpression(expr)
		if literalShapesToContext(expected) && isUntypedNumericExpression(expr) {
			// An untyped numeric literal in a float or decimal128 context is
			// shaped to that type and recorded so, not kept as decimal or int
			// (types.md "Context shaping", § 12(10); package20.md § 11).
			typ, _ = a.contextualNumericLiteralType(expr, typ, expected)
		}
		return a.typeWithExpectedDimension(expr, typ, value, expected)
	}
	if typ, value, ok := a.inferCallAsUnionVariantConstructor(call, &expected); ok {
		a.expressionTypes[expr] = typ
		return typ, value
	}
	if callExpressionName(call) == "" {
		return a.inferExpression(expr)
	}
	if typ, value, ok := a.inferCallExpressionWithExpected(call, expected); ok {
		// Context-selected calls publish the same expression fact as the
		// ordinary call path (rules/compiler/semantic_ir.md §§27A,60).
		a.expressionTypes[expr] = typ
		return typ, value
	}
	typ, value := a.inferExpression(expr)
	return a.typeWithExpectedDimension(expr, typ, value, expected)
}

func (a *Analyzer) inferExpressionInCancellableContext(expr ast.Expression) (Type, expressionValue) {
	var typ Type
	var value expressionValue
	a.withCancellableContext(func() {
		typ, value = a.inferExpression(expr)
	})
	return typ, value
}

func (a *Analyzer) inferAwaitExpression(expr *ast.AwaitExpression) (Type, expressionValue) {
	if a.inDeferBlock {
		a.reportInvalidDeferredCleanup(expr.Token, "await")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if expr.Value == nil {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.checkLiveMutexGuardsAcrossBoundary(expr.Token, "await")
	a.recordBlockingOperation("await", expr.Token)
	valueType, _ := a.inferExpression(expr.Value)
	if valueType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !isTaskType(valueType) {
		if help := TaskTypeExplanation(valueType); help != "" {
			a.addErrorAtTokenWithMetadata(expressionToken(expr.Value), diagnostics.TaskFailureDomainMismatch, help, "await requires an owning Task[T], got %s", typeDisplayName(valueType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		a.addErrorAtToken(expressionToken(expr.Value), "await requires Task[T], got %s", typeDisplayName(valueType))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.completeConcurrentOwnership(expr, selectCommitAwait, expr.Value, expr.Token)
	// rules/concurrency/await.md §§2, 5, and 17: await consumes Task[T] but
	// never erases cancellation, panic, or task-execution failure. The complete
	// task return T remains nested in TaskOutcome[T]. Runtime commit/cancellation
	// cleanup remains a later Semantic IR and lowering responsibility.
	carrier, _ := executionHandleCarrier(valueType)
	return a.intrinsicGenericType("TaskOutcome", carrier.TypeArgs[0]), expressionValue{Display: expr.String()}
}

// inferStructLiteral resolves compiler-owned literals before ordinary aggregate
// and union construction, preserving each family's own component contracts.
// Rules: rules/declarations/struct.md — struct literals;
// rules/collections/shaped-types.md — §§4.1,6.0,15.3;
// rules/concurrency/threads.md — §§7(2–6),8(1–7).
func (a *Analyzer) inferStructLiteral(expr *ast.StructLiteral) (Type, expressionValue) {
	if typ, handled := a.inferCpuSetLiteral(expr); handled {
		return typ, expressionValue{Display: expr.String()}
	}
	if typ, handled := a.inferShapedMetadataLiteral(expr); handled {
		return typ, expressionValue{Display: expr.String()}
	}
	if unionType, value, unionOK := a.inferStructLiteralAsUnionVariant(expr, nil); unionOK {
		return unionType, value
	}

	// rules/types/default_values.md: a materialized default already carries
	// its exact (possibly generic-instance) struct type.
	typ, ok := a.synthesizedStructTypes[expr]
	if !ok {
		typ, ok = a.resolveType(expr.Type)
	}
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if isBuiltinArenaType(typ) {
		return a.inferArenaDefaultLiteral(expr)
	}

	// rules/concurrency/mutex.md §13: representation is runtime-private,
	// with no source constructor defined by temporal.md §4.
	if typ.MonotonicPoint {
		a.addErrorAtToken(expr.Token, "Instant has no source struct constructor; its representation is runtime-private")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	// Rules: rules/concurrency/mutex.md — §§4–8,18(1),(6),
	// rules/concurrency/threads.md — §8(4–6);
	// rules/concurrency/cancellation.md — §§35–36;
	// rules/concurrency/atomics.md — §§7(5–7),11: opaque
	// synchronization/acquisition state is never an ordinary source struct.
	if isProcessObserverType(typ) {
		a.reportProcessObserverConstruction(expr.Token, true)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if isThreadObserverType(typ) {
		a.reportThreadObserverConstruction(expr.Token, true)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if _, owner := ownerCarrierType(typ); owner {
		a.reportOwnerConstruction(expr.Token, typ)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if typ.Intrinsic && (isMutexType(typ) || isMutexGuardType(typ) || isCancellationContextType(typ) || isThreadAttachmentType(typ) || typ.Name == "ThreadStorage" || isAtomicType(typ)) {
		a.addErrorAtToken(expr.Token, "%s has no source struct constructor; its representation is runtime-private", typ.Name)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if typ.Kind != StructType {
		a.addErrorAtToken(expr.Token, "%s is not a struct type", typ.Name)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if typ.ForeignUnion && !a.checkForeignUnionLiteral(typ, expr) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	seen := map[string]lexer.Token{}
	fieldIDs := map[string]uint32{}
	finalFields := make([]ResolvedStructFinalField, len(typ.Fields))
	for index, field := range typ.Fields {
		fieldIDs[field.Name] = uint32(index)
		finalFields[index] = ResolvedStructFinalField{
			FieldID: uint32(index), FieldName: field.Name, FieldType: field.Type, SourceEntryIndex: -1,
		}
	}
	entries := make([]ResolvedStructEntry, 0, len(expr.Fields))
	planValid := true
	ownershipValid := true
	spreadSuppliesFields := false
	for sourceIndex, field := range expr.Fields {
		if field.Spread {
			spreadType, _ := a.inferExpression(field.Value)
			if spreadType.Kind == InvalidType {
				planValid = false
				continue
			}
			if !a.validateStructSpreadSource(typ, spreadType, field.Token) {
				planValid = false
				continue
			}
			entries = append(entries, ResolvedStructEntry{SourceIndex: sourceIndex, Kind: StructEntrySpread, Expression: field.Value, Type: spreadType})
			for index, declared := range typ.Fields {
				// rules/declarations/spread.md: a spread never overwrites an
				// explicit field, but a later spread replaces an earlier spread.
				if _, explicit := seen[declared.Name]; explicit {
					continue
				}
				finalFields[index].SourceKind = StructFieldSourceSpread
				finalFields[index].SourceEntryIndex = sourceIndex
				finalFields[index].SpreadFieldID = uint32(index)
				finalFields[index].Action = resolvedStructCopyAction(declared.Type)
			}
			// rules/declarations/spread.md; correction14.md permits only a fully
			// validated spread to suppress omitted-field diagnostics.
			spreadSuppliesFields = true
			continue
		}
		if _, exists := seen[field.Name.Value]; exists {
			a.addErrorAtToken(field.Name.Token, "duplicate field %q in struct literal %s", field.Name.Value, typ.Name)
			planValid = false
			continue
		}
		seen[field.Name.Value] = field.Name.Token

		fieldType, ok := lookupStructField(typ, field.Name.Value)
		if !ok {
			a.addErrorAtToken(field.Name.Token, "unknown field %q in struct %s", field.Name.Value, typ.Name)
			planValid = false
			continue
		}
		if !a.canAccessStructField(typ, field.Name.Value) {
			a.addErrorAtToken(field.Name.Token, "field %s on %s is not accessible from module %s", field.Name.Value, typeDisplayName(typ), moduleDisplayName(a.currentModule))
			planValid = false
			continue
		}
		if definition, exists := memberDefinitionToken(typ, field.Name.Value); exists {
			a.bindDefinition(field.Name.Token, definition)
		}
		if a.rejectFlexibleLiteralField(typ, field) {
			planValid = false
			continue
		}

		// rules/types/types.md and rules/declarations/unions.md: aggregate
		// fields provide the expected union type, allowing canonical contextual
		// constructors such as None or None() for Option[T].
		if field.SynthesizedDefault && needsCompactArenaDefault(DefaultValueOf(fieldType)) {
			if _, exists := a.compactArenaDefaults[field.Value]; !exists {
				field.Value = a.defaultExpression(DefaultValueOf(fieldType), fieldType, expr.Token)
			}
		}
		// A default materialized here carries this literal's own token.
		if literal, nested := field.Value.(*ast.StructLiteral); nested && literal.Token == expr.Token && a.lostSynthesizedType(literal, fieldType) {
			field.Value = a.defaultExpression(DefaultValueOf(fieldType), fieldType, expr.Token)
			a.recordSynthesizedDefaultTypes(field.Value, fieldType)
		}
		valueType, _ := a.inferOwningConstructionValue(field.Value, fieldType)
		if a.rejectImplicitBorrow(fieldType, valueType, field.Value) {
			planValid = false
			continue
		}
		if valueType.Kind != InvalidType && !a.canInitialize(fieldType, valueType, field.Value) {
			a.addTypeMismatchError(expressionToken(field.Value), fieldType, valueType, field.Value, "cannot initialize field %s with %s", field.Name.Value, typeDisplayName(valueType))
			planValid = false
			continue
		}
		if valueType.Kind == InvalidType {
			planValid = false
			continue
		}
		if a.checkCompileTimeContractExpression(fieldType, field.Value) || !a.checkBitfieldValue(typ.Fields[fieldIDs[field.Name.Value]], field.Value, valueType) {
			planValid = false
		}
		if !a.validateOwningConstructionSource(field.Value, TransferSiteConstruction) {
			planValid = false
			ownershipValid = false
			continue
		}
		if !a.commitConstructionMove(field.Value, valueType) {
			planValid = false
			ownershipValid = false
			continue
		}
		fieldID := fieldIDs[field.Name.Value]
		entries = append(entries, ResolvedStructEntry{SourceIndex: sourceIndex, Kind: StructEntryExplicit, FieldName: field.Name.Value, FieldID: fieldID, Expression: field.Value, Type: valueType})
		finalFields[fieldID].SourceKind = StructFieldSourceExplicit
		finalFields[fieldID].SourceEntryIndex = sourceIndex
		finalFields[fieldID].Action = resolvedStructExpressionAction(field.Value, fieldType)
	}
	for index, field := range typ.Fields {
		if finalFields[index].SourceKind != "" || isEventType(field.Type) {
			continue
		}
		// A syntactically supplied explicit field may already have its own type
		// diagnostic. Do not cascade with a misleading omitted-field error.
		if _, supplied := seen[field.Name]; supplied {
			planValid = false
			continue
		}
		if typ.ForeignUnion {
			continue // The written member is the whole value.
		}
		if typ.ForeignABI != "" && !field.ForeignFlexible {
			start := len(a.errors)
			a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.MissingNonDefaultableField,
				"write every field; the C declaration gives the fields no starting value",
				"field %q of the C struct %s must be initialized", field.Name, typ.Name)
			a.relateMissingDefault(start, field.Type, field.Token)
			planValid = false
			continue
		}
		resolution := threadConfigFieldDefault(typ, field)
		if resolution.Kind == NoDefault {
			start := len(a.errors)
			// rules/types/default_values.md, "Diagnostics": an omitted field
			// whose type default is invalid or ambiguous keeps that specific
			// identity instead of the generic non-defaultable-field diagnostic.
			if field.Type.InvalidExplicitDefault {
				a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.InvalidDefaultedField, "initialize the field explicitly or correct the explicit default of "+typeDisplayName(field.Type), "omitted field %q in struct %s cannot be default-initialized because the explicit default of %s is invalid", field.Name, typ.Name, typeDisplayName(field.Type))
			} else if id, help, reason, ambiguous := noDefaultDiagnostic(field.Type); ambiguous {
				a.addErrorAtTokenWithMetadata(expr.Token, id, "initialize the field explicitly or "+help, "omitted field %q in struct %s must be initialized because %s", field.Name, typ.Name, reason)
			} else {
				a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.MissingNonDefaultableField, "initialize the field explicitly", "field %q in struct %s has no default value and must be initialized", field.Name, typ.Name)
			}
			a.relateMissingDefault(start, field.Type, field.Token)
			planValid = false
			continue
		}
		finalFields[index].SourceKind = StructFieldSourceDefault
		finalFields[index].Action = StructFieldConstructDirect
		finalFields[index].Default = resolution
		if DefaultResolutionHasArena(resolution) {
			// MD-136 T07: every omitted Arena gets its own default creation.
			if value := a.defaultExpression(resolution, field.Type, expr.Token); value != nil {
				a.recordSynthesizedDefaultTypes(value, field.Type)
				a.inferExpressionWithExpected(value, field.Type)
				finalFields[index].DefaultExpression = value
			}
		}
	}
	if planValid {
		a.resolvedStructLiteralPlans[expr] = ResolvedStructLiteralPlan{
			StructType: typ, Entries: entries, FinalFields: finalFields, FullyInitialized: true,
		}
	}
	if !ownershipValid {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if planValid && a.recordConstrainedConstruction(expr, typ) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	// A valid same-type spread supplies every direct field. Without one, apply
	// semantic defaults only after all explicit entries have been resolved.
	if a.legacyDefaultAST && !spreadSuppliesFields {
		for _, field := range typ.Fields {
			if isEventType(field.Type) || field.ForeignFlexible {
				continue
			}
			if _, supplied := seen[field.Name]; supplied {
				continue
			}
			resolution := threadConfigFieldDefault(typ, field)
			value := a.defaultExpression(resolution, field.Type, expr.Token)
			if value == nil {
				continue
			}
			a.recordSynthesizedDefaultTypes(value, field.Type)
			expr.Fields = append(expr.Fields, &ast.StructLiteralField{Token: expr.Token, Name: &ast.Identifier{Token: field.Token, Value: field.Name}, Value: value, SynthesizedDefault: needsCompactArenaDefault(resolution)})
		}
	}

	return typ, expressionValue{Display: expr.String()}
}

// inferOwningConstructionValue admits expression-level <- exactly where an
// aggregate or union payload owns its value. The surrounding return context,
// when present, is inherited by nested construction.
func (a *Analyzer) inferOwningConstructionValue(expr ast.Expression, expected Type) (Type, expressionValue) {
	a.constructionOwnershipDepth++
	defer func() { a.constructionOwnershipDepth-- }()
	return a.inferExpressionWithExpected(expr, expected)
}

func (a *Analyzer) inferMemberExpression(expr *ast.MemberExpression) (Type, bool) {
	if _, functions := a.namedFunctionValues(expr); len(functions) > 0 {
		typ, _ := a.inferNamedFunctionValue(expr)
		return typ, typ.Kind != InvalidType
	}
	if reference, unit := expr.Object.(*ast.UnitReferenceExpression); unit {
		return a.inferUnitMemberExpression(expr, reference)
	}
	if layoutType, handled := a.inferTensorLayoutVariant(expr); handled {
		return layoutType, layoutType.Kind != InvalidType
	}
	if named, ok := expr.Object.(*ast.Identifier); ok && a.rejectIncompleteSizeOf(expr, a.types[a.resolveTypeName(named.Value)]) {
		return Type{Kind: InvalidType}, false
	}
	if enumType, ok := a.inferEnumValueExpression(expr); ok {
		return enumType, true
	}
	if unionType, ok := a.inferUnionVariantExpression(expr); ok {
		return unionType, true
	}
	if staticType, ok := a.inferStaticMemberExpression(expr); ok {
		return staticType, true
	}
	if variableType, ok := a.inferModuleVariableMember(expr); ok {
		return variableType, variableType.Kind != InvalidType
	}

	if member, ok := expr.Object.(*ast.MemberExpression); ok && expr.Property.Value == "Ptr" {
		a.flexibleAddress = member
	}
	objectType, _ := a.inferPlaceBase(expr.Object)
	if objectType.Kind == InvalidType {
		return Type{Kind: InvalidType}, false
	}
	if a.rejectIncompleteSizeOf(expr, dereferenceType(objectType)) ||
		a.rejectProcessObserverPlatform(objectType, expr.Property.Value, expr.Property.Token) {
		return Type{Kind: InvalidType}, false
	}
	if a.rejectThreadObserverMember(objectType, expr.Property.Value, expr.Property.Token) {
		return Type{Kind: InvalidType}, false
	}
	if a.rejectHardwareFieldAccess(expr, objectType) {
		return Type{Kind: InvalidType}, false
	}
	objectType = dereferenceType(objectType)
	if a.rejectRetiredStringSlice(objectType, expr.Property.Value, expr.Property.Token) {
		return Type{Kind: InvalidType}, false
	}
	if definition, exists := memberDefinitionToken(objectType, expr.Property.Value); exists {
		a.bindDefinition(expr.Property.Token, definition)
	}

	// As* conversions are properties; unsafe authorizes the property read.
	// Rules: rules/memory/raw_pointers.md §18A;
	// rules/corrections/applied/md070-as-property-naming-correction-20261106.md §2.
	if objectType.Kind == RawPtrType && (expr.Property.Value == "AsRef" || expr.Property.Value == "AsRefMut") {
		if member, found := compilerKnownMember(objectType, expr.Property.Value, false); found {
			a.compilerKnownMemberFacts[sourceTokenLocation(expr.Property.Token)] = member
		}
		typ, _, _ := a.inferRawPointerReferenceConversion(expr, objectType)
		return typ, typ.Kind != InvalidType
	}

	if expr.Property.Value == "Ptr" || expr.Property.Value == "ptr" {
		member, exists := compilerKnownMember(objectType, expr.Property.Value, false)
		if !exists || member.Kind != CompilerKnownProperty {
			a.addErrorAtToken(expr.Property.Token, "unknown member %s on %s", expr.Property.Value, typeDisplayName(objectType))
			return Type{Kind: InvalidType}, false
		}
		a.compilerKnownMemberFacts[sourceTokenLocation(expr.Property.Token)] = member
		if a.rejectBitfieldAddress(expr.Object, expr.Property.Token) {
			return Type{Kind: InvalidType}, false
		}
		return a.inferPointerMember(expr, objectType)
	}

	if member, ok := compilerKnownMember(objectType, expr.Property.Value, false); ok && member.Kind == CompilerKnownProperty {
		a.compilerKnownMemberFacts[sourceTokenLocation(expr.Property.Token)] = member
		if typ, handled := a.inferFloatCheckedGetter(expr, objectType, member); handled {
			return typ, typ.Kind != InvalidType
		}
		if member.ID == arenaHasResetHeadroomID {
			a.recordArenaHeadroomObservation(expr)
		}
		if member.Name == "Len" && objectType.Kind == SliceType {
			a.recordSliceLengthUse(expr, expr.Object)
		}
		if member.Name == "Len" || member.Name == "IsEmpty" {
			a.recordTemporaryArrayOwner(expr.Object)
		}
		if member.Name == "OkRef" || member.Name == "ErrRef" {
			return a.inferBorrowedResultProjection(expr, objectType, member)
		}
		// cancellation.md §§35(4),38: this property borrows the child
		// identity from its source, never an independent owned Context.
		if member.ID == "CKM-CONTEXTSOURCE-CONTEXT" {
			return a.referenceTypeWithOriginFromExpression(a.refinedCompilerKnownType(member.Result), expr.Object), true
		}
		return a.refinedCompilerKnownType(member.Result), true
	}

	if a.rejectLegacyChannelEndpoint(expr, objectType) {
		return Type{Kind: InvalidType}, false
	}

	// rules/concurrency/mutex.md §§30–32: reuse ordinary protected-member
	// validation and metadata without changing the guard expression's type.
	if isMutexGuardType(objectType) {
		objectType = mutexGuardMemberOwner(objectType)
		if definition, exists := memberDefinitionToken(objectType, expr.Property.Value); exists {
			a.bindDefinition(expr.Property.Token, definition)
		}
	}
	if fieldType, ok := lookupStructField(objectType, expr.Property.Value); ok {
		if !a.canAccessStructField(objectType, expr.Property.Value) {
			a.addErrorAtToken(expr.Property.Token, "field %s on %s is not accessible from module %s", expr.Property.Value, typeDisplayName(objectType), moduleDisplayName(a.currentModule))
			return Type{Kind: InvalidType}, false
		}
		for fieldID, field := range objectType.Fields {
			if field.Name != expr.Property.Value {
				continue
			}
			if field.ForeignFlexible && !a.checkFlexibleMemberUse(expr) {
				return Type{Kind: InvalidType}, false
			}
			a.resolvedStructMemberPlans[expr] = ResolvedStructMemberPlan{
				Kind: MemberStoredField, OwnerType: objectType, MemberType: fieldType,
				FieldID: uint32(fieldID), FieldName: field.Name, Tags: cloneStructTags(field.Tags),
				Action: resolvedStructCopyAction(fieldType),
			}
			a.recordTemporaryFieldPlace(expr)
			break
		}
		if fieldType.Kind == ReferenceType {
			fieldType = a.storedReferenceType(fieldType, expr, expr.Object)
		}
		return a.mutexGuardMemberReference(expr, fieldType), true
	}
	if event, ok := lookupEvent(objectType, expr.Property.Value); ok {
		return event.Type, true
	}
	if field, ok := lookupRegisterFieldInfo(objectType, expr.Property.Value); ok {
		if field.Access == RegisterWriteOnly {
			a.addErrorAtToken(expr.Property.Token, "register field %s.%s is write-only and cannot be read", typeDisplayName(objectType), expr.Property.Value)
			return Type{Kind: InvalidType}, false
		}
		a.recordRegisterField(expr, objectType)
		return field.Type, true
	}
	if objectType.Kind == RegisterType && expr.Property.Value == "_" {
		a.addErrorAtToken(expr.Property.Token, "reserved register field _ cannot be accessed")
		return Type{Kind: InvalidType}, false
	}

	if candidate, exists := a.lookupResolvedProperty(objectType, expr.Property.Value); exists {
		if candidate.Static {
			a.addErrorAtToken(expr.Property.Token, "static property %s.%s must be accessed through type %s", typeDisplayName(objectType), expr.Property.Value, typeDisplayName(objectType))
			return Type{Kind: InvalidType}, false
		}
		property, readable := a.resolveReadableProperty(objectType, expr.Property.Value, expr.Property.Token)
		if !readable {
			return Type{Kind: InvalidType}, false
		}
		a.resolvedStructMemberPlans[expr] = ResolvedStructMemberPlan{
			Kind: MemberProperty, OwnerType: objectType, MemberType: property.Type, FieldName: property.Name,
		}
		if !a.recordResolvedPropertyRead(expr, objectType, property) {
			return Type{Kind: InvalidType}, false
		}
		return a.mutexGuardMemberReference(expr, property.Type), true
	}

	// A legacy lowercase spelling of a CamelCase compiler-known member, such as
	// `worker.status`, is not canonical; name the member it meant.
	// Rules: rules/concurrency/threads.md — § 26(4)–(5); rules/compiler/compiler_known_members.md — naming
	if typ, ok := a.shapedMetadataProperty(objectType, expr.Property.Value); ok {
		return typ, true
	}
	if a.rejectPortableThreadTerminationMember(objectType, expr.Property.Value, expr.Property.Token) {
		return Type{Kind: InvalidType}, false
	}
	if canonical, ok := caseInsensitiveCompilerKnownMember(objectType, expr.Property.Value); ok {
		a.addErrorAtTokenWithMetadata(expr.Property.Token, "",
			"use the canonical CamelCase member `"+canonical+"`; lowercase member spellings are not Sec 0.1 syntax",
			"unknown member %s on %s", expr.Property.Value, typeDisplayName(objectType))
		return Type{Kind: InvalidType}, false
	}
	if a.instanceQualifiedStaticStorage(objectType, expr.Property.Value) {
		a.reportInstanceQualifiedStatic(expr.Property.Token, objectType, expr.Property.Value)
		return Type{Kind: InvalidType}, false
	}
	a.addErrorAtToken(expr.Property.Token, "unknown member %s on %s", expr.Property.Value, typeDisplayName(objectType))
	return Type{Kind: InvalidType}, false
}

// inferPointerMember forms a raw address only for an authorized addressable Place.
// Rules: rules/memory/raw_pointers.md — §§17(7–9),34(1–4).
func (a *Analyzer) inferPointerMember(expr *ast.MemberExpression, objectType Type) (Type, bool) {
	memberName := expr.Property.Value
	if !a.authorizeUnsafe(UnsafeAddressOf, memberName, expr.Property.Token, nil, nil) {
		a.addErrorAtTokenWithMetadata(expr.Property.Token, diagnostics.RawPointerUnsafeRequired,
			"Form this addressable Place pointer inside an unsafe { } block; call-form unsafe cannot authorize a property read. Verify its lifetime and access contract first; the pointer does not retain the owner or grant borrow authority.", "member %s requires unsafe", memberName)
		return Type{Kind: InvalidType}, false
	}
	if !isAddressablePointerSource(expr.Object) {
		a.reportInvalidRawPointerOperation(expr.Property.Token, "Take the address of an addressable Place; a temporary or computed property does not identify stable stored memory.", "member %s requires an addressable value", memberName)
		return Type{Kind: InvalidType}, false
	}
	return compilerKnownRawPointerResult(objectType), true
}

// hasStaticMember reports a static storage member or static property of a
// type's impl, which `Type.Name` reads when no case or variant has that name.
// Rules: rules/declarations/static.md — §§ 8, 11, 13.
func (a *Analyzer) hasStaticMember(typeName string, typ Type, name string) bool {
	if symbol, ok := a.symbols.lookup(typeName + "." + name); ok && symbol.Storage == StorageOriginStatic {
		return true
	}
	property, ok := lookupProperty(typ, name)
	return ok && property.Static
}

// inferStaticMemberExpression resolves associated members against their exact
// concrete type owner before selecting the property or stored declaration.
// Rules: rules/declarations/static.md — §§8,11;
// rules/library/core-library.md — §9.4(7); rules/declarations/generics.md — §9.
func (a *Analyzer) inferStaticMemberExpression(expr *ast.MemberExpression) (Type, bool) {
	// A lexical value (including self) wins over a same-shaped type path.
	// rules/declarations/static.md, section 8 requires a type-qualified access.
	if root, ok := expressionRootIdentifier(expr.Object); ok && root == "self" {
		return Type{}, false
	}
	object := expr.Object
	if indexed, ok := object.(*ast.IndexExpression); ok && len(expr.OwnerGenericArguments) > 0 {
		object = indexed.Left
	}
	path, ok := typePathFromExpression(object)
	if !ok {
		return Type{}, false
	}
	typeName := a.resolveTypeName(path)
	typ, exists := a.types[typeName]
	if !exists {
		typ, exists = a.genericParameterOwner(expr.Object)
		sizeOf := exists && a.genericParameterSizeOf(typ, expr.Property)
		if !exists || len(typ.Properties) == 0 && !sizeOf {
			return Type{}, false
		}
		a.bindDefinition(expressionToken(expr.Object), a.genericTypeDefinitions[typ.Name])
		if sizeOf {
			return builtinType("uint"), true
		}
	}
	if owner, written := a.memberOwnerReference(expr, typeName); written {
		concrete, resolved := a.resolveType(owner)
		if !resolved {
			return Type{Kind: InvalidType}, true
		}
		typ = concrete
	}
	memberName := typeName + "." + expr.Property.Value
	symbol, exists := a.symbols.lookup(memberName)
	if !exists {
		// rules/declarations/static.md, sections 8 and 11. Static
		// properties use type-qualified lookup and getter semantics.
		if property, found := lookupProperty(typ, expr.Property.Value); found {
			if !a.checkPropertyVisibility(typ, property, expr.Property.Token) {
				return Type{Kind: InvalidType}, true
			}
			if !property.Static {
				a.addErrorAtToken(expr.Property.Token, "instance property %s.%s requires a value receiver", typeDisplayName(typ), expr.Property.Value)
				return Type{Kind: InvalidType}, true
			}
			a.bindDefinition(expr.Property.Token, property.Token)
			if !property.HasGetter {
				a.addErrorAtToken(expr.Property.Token, "property %s has no getter", expr.Property.Value)
				return Type{Kind: InvalidType}, true
			}
			a.resolvedStructMemberPlans[expr] = ResolvedStructMemberPlan{
				Kind: MemberProperty, OwnerType: typ, MemberType: property.Type, FieldName: property.Name,
			}
			a.recordResolvedPropertyRead(expr, typ, property)
			return property.Type, true
		}
		if member, ok := compilerKnownMember(typ, expr.Property.Value, true); ok && member.Kind == CompilerKnownProperty {
			a.compilerKnownMemberFacts[sourceTokenLocation(expr.Property.Token)] = member
			if member.ID == "CKM-NUMERIC-UNIT" {
				a.numericUnitOwners[expr] = typ
			}
			if a.rejectUnavailableFloatConstant(expr, typ, member) {
				return Type{Kind: InvalidType}, true
			}
			if member.ID == "CKM-SIZEOF-TYPE" {
				a.recordSizeOfTypeSubject(expr.Property.Token, typ)
			}
			return a.refinedCompilerKnownType(member.Result), true
		}
		if a.reportMisspelledNumericProperty(typ, expr) || a.reportTypeQualifiedField(expr.Property.Token, typ, expr.Property.Value) {
			return Type{Kind: InvalidType}, true
		}
		return Type{}, false
	}
	a.bindDefinition(expr.Property.Token, symbol.Token)
	// An associated declaration belongs to its concrete owner even when the
	// declaration token is shared by all specializations. Never mutate the
	// template symbol: another use may select different type arguments.
	// Rules: rules/declarations/static.md §14; generics.md §17.
	a.recordStaticMemberOwner(expr, typ)
	return a.staticMemberTypeOf(typeName, typ, symbol.Type), true
}

func (a *Analyzer) inferArrayLiteral(expr *ast.ArrayLiteral) (Type, expressionValue) {
	plan, ok := a.resolveArrayLiteralPlan(expr, Type{Kind: InvalidType})
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if len(plan.Entries) == 0 {
		a.addErrorAtToken(expr.Token, "cannot infer element type of empty array literal")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	firstType := arrayLiteralEntryElementType(plan.Entries[0])
	if firstType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	for _, entry := range plan.Entries[1:] {
		elementType := arrayLiteralEntryElementType(entry)
		if elementType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !sameConcreteType(firstType, elementType) {
			a.addErrorAtToken(expressionToken(arrayLiteralEntryExpression(expr, entry)), "array literal elements must have one identical type")
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
	}

	plan.ElementType = firstType
	a.recordResolvedArrayLiteralPlan(expr, plan)
	delete(a.constrainedConstructions, expr)
	return NewFixedArrayType(firstType, plan.Length), expressionValue{Display: expr.String()}
}

// inferArrayLiteralWithExpected resolves every source element once, validates
// the target element/shape, and consumes the resulting exact length proof for
// any named collection contracts.
//
// Rules:
//   - rules/collections/collections.md — §5.5 "Array literals" and §5.6 "Spread in fixed-array literals"
//   - rules/collections/collections.md — §5.6a excludes nonempty owning dynamic-array literals
//   - rules/types/types.md — "Contextual None and empty-literal arguments" (MD-027 permits contextual [])
//   - rules/types/contracts.md — "String and collection contracts"
func (a *Analyzer) inferArrayLiteralWithExpected(expr *ast.ArrayLiteral, expected Type) (Type, expressionValue) {
	if expected.Kind != ArrayType || expected.Element == nil {
		return a.inferArrayLiteral(expr)
	}
	if _, fixed := exactFixedArrayLength(expected); !fixed {
		// Owning dynamic-array literals are not defined in Sec 0.1 (user
		// decision 2026-10-05), so a range segment never expands into T[].
		for _, element := range expr.Elements {
			if segment, ok := element.(*ast.RangeExpression); ok {
				a.addErrorAtTokenWithMetadata(segment.Token, diagnostics.ArrayRangeSegmentInvalid,
					"Build a fixed array, as in `let values := [1..9]`, or append the range to the dynamic array with `try values.Append(1..9)`.",
					"range segment cannot initialize owning dynamic array %s; range segments build fixed arrays", typeDisplayName(expected))
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
		}
		if len(expr.Elements) != 0 {
			a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.DynamicArrayLiteralInvalid,
				"Declare an empty mutable owner (`let mut values: T[]`) and populate it with `try values.Append(value)`, or use a fixed array T[N]. Contextually typed [] remains valid.",
				"nonempty array literal cannot initialize owning dynamic array %s; owning dynamic-array literals with elements are not defined in Sec 0.1", typeDisplayName(expected))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
	}
	plan, ok := a.resolveArrayLiteralPlan(expr, *expected.Element)
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if a.checkArrayLiteralContracts(expected, expr, plan.Length) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	expectedLength, fixedExpected := exactFixedArrayLength(expected)
	if fixedExpected && plan.Length.Cmp(expectedLength) != 0 {
		if arrayShapeOf(expected) == ArrayShapeFixed {
			a.addErrorAtToken(expr.Token, "array literal has %s elements, expected %s", plan.Length.String(), expectedLength.String())
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
	}
	elementIndex := new(big.Int)
	for _, entry := range plan.Entries {
		elementType := arrayLiteralEntryElementType(entry)
		if elementType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		source := arrayLiteralEntryExpression(expr, entry)
		if entry.Kind == ArrayLiteralRange {
			// The segment's bounds were already resolved against the target
			// element type.
			elementIndex.Add(elementIndex, entry.Length)
			continue
		}
		if entry.Kind != ArrayLiteralSpread && a.rejectImplicitBorrow(*expected.Element, elementType, source) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !a.canInitialize(*expected.Element, elementType, source) {
			a.addTypeMismatchError(expressionToken(source), *expected.Element, elementType, source, "array element %s must be %s, got %s", new(big.Int).Add(elementIndex, big.NewInt(1)).String(), typeDisplayName(*expected.Element), typeDisplayName(elementType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		// rules/types/types.md "Context shaping" and rules/types/contracts.md
		// "Initialization and assignment": an element literal is shaped by the
		// element type, so its representability and contracts are proven here.
		if entry.Kind != ArrayLiteralSpread && a.checkDeclaredContractExpression(*expected.Element, source) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		elementIndex.Add(elementIndex, entry.Length)
	}
	plan.ElementType = *expected.Element
	if fixedExpected {
		a.recordResolvedArrayLiteralPlan(expr, plan)
		if a.recordConstrainedConstruction(expr, expected) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
	}
	return expected, expressionValue{Display: expr.String()}
}

// inferIndexExpression resolves indexed reads for the canonical string,
// array, slice, variadic-pack, and list surfaces.
//
// Rules:
//   - rules/collections/collections.md — §8 "Indexing"
func (a *Analyzer) inferIndexExpression(expr *ast.IndexExpression) (Type, expressionValue) {
	if function, named := a.inferNamedFunctionValue(expr); named {
		return function, expressionValue{Display: expr.String()}
	}
	if len(expr.TypeArguments) > 0 {
		// Only a type list, so this cannot be an index.
		if left, _ := a.inferExpression(expr.Left); left.Kind != InvalidType {
			a.addErrorAtToken(expr.Token, "%s is not a generic function and takes no type arguments", expr.Left.String())
		}
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if elementType, ok := a.inferStringPointerIndex(expr); ok {
		return elementType, expressionValue{Display: expr.String()}
	}
	leftType, _ := a.inferPlaceBase(expr.Left)
	if leftType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	leftType = dereferenceType(leftType)
	if isCompilerKnownMapType(leftType) {
		return a.inferMapIndexExpression(expr, leftType)
	}
	indexType, _ := a.inferExpression(expr.Index)
	a.noteIntegerLiteralContext(expr.Index, Type{Kind: InvalidType})
	if indexType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !isIntegerType(indexType) {
		a.addErrorAtToken(expressionToken(expr.Index), "%s index must be integer, got %s", indexableKindName(leftType), typeDisplayName(indexType))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	switch leftType.Kind {
	case ArrayType, SliceType, VariadicPackType:
		if leftType.Element == nil {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if leftType.Kind == VariadicPackType {
			if element, heterogeneous := a.typePackIndexElement(expr, *leftType.Element); heterogeneous {
				return element, expressionValue{Display: expr.String()}
			}
		}
		if leftType.Kind != VariadicPackType && !a.checkConstantIndexBounds(expr, leftType) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		elementType := *leftType.Element
		if leftType.Kind == ArrayType && arrayShapeOf(leftType) == ArrayShapeFixed {
			a.recordFixedArrayIndexPlan(expr, leftType, elementType, indexType, ArrayIndexRead)
		} else if leftType.Kind == SliceType {
			a.recordSliceIndexPlan(expr, a.expressionTypes[expr.Left], leftType, elementType, indexType)
		} else if arrayShapeOf(leftType) == ArrayShapeDynamic {
			a.recordDynamicArrayIndexPlan(expr, leftType, elementType, indexType)
		}
		if elementType.Kind == ReferenceType {
			elementType = a.storedReferenceType(elementType, expr, expr.Left)
		}
		return elementType, expressionValue{Display: expr.String()}
	case StringType:
		return Type{Name: "rune", Kind: RuneType}, expressionValue{Display: expr.String()}
	default:
		if isCompilerKnownListType(leftType) {
			elementType := leftType.TypeArgs[0]
			if !a.checkConstantListIndexBounds(expr, leftType) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			a.recordListIndexPlan(expr, leftType, elementType, indexType, ArrayIndexRead)
			if elementType.Kind == ReferenceType {
				elementType = a.storedReferenceType(elementType, expr, expr.Left)
			}
			return elementType, expressionValue{Display: expr.String()}
		}
		if elementType, handled := a.shapedMetadataIndex(expr, leftType, indexType); handled {
			return elementType, expressionValue{Display: expr.String()}
		}
		a.addErrorAtToken(expr.Token, "type %s is not indexable", typeDisplayName(leftType))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
}

func (a *Analyzer) inferStringPointerIndex(expr *ast.IndexExpression) (Type, bool) {
	member, ok := expr.Left.(*ast.MemberExpression)
	if !ok || member.Property == nil || member.Property.Value != "ptr" {
		return Type{}, false
	}
	objectType, _ := a.inferExpression(member.Object)
	if dereferenceType(objectType).Kind != StringType {
		return Type{}, false
	}
	if !a.authorizeUnsafe(UnsafeAddressOf, "ptr", member.Property.Token, nil, nil) {
		a.addErrorAtTokenWithMetadata(member.Property.Token, diagnostics.RawPointerUnsafeRequired, missingUnsafeHelp(UnsafeAddressOf, nil), "member ptr requires unsafe")
		return Type{Kind: InvalidType}, true
	}
	if !isAddressablePointerSource(member.Object) {
		a.addErrorAtToken(member.Property.Token, "member ptr requires an addressable value")
		return Type{Kind: InvalidType}, true
	}
	indexType, _ := a.inferExpression(expr.Index)
	a.noteIntegerLiteralContext(expr.Index, Type{Kind: InvalidType})
	if indexType.Kind == InvalidType {
		return Type{Kind: InvalidType}, true
	}
	if !isIntegerType(indexType) {
		a.addErrorAtToken(expressionToken(expr.Index), "string byte index must be integer, got %s", typeDisplayName(indexType))
		return Type{Kind: InvalidType}, true
	}
	return a.types["byte"], true
}

// genericEnumPatternType gives `State.Idle` in a match over State[int] the
// subject's own instance, as a qualified union variant takes it.
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — §§ 8, 26
//   - rules/declarations/enums.md — "Generic enums", "match and exhaustiveness"
func (a *Analyzer) genericEnumPatternType(pattern *ast.MemberExpression, subject Type) (Type, bool) {
	if subject.Kind != EnumType || len(subject.TypeArgs) == 0 || len(pattern.OwnerGenericArguments) > 0 {
		return Type{}, false
	}
	owner, ok := typePathFromExpression(pattern.Object)
	if !ok || a.resolveTypeName(owner) != subject.Name {
		return Type{}, false
	}
	value, declared := subject.EnumConsts[pattern.Property.Value]
	if !declared {
		return Type{}, false
	}
	if definition, exists := a.typeDefinitionTokens[subject.Name]; exists {
		a.bindDefinition(expressionToken(pattern.Object), definition)
	}
	a.bindDefinition(pattern.Property.Token, value.Token)
	a.resolvedEnumCaseOwners[pattern] = subject
	return subject, true
}

// inferEnumValueExpression resolves a qualified enum member against either its
// ordinary owner or the concrete generic owner written as Enum[T].Member.
//
// Rules:
//   - rules/declarations/enums.md — "Generic enums"
//   - rules/declarations/generics.md — "Generic enums"
func (a *Analyzer) inferEnumValueExpression(expr *ast.MemberExpression) (Type, bool) {
	owner := expr.Object
	if len(expr.OwnerGenericArguments) > 0 {
		if indexed, ok := owner.(*ast.IndexExpression); ok {
			owner = indexed.Left
		}
	}
	typeName, ok := typePathFromExpression(owner)
	if !ok {
		return Type{}, false
	}
	typeName = a.resolveTypeName(typeName)

	typ, ok := a.types[typeName]
	if !ok || typ.Kind != EnumType {
		return Type{}, false
	}
	// rules/concurrency/atomics.md §44(4–5): the owner and variant both
	// navigate to their canonical source declarations.
	if definition, exists := a.typeDefinitionTokens[typeName]; exists {
		a.bindDefinition(expressionToken(owner), definition)
	}
	if reference, written := a.memberOwnerReference(expr, typeName); written {
		concrete, resolved := a.resolveType(reference)
		if !resolved {
			return Type{Kind: InvalidType}, true
		}
		typ = concrete
	} else if len(typ.GenericParameters) > 0 {
		a.addErrorAtToken(expr.Token, "%s requires %d generic arguments, got 0", typeName, len(typ.GenericParameters))
		return Type{Kind: InvalidType}, true
	}
	value, ok := typ.EnumConsts[expr.Property.Value]
	if !ok && (a.hasStaticMember(typeName, typ, expr.Property.Value) || knownTypeMember(typ, expr.Property.Value)) {
		return Type{}, false
	}
	if !ok {
		a.addTaskCategoryError(expr.Property.Token, typ, "unknown enum value: %s.%s has never been declared", typeName, expr.Property.Value)
		return Type{Kind: InvalidType}, true
	}
	a.bindDefinition(expr.Property.Token, value.Token)
	// Retain the selected concrete owner even for compiler-provided enums,
	// whose cases need not have source declaration tokens.
	// Rules: rules/declarations/enums.md §§4,7,12.1;
	// rules/compiler/semantic_ir.md — resolved enum case identities.
	a.resolvedEnumCaseOwners[expr] = typ
	return typ, true
}

func (a *Analyzer) inferConversionExpression(expr *ast.ConversionExpression) (result Type, display expressionValue) {
	defer func() {
		a.recordDecimalConversionPlan(expr, result)
		a.noteIntegerLiteralContext(expr.Value, result)
	}()
	targetType, ok := a.resolveType(expr.Type)
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if expr.Rounding != nil {
		if !a.isRoundingModeArgument(expr.Rounding) {
			a.addErrorAtToken(expressionToken(expr.Rounding), "the second argument of %s(...) must be a RoundingMode such as RoundingMode.Ceil", typeDisplayName(targetType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return a.inferRoundedConversion(expr, expr.Value, expr.Rounding, targetType)
	}

	valueType, _ := a.inferExpression(expr.Value)
	if targetType.Kind != ResultType {
		if success, unwrapped := a.unwrapTryChainReceiver(expr.Value, valueType); unwrapped {
			valueType = success
		}
	}
	if valueType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	valueType, ok = a.shapeConversionLiteral(targetType, valueType, expr.Value)
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if (targetType.Kind == RawPtrType || valueType.Kind == RawPtrType) && !a.authorizeUnsafe(UnsafeRawAddressConvert, "RawPtr conversion", expr.Token, nil, nil) {
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.RawPointerUnsafeRequired,
			"Perform an allowed raw-address conversion inside an unsafe { } block after checking the target pointer width, address space and representation. Unsafe does not create a missing conversion or legalize truncation; use AsRef/AsRefMut for a safe reference.", "conversion involving RawPtr requires unsafe")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if !a.canExplicitConvert(targetType, valueType) {
		if !a.reportCallableCopyErasure(expr.Token, targetType, valueType, expr.Value, "cannot convert %s to %s", typeDisplayName(valueType), typeDisplayName(targetType)) {
			a.reportUnavailableConversion(expr.Token, targetType, valueType)
		}
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !a.checkRawAddressWidth(expr.Token, targetType, valueType, expr.Value) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.recordNamedFunctionTypeIntroduction(expr, expr.Token, expr.Value, targetType, valueType)
	if (hasUnitSemantics(targetType) || hasUnitSemantics(valueType)) && !a.validateExplicitUnitConversion(expr.Token, targetType, valueType) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	converted, carrierOnly := numericCarrierConversionResult(targetType, valueType)
	if !carrierOnly {
		converted = targetType
	}
	if hasUnitSemantics(converted) {
		handled, ok := a.resolveExplicitUnitConversion(expr, expr.Value, converted, valueType)
		if !ok {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if handled || carrierOnly {
			return converted, expressionValue{Display: expr.String()}
		}
	}
	if targetType.Kind == EnumType {
		if a.checkNominalMembershipValue(targetType, expr.Value) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if converted, ok := a.enumNominalConversionType(nil, targetType, valueType); ok {
			return converted, expressionValue{Display: expr.String()}
		}
		conversionType, valid := a.enumConversionResultType(targetType, valueType, expr.Value)
		if !valid {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return conversionType, expressionValue{Display: expr.String()}
	}
	if targetType.Kind == RegisterType && isIntegerType(valueType) {
		return a.integerToRegisterConversion(expr, targetType, valueType, expr.Value), expressionValue{Display: expr.String()}
	}
	if isIntegerType(targetType) && valueType.Kind == RegisterType {
		return a.registerToIntegerConversion(targetType, valueType, expr.Value), expressionValue{Display: expr.String()}
	}
	if isIntegerType(targetType) && valueType.Kind == EnumType {
		return a.enumToIntegerConversionResultType(expr, targetType, valueType, expr.Value), expressionValue{Display: expr.String()}
	}
	if targetType.Kind == StringType && valueType.Kind == EnumType && valueType.Underlying == "string" {
		return targetType, expressionValue{Display: expr.String()}
	}
	if result, numeric := a.numericStringConversionType(expr, targetType, valueType); numeric {
		return result, expressionValue{Display: expr.String()}
	}
	if !a.validateConstantIntegerConversion(targetType, valueType, expr.Value) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if a.checkEmptyListLiteralContracts(targetType, expr.Value) || a.checkStringLiteralContracts(targetType, expr.Value) || a.checkNominalMembershipValue(targetType, expr.Value) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	return targetType, expressionValue{Display: expr.String()}
}

// inferFactorProvidedUnitConversion implements rules/types/units.md,
// "Runtime/configured currency conversion". The frontend proves the unit
// equation source*factor=target but deliberately does not inspect factor value.
func (a *Analyzer) inferFactorProvidedUnitConversion(expr *ast.CallExpression, target Type) (Type, expressionValue) {
	source, _ := a.inferExpression(expr.Arguments[0])
	factor, _ := a.inferExpression(expr.Arguments[1])
	if source.Kind == InvalidType || factor.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	to, from := effectiveUnitSemantics(target), effectiveUnitSemantics(source)
	if !isNumericType(source) || !isNumericType(factor) || !hasUnitSemantics(source) || !hasUnitSemantics(factor) ||
		!isLinearRatioSemantics(to) || !isLinearRatioSemantics(from) || !isLinearRatioSemantics(factor.UnitSemantics) {
		a.addErrorAtToken(expr.Token, "factor-provided conversion to %s requires linear unit-bearing source and factor quantities", typeDisplayName(target))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	expectedFactorDimension := target.Dimension.Div(source.Dimension)
	if !factor.Dimension.Equal(expectedFactorDimension) {
		a.addErrorAtToken(expressionToken(expr.Arguments[1]), "conversion factor for %s from %s must have unit dimension %v", typeDisplayName(target), typeDisplayName(source), expectedFactorDimension.Base)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	return target, expressionValue{Display: expr.String()}
}

// inferTestingOperationCall validates the implemented compiler-known testing
// operations. It recognizes testing contextually and never resolves it as an
// imported module, ordinary object, or user-declared function namespace.
//
// Rules:
//   - rules/tooling/testing.md — §11 "Compiler-known testing namespace"
//   - rules/tooling/testing.md — §§12–14 "testing.Pass", "testing.Fail", "testing.Skip"
//   - rules/tooling/testing.md — §15 "testing.Log"
//   - rules/tooling/testing.md — §16 "testing.Expect"
//   - rules/tooling/testing.md — §17 "testing.Require"
//   - rules/tooling/testing.md — §18 "Equality expectations"
//   - rules/tooling/diagnostics.md — §§12 and 30 "Diagnostic registry" and "Testing requirements"
func (a *Analyzer) inferTestingOperationCall(expr *ast.CallExpression) (Type, expressionValue, bool) {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member == nil || member.Property == nil {
		return Type{}, expressionValue{}, false
	}
	namespace, ok := member.Object.(*ast.Identifier)
	if !ok || namespace == nil || namespace.Value != "testing" {
		return Type{}, expressionValue{}, false
	}

	var kind TestingOperationKind
	var diagnosticID string
	switch member.Property.Value {
	case "Pass":
		kind = TestingOperationPass
		diagnosticID = diagnostics.InvalidTestingTerminationArguments
	case "Fail":
		kind = TestingOperationFail
		diagnosticID = diagnostics.InvalidTestingTerminationArguments
	case "Skip":
		kind = TestingOperationSkip
		diagnosticID = diagnostics.InvalidTestingTerminationArguments
	case "Expect":
		kind = TestingOperationExpect
		diagnosticID = diagnostics.InvalidTestingExpectArguments
	case "Require":
		kind = TestingOperationRequire
		diagnosticID = diagnostics.InvalidTestingRequireArguments
	case "Log":
		kind = TestingOperationLog
		diagnosticID = diagnostics.InvalidTestingLogArguments
	case "ExpectEqual":
		kind = TestingOperationExpectEqual
		diagnosticID = diagnostics.InvalidTestingExpectEqualArguments
	case "RequireEqual":
		kind = TestingOperationRequireEqual
		diagnosticID = diagnostics.InvalidTestingRequireEqualArguments
	case "Run":
		kind = TestingOperationRun
		diagnosticID = diagnostics.InvalidTestingRunArguments
	default:
		return Type{}, expressionValue{}, false
	}

	display := expressionValue{Display: expr.String()}
	if a.currentTest == nil {
		for _, argument := range expr.Arguments {
			a.inferExpression(argument)
		}
		a.addErrorAtTokenWithID(
			namespace.Token,
			diagnostics.TestingOutsideTestContext,
			"compiler-known testing.%s is only available inside a test declaration",
			member.Property.Value,
		)
		return Type{Kind: InvalidType}, display, true
	}
	if len(expr.GenericArguments) != 0 {
		a.addErrorAtTokenWithID(
			member.Property.Token,
			diagnosticID,
			"testing.%s does not accept generic arguments",
			member.Property.Value,
		)
		return Type{Kind: InvalidType}, display, true
	}
	if a.inDeferBlock && testingMayTerminateInvocation(kind) {
		// testing.md § 21.5(2)-(4), (13): the resolved operation targets the
		// invocation whose defer is executing, whatever its arguments,
		// condition or enclosing branch. A testing.Run child body is its own
		// invocation; lambdas reset inDeferBlock (§ 21.5(5)).
		for _, argument := range expr.Arguments {
			a.inferExpression(argument)
		}
		a.addErrorAtTokenWithMetadata(member.Property.Token, diagnostics.TerminalTestingOperationInDefer,
			"Use testing.Expect or testing.ExpectEqual to record a cleanup failure without ending the cleanup, or perform the terminal operation in the test body.",
			"testing.%s cannot terminate a test invocation from its defer body", member.Property.Value)
		return Type{Name: "void", Kind: VoidType}, display, true
	}
	if kind == TestingOperationRun {
		return a.inferTestingRun(expr, member, display)
	}
	if kind == TestingOperationPass {
		if len(expr.Arguments) != 0 {
			for _, argument := range expr.Arguments {
				a.inferExpression(argument)
			}
			a.addErrorAtTokenWithID(member.Property.Token, diagnosticID,
				"testing.Pass expects no arguments, got %d", len(expr.Arguments))
			return Type{Kind: InvalidType}, display, true
		}
		a.resolvedTestingOperations[expr] = ResolvedTestingOperation{Kind: kind, Test: a.currentTest}
		a.recordTestTermination(kind, member.Property.Token)
		return Type{Name: "void", Kind: VoidType}, display, true
	}
	if kind == TestingOperationLog || kind == TestingOperationFail || kind == TestingOperationSkip {
		if len(expr.Arguments) != 1 {
			for _, argument := range expr.Arguments {
				a.inferExpression(argument)
			}
			a.addErrorAtTokenWithID(
				member.Property.Token,
				diagnosticID,
				"testing.%s expects exactly one string message, got %d arguments",
				member.Property.Value,
				len(expr.Arguments),
			)
			return Type{Kind: InvalidType}, display, true
		}
		message := expr.Arguments[0]
		stringType := a.types["string"]
		messageType, _ := a.inferExpressionWithExpected(message, stringType)
		if messageType.Kind == InvalidType {
			return Type{Kind: InvalidType}, display, true
		}
		if !a.canInitialize(stringType, messageType, message) {
			a.addErrorAtTokenWithID(
				expressionToken(message),
				diagnosticID,
				"testing.%s message must be string, got %s",
				member.Property.Value,
				typeDisplayName(messageType),
			)
			return Type{Kind: InvalidType}, display, true
		}
		a.resolvedTestingOperations[expr] = ResolvedTestingOperation{
			Kind:    kind,
			Test:    a.currentTest,
			Message: message,
		}
		a.recordTestTermination(kind, member.Property.Token)
		return Type{Name: "void", Kind: VoidType}, display, true
	}
	if kind == TestingOperationExpectEqual || kind == TestingOperationRequireEqual {
		if len(expr.Arguments) < 2 || len(expr.Arguments) > 3 {
			for _, argument := range expr.Arguments {
				a.inferExpression(argument)
			}
			a.addErrorAtTokenWithID(member.Property.Token, diagnosticID,
				"testing.%s expects expected and actual values and an optional string message, got %d arguments",
				member.Property.Value, len(expr.Arguments))
			return Type{Kind: InvalidType}, display, true
		}
		expected, actual := expr.Arguments[0], expr.Arguments[1]
		expectedType, _ := a.inferExpression(expected)
		actualType, _ := a.inferExpression(actual)
		valid := expectedType.Kind != InvalidType && actualType.Kind != InvalidType
		comparison := &ast.InfixExpression{Token: member.Property.Token, Left: expected, Operator: "==", Right: actual}
		if valid {
			valid = a.validateTestingEquality(comparison, expectedType, actualType, member.Property.Token, diagnosticID)
		}
		var message ast.Expression
		if len(expr.Arguments) == 3 {
			message = expr.Arguments[2]
			stringType := a.types["string"]
			messageType, _ := a.inferExpressionWithExpected(message, stringType)
			if messageType.Kind == InvalidType {
				valid = false
			} else if !a.canInitialize(stringType, messageType, message) {
				a.addErrorAtTokenWithID(expressionToken(message), diagnosticID,
					"testing.%s message must be string, got %s", member.Property.Value, typeDisplayName(messageType))
				valid = false
			}
		}
		if !valid {
			return Type{Kind: InvalidType}, display, true
		}
		a.resolvedTestingOperations[expr] = ResolvedTestingOperation{
			Kind: kind, Test: a.currentTest, Expected: expected, Actual: actual, Message: message,
			Equality: a.testingEqualityPlan(comparison),
		}
		a.recordTestTermination(kind, member.Property.Token)
		return Type{Name: "void", Kind: VoidType}, display, true
	}
	if len(expr.Arguments) < 1 || len(expr.Arguments) > 2 {
		for _, argument := range expr.Arguments {
			a.inferExpression(argument)
		}
		a.addErrorAtTokenWithID(
			member.Property.Token,
			diagnosticID,
			"testing.%s expects one bool condition and an optional string message, got %d arguments",
			member.Property.Value,
			len(expr.Arguments),
		)
		return Type{Kind: InvalidType}, display, true
	}

	boolType := a.types["bool"]
	conditionType, _ := a.inferExpressionWithExpected(expr.Arguments[0], boolType)
	valid := true
	if conditionType.Kind != InvalidType && !a.canInitialize(boolType, conditionType, expr.Arguments[0]) {
		a.addErrorAtTokenWithID(
			expressionToken(expr.Arguments[0]),
			diagnosticID,
			"testing.%s condition must be bool, got %s",
			member.Property.Value,
			typeDisplayName(conditionType),
		)
		valid = false
	}

	var message ast.Expression
	if len(expr.Arguments) == 2 {
		message = expr.Arguments[1]
		stringType := a.types["string"]
		messageType, _ := a.inferExpressionWithExpected(message, stringType)
		if messageType.Kind != InvalidType && !a.canInitialize(stringType, messageType, message) {
			a.addErrorAtTokenWithID(
				expressionToken(message),
				diagnosticID,
				"testing.%s message must be string, got %s",
				member.Property.Value,
				typeDisplayName(messageType),
			)
			valid = false
		}
	}
	if !valid || conditionType.Kind == InvalidType {
		return Type{Kind: InvalidType}, display, true
	}

	a.resolvedTestingOperations[expr] = ResolvedTestingOperation{
		Kind:      kind,
		Test:      a.currentTest,
		Condition: expr.Arguments[0],
		Message:   message,
	}
	a.recordTestTermination(kind, member.Property.Token)
	return Type{Name: "void", Kind: VoidType}, display, true
}

// inferCallExpression checks an ordinary call using the canonical overload,
// argument, ownership and effect pipeline.
// Rules: rules/declarations/functions.md — overload resolution;
// rules/declarations/generics.md §§18,25,29.
func (a *Analyzer) inferCallExpression(expr *ast.CallExpression) (Type, expressionValue) {
	return a.inferCallExpressionWithConstruction(expr, nil)
}

// inferCallExpressionWithConstruction shares ordinary call validation with
// lifecycle calls whose owner arguments were fixed by the constructed type.
// Rules: rules/declarations/impl.md §§15–16,21;
// rules/declarations/generics.md §§17–18,25,29.
func (a *Analyzer) inferCallExpressionWithConstruction(expr *ast.CallExpression, construction *Type) (Type, expressionValue) {
	a.noteUnsafePrefix(expr)
	defer a.invalidateCallProofFacts(expr)
	if typ, value, ok := a.inferTestingOperationCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferForeignCallback(expr); ok {
		return typ, value
	}
	if typ, ok := a.foreignPointerCallee(expr); ok {
		return a.inferForeignPointerCall(expr, typ)
	}
	if typ, value, ok := a.inferCompilerKnownFunction(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferCompilerKnownConstructor(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferCompilerKnownMemberCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferExecutionContextCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferChannelCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferEventCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferSubscriptionCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferMutexCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferAtomicCall(expr); ok {
		return typ, value
	}
	if a.isAtomicFenceCall(expr) {
		typ, value, _ := a.inferAtomicFence(expr)
		return typ, value
	}
	if typ, value, ok := a.inferArenaCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferRawPointerCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferRegisterOperationCall(expr); ok {
		return typ, value
	}
	if typ, value, ok := a.inferRuneArrayToStringCall(expr); ok {
		return typ, value
	}

	name := callExpressionName(expr)
	functions, ok := a.functions[name]
	if construction != nil {
		functions = a.constructionCandidates(*construction, functions)
	}
	methodReceiver := methodReceiverInfo{}
	isMethodCall := false
	if !ok || len(functions) == 0 {
		if implName, implOK := a.implScopedFunctionName(name); implOK {
			if implFunctions := a.functions[implName]; len(implFunctions) > 0 {
				name = implName
				functions = implFunctions
				ok = true
			}
		}
	}
	if (!ok || len(functions) == 0) && a.calleeNamesModuleType(expr) {
		return a.inferCallAsConversion(expr)
	}
	if !ok || len(functions) == 0 {
		if methodName, methodOK := a.methodCallName(expr); methodOK {
			if methodFunctions := a.functions[methodName]; len(methodFunctions) > 0 {
				methodReceiver, isMethodCall = a.methodCallReceiver(expr)
				if !isMethodCall {
					return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
				}
				if member, ok := expr.Callee.(*ast.MemberExpression); ok && member.Property != nil && allStaticFunctions(methodFunctions) {
					a.reportInstanceQualifiedStatic(member.Property.Token, methodReceiver.Type, member.Property.Value)
					return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
				}
				if member, ok := expr.Callee.(*ast.MemberExpression); ok && member.Property != nil {
					if selected, ok := resolvedInterfaceOverloads(methodReceiver.Type, member.Property.Value); ok {
						methodFunctions = selected
					}
				}
				name = methodName
				functions = methodFunctions
				ok = true
			}
		}
	}
	if !ok || len(functions) == 0 {
		if constraintFunctions, receiver, constraintOK := a.constrainedGenericMethodCall(expr); constraintOK {
			functions = constraintFunctions
			methodReceiver = receiver
			isMethodCall = true
			ok = true
		}
	}
	if !ok || len(functions) == 0 {
		if static := a.constrainedStaticCandidates(expr); len(static) > 0 {
			functions = static
			ok = true
		}
	}
	if !ok || len(functions) == 0 {
		if methodName, methodOK := a.inheritedCoreMethodCallName(expr); methodOK {
			if methodFunctions := a.functions[methodName]; len(methodFunctions) > 0 {
				methodReceiver, isMethodCall = a.methodCallReceiver(expr)
				if !isMethodCall {
					return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
				}
				name = methodName
				functions = methodFunctions
				ok = true
			}
		}
	}
	if !ok || len(functions) == 0 {
		// A computed receiver such as byte(value) has no syntactic callee path,
		// but ordinary method lookup above can still resolve it from its semantic
		// type. Only treat the callee as a function value after those method
		// candidates have been exhausted.
		//
		// Rules:
		//   - rules/compiler/compiler_known_members.md — "Lookup order"
		//   - rules/compiler/compiler_known_members.md — "Built-in type member lookup"
		if name == "" {
			return a.inferFunctionValueCall(expr, Type{Kind: InvalidType})
		}
		if symbol, exists := a.symbols.lookup(name); exists && dereferenceType(symbol.Type).Kind == FunctionType {
			// rules/declarations/lambda-functions.md: retain the callable value's
			// resolved capability on the callee expression so LSP and later
			// compiler stages do not reconstruct it from source spelling.
			a.recordFunctionValueCalleeBinding(expr.Callee, symbol)
			// A callable reached through `ref` or `ref mut` is called in place;
			// applyCallableInvocationAuthority checks what the reference allows.
			return a.inferFunctionValueCall(expr, dereferenceType(symbol.Type))
		}
		if symbol, exists := a.symbols.lookup(name); exists && symbol.Type.Kind == InvalidType {
			a.bindDefinition(expressionToken(expr.Callee), symbol.Token)
			return a.recoveredExpression(expr)
		}
		if typ, stored := a.callableFieldCallee(expr.Callee); stored {
			return a.inferFunctionValueCall(expr, typ)
		}
		if typ, value, ok := a.inferCallAsUnionVariantConstructor(expr, nil); ok {
			return typ, value
		}
		if typ, value, ok := a.inferStandaloneSome(expr); ok {
			return typ, value
		}
		return a.inferCallAsConversion(expr)
	}
	if !isMethodCall {
		functions = a.staticReceiverlessCandidates(expr, functions)
		if len(functions) == 0 {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
	}
	functions = a.accessibleFunctions(functions)
	if len(functions) == 0 {
		a.addErrorAtToken(expr.Token, "function %s is not accessible from module %s", name, a.currentModule)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.bindDefinitions(callCalleeDefinitionToken(expr), functionDeclarationTokens(functions))
	functions, ok = a.prepareMethodGenericCandidates(expr, functions, methodReceiver, isMethodCall)
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if a.callExpandsDeclaredPack(expr) {
		return a.inferTypePackForward(expr, functions, methodReceiver, isMethodCall)
	}

	releaseNullContexts := a.bindNullArgumentContexts(a.explicitArgumentContexts(functions, expr.GenericArguments), expr.Arguments)
	releaseDeferred := a.deferContextualArguments(expr.Arguments)
	defer releaseDeferred()
	sourceArgTypes, sourceArgs, preparedSpreadValues, runtimeSpreadValues, ok := a.callArgumentTypes(expr.Arguments, anyFunctionIsVariadic(functions))
	releaseNullContexts()
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	arityMatches := []Function{}
	for _, function := range functions {
		argTypes := a.callArgumentTypesForFunction(function, sourceArgTypes, methodReceiver, isMethodCall)
		if functionAcceptsCallArguments(function, len(argTypes), runtimeSpreadValues) {
			arityMatches = append(arityMatches, function)
		}
	}

	if len(arityMatches) == 0 {
		if a.reportRuntimeSpreadIntoTypePack(functions, expr, runtimeSpreadValues) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		maximumArity := 0
		for _, function := range functions {
			maximumArity = max(maximumArity, len(function.Parameters))
		}
		if len(expr.Arguments) > maximumArity && maximumArity < len(expr.Arguments) {
			a.addErrorAtExpression(expr.Arguments[maximumArity], "function %s expects %s arguments, got %d", name, formatFunctionArities(functions), len(sourceArgTypes))
		} else {
			a.addErrorAtToken(expr.Token, "function %s expects %s arguments, got %d", name, formatFunctionArities(functions), len(sourceArgTypes))
		}
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	partialGenericSelection := (!isMethodCall && typePackOverloadSet(functions)) || methodGenericOverloadSet(functions)
	partialTemplates := map[sourceTokenKey]Function{}
	matches := []overloadMatch{}
	var receiverError string
	var receiverErrorDeclaration lexer.Token
	var constraintFailure *GenericConstraintFailure
	hadGenericArityMatch := false
	hadGenericInference := false
	hadExplicitGenericCall := len(expr.GenericArguments) > 0
	hadGenericFunctionForExplicitCall := false
	hadExplicitGenericArityMatch := false
	hadExplicitGenericInferenceFailure := false
	uninferred := []uninferredGenericCall{}
	for _, function := range arityMatches {
		// A pack method infers its own parameters with the owner's already fixed.
		if isMethodCall && function.GenericTypePack != "" {
			function = a.instantiateGenericImplMethod(function, methodReceiver)
		}
		if partialGenericSelection && len(function.GenericParameters) > 0 {
			template := function
			hadGenericArityMatch = true
			if hadExplicitGenericCall {
				hadGenericFunctionForExplicitCall = true
				hadExplicitGenericArityMatch = hadExplicitGenericArityMatch || len(expr.GenericArguments) <= len(function.GenericParameters)
			}
			inferenceTypes := sourceArgTypes
			if a.hasDeferredContextualArgument(sourceArgs) {
				inferenceTypes = a.contextualInferenceArgumentTypes(sourceArgs, sourceArgTypes)
			}
			inferenceTypes = a.callArgumentTypesForFunction(function, inferenceTypes, methodReceiver, isMethodCall)
			partial, ok := a.partialGenericOverload(function, expr.GenericArguments, inferenceTypes)
			if !ok {
				hadExplicitGenericInferenceFailure = hadExplicitGenericInferenceFailure || hadExplicitGenericCall
				uninferred = append(uninferred, uninferredGenericCall{function, inferenceTypes})
				continue
			}
			hadGenericInference = true
			if partial.GenericConstraintFailure != nil {
				if constraintFailure == nil {
					failure := *partial.GenericConstraintFailure
					constraintFailure = &failure
				}
				continue
			}
			function = partial
			partialTemplates[sourceTokenLocation(function.Token)] = template
		} else if hadExplicitGenericCall {
			if len(function.GenericParameters) == 0 {
				continue
			}
			hadGenericFunctionForExplicitCall = true
			if len(expr.GenericArguments) <= len(function.GenericParameters) {
				hadExplicitGenericArityMatch = true
			}
			argTypes := a.callArgumentTypesForFunction(function, sourceArgTypes, methodReceiver, isMethodCall)
			expected := Type{}
			if function.ImplTarget != "" {
				expected = a.expectedExpressionTypes[expr]
			}
			instantiated, inferenceFailed, ok := a.explicitGenericFunctionInstance(function, expr.GenericArguments, argTypes, expected)
			if !ok {
				hadExplicitGenericInferenceFailure = hadExplicitGenericInferenceFailure || inferenceFailed
				uninferred = append(uninferred, uninferredGenericCall{function, argTypes})
				continue
			}
			if instantiated.GenericConstraintFailure != nil {
				if constraintFailure == nil {
					failure := *instantiated.GenericConstraintFailure
					constraintFailure = &failure
				}
				continue
			}
			function = instantiated
		} else if len(function.GenericParameters) > 0 {
			hadGenericArityMatch = true
			// A deferred Some(value) supplies Option[T] from its payload; other
			// contextual arguments have no type to infer from, so another
			// argument must supply their type parameters (MD-102).
			inferenceTypes := sourceArgTypes
			if a.hasDeferredContextualArgument(sourceArgs) {
				inferenceTypes = a.contextualInferenceArgumentTypes(sourceArgs, sourceArgTypes)
			}
			argTypes := a.callArgumentTypesForFunction(function, inferenceTypes, methodReceiver, isMethodCall)
			instantiated, ok := a.inferGenericFunctionInstance(function, argTypes)
			if !ok && function.ImplTarget != "" {
				instantiated, ok = a.inferGenericFunctionInstanceWithExpected(function, argTypes, a.expectedExpressionTypes[expr])
			}
			if !ok {
				uninferred = append(uninferred, uninferredGenericCall{function, argTypes})
				continue
			}
			hadGenericInference = true
			if instantiated.GenericConstraintFailure != nil {
				if constraintFailure == nil {
					failure := *instantiated.GenericConstraintFailure
					constraintFailure = &failure
				}
				continue
			}
			function = instantiated
		}
		if isMethodCall {
			function = a.instantiateGenericImplMethod(function, methodReceiver)
		}
		if function.CVariadic {
			accepted, ok := a.acceptCVariadicArguments(function, sourceArgs, sourceArgTypes, preparedSpreadValues, len(arityMatches) == 1)
			if !ok {
				if len(arityMatches) == 1 {
					return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
				}
				continue
			}
			function = accepted
		}
		matchesArguments := true
		rank := 0
		argTypes := a.callArgumentTypesForFunction(function, sourceArgTypes, methodReceiver, isMethodCall)
		candidateReceiver, candidateMethod := methodReceiver, isMethodCall
		if function.GenericTypePack != "" && functionUsesReceiver(function) && !candidateMethod {
			candidateReceiver, candidateMethod = a.implicitTypePackReceiver(function, expr)
			if !candidateMethod {
				receiverError = "method " + function.Name + " requires an instance receiver"
				receiverErrorDeclaration = function.Token
				matchesArguments = false
			}
		}
		if candidateMethod && functionUsesReceiver(function) && !a.canPassImplicitMethodReceiver(function, candidateReceiver) {
			receiverError = a.implicitMethodReceiverError(function, candidateReceiver)
			receiverErrorDeclaration = function.Token
			matchesArguments = false
		}
		for i := range argTypes {
			if !matchesArguments {
				break
			}
			var arg ast.Expression
			arg = sourceArgs[i]
			parameter, parameterOK := functionParameterForArgument(function, i)
			if !parameterOK {
				matchesArguments = false
				break
			}
			if a.deferredContextualArguments[arg] {
				if !a.contextualArgumentAccepts(arg, parameter.Type) {
					matchesArguments = false
					continue
				}
				payloadRank, payloadOK := a.contextualArgumentPayloadRank(arg, parameter.Type)
				matchesArguments = payloadOK
				rank += payloadRank
				continue
			}
			argType := a.contextualCallArgumentType(arg, argTypes[i], parameter.Type)
			if !a.canPassCallArgumentUnrecorded(parameter.Type, argType, arg) {
				matchesArguments = false
				break
			}
			rank += overloadArgumentRank(parameter.Type, argType)
		}
		if matchesArguments {
			matches = append(matches, overloadMatch{Function: function, Rank: rank})
		}
	}

	best := bestOverloadMatches(matches)
	if len(best) == 1 {
		if template, partial := partialTemplates[sourceTokenLocation(best[0].Function.Token)]; partial {
			completed, known := a.completeGenericOverload(template, best[0].Function.GenericSubstitution, a.expectedExpressionTypes[expr])
			if !known {
				a.reportUninferredGenericCall(expr, name, []uninferredGenericCall{{template, a.callArgumentTypesForFunction(template, sourceArgTypes, methodReceiver, isMethodCall)}})
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			if failure := completed.GenericConstraintFailure; failure != nil {
				a.addErrorAtToken(expr.Token, "type %s does not satisfy constraint %s for %s", typeDisplayName(failure.Argument), typeDisplayName(failure.Interface), failure.Parameter)
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			best[0].Function = completed
		}
	}
	if len(best) > 1 && a.reportAmbiguousContextualArguments(expr.Token, name, best, sourceArgs) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if len(best) == 1 && !a.typeDeferredContextualArguments(best[0].Function, sourceArgs, sourceArgTypes) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if len(best) == 1 {
		if !a.validateConsumingPackSpreads(best[0].Function, expr) || a.rejectUnavailableTypePackCall(best[0].Function, expr, preparedSpreadValues) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !isMethodCall && best[0].Function.GenericTypePack != "" && functionUsesReceiver(best[0].Function) {
			methodReceiver, isMethodCall = a.implicitTypePackReceiver(best[0].Function, expr)
		}
		if best[0].Function.Unsafe && !a.authorizeUnsafe(UnsafeCallableCall, name, expr.Token, expr, nil) {
			kind := "function"
			if best[0].Function.Extern {
				kind = "extern function"
			}
			a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.UnsafeCallRequiresContext, missingUnsafeHelp(UnsafeCallableCall, nil), "calling unsafe %s %s requires unsafe", kind, name)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if a.checkCompileTimeCallArgumentContracts(best[0].Function, sourceArgs) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if isMethodCall && !a.validateTypePackReceiverArguments(best[0].Function, methodReceiver, sourceArgs) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !a.validateCallArgumentOwnership(best[0].Function, sourceArgs, preparedSpreadValues, expr) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !a.validateCallArgumentBorrows(best[0].Function, sourceArgs, preparedSpreadValues, expr) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		a.recordCallBoundaryEscapeFacts(best[0].Function, sourceArgs, preparedSpreadValues)
		a.recordCallReferencePlans(best[0].Function, sourceArgs, preparedSpreadValues)
		var receiverExpression ast.Expression
		if member, isMember := expr.Callee.(*ast.MemberExpression); isMember && isMethodCall {
			receiverExpression = member.Object
			a.recordReceiverReferencePlan(best[0].Function, member.Object)
		}
		if a.currentInitializer != nil && !isMethodCall && construction == nil && functionUsesReceiver(best[0].Function) {
			// `Refresh()` inside init uses self as a whole (impl.md § 15.5).
			if place, ok := a.rootPlace("self"); ok && a.checkPlaceAvailableForRead(place, expr.Token) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
		}
		a.recordReceiverReborrow(expr, best[0].Function)
		arenaCallee := best[0].Function
		_, dispatched := a.interfaceReceiverForCall(expr, methodReceiver.Type)
		_, constrained := a.constraintCallOwner(arenaCallee, methodReceiver.Type, isMethodCall)
		a.recordStructuralCall(arenaCallee, receiverExpression, sourceArgs, dispatched || constrained || arenaCallee.Extern, callCalleeDefinitionToken(expr))
		if dispatched || arenaCallee.Extern {
			arenaCallee.ArenaParameterResets = mutableArenaParameterIndexes(arenaCallee)
			arenaCallee.ArenaPlaceResets = a.arenaHolderRoots(arenaCallee)
		}
		retaining := best[0].Function
		if dispatched || constrained {
			retaining.EnvironmentStores = opaqueEnvironmentStores(retaining)
		}
		if a.applyEnvironmentStores(expr, retaining, receiverExpression, sourceArgs) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !a.applyCalleeArenaParameterResets(arenaCallee, receiverExpression, sourceArgs, preparedSpreadValues) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		a.recordCallArgumentUnitConversions(best[0].Function, sourceArgs, a.callArgumentTypesForFunction(best[0].Function, sourceArgTypes, methodReceiver, isMethodCall))
		a.setDefinitions(callCalleeDefinitionToken(expr), best[0].Function.Token)
		dispatch := CallDispatchDirect
		if isMethodCall {
			dispatch = CallDispatchStaticMethod
			if dereferenceType(methodReceiver.Type).Kind == InterfaceType {
				dispatch = CallDispatchInterface
			}
		} else if best[0].Function.GenericTypePack != "" && best[0].Function.Static && best[0].Function.ImplTarget != "" {
			dispatch = CallDispatchStaticMethod
		} else if best[0].Function.Extern {
			dispatch = CallDispatchForeign
		}
		contractReceiver := methodReceiver.Type
		if iface, ok := a.interfaceReceiverForCall(expr, methodReceiver.Type); ok {
			dispatch = CallDispatchInterface
			contractReceiver = iface
		}
		a.recordResolvedCall(expr, best[0].Function, dispatch, contractReceiver)
		a.recordGenericInstantiation(best[0].Function, callCalleeDefinitionToken(expr))
		a.recordForeignBufferExtents(expr, a.resolvedCalls[expr])
		a.recordResolvedCallGraph(expr, best[0].Function, dispatch, methodReceiver.Type, isMethodCall, contractReceiver)
		a.setCallReferenceOrigin(expr, best[0].Function, sourceArgs, isMethodCall)
		a.markMovedCallArguments(best[0].Function, sourceArgs, preparedSpreadValues, isMethodCall)
		a.markConsumedPackSpreads(expr)
		if isMethodCall && best[0].Function.ReceiverMutable {
			if member, ok := expr.Callee.(*ast.MemberExpression); ok {
				a.invalidateMutexAcquisitionsForWrite(member.Object)
				if place, placed := a.resolvePlace(member.Object); placed {
					a.noteLambdaEnvironmentWrite(place, expressionToken(member.Object))
				}
			}
		}

		a.markClosedResourceCall(best[0].Function, methodReceiver, isMethodCall, expr.Token)
		return a.returnTypeWithArenaOrigin(expr, best[0].Function.ReturnType), expressionValue{Display: expr.String()}
	}

	if len(best) > 1 {
		ambiguous := make([]lexer.Token, 0, len(best))
		for _, match := range best {
			ambiguous = append(ambiguous, match.Function.Token)
		}
		a.bindDefinitions(callCalleeDefinitionToken(expr), ambiguous)
		// Overloads whose parameter types are already reported cannot be told
		// apart; that is not a second finding.
		if !slices.ContainsFunc(best, func(match overloadMatch) bool { return functionSignatureHasInvalidType(match.Function) }) {
			a.addErrorAtToken(expr.Token, "ambiguous call to %s", name)
		}
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if constraintFailure != nil {
		a.addErrorAtToken(
			expr.Token,
			"type %s does not satisfy constraint %s for %s",
			typeDisplayName(constraintFailure.Argument),
			typeDisplayName(constraintFailure.Interface),
			constraintFailure.Parameter,
		)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if hadExplicitGenericCall && !hadGenericFunctionForExplicitCall {
		a.addErrorAtToken(expr.Token, "function %s is not generic", name)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if hadExplicitGenericCall && !hadExplicitGenericArityMatch {
		for _, function := range arityMatches {
			if len(function.GenericParameters) > 0 {
				a.addErrorAtToken(expr.Token, "too many explicit generic arguments for %s: it has %d, got %d", name, len(function.GenericParameters), len(expr.GenericArguments))
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
		}
	}
	if hadExplicitGenericInferenceFailure {
		a.reportUninferredGenericCall(expr, name, uninferred)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if hadGenericArityMatch && !hadGenericInference {
		a.reportUninferredGenericCall(expr, name, uninferred)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if receiverError != "" {
		a.addErrorAtTokenWithPreviousMetadata(expr.Token, receiverErrorDeclaration, diagnostics.InterfaceReceiverCapability, "Use a receiver with the authority required by this method; a shared borrow cannot grant mutable or consuming access.", "%s", receiverError)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if a.reportNoMatchingOverload(expr, name, arityMatches, sourceArgs, sourceArgTypes, methodReceiver, isMethodCall) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	for _, function := range arityMatches {
		displayName := name
		// Selection compared the owner's concrete arguments, so the report does
		// too; a template's V would accept anything and report nothing.
		if isMethodCall {
			function = a.instantiateGenericImplMethod(function, methodReceiver)
		}
		if hadExplicitGenericCall {
			if len(function.GenericParameters) == 0 {
				continue
			}
			argTypes := a.callArgumentTypesForFunction(function, sourceArgTypes, methodReceiver, isMethodCall)
			instantiated, _, ok := a.explicitGenericFunctionInstance(function, expr.GenericArguments, argTypes, Type{})
			if !ok {
				continue
			}
			function = instantiated
			displayName = genericFunctionDisplayName(name, function)
		} else if len(function.GenericParameters) > 0 {
			argTypes := a.callArgumentTypesForFunction(function, sourceArgTypes, methodReceiver, isMethodCall)
			instantiated, ok := a.inferGenericFunctionInstance(function, argTypes)
			if !ok {
				continue
			}
			function = instantiated
			displayName = genericFunctionDisplayName(name, function)
		}
		argTypes := a.callArgumentTypesForFunction(function, sourceArgTypes, methodReceiver, isMethodCall)
		for i := range argTypes {
			arg := sourceArgs[i]
			param, parameterOK := functionParameterForArgument(function, i)
			if !parameterOK {
				break
			}
			if a.deferredContextualArguments[arg] {
				// A contextual argument has no standalone type to compare;
				// name its family so the mismatch is never silent (MD-027).
				if !a.contextualArgumentAccepts(arg, param.Type) {
					a.addErrorAtToken(expressionToken(arg), "argument %d to %s must be %s, got %s", i+1, displayName, typeDisplayName(param.Type), a.contextualArgumentFamily(arg))
				} else if _, payloadOK := a.contextualArgumentPayloadRank(arg, param.Type); !payloadOK {
					// The Some payload cannot initialize the Option payload
					// type; typing it in that context reports why (MD-102).
					a.inferExpressionWithExpected(arg, param.Type)
				}
				continue
			}
			argType := a.contextualCallArgumentType(arg, argTypes[i], param.Type)
			if !sharedReferenceCallReborrow(param.Type, argType) && !a.canInitialize(param.Type, argType, arg) {
				a.addTypeMismatchError(expressionToken(arg), param.Type, argType, arg, "argument %d to %s must be %s, got %s", i+1, displayName, typeDisplayName(param.Type), typeDisplayName(argType))
			}
		}
		break
	}

	return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
}

// inferCompilerKnownConstructor dispatches compiler-owned storage constructors.
// Rules: rules/concurrency/thread_local.md — §§4(2),7;
// rules/concurrency/atomics.md — §7; rules/concurrency/mutex.md — §18;
// rules/concurrency/channels.md — channel construction;
// rules/concurrency/threads.md — §§8(1–7),10(1).
func (a *Analyzer) inferCompilerKnownConstructor(expr *ast.CallExpression) (Type, expressionValue, bool) {
	name := callExpressionName(expr)
	// rules/concurrency/thread_local.md §30: attachment tokens cannot be fabricated.
	if name == "ThreadAttachment" && a.expressionNamesType(expr.Callee) {
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.UnknownCallTarget, "Obtain the attachment token through Thread.AttachCurrent().", "ThreadAttachment has no source constructor; its representation is runtime-private")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if name == "ProcessObserver" && a.expressionNamesType(expr.Callee) {
		a.reportProcessObserverConstruction(expr.Token, false)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if name == "ThreadObserver" && a.expressionNamesType(expr.Callee) {
		a.reportThreadObserverConstruction(expr.Token, false)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	// cancellation.md §§35–38: opaque owners are created by Background or
	// derivation, never by fabricated empty runtime-state constructors.
	if typ, exists := a.types[name]; exists && a.expressionNamesType(expr.Callee) {
		if _, owner := ownerCarrierType(typ); owner {
			a.reportOwnerConstruction(expr.Token, typ)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
	}
	if (name == "Context" || name == "ContextSource") && len(a.functions[name]) == 0 && a.expressionNamesType(expr.Callee) {
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.UnknownCallTarget,
			"Create a root with Context.Background(), or derive a child source with context.WithCancel(), WithTimeout(duration) or WithDeadline(Instant).",
			"%s has no source constructor; its representation is runtime-private", name)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if name == "ThreadConfig" && len(a.functions[name]) == 0 && a.expressionNamesType(expr.Callee) {
		return a.inferThreadConfigConstructor(expr)
	}
	if name == "Channel" {
		if len(expr.GenericArguments) != 1 {
			a.addErrorAtToken(expr.Token, "Channel requires exactly 1 message type, got %d", len(expr.GenericArguments))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.inferChannelConstructor(expr)
	}
	if name == "Atomic" {
		return a.inferAtomicConstructor(expr)
	}
	if name == "ThreadStorage" {
		return a.inferThreadStorageConstructor(expr)
	}
	if name == "ThreadLocal" {
		return a.inferThreadLocalConstructor(expr)
	}
	if name != "Mutex" {
		return Type{}, expressionValue{}, false
	}
	if len(expr.GenericArguments) > 0 {
		a.addErrorAtToken(expr.Token, "%s constructor infers its type argument from the initializer", name)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if len(expr.Arguments) != 1 {
		a.addErrorAtToken(expr.Token, "%s expects 1 argument, got %d", name, len(expr.Arguments))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	valueType, _ := a.inferExpression(expr.Arguments[0])
	if valueType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	return a.intrinsicGenericType(name, valueType), expressionValue{Display: expr.String()}, true
}

func (a *Analyzer) inferEventCall(expr *ast.CallExpression) (Type, expressionValue, bool) {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return Type{}, expressionValue{}, false
	}
	if member.Property.Value != "Publish" && member.Property.Value != "Subscribe" {
		return Type{}, expressionValue{}, false
	}
	receiver, ok := a.eventReceiverInfo(member.Object)
	if !ok {
		return Type{}, expressionValue{}, false
	}
	payload := receiver.Type.TypeArgs[0]
	switch member.Property.Value {
	case "Publish":
		if !a.checkCompilerKnownCallArity(expr, "Event.Publish", 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if receiver.Owner == "" || receiver.Owner != a.currentImplTarget {
			owner := receiver.Owner
			if owner == "" {
				owner = "the owning type"
			}
			a.addErrorAtToken(member.Property.Token, "event %s may only be published by %s", receiver.Name, owner)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		// Publish(data: ref T) borrows one caller-owned payload for the whole
		// synchronous publication: an owned value or temporary is borrowed,
		// never moved, and a `ref T` holder is passed (events.md §§ 11(1), 11(4)).
		argType, _ := a.inferExpressionWithExpected(expr.Arguments[0], payload)
		if argType.Kind == ReferenceType && argType.Element != nil && a.canInitialize(payload, *argType.Element, expr.Arguments[0]) {
			return Type{Name: "void", Kind: VoidType}, expressionValue{Display: expr.String()}, true
		}
		if argType.Kind != InvalidType && !a.canInitialize(payload, argType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "Event.Publish payload must be %s or ref %s, got %s", typeDisplayName(payload), typeDisplayName(payload), typeDisplayName(argType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return Type{Name: "void", Kind: VoidType}, expressionValue{Display: expr.String()}, true
	case "Subscribe":
		if !a.checkCompilerKnownCallArity(expr, "Event.Subscribe", 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.checkEventHandlerArgument(expr.Arguments[0], payload) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.types["EventSubscribeResult"], expressionValue{Display: expr.String()}, true
	default:
		return Type{}, expressionValue{}, false
	}
}

func (a *Analyzer) inferSubscriptionCall(expr *ast.CallExpression) (Type, expressionValue, bool) {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member.Property == nil || member.Property.Value != "Close" {
		return Type{}, expressionValue{}, false
	}
	if ident, ok := member.Object.(*ast.Identifier); ok {
		symbol, exists := a.symbols.lookup(ident.Value)
		if !exists || !isSubscriptionType(symbol.Type) {
			return Type{}, expressionValue{}, false
		}
	} else {
		receiverType, _ := a.inferExpression(member.Object)
		if !isSubscriptionType(receiverType) {
			return Type{}, expressionValue{}, false
		}
	}
	receiverType, _ := a.inferExpression(member.Object)
	if !isSubscriptionType(receiverType) {
		return Type{}, expressionValue{}, false
	}
	if !a.checkCompilerKnownCallArity(expr, "Subscription.Close", 0, 0) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	a.markMoveSource(member.Object)
	return Type{Name: "void", Kind: VoidType}, expressionValue{Display: expr.String()}, true
}

func (a *Analyzer) inferGenericUnionVariantInstance(template Type, variant UnionVariant, expr *ast.CallExpression) (Type, bool) {
	if variant.Payload == nil {
		a.addErrorAtToken(expr.Token, "cannot infer generic arguments for %s.%s", template.Name, variant.Name)
		return Type{}, false
	}
	if len(expr.Arguments) != 1 {
		a.addErrorAtToken(expr.Token, "union variant %s.%s expects 1 argument, got %d", typeDisplayName(template), variant.Name, len(expr.Arguments))
		return Type{}, false
	}

	argType, _ := a.inferExpression(expr.Arguments[0])
	if argType.Kind == InvalidType {
		return Type{}, false
	}

	substitution := map[string]Type{}
	if !inferGenericTypeSubstitution(*variant.Payload, argType, substitution) {
		a.addErrorAtToken(expressionToken(expr.Arguments[0]), "cannot infer generic arguments for %s.%s", template.Name, variant.Name)
		return Type{}, false
	}

	typeArgs := make([]Type, 0, len(template.GenericParameters))
	for _, name := range template.GenericParameters {
		arg, ok := substitution[name]
		if !ok {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "cannot infer generic arguments for %s.%s", template.Name, variant.Name)
			return Type{}, false
		}
		typeArgs = append(typeArgs, arg)
	}

	concrete := template
	concrete.TypeArgs = typeArgs
	if !a.validateGenericTypeConstraintArguments(expr.Token, concrete) {
		return Type{}, false
	}
	return a.instantiateGenericType(concrete), true
}

func (a *Analyzer) inferCallExpressionWithExpected(expr *ast.CallExpression, expected Type) (callType Type, callValue expressionValue, matched bool) {
	a.noteUnsafePrefix(expr)
	defer func() {
		if matched {
			a.invalidateCallProofFacts(expr)
		}
	}()
	// A forward's arity exists per specialization, so no expected type selects it.
	if a.callExpandsDeclaredPack(expr) {
		return Type{}, expressionValue{}, false
	}
	name := callExpressionName(expr)
	if name == "fill" {
		return a.inferCompilerKnownFill(expr, expected, true)
	}
	if name == "len" {
		return a.inferCompilerKnownFunction(expr)
	}
	if a.isAtomicFenceCall(expr) {
		return a.inferAtomicFence(expr)
	}
	functions, ok := a.functions[name]
	if !ok || len(functions) == 0 {
		if implName, implOK := a.implScopedFunctionName(name); implOK {
			if implFunctions := a.functions[implName]; len(implFunctions) > 0 {
				name = implName
				functions = implFunctions
				ok = true
			}
		}
	}
	if !ok || len(functions) == 0 {
		return Type{}, expressionValue{}, false
	}
	functions = a.staticReceiverlessCandidates(expr, functions)
	if len(functions) == 0 {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	functions = a.accessibleFunctions(functions)
	if len(functions) == 0 {
		return Type{}, expressionValue{}, false
	}
	// Method argument preparation and receiver binding belong to the ordinary
	// call path; its expected-expression fact supplies result inference too.
	// Rules: rules/declarations/generics.md — §§9,18,20.
	if _, member := expr.Callee.(*ast.MemberExpression); member {
		for _, function := range functions {
			if function.ImplTarget != "" && (len(function.GenericParameters) > 0 || len(expr.Callee.(*ast.MemberExpression).OwnerGenericArguments) > 0) {
				return Type{}, expressionValue{}, false
			}
		}
	}
	for _, function := range functions {
		if function.GenericTypePack != "" && functionUsesReceiver(function) {
			return Type{}, expressionValue{}, false
		}
	}
	// Competing pack signatures use the ordinary argument-only resolver. Defer
	// before argument preparation: neither expected returns nor repeated nested
	// calls may affect selection (rules/declarations/functions.md §38A(4)(5),(6)(1–2)).
	if typePackOverloadSet(functions) {
		return Type{}, expressionValue{}, false
	}
	// This path only infers generic arguments from the expected type. A call
	// without a generic candidate, or with a contextual None/Some/[]/null
	// argument that needs MD-027 deferral, belongs to the ordinary call path;
	// inferring its arguments here would type them without their context.
	hasGeneric := false
	for _, function := range functions {
		hasGeneric = hasGeneric || len(function.GenericParameters) > 0
	}
	if !hasGeneric {
		return Type{}, expressionValue{}, false
	}
	for _, argument := range expr.Arguments {
		if a.isContextualOptionArgument(argument) || isEmptyArrayLiteral(argument) || a.isNullSentinel(argument) || isEmptyContextualSetLiteral(argument) {
			return Type{}, expressionValue{}, false
		}
	}

	argTypes, args, preparedSpreadValues, runtimeSpreadValues, argsOK := a.callArgumentTypes(expr.Arguments, anyFunctionIsVariadic(functions))
	if !argsOK {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}

	matches := []overloadMatch{}
	var constraintFailure *GenericConstraintFailure
	for _, function := range functions {
		if !functionAcceptsCallArguments(function, len(argTypes), runtimeSpreadValues) || len(function.GenericParameters) == 0 {
			continue
		}
		var instantiated Function
		var ok bool
		if len(expr.GenericArguments) > 0 {
			instantiated, _, ok = a.explicitGenericFunctionInstance(function, expr.GenericArguments, argTypes, expected)
		} else {
			instantiated, ok = a.inferGenericFunctionInstanceWithExpected(function, argTypes, expected)
		}
		if !ok {
			continue
		}
		if instantiated.GenericConstraintFailure != nil {
			if constraintFailure == nil {
				failure := *instantiated.GenericConstraintFailure
				constraintFailure = &failure
			}
			continue
		}

		matchesArguments := true
		rank := 0
		for i, arg := range args {
			parameter, parameterOK := functionParameterForArgument(instantiated, i)
			if !parameterOK || !a.canPassCallArgumentUnrecorded(parameter.Type, argTypes[i], arg) {
				matchesArguments = false
				break
			}
			rank += overloadArgumentRank(parameter.Type, argTypes[i])
		}
		if matchesArguments {
			matches = append(matches, overloadMatch{Function: instantiated, Rank: rank})
		}
	}

	best := bestOverloadMatches(matches)
	if len(best) == 1 {
		// A generic call selected through its expected type is an ordinary
		// call: it gets the same unsafe, ownership, borrow, resolution and
		// call-graph checks as the main call path, so effects, borrows and
		// moves of calls in return and typed-let positions are not lost.
		function := best[0].Function
		if !a.validateConsumingPackSpreads(function, expr) || a.rejectUnavailableTypePackCall(function, expr, preparedSpreadValues) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if function.Unsafe && !a.authorizeUnsafe(UnsafeCallableCall, name, expr.Token, expr, nil) {
			a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.UnsafeCallRequiresContext, missingUnsafeHelp(UnsafeCallableCall, nil), "calling unsafe function %s requires unsafe", name)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if a.checkCompileTimeCallArgumentContracts(function, args) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.validateCallArgumentOwnership(function, args, preparedSpreadValues, expr) || !a.validateCallArgumentBorrows(function, args, preparedSpreadValues, expr) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.recordCallBoundaryEscapeFacts(function, args, preparedSpreadValues)
		a.recordCallReferencePlans(function, args, preparedSpreadValues)
		a.recordStructuralCall(function, nil, args, function.Extern, callCalleeDefinitionToken(expr))
		if a.applyEnvironmentStores(expr, function, nil, args) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.applyCalleeArenaParameterResets(function, nil, args, runtimeSpreadValues) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		a.recordCallArgumentUnitConversions(function, args, argTypes)
		a.setDefinitions(callCalleeDefinitionToken(expr), function.Token)
		dispatch := CallDispatchDirect
		if function.Static && function.ImplTarget != "" {
			dispatch = CallDispatchStaticMethod
		}
		a.recordResolvedCall(expr, function, dispatch, Type{})
		a.recordGenericInstantiation(function, callCalleeDefinitionToken(expr))
		if execution, recordCall := a.callGraphExecutionForCall(expr); !a.summaryPass && a.callGraphPathReachable && recordCall {
			a.noteStaticWriteCall(function.Name, callCalleeDefinitionToken(expr))
			a.callGraph.addCall(a.currentCallable, function, callCalleeDefinitionToken(expr), dispatch, execution)
		}
		a.setCallReferenceOrigin(expr, function, args, false)
		a.markMovedCallArguments(function, args, preparedSpreadValues, false)
		a.markConsumedPackSpreads(expr)
		return a.returnTypeWithArenaOrigin(expr, function.ReturnType), expressionValue{Display: expr.String()}, true
	}
	if len(best) > 1 {
		ambiguous := make([]lexer.Token, 0, len(best))
		for _, match := range best {
			ambiguous = append(ambiguous, match.Function.Token)
		}
		a.bindDefinitions(callCalleeDefinitionToken(expr), ambiguous)
		// Overloads whose parameter types are already reported cannot be told
		// apart; that is not a second finding.
		if !slices.ContainsFunc(best, func(match overloadMatch) bool { return functionSignatureHasInvalidType(match.Function) }) {
			a.addErrorAtToken(expr.Token, "ambiguous call to %s", name)
		}
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	// Non-generic overloads are resolved by the main call path; a generic
	// candidate's constraint failure is reported here only when no other
	// overload could accept the call.
	if constraintFailure != nil && !anyNonGenericFunction(functions) {
		a.addErrorAtToken(
			expr.Token,
			"type %s does not satisfy constraint %s for %s",
			typeDisplayName(constraintFailure.Argument),
			typeDisplayName(constraintFailure.Interface),
			constraintFailure.Parameter,
		)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	return Type{}, expressionValue{}, false
}

func anyNonGenericFunction(functions []Function) bool {
	for _, function := range functions {
		if len(function.GenericParameters) == 0 {
			return true
		}
	}
	return false
}

// inferGenericFunctionInstance infers unresolved callable parameters from
// arguments while retaining the owner's already fixed generic environment.
// Rules: rules/declarations/generics.md — §§9,18,20.
func (a *Analyzer) inferGenericFunctionInstance(function Function, argTypes []Type) (Function, bool) {
	if function.GenericTypePack != "" {
		return a.inferTypePackCall(function, nil, argTypes, Type{})
	}
	if !functionAcceptsArgumentCount(function, len(argTypes)) {
		return Function{}, false
	}

	substitution := genericInferenceBindings(function)
	for i, argType := range argTypes {
		parameter, parameterOK := functionParameterForArgument(function, i)
		if !parameterOK {
			return Function{}, false
		}
		// A deferred contextual argument (MD-027) supplies no type.
		if isDeferredContextualPlaceholder(argType) {
			continue
		}
		if !inferGenericArgumentSubstitution(parameter.Type, a.conformingViewArgument(parameter.Type, argType, substitution), substitution) {
			return Function{}, false
		}
	}
	for _, name := range function.GenericParameters {
		if _, ok := substitution[name]; !ok {
			return Function{}, false
		}
	}

	return a.instantiateGenericFunction(function, substitution), true
}

// inferGenericFunctionInstanceWithExpected supplements argument inference with
// permitted expected-result context without replacing owner bindings.
// Rules: rules/declarations/generics.md — §§9,18,20.
func (a *Analyzer) inferGenericFunctionInstanceWithExpected(function Function, argTypes []Type, expected Type) (Function, bool) {
	if function.GenericTypePack != "" {
		return a.inferTypePackCall(function, nil, argTypes, expected)
	}
	if !functionAcceptsArgumentCount(function, len(argTypes)) {
		return Function{}, false
	}

	substitution := genericInferenceBindings(function)
	for i, argType := range argTypes {
		parameter, parameterOK := functionParameterForArgument(function, i)
		if !parameterOK || !inferGenericArgumentSubstitution(parameter.Type, a.conformingViewArgument(parameter.Type, argType, substitution), substitution) {
			return Function{}, false
		}
	}

	if expected.Kind != InvalidType && expected.Kind != "" {
		before := len(substitution)
		if !inferGenericTypeSubstitution(function.ReturnType, expected, substitution) {
			if before < len(function.GenericParameters) {
				return Function{}, false
			}
		}
	}

	for _, name := range function.GenericParameters {
		if _, ok := substitution[name]; !ok {
			return Function{}, false
		}
	}

	return a.instantiateGenericFunction(function, substitution), true
}

func (a *Analyzer) inferRuntimeCallExpression(expr *ast.RuntimeCallExpression) (Type, expressionValue) {
	// TODO: Replace hard-coded runtime hooks with proper runtime library metadata.
	switch expr.Name {
	case "runtime.PrintlnString":
		if len(expr.Arguments) != 1 {
			a.addErrorAtToken(expr.Token, "@runtime.PrintlnString expects 1 argument, got %d", len(expr.Arguments))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		argType, _ := a.inferExpression(expr.Arguments[0])
		if argType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if argType.Kind != StringType {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "@runtime.PrintlnString argument must be string, got %s", typeDisplayName(argType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return Type{Name: "void", Kind: VoidType}, expressionValue{Display: expr.String()}
	default:
		a.addErrorAtToken(expr.Token, "unknown runtime function @%s", expr.Name)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
}

// calleeNamesModuleType reports a call whose complete callee is a type written
// through its module, `module.Type(value)`: a conversion, never a method call
// on a value named like the module.
// Rules: rules/types/types.md — § 25; rules/foundations/names_scopes_visibility.md — § 17.
func (a *Analyzer) calleeNamesModuleType(expr *ast.CallExpression) bool {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok {
		return false
	}
	path, ok := typePathFromExpression(member)
	if !ok {
		return false
	}
	root, _, _ := strings.Cut(path, ".")
	if _, shadowed := a.symbols.lookup(root); shadowed {
		return false
	}
	typ, exists := a.types[path]
	return exists && typ.Module != "" && typ.Module != a.currentModule
}

func (a *Analyzer) inferCallAsConversion(expr *ast.CallExpression) (result Type, display expressionValue) {
	defer func() {
		a.recordDecimalConversionPlan(expr, result)
		if len(expr.Arguments) == 1 {
			a.noteIntegerLiteralContext(expr.Arguments[0], result)
		}
	}()
	name := callExpressionName(expr)
	var targetType Type
	if reference, qualified := expr.Callee.(*ast.UnitReferenceExpression); qualified {
		// MD-040: `<U>(value)` converts to the unit-bearing type `<U>` when
		// the unit declares no conversion function for the argument.
		resolved, ok := a.resolveUnitOnlyType(&ast.TypeReference{Token: reference.Token, Unit: reference.Unit, UnitExpression: reference.UnitExpression, UnitOnly: true})
		if !ok {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		targetType = resolved
	} else {
		typeName := a.resolveTypeName(name)
		// A C alias converts like its target: c::stddef::size_t(value).
		if _, exists := a.types[typeName]; !exists && a.cAliases[name] == nil {
			if _, isUnit := a.units[name]; isUnit {
				a.addErrorAtTokenWithMetadata(expr.Token, "",
					"A unit is always referenced as <Unit> (MD-040); write <"+name+">(...) for a unit conversion.",
					"%s is a unit, not a function or type", name)
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			if name == "None" && len(expr.Arguments) == 0 && a.isBareNoneArgument(expr.Callee) {
				a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.UnknownCallTarget,
					"None is the Option variant without a payload; write None without parentheses.",
					"None is not a function and takes no arguments")
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			if a.reportUnguaranteedMember(expr.Token, expr.Callee) || a.reportLambdaSelfReference(expr.Token, name) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.UnknownCallTarget,
				"Verify the import and qualifier, the type name, and the associated static function. The compiler could not resolve this complete call target; imported modules are not ordinary value variables.",
				"unknown function or type %s", name)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		targetRef := &ast.TypeReference{
			Token:    expr.Token,
			Name:     name,
			TypeArgs: expr.GenericArguments,
		}
		if member, nested := expr.Callee.(*ast.MemberExpression); nested {
			// `Box[int].Mark(value)` converts to a type of one instance.
			if owner, ok := member.OwnerTypeReference(); ok && len(owner.TypeArgs) != 0 {
				reference := owner.Nested(member.Property)
				reference.Token = expr.Token
				reference.TypeArgs = append(append([]*ast.TypeReference(nil), owner.TypeArgs...), expr.GenericArguments...)
				targetRef = reference
			}
		}
		resolved, ok := a.resolveType(targetRef)
		if !ok {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		targetType = resolved
	}
	if a.isDurationType(targetType) {
		return a.inferDurationConversion(expr, targetType)
	}
	if len(expr.Arguments) == 2 && a.isRoundingModeArgument(expr.Arguments[1]) {
		return a.inferRoundedConversion(expr, expr.Arguments[0], expr.Arguments[1], targetType)
	}
	if len(expr.Arguments) == 2 && hasUnitSemantics(targetType) {
		return a.inferFactorProvidedUnitConversion(expr, targetType)
	}

	if len(expr.Arguments) != 1 {
		a.addErrorAtToken(expr.Token, "conversion to %s expects 1 argument, or 2 for a factor-provided unit conversion; got %d", name, len(expr.Arguments))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if _, owning := executionHandleCarrier(targetType); owning {
		return a.inferExecutionHandleConversion(expr, targetType)
	}
	valueType, accepted := a.inferConversionOperand(expr, targetType)
	if !accepted {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if targetType.Kind != ResultType {
		if success, unwrapped := a.unwrapTryChainReceiver(expr.Arguments[0], valueType); unwrapped {
			valueType = success
		}
	}
	if valueType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	valueType, ok := a.shapeConversionLiteral(targetType, valueType, expr.Arguments[0])
	if !ok {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if (targetType.Kind == RawPtrType || valueType.Kind == RawPtrType) && !a.authorizeUnsafe(UnsafeRawAddressConvert, "RawPtr conversion", expr.Token, nil, nil) {
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.RawPointerUnsafeRequired,
			"Perform an allowed raw-address conversion inside an unsafe { } block after checking the target pointer width, address space and representation. Unsafe does not create a missing conversion or legalize truncation; use AsRef/AsRefMut for a safe reference.", "conversion involving RawPtr requires unsafe")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if !a.canExplicitConvert(targetType, valueType) {
		if !a.reportCallableCopyErasure(expr.Token, targetType, valueType, expr.Arguments[0], "cannot convert %s to %s", typeDisplayName(valueType), typeDisplayName(targetType)) {
			a.reportUnavailableConversion(expr.Token, targetType, valueType)
		}
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !a.checkRawAddressWidth(expr.Token, targetType, valueType, expr.Arguments[0]) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if targetType.Kind == FunctionType && !a.commitConstructionMove(expr.Arguments[0], valueType) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.recordBorrowKeepingConversion(expr, targetType)
	a.recordNamedFunctionTypeIntroduction(expr, expr.Token, expr.Arguments[0], targetType, valueType)
	if (hasUnitSemantics(targetType) || hasUnitSemantics(valueType)) && !a.validateExplicitUnitConversion(expr.Token, targetType, valueType) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	converted, carrierOnly := numericCarrierConversionResult(targetType, valueType)
	if !carrierOnly {
		converted = targetType
	}
	if hasUnitSemantics(converted) {
		handled, ok := a.resolveExplicitUnitConversion(expr, expr.Arguments[0], converted, valueType)
		if !ok {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if handled || carrierOnly {
			return converted, expressionValue{Display: expr.String()}
		}
	}
	if targetType.Kind == EnumType {
		if a.checkNominalMembershipValue(targetType, expr.Arguments[0]) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if converted, ok := a.enumNominalConversionType(expr, targetType, valueType); ok {
			return converted, expressionValue{Display: expr.String()}
		}
		conversionType, valid := a.enumConversionResultType(targetType, valueType, expr.Arguments[0])
		if !valid {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		a.recordEnumConversionCall(expr)
		return conversionType, expressionValue{Display: expr.String()}
	}
	if targetType.Kind == RegisterType && isIntegerType(valueType) {
		return a.integerToRegisterConversion(expr, targetType, valueType, expr.Arguments[0]), expressionValue{Display: expr.String()}
	}
	if isIntegerType(targetType) && valueType.Kind == RegisterType {
		return a.registerToIntegerConversion(targetType, valueType, expr.Arguments[0]), expressionValue{Display: expr.String()}
	}
	if isIntegerType(targetType) && valueType.Kind == EnumType {
		result := a.enumToIntegerConversionResultType(expr, targetType, valueType, expr.Arguments[0])
		if result.Kind != InvalidType {
			a.recordEnumConversionCall(expr)
		}
		return result, expressionValue{Display: expr.String()}
	}
	if targetType.Kind == StringType && valueType.Kind == EnumType && valueType.Underlying == "string" {
		a.recordEnumConversionCall(expr)
		return targetType, expressionValue{Display: expr.String()}
	}
	if result, numeric := a.numericStringConversionType(expr, targetType, valueType); numeric {
		return result, expressionValue{Display: expr.String()}
	}
	if !a.validatePrimitiveNumericConversion(targetType, valueType, expr.Arguments[0]) {
		delete(a.resolvedNumericConversionPlans, expr)
		delete(a.checkedConversions, expr)
		delete(a.fallibleConversionRelations, expr)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if !a.validateConstantIntegerConversion(targetType, valueType, expr.Arguments[0]) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if a.checkEmptyListLiteralContracts(targetType, expr.Arguments[0]) || a.checkStringLiteralContracts(targetType, expr.Arguments[0]) || a.checkNominalMembershipValue(targetType, expr.Arguments[0]) ||
		a.checkFloatConstantContracts(targetType, expr.Arguments[0]) || a.checkDecimalConstantConversion(expr, targetType, expr.Arguments[0]) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.expressionTypes[expr] = targetType
	if a.runtimeContractConversion(expr) {
		a.recordContractConversionEffect(expr)
	}
	// The plan-aware exactness proof (MD-104) is recorded first: a
	// conversion it proves exact needs no try.
	a.recordIntegerConversion(expr, targetType, valueType)
	a.recordNamedConversion(expr, targetType, valueType)
	a.recordCheckedConversion(expr, targetType, valueType)
	a.recordNumericConversionPlan(expr, targetType, valueType)
	a.recordNamedContractConversion(expr, targetType, valueType)

	return targetType, expressionValue{Display: expr.String()}
}

// protectedCollectionLiteral reports the literals errorhandling.md §9
// (Amendment MD-137) admits as try operands even without a failure state: an
// array literal, the empty list literal and an empty set literal. A nonempty
// set literal has its own CollectionError construction channel.
// Rules: rules/errors/errorhandling.md — §9 Amendment MD-137;
// rules/collections/collections.md — §§5.6b, 15.1A(5).
func protectedCollectionLiteral(expr ast.Expression) bool {
	switch literal := expr.(type) {
	case *ast.ArrayLiteral, *ast.CollectionLiteral:
		return true
	case *ast.SetLiteral:
		return len(literal.Elements) == 0
	}
	return false
}

// inferInfallibleLiteralTry resolves try over a protected literal with no
// failure state: it has only its success path, needs no Result or Option
// return channel and creates no synthetic failure. A handler cannot match a
// failure that does not exist, so handlers are rejected.
// Rules: rules/errors/errorhandling.md — §9 Amendment MD-137;
// rules/corrections/applied/MD-137-set-literals-channel-capabilities-v0.1.1-correction-2026-11-24-20261201.md — §6(3), (5).
func (a *Analyzer) inferInfallibleLiteralTry(expr *ast.TryExpression, valueType Type) (Type, expressionValue) {
	if len(expr.Handlers) > 0 {
		a.addErrorAtToken(expr.Handlers[0].Token, "try handler can never run: %s has no failure path, so there is no failure for a handler to match", expr.Expression.String())
	}
	a.resolvedTries[expr] = ResolvedTry{Kind: ResolvedTryInfallibleLiteral, SuccessType: valueType}
	return valueType, expressionValue{Display: expr.String()}
}

// inferTryExpression resolves protected failures and handlers, transfers owned
// carriers and rejects child obligations abandoned by a propagation edge.
// Rules: rules/errors/errorhandling.md §§11–12,16,29;
// rules/memory/ownership.md §17; rules/concurrency/tasks.md §30.
func (a *Analyzer) inferTryExpression(expr *ast.TryExpression) (Type, expressionValue) {
	var pending []Symbol
	var empty []emptyReceiverField
	defer func() {
		resolved, exists := a.resolvedTries[expr]
		plan := a.resolvedTryPlans[expr]
		if exists && (tryPropagates(resolved.Kind) || plan.ResidualPropagates) {
			for _, symbol := range pending {
				a.reportUnresolvedChildLifecycle(symbol)
			}
			a.reportEmptyReceiverFields(empty)
		}
	}()
	var valueType Type
	start, tracked := a.beginTryProtection()
	if construction, ok := expr.Expression.(*ast.NewExpression); ok {
		valueType, _ = a.inferNewExpression(construction, true)
		if resolved, exists := a.resolvedConstructions[construction]; exists {
			a.expressionTypes[construction] = resolved.Target
		}
	} else if expected, contextual := a.expectedExpressionTypes[expr.Expression]; contextual && (protectedCollectionLiteral(expr.Expression) || isContextualSetLiteral(expr.Expression)) {
		// errorhandling.md §9 Amendment MD-137: try changes neither the
		// type nor the context of a protected literal (collections.md §5.6b).
		valueType, _ = a.inferExpressionWithExpected(expr.Expression, expected)
	} else {
		marked := a.markTryChainReceivers(expr.Expression)
		valueType, _ = a.inferExpression(expr.Expression)
		a.acceptCollectionTransaction(expr.Expression)
		for _, receiver := range marked {
			delete(a.tryChainReceivers, receiver)
		}
	}
	if tracked {
		// Only the protected expression: handler bodies are not protected.
		a.endTryProtection(expr, start)
	}
	if valueType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	// rules/errors/errorhandling.md §11 and runtime_checks.md "What try
	// converts": every language-defined check in the protected subtree is a
	// failure point. Sets the dedicated paths below represent exactly keep
	// them; any other set uses the failure-set path.
	rootIsResult := valueType.Kind == ResultType && len(valueType.TypeArgs) == 2
	isOption := valueType.Kind == UnionType && valueType.Name == "Option" && len(valueType.TypeArgs) == 1
	// A try binding consumes a named owner on every path; each one hands the
	// value over or ends it (errorhandling.md § 29).
	switch expr.Expression.(type) {
	case *ast.Identifier, *ast.MemberExpression:
		if rootIsResult || isOption {
			a.markMoveSource(expr.Expression)
		}
	}
	if !a.provesResultProjectionSafe(expr.Expression, "Ok") {
		pending = a.pendingChildLifecycles()
		empty = a.emptyReceiverFields()
	}
	points := a.collectTryFailurePoints(expr.Expression)
	a.checkImpossibleArenaTrySuccess(expr.Expression, points)
	if len(points) == 0 && !rootIsResult && !isOption && protectedCollectionLiteral(expr.Expression) {
		return a.inferInfallibleLiteralTry(expr, valueType)
	}
	if isOption && len(points) > 0 {
		a.addErrorAtTokenWithPrevious(expr.Token, points[0].Token,
			"try over an Option cannot also protect the %s from %s, because absence and errors use different channels; protect that operation with its own try",
			typeDisplayName(points[0].ErrorType), points[0].Expression.String())
		return valueType.TypeArgs[0], expressionValue{Display: expr.String()}
	}
	if !isOption && !a.usesExistingTryPath(expr.Expression, rootIsResult, points) {
		successType := valueType
		if rootIsResult {
			successType = valueType.TypeArgs[0]
			points = append(points, TryFailurePoint{Kind: TryFailureCarrier, ErrorType: valueType.TypeArgs[1], Expression: expr.Expression, Token: expressionToken(expr.Expression), CarrierType: valueType})
		}
		return a.inferFailureSetTryExpression(expr, successType, points)
	}

	if operator, ok := a.ResolvedOperatorOf(expr.Expression); ok && operator.RuntimeCheck {
		return a.inferArithmeticTryExpression(expr, operator)
	}
	if index, ok := expr.Expression.(*ast.IndexExpression); ok {
		if plan, exists := a.resolvedArrayIndexPlans[index]; exists {
			return a.inferBoundsTryExpression(expr, index, plan)
		}
	}
	if valueType.Kind == UnionType && valueType.Name == "Option" && len(valueType.TypeArgs) == 1 && len(expr.Handlers) == 0 {
		return a.inferNakedOptionTryExpression(expr, valueType)
	}
	if valueType.Kind == UnionType && valueType.Name == "Option" && len(valueType.TypeArgs) == 1 && len(expr.Handlers) > 0 {
		if a.rejectForbiddenOptionTrySuccessHandlers(expr) {
			return valueType.TypeArgs[0], expressionValue{Display: expr.String()}
		}
		return a.inferHandledOptionTryExpression(expr, valueType)
	}

	if valueType.Kind != ResultType || len(valueType.TypeArgs) != 2 {
		if help := TaskTypeExplanation(valueType); help != "" {
			a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.TaskFailureDomainMismatch, help, "ordinary try cannot unwrap %s", typeDisplayName(valueType))
			return valueType, expressionValue{Display: expr.String()}
		}
		a.addErrorAtToken(expr.Token, "try requires Result expression, Option expression, or a language-defined runtime check such as checked arithmetic, indexing, or a constrained conversion; %s contains none", expr.Expression.String())
		return valueType, expressionValue{Display: expr.String()}
	}

	if a.tryPropagationLeavesDefer() && len(expr.Handlers) == 0 {
		a.addBodylessTryError(expr.Token, "bodyless try cannot propagate from inside defer; add a local try handler")
		return valueType.TypeArgs[0], expressionValue{Display: expr.String()}
	}

	if len(expr.Handlers) > 0 {
		plan, valid := a.analyzeTryHandlers(expr, valueType)
		success := valueType.TypeArgs[0]
		if valid {
			success = a.joinResultTryReferenceOrigins(expr, success, plan)
			plan.SuccessType = success
		}
		a.resolvedTries[expr] = ResolvedTry{
			Kind: ResolvedTryHandledResult, SuccessType: success, ErrorType: valueType.TypeArgs[1],
		}
		if valid {
			a.resolvedTryPlans[expr] = plan
		}
		return success, expressionValue{Display: expr.String()}
	}

	if !a.inFunctionBody {
		a.addBodylessTryError(expr.Token, "bodyless try cannot propagate outside a function; add a local try handler")
		return valueType.TypeArgs[0], expressionValue{Display: expr.String()}
	}

	if a.tryPropagatesToTestBoundary() {
		a.resolvedTries[expr] = ResolvedTry{
			Kind: ResolvedTryResultPropagation, SuccessType: valueType.TypeArgs[0], ErrorType: valueType.TypeArgs[1], TestBoundary: true,
		}
		return valueType.TypeArgs[0], expressionValue{Display: expr.String()}
	}
	if !a.deferTryToBlockChannel(func() { a.checkNakedResultTryChannel(expr, valueType) }) {
		a.checkNakedResultTryChannel(expr, valueType)
	}
	return valueType.TypeArgs[0], expressionValue{Display: expr.String()}
}

// checkNakedResultTryChannel validates that the failure of a bodyless Result
// try fits the current propagation channel (the function return or the
// block expression result) and records the propagation decision.
//
// Rules:
//   - rules/errors/errorhandling.md — §12.1 "Result/error propagation", § 12 amendment (block expressions)
func (a *Analyzer) checkNakedResultTryChannel(expr *ast.TryExpression, valueType Type) {
	if a.currentFunctionReturn.Kind != ResultType || len(a.currentFunctionReturn.TypeArgs) != 2 {
		a.addBodylessTryError(
			expr.Token,
			"bodyless try propagates %s with return Err, but this function returns %s; add a local try handler or change the function return type to Result[%s, %s]",
			typeDisplayName(valueType.TypeArgs[1]),
			typeDisplayName(a.currentFunctionReturn),
			typeDisplayName(a.currentFunctionReturn),
			typeDisplayName(valueType.TypeArgs[1]),
		)
		return
	}

	valueErrorType := valueType.TypeArgs[1]
	functionErrorType := a.currentFunctionReturn.TypeArgs[1]
	if !a.canInitialize(functionErrorType, valueErrorType, expr.Expression) {
		a.addBodylessTryError(expr.Token, "bodyless try propagates %s with return Err, but this function returns %s; add a local try handler or map %s to %s", typeDisplayName(valueErrorType), typeDisplayName(a.currentFunctionReturn), typeDisplayName(valueErrorType), typeDisplayName(functionErrorType))
		// rules/errors/errorhandling.md §12.1: an incompatible channel
		// cannot publish a completed propagation decision to tooling.
		return
	}
	a.resolvedTries[expr] = ResolvedTry{
		Kind: ResolvedTryResultPropagation, SuccessType: valueType.TypeArgs[0], ErrorType: valueErrorType,
		EnclosingResultType: a.currentFunctionReturn,
	}
}

// inferBoundsTryExpression converts a fixed-array runtime bounds check into
// typed IndexError flow. Rules: rules/errors/errorhandling.md section 10.3 and
// rules/mlir/packages/sec-mlir-dialect_package14.md sections 50-54.
func (a *Analyzer) inferBoundsTryExpression(expr *ast.TryExpression, index *ast.IndexExpression, plan ResolvedArrayIndexPlan) (Type, expressionValue) {
	result := expressionValue{Display: expr.String()}
	errorType := plan.ErrorType
	if errorType.Kind == InvalidType || errorType.Kind == "" {
		errorType = a.indexErrorType()
	}

	if len(expr.Handlers) != 0 {
		resultType := Type{Name: "Result", Kind: ResultType, TypeArgs: []Type{plan.ElementType, errorType}}
		handlerPlan, valid := a.analyzeTryHandlers(expr, resultType)
		a.resolvedTries[expr] = ResolvedTry{Kind: ResolvedTryHandledBounds, SuccessType: plan.ElementType, ErrorType: errorType}
		if valid {
			a.commitFallibleBoundsIndex(index, plan, errorType)
			a.resolvedTryPlans[expr] = handlerPlan
		}
		return plan.ElementType, result
	}
	if a.tryPropagationLeavesDefer() {
		a.addBodylessTryError(expr.Token, "bodyless try cannot propagate from inside defer; add a local try handler")
		return plan.ElementType, result
	}
	if !a.inFunctionBody {
		a.addBodylessTryError(expr.Token, "bodyless bounds try cannot propagate outside a function; add a local try handler")
		return plan.ElementType, result
	}
	if a.tryPropagatesToTestBoundary() {
		a.resolvedTries[expr] = ResolvedTry{Kind: ResolvedTryBoundsPropagation, SuccessType: plan.ElementType, ErrorType: errorType, TestBoundary: true}
		a.commitFallibleBoundsIndex(index, plan, errorType)
		return plan.ElementType, result
	}
	if !a.deferTryToBlockChannel(func() { a.checkBoundsTryChannel(expr, index, plan, errorType) }) {
		a.checkBoundsTryChannel(expr, index, plan, errorType)
	}
	return plan.ElementType, result
}

// checkBoundsTryChannel validates that IndexError fits the current
// propagation channel and commits the fallible index.
//
// Rules:
//   - rules/errors/errorhandling.md — section 10.3, § 12 amendment (block expressions)
func (a *Analyzer) checkBoundsTryChannel(expr *ast.TryExpression, index *ast.IndexExpression, plan ResolvedArrayIndexPlan, errorType Type) {
	if a.currentFunctionReturn.Kind != ResultType || len(a.currentFunctionReturn.TypeArgs) != 2 {
		a.addBodylessTryError(expr.Token, "bodyless bounds try propagates IndexError with return Err, but this function returns %s", typeDisplayName(a.currentFunctionReturn))
		return
	}
	functionError := a.currentFunctionReturn.TypeArgs[1]
	if !a.canInitialize(functionError, errorType, expr.Expression) {
		a.addBodylessTryError(expr.Token, "bodyless bounds try propagates IndexError with return Err, but this function returns %s", typeDisplayName(a.currentFunctionReturn))
		return
	}
	a.resolvedTries[expr] = ResolvedTry{Kind: ResolvedTryBoundsPropagation, SuccessType: plan.ElementType, ErrorType: errorType, EnclosingResultType: a.currentFunctionReturn}
	a.commitFallibleBoundsIndex(index, plan, errorType)
}

func (a *Analyzer) inferArithmeticTryExpression(expr *ast.TryExpression, operator ResolvedOperator) (Type, expressionValue) {
	result := expressionValue{Display: expr.String()}
	arithmeticError := a.types["ArithmeticError"]
	if len(expr.Handlers) != 0 {
		resultType := Type{Name: "Result", Kind: ResultType, TypeArgs: []Type{operator.ResultType, arithmeticError}}
		plan, valid := a.analyzeTryHandlers(expr, resultType)
		a.resolvedTries[expr] = ResolvedTry{
			Kind: ResolvedTryHandledArithmetic, SuccessType: operator.ResultType, ErrorType: arithmeticError,
		}
		if valid {
			a.resolvedTryPlans[expr] = plan
			a.resolveArithmeticFailureEffect(expr.Expression)
		}
		return operator.ResultType, result
	}
	if a.tryPropagationLeavesDefer() {
		a.addBodylessTryError(expr.Token, "bodyless try cannot propagate from inside defer; add a local try handler")
		return operator.ResultType, result
	}
	if !a.inFunctionBody {
		a.addBodylessTryError(expr.Token, "bodyless arithmetic try cannot propagate outside a function; add a local try handler")
		return operator.ResultType, result
	}
	if a.tryPropagatesToTestBoundary() {
		a.resolvedTries[expr] = ResolvedTry{
			Kind: ResolvedTryArithmeticPropagation, SuccessType: operator.ResultType, ErrorType: arithmeticError, TestBoundary: true,
		}
		a.resolveArithmeticFailureEffect(expr.Expression)
		return operator.ResultType, result
	}
	if !a.deferTryToBlockChannel(func() { a.checkArithmeticTryChannel(expr, operator, arithmeticError) }) {
		a.checkArithmeticTryChannel(expr, operator, arithmeticError)
	}
	return operator.ResultType, result
}

// checkArithmeticTryChannel validates that ArithmeticError fits the current
// propagation channel and removes the checked operation's panic effect.
//
// Rules:
//   - rules/errors/errorhandling.md — §12.1, § 12 amendment (block expressions)
func (a *Analyzer) checkArithmeticTryChannel(expr *ast.TryExpression, operator ResolvedOperator, arithmeticError Type) {
	if a.currentFunctionReturn.Kind != ResultType || len(a.currentFunctionReturn.TypeArgs) != 2 {
		a.addBodylessTryError(expr.Token, "bodyless arithmetic try propagates ArithmeticError with return Err, but this function returns %s; add a local try handler or change the function return type to Result[%s, ArithmeticError]", typeDisplayName(a.currentFunctionReturn), typeDisplayName(a.currentFunctionReturn))
		return
	}
	functionError := a.currentFunctionReturn.TypeArgs[1]
	if !a.canInitialize(functionError, arithmeticError, expr.Expression) {
		a.addBodylessTryError(expr.Token, "bodyless arithmetic try propagates ArithmeticError with return Err, but this function returns %s; add a local try handler or map ArithmeticError to %s", typeDisplayName(a.currentFunctionReturn), typeDisplayName(functionError))
		return
	}
	a.resolvedTries[expr] = ResolvedTry{
		Kind: ResolvedTryArithmeticPropagation, SuccessType: operator.ResultType,
		ErrorType: arithmeticError, EnclosingResultType: a.currentFunctionReturn,
	}
	a.resolveArithmeticFailureEffect(expr.Expression)
}

// inferMatchExpression maps a complete match to its resolved value type while
// treating parser-recovered typed-nil nodes as invalid editor input.
//
// Rules:
//   - rules/control-flow/flowcontrol_match.md — match expressions
//   - rules/compiler/parser_recovery.md — "Invalid node" and tooling continuation
func (a *Analyzer) inferMatchExpression(expr *ast.MatchExpression) (Type, expressionValue) {
	if expr == nil {
		return Type{Kind: InvalidType}, expressionValue{}
	}
	typ := a.analyzeMatch(expr, true)
	return typ, expressionValue{Display: expr.String()}
}

func (a *Analyzer) inferInfixExpression(expr *ast.InfixExpression) (Type, expressionValue) {
	if a.rejectNullEquality(expr) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if isComparisonOperator(expr.Operator) && containsComparisonExpression(expr.Left) {
		a.addComparisonChainError(expr.Token, "comparison chaining is not supported")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	// MD-006 § 7.5: an ungrouped `is` test shares the equality level.
	if isComparisonOperator(expr.Operator) && (ungroupedStateTest(expr.Left) || ungroupedStateTest(expr.Right)) {
		a.addComparisonChainError(expr.Token, "comparison chaining is not supported; parenthesize the is state test before comparing it")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	a.adviseRedundantStateTestComparison(expr)

	leftType, _ := a.inferExpression(expr.Left)
	if leftType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if expr.Operator == "in" || expr.Operator == "not in" {
		return a.inferMembershipExpression(expr, leftType)
	}
	if isLogicalOperator(expr.Operator) {
		return a.inferLogicalExpression(expr, leftType)
	}

	rightType, _ := a.inferExpression(expr.Right)
	if rightType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	leftType, rightType = a.shapeUnitLiteralOperand(expr, leftType, rightType)
	if expr.Operator == "x" {
		return a.inferMatrixMultiplyExpression(expr, leftType, rightType)
	}

	if isComparisonOperator(expr.Operator) {
		a.recordComparisonConstantOperand(expr.Left)
		a.recordComparisonConstantOperand(expr.Right)
		// A character literal compared with a char operand is shaped to char.
		if typ, shaped := a.shapeCharacterLiteral(expr.Right, leftType); shaped {
			rightType = typ
		}
		if typ, shaped := a.shapeCharacterLiteral(expr.Left, rightType); shaped {
			leftType = typ
		}
		var valid bool
		rightType, valid = a.contextualNumericLiteralType(expr.Right, rightType, leftType)
		if !valid {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		leftType, valid = a.contextualNumericLiteralType(expr.Left, leftType, rightType)
		if !valid {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if hasUnitSemantics(leftType) || hasUnitSemantics(rightType) {
			if !a.validateUnitComparison(expr, leftType, rightType) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
		}
	}

	if isEqualityOperator(expr.Operator) {
		if !canCompareEquality(leftType, rightType) {
			help := "Compare values of the same equality-comparable type, or use an explicit content or identity operation for views and resources."
			if owner := customFreePart(leftType); owner != "" && sameConcreteType(leftType, rightType) {
				help = owner + " has its own free, so no equality is derived from its fields. Declare a method that says when two values are equal, for example Equals, and call it."
			}
			if intent, ok := booleanLiteralComparisonIntent(expr, leftType, rightType); ok && intent.numericLiteral {
				help = fmt.Sprintf(
					"A bool cannot be compared with an integer, but this operand represents %t. Did you mean `%s`?",
					intent.literalValue,
					intent.replacement,
				)
			}
			format := "cannot compare %s and %s"
			if parameter, generic := genericOperand(leftType, rightType); generic && sameConcreteType(leftType, rightType) {
				help = unguaranteedCapabilityHelp(parameter)
				format = "generic operation requires capability not guaranteed for " + parameter + ": " + format
			}
			before := len(a.errors)
			a.addErrorAtTokenWithMetadata(
				expr.Token,
				diagnostics.OperatorNonComparable,
				help,
				format,
				typeDisplayName(leftType),
				typeDisplayName(rightType),
			)
			a.recordPitfallDiagnosticOwner(expr, "equality-type-compatibility", before)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
	}

	if isOrderedComparisonOperator(expr.Operator) {
		if !canCompareOrdered(leftType, rightType) {
			a.addErrorAtTokenWithMetadata(
				expr.Token,
				diagnostics.OperatorNonOrderable,
				"Use compatible numeric operands, or compare two char, rune, or string values.",
				"operator %s cannot order %s and %s",
				expr.Operator,
				typeDisplayName(leftType),
				typeDisplayName(rightType),
			)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
	}

	if isBitwiseOperator(expr.Operator) {
		if !isIntegerType(leftType) || !isIntegerType(rightType) {
			a.addOperatorRequirementError(expr.Token, expr.Operator, "integer operands", leftType, rightType)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if expr.Operator == "<<" || expr.Operator == ">>" {
			if !a.validateShiftExpression(expr, leftType) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			return leftType, expressionValue{Display: expr.String()}
		}
		var valid bool
		rightType, valid = a.contextualNumericLiteralType(expr.Right, rightType, leftType)
		if !valid {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		leftType, valid = a.contextualNumericLiteralType(expr.Left, leftType, rightType)
		if !valid {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !sameConcreteType(leftType, rightType) {
			a.addOperatorOperandTypeError(expr, leftType, rightType)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return leftType, expressionValue{Display: expr.String()}
	}

	if expr.Operator == "+" && (isConcatTextual(leftType) || isConcatTextual(rightType)) {
		return a.inferPlainArithmeticExpression(expr, leftType, rightType)
	}

	leftType, rightType, valid := a.shapeIntegerLiteralOperand(expr, leftType, rightType)
	if !valid {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if isIntegerType(leftType) && isIntegerType(rightType) && !a.validateIntegerDivisor(expr.Operator, expr.Right, expr.Token) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	// operators.md § 17(7): mixed widths of one plain numeric family widen
	// to the wider type; the operator is typed as if both operands had it.
	if wide, ok := a.widenedNumericOperandType(expr.Operator, leftType, rightType); ok && isArithmeticOperator(expr.Operator) {
		return a.inferScalarOperatorType(expr, wide, wide)
	}

	if isNumericType(leftType) && isNumericType(rightType) && (hasUnitSemantics(leftType) || hasUnitSemantics(rightType)) {
		return a.inferNumericUnitInfixExpression(expr, leftType, rightType)
	}

	// An untyped fractional literal beside a float operand is shaped to that
	// float type by the expression context, not read as decimal
	// (types.md "Context shaping"; package20.md § 11).
	if (leftType.Kind == FloatType && isUntypedNumericExpression(expr.Right)) || (rightType.Kind == FloatType && isUntypedNumericExpression(expr.Left)) {
		return a.inferPlainArithmeticExpression(expr, leftType, rightType)
	}

	if leftType.Kind == DecimalType || rightType.Kind == DecimalType {
		return a.inferDecimalInfixExpression(expr, leftType, rightType)
	}

	if isNumericType(leftType) && isNumericType(rightType) && (!leftType.Dimension.IsZero() || !rightType.Dimension.IsZero()) {
		return a.inferNumericUnitInfixExpression(expr, leftType, rightType)
	}

	if isArithmeticOperator(expr.Operator) {
		return a.inferPlainArithmeticExpression(expr, leftType, rightType)
	}

	return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
}

// inferCompoundAssignmentType resolves operation-local primitive widening before
// independently checking the destination identity; ordinary contextual literals,
// unit and named types, shifts and bitwise operators keep their own rules.
// Rules: rules/foundations/operators.md §§ 17(7)-(11), 84-87; MD-156 § 3(5).
func (a *Analyzer) inferCompoundAssignmentType(operator string, target Type, value Type, expr ast.Expression) (Type, bool) {
	// MD-066 § 6(1): `x /= 0m` is the same provably zero decimal divisor.
	if dereferenceType(target).Kind == DecimalType && !a.validateDecimalDivisor(operator, expr, expressionToken(expr)) {
		return Type{Kind: InvalidType}, false
	}
	if isIntegerType(dereferenceType(target)) && isIntegerType(dereferenceType(value)) && !a.validateIntegerDivisor(operator, expr, expressionToken(expr)) {
		return Type{Kind: InvalidType}, false
	}
	if operator == "+=" && (isTextConcatKind(target) || isTextConcatKind(value)) {
		if target.Kind == StringType && !target.Named && isDirectTextConcatOperand(value) {
			a.recordStringAppend(expr, false)
			return Type{Name: "string", Kind: StringType}, true
		}
		// A Result operand is never unwrapped implicitly: an outer try covers it
		// and the append as one StringError channel (MD-039 § 3).
		if target.Kind == StringType && !target.Named && isToStringResultType(value) {
			if a.tryAppendValue == expr {
				a.recordStringAppend(expr, true)
				return Type{Name: "string", Kind: StringType}, true
			}
			a.addErrorAtTokenWithMetadata(expressionToken(expr), diagnostics.OperatorInvalidConcatOperand,
				"Write `try target += value.ToString()` to handle the operand and the append together, or `target += try value.ToString()` to handle only the operand.",
				"string += cannot append an unhandled Result[string, StringError]; its failure must be handled")
			return Type{Kind: InvalidType}, false
		}
		a.addInvalidConcatOperandError(expressionToken(expr), target, value)
		return Type{Kind: InvalidType}, false
	}

	// MD-156 § 3(5): resolve the arithmetic first; its common result must
	// independently retain the destination's type identity. Untyped operands
	// still take their ordinary contextual type, as count += 1 does.
	if arithmetic, ok := compoundAssignmentOperators[operator]; ok && !isUntypedNumericExpression(expr) {
		if common, widened := a.widenedNumericOperandType(arithmetic, target, value); widened {
			if sameConcreteType(common, target) {
				return common, true
			}
			a.addErrorAtTokenWithMetadata(expressionToken(expr), diagnostics.OperatorIncompatibleOperands, compoundOperandHelp(target), "cannot %s %s to %s: compound result %s cannot be stored without an explicit conversion", assignmentVerb(operator), typeDisplayName(value), typeDisplayName(target), typeDisplayName(common))
			return Type{Kind: InvalidType}, false
		}
	}
	// operators.md § 17(9a): a plain decimal target combines with a typed
	// built-in integer as with the exact decimal at scale 0.
	if binary := compoundAssignmentOperators[operator]; (binary == "+" || binary == "-" || binary == "*" || binary == "/" || binary == "%") && target.Kind == DecimalType && !target.Named &&
		!hasUnitSemantics(target) && target.Dimension.IsZero() && plainBuiltinInteger(value) {
		return target, true
	}
	// operators.md § 37(2)-(3): a shift count is an integer of its own type and
	// the result keeps the target's type.
	if binary := compoundAssignmentOperators[operator]; (binary == "<<" || binary == ">>") && isIntegerType(target) && isIntegerType(value) &&
		!hasUnitSemantics(target) && !hasUnitSemantics(value) && target.Dimension.IsZero() && value.Dimension.IsZero() {
		return target, true
	}
	scales, plain := compoundQuantityScaling(compoundAssignmentOperators[operator], target, value)
	if plain {
		return target, true
	}
	if scales && !value.Dimension.IsZero() || !a.canInitialize(target, value, expr) {
		a.addErrorAtTokenWithMetadata(
			expressionToken(expr),
			diagnostics.OperatorIncompatibleOperands,
			compoundOperandHelp(target),
			"cannot %s %s to %s",
			assignmentVerb(operator),
			typeDisplayName(value),
			typeDisplayName(target),
		)
		return Type{Kind: InvalidType}, false
	}
	return target, true
}

// compoundQuantityScaling reports whether `quantity op= value` multiplies or
// divides a quantity, and whether value is a plain number that scales it within
// its unit: one of the same carrier, or a built-in integer beside a decimal. A
// value with a dimension gives another unit than the destination's.
// Rules: rules/foundations/operators.md — §§ 17(9a), 84(3); rules/types/units.md — § 27.
func compoundQuantityScaling(operator string, target, value Type) (scales, plain bool) {
	if operator != "*" && operator != "/" || !isNumericType(target) || !isNumericType(value) || !hasUnitSemantics(target) {
		return false, false
	}
	if hasUnitSemantics(value) || !value.Dimension.IsZero() || value.Named || len(value.Contracts) != 0 {
		return true, false
	}
	return true, sameNumericCarrier(target, value) || target.Kind == DecimalType && plainBuiltinInteger(value)
}

func (a *Analyzer) inferScalarOperatorType(expr *ast.InfixExpression, left, right Type) (Type, expressionValue) {
	if isNumericType(left) && isNumericType(right) && (hasUnitSemantics(left) || hasUnitSemantics(right)) {
		return a.inferNumericUnitInfixExpression(expr, left, right)
	}
	if left.Kind == DecimalType || right.Kind == DecimalType {
		return a.inferDecimalInfixExpression(expr, left, right)
	}
	if isNumericType(left) && isNumericType(right) && (!left.Dimension.IsZero() || !right.Dimension.IsZero()) {
		return a.inferNumericUnitInfixExpression(expr, left, right)
	}
	return a.inferPlainArithmeticExpression(expr, left, right)
}

func (a *Analyzer) inferNumericUnitInfixExpression(expr *ast.InfixExpression, leftType Type, rightType Type) (Type, expressionValue) {
	left := effectiveUnitSemantics(leftType)
	right := effectiveUnitSemantics(rightType)
	invalid := func(format string, args ...any) (Type, expressionValue) {
		a.addErrorAtToken(expr.Token, format, args...)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	carrier, carrierOK := unitArithmeticCarrier(leftType, rightType, expr.Operator)
	if !carrierOK {
		return invalid("cannot apply operator %s to numeric carriers %s and %s", expr.Operator, typeDisplayName(leftType), typeDisplayName(rightType))
	}

	// rules/types/units.md, "Logarithmic transform": logarithmic coordinates
	// never fall through to ordinary linear arithmetic.
	if left.Transform == LogarithmicUnitTransform || right.Transform == LogarithmicUnitTransform {
		return invalid("operator %s is not defined for logarithmic unit quantities", expr.Operator)
	}
	switch expr.Operator {
	case "+", "-", "%":
		if !leftType.Dimension.Equal(rightType.Dimension) || !unitKindCompatible(left, right) {
			return invalid("cannot %s %s to %s: incompatible unit dimension or Kind", infixVerb(expr.Operator), typeDisplayName(rightType), typeDisplayName(leftType))
		}
		if left.Role == UnitPointRolePoint && right.Role == UnitPointRolePoint && !unitOriginCompatible(left, right) {
			return invalid("cannot %s unit points with different origins", infixVerb(expr.Operator))
		}
		if expr.Operator == "%" && (left.Role == UnitPointRolePoint || right.Role == UnitPointRolePoint) {
			return invalid("remainder is not defined for unit points")
		}
		// rules/types/units.md, "Exact fixed conversions": the right operand
		// converts into the left operand's unit, statically or by its proven
		// value range.
		from, to := right, left
		if (left.Role == UnitPointRolePoint) != (right.Role == UnitPointRolePoint) {
			leftCoordinate, rightCoordinate := left, right
			leftCoordinate.Role, rightCoordinate.Role = UnitVectorRole, UnitVectorRole
			leftCoordinate.Origin, rightCoordinate.Origin = "", ""
			leftCoordinate.Offset, rightCoordinate.Offset = big.NewRat(0, 1), big.NewRat(0, 1)
			from, to = rightCoordinate, leftCoordinate
		}
		if !sameConcreteType(leftType, rightType) && !a.implicitUnitOperandConversion(expr.Right, from, to, carrier) {
			return invalid("cannot implicitly convert %s to %s without loss", typeDisplayName(rightType), typeDisplayName(leftType))
		}

		// rules/types/units.md, "Point algebra".
		if left.Role == UnitPointRolePoint || right.Role == UnitPointRolePoint {
			if left.Role == UnitPointRolePoint && right.Role == UnitPointRolePoint {
				if expr.Operator != "-" {
					return invalid("operator %s is not defined for two unit points", expr.Operator)
				}
				result := left
				result.Identity, result.Named, result.Source = StructuralUnitIdentity, "", "difference("+left.Source+")"
				result.Role, result.Transform, result.Offset = UnitDifferenceRole, LinearUnitTransform, big.NewRat(0, 1)
				return unitResultType(carrier, result, leftType.Dimension), expressionValue{Display: expr.String()}
			}
			if left.Role == UnitPointRolePoint {
				return leftType, expressionValue{Display: expr.String()}
			}
			if expr.Operator == "+" && right.Role == UnitPointRolePoint {
				return rightType, expressionValue{Display: expr.String()}
			}
			return invalid("cannot subtract a unit point from a difference")
		}
		return leftType, expressionValue{Display: expr.String()}
	case "*", "/":
		if left.Role == UnitPointRolePoint || right.Role == UnitPointRolePoint {
			return invalid("operator %s is not defined for unit points", expr.Operator)
		}
		result := combineQuantitySemantics(left, right, expr.Operator)
		dimension := leftType.Dimension.Mul(rightType.Dimension)
		if expr.Operator == "/" {
			dimension = leftType.Dimension.Div(rightType.Dimension)
		}
		if result.Categories[CurrencyUnit] {
			a.addWarningAtToken(expr.Token, "anonymous derived unit %s contains currency", result.Source)
		}
		// Scaling by a plain scalar preserves the named operand. Named ratios are
		// not plain scalars and therefore retain structural provenance.
		if expr.Operator == "*" && !hasUnitSemantics(leftType) {
			return rightType, expressionValue{Display: expr.String()}
		}
		if (expr.Operator == "*" || expr.Operator == "/") && !hasUnitSemantics(rightType) {
			return leftType, expressionValue{Display: expr.String()}
		}
		return unitResultType(carrier, result, dimension), expressionValue{Display: expr.String()}
	}

	return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
}

// inferMembershipExpression checks the supported collection and element equality
// without converting named types implicitly or consuming the searched array.
// `not in` has the identical operand contract and produces the complement of
// the membership result without changing evaluation or ownership behavior.
//
// Rules: rules/foundations/operators.md — "Membership expression",
// "Fixed-array membership", "Dynamic-array membership", "Slice membership".
func (a *Analyzer) inferMembershipExpression(expr *ast.InfixExpression, leftType Type) (Type, expressionValue) {
	rangeExpr, ok := expr.Right.(*ast.RangeExpression)
	if ok {
		return a.inferRangeMembershipExpression(expr, rangeExpr, leftType)
	}

	rightType, _ := a.inferExpression(expr.Right)
	if rightType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	elementType, ok := membershipElementType(rightType)
	if !ok {
		a.addErrorAtTokenWithMetadata(
			expr.Token,
			diagnostics.OperatorInvalidMembership,
			"Use a contextual range, a fixed array, a dynamic array, or a slice. For other containers, call an explicit membership API such as Contains.",
			"operator %s supports ranges, fixed arrays, dynamic arrays, and slices in Sec 0.1; got %s",
			expr.Operator,
			typeDisplayName(rightType),
		)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	if !EqualityComparable(elementType) {
		a.addErrorAtTokenWithMetadata(
			expr.Token,
			diagnostics.OperatorInvalidMembership,
			"Use a collection whose element type supports equality, or perform an explicit content or identity search.",
			"cannot test membership in %s because element type %s is not equality-comparable",
			typeDisplayName(rightType),
			typeDisplayName(elementType),
		)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	leftType = a.contextualMembershipValueType(expr.Left, leftType, elementType)
	if !canCompareEquality(leftType, elementType) {
		a.addErrorAtTokenWithMetadata(
			expr.Token,
			diagnostics.OperatorInvalidMembership,
			fmt.Sprintf("Search with a value compatible with the collection element type %s.", typeDisplayName(elementType)),
			"cannot test %s for membership in %s with element type %s",
			typeDisplayName(leftType),
			typeDisplayName(rightType),
			typeDisplayName(elementType),
		)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
}

func (a *Analyzer) inferRangeMembershipExpression(expr *ast.InfixExpression, rangeExpr *ast.RangeExpression, leftType Type) (Type, expressionValue) {
	if rangeExpr.Start != nil {
		startType, _ := a.inferExpression(rangeExpr.Start)
		if typ, shaped := a.shapeCharacterLiteral(rangeExpr.Start, leftType); shaped {
			startType = typ
		}
		if startType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !canRangeBoundType(leftType, startType, rangeExpr.Start) {
			a.addErrorAtTokenWithMetadata(expressionToken(rangeExpr.Start), diagnostics.OperatorInvalidMembership, rangeBoundHelp(leftType), "cannot test %s in range of %s", typeDisplayName(leftType), typeDisplayName(startType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		a.contextualRangeBoundType(rangeExpr.Start, startType, leftType)
	}

	if rangeExpr.End != nil {
		endType, _ := a.inferExpression(rangeExpr.End)
		if typ, shaped := a.shapeCharacterLiteral(rangeExpr.End, leftType); shaped {
			endType = typ
		}
		if endType.Kind == InvalidType {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		if !canRangeBoundType(leftType, endType, rangeExpr.End) {
			a.addErrorAtTokenWithMetadata(expressionToken(rangeExpr.End), diagnostics.OperatorInvalidMembership, rangeBoundHelp(leftType), "cannot test %s in range of %s", typeDisplayName(leftType), typeDisplayName(endType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		a.contextualRangeBoundType(rangeExpr.End, endType, leftType)
	}

	if leftType.Kind != InvalidType {
		a.resolvedRangeMemberships[expr] = ResolvedRangeMembership{
			Negated:   expr.Operator == "not in",
			ValueType: leftType,
			HasStart:  rangeExpr.Start != nil,
			HasEnd:    rangeExpr.End != nil,
			Exclusive: rangeExpr.Exclusive,
		}
	}
	return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
}

// plainBuiltinInteger reports a typed built-in integer (int, uint or a
// fixed-width one) without a unit, dimension or nominal identity.
// Rules: rules/foundations/operators.md — § 17(9a).
func plainBuiltinInteger(t Type) bool {
	return (t.Kind == IntType || t.Kind == UintType) && !t.Named && t.Unit == "" && t.Dimension.IsZero() && !hasUnitSemantics(t)
}

// plainDecimalLike is the plain decimal or decimal128 of the same width as
// the decimal type t, the type an integer operand widens to (§ 17(9a)).
// Rules: rules/foundations/operators.md — § 17(9a).
func plainDecimalLike(t Type) Type {
	if decimalCoefficientBits(dereferenceType(t)) == 128 {
		return Type{Name: "decimal128", Kind: DecimalType}
	}
	return Type{Name: "decimal", Kind: DecimalType}
}

func (a *Analyzer) inferDecimalInfixExpression(expr *ast.InfixExpression, leftType Type, rightType Type) (Type, expressionValue) {
	if !a.validateDecimalZeroDivisor(expr) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}
	if isComparisonOperator(expr.Operator) {
		if isEqualityOperator(expr.Operator) && !canCompareEquality(leftType, rightType) {
			a.addErrorAtToken(expr.Token, "cannot compare %s and %s", typeDisplayName(leftType), typeDisplayName(rightType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
	}

	// operators.md § 17(9a): a typed built-in integer without a unit is the
	// exact decimal of the other operand's width at scale 0, so the ordinary
	// decimal rules below decide the result (a named decimal stays nominal).
	if plainBuiltinInteger(rightType) && leftType.Kind == DecimalType {
		rightType = plainDecimalLike(leftType)
	} else if plainBuiltinInteger(leftType) && rightType.Kind == DecimalType {
		leftType = plainDecimalLike(rightType)
	}

	if leftType.Kind == DecimalType && (rightType.Kind == IntType || rightType.Kind == UintType) {
		switch expr.Operator {
		case "*", "/":
			if !rightType.Dimension.IsZero() {
				if expr.Operator == "*" {
					return a.typeForDimension(DecimalType, leftType.Dimension.Mul(rightType.Dimension)), expressionValue{Display: expr.String()}
				}
				return a.typeForDimension(DecimalType, leftType.Dimension.Div(rightType.Dimension)), expressionValue{Display: expr.String()}
			}
			return leftType, expressionValue{Display: expr.String()}
		}
	}

	if (leftType.Kind == IntType || leftType.Kind == UintType) && rightType.Kind == DecimalType {
		switch expr.Operator {
		case "*":
			if !leftType.Dimension.IsZero() {
				return a.typeForDimension(DecimalType, leftType.Dimension.Mul(rightType.Dimension)), expressionValue{Display: expr.String()}
			}
			return rightType, expressionValue{Display: expr.String()}
		case "/":
			if !leftType.Dimension.IsZero() {
				return a.typeForDimension(DecimalType, leftType.Dimension.Div(rightType.Dimension)), expressionValue{Display: expr.String()}
			}
			if !rightType.Dimension.IsZero() {
				return a.typeForDimension(DecimalType, Dimension{}.Div(rightType.Dimension)), expressionValue{Display: expr.String()}
			}
		}
	}

	if leftType.Kind != DecimalType || rightType.Kind != DecimalType {
		// No implicit conversion relates decimal and another numeric family
		// here; reporting it keeps an invalid operand pair from passing
		// silently (types.md "No implicit conversion").
		a.addOperatorOperandTypeError(expr, leftType, rightType)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	switch expr.Operator {
	case "==", "!=", "<", "<=", ">", ">=":
		return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
	case "+", "-":
		if sameConcreteType(leftType, rightType) {
			return leftType, expressionValue{Display: expr.String()}
		}
		if leftType.Dimension.Equal(rightType.Dimension) {
			if isNominal(leftType) || isNominal(rightType) {
				a.addErrorAtToken(
					expr.Token,
					"cannot %s %s to %s",
					infixVerb(expr.Operator),
					typeDisplayName(rightType),
					typeDisplayName(leftType),
				)
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
			}
			return a.typeForDimension(DecimalType, leftType.Dimension), expressionValue{Display: expr.String()}
		}
		a.addErrorAtToken(
			expr.Token,
			"cannot %s %s to %s",
			infixVerb(expr.Operator),
			typeDisplayName(rightType),
			typeDisplayName(leftType),
		)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	case "*":
		if leftType.Dimension.IsZero() && !rightType.Dimension.IsZero() {
			return rightType, expressionValue{Display: expr.String()}
		}
		if rightType.Dimension.IsZero() && !leftType.Dimension.IsZero() {
			return leftType, expressionValue{Display: expr.String()}
		}
		if leftType.Dimension.IsZero() && rightType.Dimension.IsZero() {
			return leftType, expressionValue{Display: expr.String()}
		}
		if leftType.Dimension.Equal(rightType.Dimension) && leftType.Dimension.HasCurrencyBase() {
			a.addErrorAtToken(
				expr.Token,
				"cannot multiply %s by %s",
				typeDisplayName(leftType),
				typeDisplayName(rightType),
			)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return a.typeForDimension(DecimalType, leftType.Dimension.Mul(rightType.Dimension)), expressionValue{Display: expr.String()}
	case "/":
		if leftType.Dimension.IsZero() && rightType.Dimension.IsZero() {
			return leftType, expressionValue{Display: expr.String()}
		}
		return a.typeForDimension(DecimalType, leftType.Dimension.Div(rightType.Dimension)), expressionValue{Display: expr.String()}
	case "%":
		// Decimal `%` is the truncation remainder (operators.md "Decimal
		// remainder"); like + and -, both operands share one dimension and
		// the result keeps the dividend's type.
		if sameConcreteType(leftType, rightType) || (leftType.Dimension.Equal(rightType.Dimension) && !isNominal(leftType) && !isNominal(rightType)) {
			return leftType, expressionValue{Display: expr.String()}
		}
	}

	a.addOperatorOperandTypeError(expr, leftType, rightType)
	return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
}

func (a *Analyzer) inferPrefixExpression(expr *ast.PrefixExpression) (Type, expressionValue) {
	a.adviseNegatedStateTest(expr)
	if expr.Operator == "<-" {
		if a.terminalReturnDepth == 0 && a.constructionOwnershipDepth == 0 {
			a.addErrorAtTokenWithMetadata(expr.Token, "", "To move into a variable or field, write `destination <- source`, or `let destination :<- source` for a new binding. To end a value, write `discard source`.", "explicit <- move requires a return, consuming argument, aggregate field, or union payload context")
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		rightType, rightValue := a.inferExpression(expr.Right)
		site := TransferSiteConstruction
		if a.terminalReturnDepth > 0 && a.constructionOwnershipDepth == 0 {
			site = TransferSiteReturn
		}
		if rightType.Kind == InvalidType || !a.validateNamedOwnershipSource(ast.OwnershipMove, expr.Right, expr.Token, false, false, site) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return rightType, rightValue
	}
	if expr.Operator == "*" {
		return a.inferDereferenceExpression(expr)
	}
	// A sign is an ordinary unary expression (units.md § 16(3)), so the
	// expected type of -250<ms> is the expected type of 250<ms> (§ 16(5)).
	if _, quantity := expr.Right.(*ast.QuantityLiteral); quantity && (expr.Operator == "-" || expr.Operator == "+") {
		if expected, has := a.expectedExpressionTypes[expr]; has {
			if _, inner := a.expectedExpressionTypes[expr.Right]; !inner {
				a.expectedExpressionTypes[expr.Right] = expected
				defer delete(a.expectedExpressionTypes, expr.Right)
			}
		}
	}
	rightType, rightValue := a.inferExpression(expr.Right)
	if rightType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
	}

	switch expr.Operator {
	case "+":
		if isNumericType(rightType) {
			return rightType, expressionValue{Display: rightValue.Display}
		}
	case "-":
		if rightType.Kind == IntType || rightType.Kind == FloatType || rightType.Kind == DecimalType {
			if isBuiltinIntegerOperatorType(rightType) {
				if value, known := a.integerConstantValue(expr.Right); known {
					representation, _, ok := a.integerRepresentation(rightType)
					if ok && representation.MinInteger != nil && value.Cmp(representation.MinInteger) == 0 {
						a.addWarningAtTokenWithMetadata(
							expr.Token,
							diagnostics.OperatorIntegerOverflow,
							"Ensure a dominating condition excludes the minimum value, or use a wider signed integer type. The operation retains checked runtime semantics.",
							"integer negation %s may overflow %s",
							expr.String(),
							typeDisplayName(rightType),
						)
					}
				}
			}
			return rightType, expressionValue{
				Display:  "-" + rightValue.Display,
				Negative: true,
			}
		}
	case "!":
		if rightType.Kind != BoolType {
			a.addOperatorRequirementError(expr.Token, "!", "bool operand", rightType)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return Type{Name: "bool", Kind: BoolType}, expressionValue{Display: expr.String()}
	case "~":
		if !isIntegerType(rightType) {
			a.addOperatorRequirementError(expr.Token, "~", "integer operand", rightType)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
		}
		return rightType, expressionValue{Display: expr.String()}
	}

	a.addSignOperandError(expr, rightType)
	return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}
}

// inferRuneArrayToStringCall recognizes the allocation-backed text
// materialization available on rune arrays and rune slice views.
func (a *Analyzer) inferRuneArrayToStringCall(expr *ast.CallExpression) (Type, expressionValue, bool) {
	member, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || member == nil || member.Property == nil || member.Property.Value != "ToString" || a.expressionNamesType(member.Object) {
		return Type{}, expressionValue{}, false
	}

	receiverType, _ := a.inferExpression(member.Object)
	if receiverType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	receiverType = dereferenceType(receiverType)
	if (receiverType.Kind != ArrayType && receiverType.Kind != SliceType) || receiverType.Element == nil || receiverType.Element.Kind != RuneType {
		return Type{}, expressionValue{}, false
	}
	if len(expr.Arguments) != 0 {
		a.addErrorAtToken(expr.Token, "rune array ToString expects 0 arguments, got %d", len(expr.Arguments))
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	return toStringResultType(), expressionValue{Display: expr.String()}, true
}
