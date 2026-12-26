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

// shapeUnitLiteralOperand gives a literal beside a typed quantity that
// quantity's numeric carrier, in arithmetic and comparison: `length + 1.5<m>`
// and `length * 2.0` compute in float64 when length is a float64<m>. A
// quantity literal must use the other operand's unit coordinates and a plain
// literal scales by * or /. Only the carrier is chosen: the literal takes no
// nominal type or contract, and one that the carrier cannot represent exactly
// keeps its default type and the ordinary rules. An integer carrier never
// changes a quotient the default decimal carrier defines.
// Rules: rules/types/units.md — §§ 8, 16(5);
// rules/foundations/operators.md — §§ 17(2)-(4), 97.
func (a *Analyzer) shapeUnitLiteralOperand(expr *ast.InfixExpression, left, right Type) (Type, Type) {
	if !isArithmeticOperator(expr.Operator) && !isComparisonOperator(expr.Operator) {
		return left, right
	}
	literal := func(operand ast.Expression) bool {
		return isQuantityLiteralExpression(operand) || isUntypedNumericExpression(operand)
	}
	switch leftLiteral, rightLiteral := literal(expr.Left), literal(expr.Right); {
	case leftLiteral == rightLiteral:
	case rightLiteral:
		right = a.shapeLiteralToQuantityCarrier(expr.Operator, expr.Right, right, left)
	default:
		left = a.shapeLiteralToQuantityCarrier(expr.Operator, expr.Left, left, right)
	}
	return left, right
}

// shapeLiteralToQuantityCarrier is shapeUnitLiteralOperand for one literal
// beside an operand of type quantity.
// Rules: rules/types/units.md — § 16(5); rules/foundations/operators.md — § 97.
func (a *Analyzer) shapeLiteralToQuantityCarrier(operator string, literal ast.Expression, actual, quantity Type) Type {
	scaling := operator == "*" || operator == "/"
	if !isNumericType(quantity) || !hasUnitSemantics(quantity) || quantity.Kind == DecimalType && decimalCoefficientBits(quantity) != 128 {
		return actual
	}
	carrier := quantity
	carrier.Name, carrier.Named, carrier.Declared, carrier.Underlying, carrier.Contracts = numericCarrierName(quantity), false, false, "", nil
	if isQuantityLiteralExpression(literal) {
		if !sameUnitCoordinates(quantity, actual) || scaling && isIntegerType(quantity) {
			return actual
		}
		target := unitResultType(carrier, effectiveUnitSemantics(quantity), quantity.Dimension)
		number := literal
		for prefix, signed := number.(*ast.PrefixExpression); signed; prefix, signed = number.(*ast.PrefixExpression) {
			number = prefix.Right
		}
		value := number.(*ast.QuantityLiteral).Value
		if numberType, _ := a.inferExpression(value); !canInitialize(target, numberType, value) {
			return actual
		}
		a.expectedExpressionTypes[literal] = target
		defer delete(a.expectedExpressionTypes, literal)
		shaped, _ := a.inferExpression(literal)
		return shaped
	}
	if !scaling {
		return actual
	}
	plain := Type{Name: carrier.Name, Kind: quantity.Kind, FloatBits: quantity.FloatBits}
	if builtin, known := a.types[carrier.Name]; known {
		plain = builtin
		plain.FloatBits = quantity.FloatBits
	}
	if shaped, valid := a.contextualNumericLiteralType(literal, actual, plain); valid {
		return shaped
	}
	return Type{Kind: InvalidType}
}
