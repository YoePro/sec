package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// analyzePanicStatement records canonical explicit-panic metadata and, on a
// reachable live path, the matching non-returning panic effect. The parser has
// already restricted the optional message to one static string literal.
//
// Rules:
//   - rules/errors/panic.md — § 13 "Panic information and reason IDs"
//   - rules/errors/panic.md — § 17 "Explicit panic"
//   - rules/errors/panic.md — § 21 "@noPanic"
func (a *Analyzer) analyzePanicStatement(stmt *ast.PanicStatement) {
	if stmt == nil {
		return
	}
	message := ""
	hasMessage := stmt.Message != nil
	if hasMessage {
		message = stmt.Message.Value
	}
	a.resolvedExplicitPanics[stmt] = ResolvedExplicitPanic{
		Reason:     PanicReasonExplicitPanic,
		ReasonID:   diagnostics.PanicReasonExplicitPanic,
		Message:    message,
		HasMessage: hasMessage,
		File:       stmt.Token.File,
		Line:       stmt.Token.Line,
		Column:     stmt.Token.Column,
		Function:   a.currentFunctionName,
	}
	if a.summaryPass || !a.callGraphPathReachable {
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{
		Kind:           EffectMayPanicExplicit,
		Source:         stmt.Token,
		PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonExplicitPanic},
		Message:        message,
		HasMessage:     hasMessage,
	})
}

// recordResolvedOperatorEffect publishes the exact set of canonical panic
// reasons possible for a checked integer operation. It consumes resolved
// operator meaning and types rather than rediscovering semantics from syntax.
//
// Rules:
//   - rules/errors/panic.md — §13(1)–(2) "Panic information and reason IDs"
//   - rules/errors/panic.md — §25 "Effect analysis"
//   - rules/errors/runtime_checks.md — "Arithmetic checks", "Division and remainder", "Shift checks"
func (a *Analyzer) recordResolvedOperatorEffect(expr ast.Expression) {
	if a.summaryPass || !a.callGraphPathReachable || expr == nil {
		return
	}
	resolved, ok := a.resolvedOperators[expr]
	if !ok {
		a.recordUnresolvedArithmeticEffect(expr)
		return
	}
	if plan, constrained := a.constrainedOperators[expr]; constrained && plan.contractsMayFail() {
		// operators.md § 99(5): the new value is validated; without try a
		// violation is the ContractFailure panic.
		source := expressionToken(expr)
		a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicContract, Source: source, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonContractFailure}})
		a.noteUncheckedContract(source, "operator result", resolved.ResultType)
	}
	a.recordArithmeticPanicEffect(resolved, expressionToken(expr))
}

// recordUnresolvedArithmeticEffect keeps an accepted checked operator without a
// resolved plan from counting as safe: absence of a fact is no proof.
// A constant result was evaluated and checked at compile time.
// Rules: rules/errors/panic.md — § 25; rules/foundations/operators.md — § 94(2).
func (a *Analyzer) recordUnresolvedArithmeticEffect(expr ast.Expression) {
	var operator string
	var operand ast.Expression
	switch expr := expr.(type) {
	case *ast.PrefixExpression:
		operator, operand = expr.Operator, expr.Right
	case *ast.InfixExpression:
		operator, operand = expr.Operator, expr.Left
	}
	if operand == nil || operator == "+" && unaryOperand(expr) || !isArithmeticOperator(operator) && operator != "<<" && operator != ">>" {
		return
	}
	left, known := a.ResolvedTypeOf(operand)
	if !known || !isIntegerType(left) && left.Kind != DecimalType {
		return
	}
	if result, typed := a.ResolvedTypeOf(expr); !typed || result.Kind == InvalidType {
		return
	}
	if _, constant := a.integerConstantValue(expr); constant || isUntypedNumericExpression(expr) {
		return
	}
	reasons := []diagnostics.PanicReasonID{diagnostics.PanicReasonArithmeticOverflow}
	if operator == "/" || operator == "%" {
		reasons = append([]diagnostics.PanicReasonID{diagnostics.PanicReasonDivisionByZero}, reasons...)
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicArithmetic, Source: expressionToken(expr), PanicReasonIDs: reasons})
}

// Rules: rules/foundations/operators.md — § 10.2.
func unaryOperand(expr ast.Expression) bool {
	_, unary := expr.(*ast.PrefixExpression)
	return unary
}

// recordArithmeticPanicEffect records the may-panic effect of one checked
// integer operation, whether written as an expression or a compound
// assignment.
func (a *Analyzer) recordArithmeticPanicEffect(resolved ResolvedOperator, source lexer.Token) {
	if a.summaryPass || !a.callGraphPathReachable || !resolved.RuntimeCheck || resolved.FailureBehavior != OperatorArithmeticFailure {
		return
	}
	if resolved.Decimal != nil && resolved.Decimal.FixedScale != nil && resolved.Decimal.ContractChecked {
		// MD-049 § 15(4): without try a contract violation of the exact
		// fixed-scale result is the ContractFailure panic.
		a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicContract, Source: source, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonContractFailure}})
	}
	reasons := arithmeticPanicReasonIDs(resolved)
	if len(reasons) == 0 {
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{
		Kind:           EffectMayPanicArithmetic,
		Source:         source,
		PanicReasonIDs: reasons,
	})
}

// arithmeticPanicReasonIDs maps one compiler-resolved integer or decimal operation to
// every panic category it can produce. Ordering follows the operation's stable
// runtime-check precedence, with invalid divisor/count checks before overflow.
func arithmeticPanicReasonIDs(resolved ResolvedOperator) []diagnostics.PanicReasonID {
	switch resolved.Kind {
	case ResolvedIntegerNegateChecked, ResolvedIntegerAddChecked,
		ResolvedIntegerSubtractChecked, ResolvedIntegerMultiplyChecked:
		return []diagnostics.PanicReasonID{diagnostics.PanicReasonArithmeticOverflow}
	case ResolvedIntegerDivideChecked, ResolvedIntegerRemainderChecked:
		reasons := []diagnostics.PanicReasonID{diagnostics.PanicReasonDivisionByZero}
		if resolved.LeftType.Kind == IntType {
			reasons = append(reasons, diagnostics.PanicReasonArithmeticOverflow)
		}
		return reasons
	case ResolvedIntegerShiftLeftSignedChecked:
		return []diagnostics.PanicReasonID{
			diagnostics.PanicReasonInvalidShift,
			diagnostics.PanicReasonArithmeticOverflow,
		}
	case ResolvedDecimalNegateChecked, ResolvedDecimalAddChecked,
		ResolvedDecimalSubtractChecked, ResolvedDecimalMultiplyChecked:
		// Decimal overflow, PrecisionExhausted and ScaleOverflow share the
		// overflow failure category of the checked operation (runtime_checks.md
		// § 4.1(1)); a rounded inexact quotient is a success, not a failure.
		return []diagnostics.PanicReasonID{diagnostics.PanicReasonArithmeticOverflow}
	case ResolvedDecimalDivideChecked, ResolvedDecimalRemainderChecked:
		return []diagnostics.PanicReasonID{diagnostics.PanicReasonDivisionByZero, diagnostics.PanicReasonArithmeticOverflow}
	case ResolvedIntegerShiftLeftUnsignedChecked,
		ResolvedIntegerShiftRightUnsignedChecked,
		ResolvedIntegerShiftRightSignedChecked:
		return []diagnostics.PanicReasonID{diagnostics.PanicReasonInvalidShift}
	default:
		return nil
	}
}

// resolveArithmeticFailureEffect removes the ordinary panic edge after try has
// converted that exact operation's failure into typed ArithmeticError flow.
//
// Rules:
//   - rules/errors/runtime_checks.md — "Arithmetic checks"
//   - rules/errors/errorhandling.md — checked arithmetic with try
func (a *Analyzer) resolveArithmeticFailureEffect(expr ast.Expression) {
	if a.summaryPass || expr == nil {
		return
	}
	a.callGraph.removeEffect(a.currentCallable, EffectMayPanicArithmetic, expressionToken(expr))
}

// recordSequenceIndexEffect publishes the ordinary bounds check of a
// dynamic-array or slice index, whose length is run-time state, as a
// may-panic effect. A try that converts the check removes it again.
//
// Rules:
//   - rules/errors/runtime_checks.md — "Index checks"
//   - rules/errors/panic.md — BoundsFailure, § 21 "@noPanic"
func (a *Analyzer) recordSequenceIndexEffect(expr *ast.IndexExpression) {
	if a.summaryPass || expr == nil {
		return
	}
	source := expressionToken(expr)
	a.callGraph.removeEffect(a.currentCallable, EffectMayPanicBounds, source)
	if !a.callGraphPathReachable {
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicBounds, Source: source, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonBoundsFailure}})
}

// recordContractConversionEffect publishes an ordinary run-time conversion
// into a constrained named type as a may-panic contract effect.
//
// Rules:
//   - rules/types/contracts.md — "Runtime conversion into a constrained named type is fallible"
//   - rules/errors/panic.md — ContractFailure, § 21 "@noPanic"
func (a *Analyzer) recordContractConversionEffect(call *ast.CallExpression) {
	if a.summaryPass || call == nil {
		return
	}
	a.callGraph.removeEffect(a.currentCallable, EffectMayPanicContract, call.Token)
	if !a.callGraphPathReachable {
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicContract, Source: call.Token, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonContractFailure}})
	a.noteUncheckedContract(call.Token, "this conversion", a.expressionTypes[call])
}

// resolveContractFailureEffect removes the contract panic of a conversion
// whose failure a try or fallible assignment converts into ContractError.
func (a *Analyzer) resolveContractFailureEffect(call *ast.CallExpression) {
	if a.summaryPass || call == nil {
		return
	}
	// Both expression try and fallible assignment protect the declared
	// contract check; an inner-only try around its argument does not (MD-093).
	a.protectedCheckedConversions[call] = true
	a.callGraph.removeEffect(a.currentCallable, EffectMayPanicContract, call.Token)
}

// recordForeignAbortEffect treats a call to an extern function as possibly
// aborting unless its declaration carries a trusted @noPanic foreign
// contract; unknown foreign behavior is never positive noPanic proof.
//
// Rules:
//   - rules/errors/panic.md — § 19(2)–(3) "Foreign code and unsafe boundaries", ForeignAbort
//   - rules/platform/ffi.md — §42 "Foreign effects"
func (a *Analyzer) recordForeignAbortEffect(callee Function, source lexer.Token) {
	if !callee.Extern || callee.TrustedNoPanic || a.summaryPass || !a.callGraphPathReachable {
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicForeign, Source: source, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonForeignAbort}})
}

// recordForeignAllocationEffect treats a call to an extern function as having
// unknown allocation behavior unless its declaration carries a trusted
// @noAlloc foreign contract.
//
// Rules:
//   - rules/foundations/attributes.md — "Sec code versus foreign declarations", "@noAlloc verification"
//   - rules/memory/allocation.md — § 19 "FFI and foreign allocation", § 24(6)
func (a *Analyzer) recordForeignAllocationEffect(callee Function, source lexer.Token) {
	if !callee.Extern || callee.TrustedNoAlloc || a.summaryPass || !a.callGraphPathReachable {
		return
	}
	a.callGraph.addArenaEffect(a.currentCallable, ArenaEffectSite{Kind: ArenaEffectForeign, Source: source, UnknownAllocation: true})
}

// analyzeAssertStatement enforces exact bool typing and records a panic effect
// unless canonical condition proof establishes truth on every path. Condition
// evaluation retains its independently inferred effects.
//
// Rules:
//   - rules/errors/panic.md — § 15.2 "Condition typing"
//   - rules/errors/panic.md — §§ 15.3, 15.5, 15.8 "Meaning", "Assertions are always active", "Assertions in @noPanic"
func (a *Analyzer) analyzeAssertStatement(stmt *ast.AssertStatement) {
	if stmt == nil || stmt.Condition == nil {
		return
	}
	conditionType, _ := a.inferExpression(stmt.Condition)
	if conditionType.Kind != InvalidType && conditionType.Kind != BoolType {
		a.addErrorAtTokenWithMetadata(expressionToken(stmt.Condition), diagnostics.AssertConditionNotBool,
			assertConditionHelp(stmt.Condition, conditionType),
			"assert condition must be bool, got %s", typeDisplayName(conditionType))
		return
	}
	if conditionType.Kind == BoolType {
		// rules/errors/panic.md §15.8: proof is decided before this assertion
		// adds its own condition fact, so it never proves itself.
		proven := isBoolLiteral(stmt.Condition, true) || a.proveCondition(stmt.Condition)
		refinement := a.recordConditionFact(stmt.Condition, ConditionFactAssertionSuccess, stmt.Token)
		a.refineConditionAvailability(stmt.Condition, true)
		message := ""
		hasMessage := stmt.Message != nil
		if hasMessage {
			message = stmt.Message.Value
		}
		a.resolvedAssertions[stmt] = ResolvedAssertion{
			Reason:      PanicReasonAssertionFailed,
			ReasonID:    diagnostics.PanicReasonAssertionFailure,
			Condition:   stmt.Condition,
			Message:     message,
			HasMessage:  hasMessage,
			File:        stmt.Token.File,
			Line:        stmt.Token.Line,
			Column:      stmt.Token.Column,
			Function:    a.currentFunctionName,
			Proven:      proven,
			AlwaysFails: isBoolLiteral(stmt.Condition, false),
			Refinement:  refinement,
		}
		if !proven && !a.summaryPass && a.callGraphPathReachable {
			a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicAssertion, Source: stmt.Token, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonAssertionFailure}, Message: message, HasMessage: hasMessage})
		}
	}
}
