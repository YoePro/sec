package sema

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// addOperatorOperandTypeError gives an already-rejected binary operand pair a
// stable mandatory diagnostic, retaining the operator's exact span and existing
// message. Guidance requires an explicit compatible type rather than promising
// an implicit signed/unsigned conversion or an infallible cast.
// Rules: rules/tooling/diagnostics.md — §§5–9,12,15;
// rules/foundations/operators.md — §§16–17;
// rules/types/types.md — No implicit conversion.
func (a *Analyzer) addOperatorOperandTypeError(expr *ast.InfixExpression, left, right Type) {
	a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.OperatorIncompatibleOperands,
		"Use operands with compatible types. If a conversion is intended, choose the common type explicitly and handle any conversion failure; signed and unsigned integers are not implicitly interchangeable.",
		"cannot apply operator %s to %s and %s", expr.Operator, typeDisplayName(left), typeDisplayName(right))
}

// addOperatorRequirementError reports an operator whose operands belong to the
// wrong family and names the types that were found.
// Rules: rules/foundations/operators.md — §§ 15, 16, 33, 75, 108; rules/declarations/generics.md — § 35.
func (a *Analyzer) addOperatorRequirementError(token lexer.Token, operator, requirement string, operands ...Type) {
	found := typeDisplayName(operands[0])
	if len(operands) == 2 {
		found += " and " + typeDisplayName(operands[1])
	}
	help := "Got " + found + ". Convert explicitly to a type the operator accepts, or use a method of the type."
	if requirement == "bool operand" || requirement == "bool operands" {
		help = "Got " + found + ". Sec has no truthiness: write the comparison that gives a bool."
	}
	if parameter, generic := genericOperand(operands...); generic {
		a.addErrorAtTokenWithMetadata(token, diagnostics.OperatorIncompatibleOperands, unguaranteedCapabilityHelp(parameter),
			"generic operation requires capability not guaranteed for %s: operator %s requires %s", parameter, operator, requirement)
		return
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.OperatorIncompatibleOperands, help, "operator %s requires %s", operator, requirement)
}

// addSignOperandError reports a unary `+` or `-` whose operand has no sign
// operation: an unsigned value cannot be negated and other families have none.
// Rules: rules/foundations/operators.md — §§ 15.1(1), 15.2(1)–(2).
func (a *Analyzer) addSignOperandError(expr *ast.PrefixExpression, operand Type) {
	if expr.Operator != "+" && expr.Operator != "-" {
		return
	}
	if expr.Operator == "-" && isIntegerType(operand) {
		a.addErrorAtTokenWithMetadata(expr.Token, diagnostics.OperatorIncompatibleOperands,
			"An unsigned type has no negative values. Convert to a signed type first, or subtract from a value.",
			"operator - cannot negate %s", typeDisplayName(operand))
		return
	}
	a.addOperatorRequirementError(expr.Token, expr.Operator, "numeric operand", operand)
}

// addComparisonChainError reports a comparison whose operand is a comparison.
// Rules: rules/foundations/operators.md — §§ 10.3, 109.5.
func (a *Analyzer) addComparisonChainError(token lexer.Token, format string, args ...any) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.ParserChainedComparison,
		"Write each comparison and join them, as in `a < b && b < c`.", format, args...)
}

// validateIntegerDivisor rejects an integer division or remainder whose divisor
// is known to be zero, whatever the dividend and the target word size are.
// Rules: rules/foundations/operators.md — §§ 22(3), 23(6), 87.
func (a *Analyzer) validateIntegerDivisor(operator string, divisor ast.Expression, token lexer.Token) bool {
	id, operation := diagnostics.OperatorDivisionByZero, "division"
	switch strings.TrimSuffix(operator, "=") {
	case "/":
	case "%":
		id, operation = diagnostics.OperatorRemainderByZero, "remainder"
	default:
		return true
	}
	value, known := a.integerConstantValue(divisor)
	if !known || value.Sign() != 0 {
		return true
	}
	a.addErrorAtTokenWithMetadata(token, id, "Use a non-zero divisor or guard the operation before evaluating it.", "constant integer %s by zero", operation)
	return false
}

// compoundOperandHelp explains what a compound assignment may store.
// Rules: rules/foundations/operators.md — §§ 17(7)–(11), 84–87.
func compoundOperandHelp(target Type) string {
	return "The result of the operation must have the type of the destination, " + typeDisplayName(target) + ". Convert the value explicitly first."
}

// rangeBoundHelp explains the bound types of a range membership test.
// Rules: rules/foundations/operators.md — §§ 65, 74.
func rangeBoundHelp(value Type) string {
	return "Both bounds must have the type of the tested value, " + typeDisplayName(value) + ", and that type must be ordered."
}

// checkCompoundOperandFamily applies the operand family of the underlying
// operator to a compound assignment, so `flag += flag` or `e += e` is rejected
// like `flag + flag` although both sides have one type.
// Rules: rules/foundations/operators.md — §§ 84(3), 87(1), 100(3).
func (a *Analyzer) checkCompoundOperandFamily(operator string, target, value Type, expr ast.Expression) bool {
	binary, ok := compoundAssignmentOperators[operator]
	target, value = dereferenceType(target), dereferenceType(value)
	switch {
	case !ok || target.Kind == InvalidType || value.Kind == InvalidType || operator == "+=" && (isTextConcatKind(target) || isTextConcatKind(value)):
		return true
	case isBitwiseOperator(binary) && !isIntegerType(target):
		a.addOperatorRequirementError(expressionToken(expr), operator, "integer operands", target, value)
		return false
	case isArithmeticOperator(binary) && !isNumericType(target):
		a.addOperatorRequirementError(expressionToken(expr), operator, "numeric operands", target, value)
		return false
	}
	return true
}
