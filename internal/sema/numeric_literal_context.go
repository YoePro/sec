package sema

import "sec/internal/ast"

// contextualNumericLiteralType publishes a numeric literal's expected type,
// including signed operands, without inserting a typed runtime conversion.
// Rules: rules/types/types.md — "Context shaping";
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§11–19.
func (a *Analyzer) contextualNumericLiteralType(expr ast.Expression, actual Type, target Type) (Type, bool) {
	if !isUntypedNumericExpression(expr) || !isNumericType(target) || !a.canInitialize(target, actual, expr) {
		return actual, true
	}
	if isIntegerType(target) {
		value, known := a.integerConstantValue(expr)
		if known && a.checkIntegerValueRange(target, value, expressionToken(expr)) {
			return Type{Kind: InvalidType}, false
		}
	}
	a.expressionTypes[expr] = target
	// A signed literal shapes its operand with it (`-1.5` beside a float64 is
	// the float64 literal 1.5 negated, package20.md § 17).
	if prefix, ok := expr.(*ast.PrefixExpression); ok && (prefix.Operator == "-" || prefix.Operator == "+") && target.Kind == FloatType {
		if operand, recorded := a.expressionTypes[prefix.Right]; recorded {
			a.contextualNumericLiteralType(prefix.Right, operand, target)
		}
		// A g literal may already have published a platform-float sign
		// operator. Refresh it after shaping both operand and result, so
		// downstream consumers cannot retain the earlier platform width.
		// A contract-bearing float target has no operator plan of its own
		// (its literal is checked against the contracts at compile time),
		// so the stale default-typed fact is dropped rather than kept.
		delete(a.resolvedOperators, expr)
		a.recordResolvedOperator(expr, target)
	}
	return target, true
}

// numericLiteralSource peels signs without losing an explicit family suffix.
// Rules: rules/types/types.md — "Numeric literal suffixes";
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§11–17.
func numericLiteralSource(expression ast.Expression) string {
	if prefix, ok := expression.(*ast.PrefixExpression); ok {
		return numericLiteralSource(prefix.Right)
	}
	return expression.TokenLiteral()
}

// literalShapesToContext reports the contexts that record an untyped
// numeric literal with the context type instead of its default: a float
// type (types.md "Context shaping"; package20.md § 11) and decimal128,
// which context may select for a decimal literal (types.md § 12(10)).
func literalShapesToContext(target Type) bool {
	return target.Kind == FloatType || target.Kind == DecimalType && decimalCoefficientBits(target) == 128
}

// shapeIntegerLiteralOperand gives an untyped integer literal beside a plain
// typed integer operand of an arithmetic operator that operand's type, before
// mixed widths are widened: `v + 1` with v of int32 is int32, never the wider
// type of int32 and int. Named, constrained and unit-bearing operands and two
// literals keep their own rules. It reports false after diagnosing a literal
// the operand type cannot represent.
// Rules: rules/foundations/operators.md — §§ 17(2)–(4), 17(7), 17(11), 97.
func (a *Analyzer) shapeIntegerLiteralOperand(expr *ast.InfixExpression, left, right Type) (Type, Type, bool) {
	leftLiteral, rightLiteral := isUntypedNumericExpression(expr.Left), isUntypedNumericExpression(expr.Right)
	if !isArithmeticOperator(expr.Operator) || leftLiteral == rightLiteral || !isIntegerType(left) || !isIntegerType(right) {
		return left, right, true
	}
	operand := left
	if leftLiteral {
		operand = right
	}
	if operand.Named || operand.Declared || len(operand.Contracts) > 0 || hasUnitSemantics(operand) || !operand.Dimension.IsZero() {
		return left, right, true
	}
	var valid bool
	if leftLiteral {
		left, valid = a.contextualNumericLiteralType(expr.Left, left, right)
	} else {
		right, valid = a.contextualNumericLiteralType(expr.Right, right, left)
	}
	return left, right, valid
}
