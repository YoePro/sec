package sema

import "sec/internal/ast"

// isPlainQuantityType admits a number with a unit or a dimension and no
// contract, unnamed or named: `float64<m>` and `type Length float64<m>`.
// Rules: rules/types/units.md — §§ 16, 27; rules/compiler/semantic_ir.md — § 20(1).
func isPlainQuantityType(typ Type) bool {
	return isNumericType(typ) && len(typ.Contracts) == 0 && (typ.Unit != "" || !typ.Dimension.IsZero())
}

// quantityArithmeticOperands reports two operands of one numeric carrier of
// which at least one is a quantity. The unit algebra has already accepted them
// and typed the result, so the operation and its failures are those of the
// carrier.
// Rules: rules/types/units.md — § 27; rules/foundations/operators.md — §§ 18, 30;
// rules/compiler/semantic_ir.md — § 20(1), (4).
func quantityArithmeticOperands(operator string, left, right Type) bool {
	if !isArithmeticOperator(operator) || !isPlainQuantityType(left) && !isPlainQuantityType(right) || !sameNumericCarrier(left, right) {
		return false
	}
	for _, operand := range []Type{left, right} {
		if len(operand.Contracts) > 0 || !isPlainQuantityType(operand) && (operand.Named || operand.Declared) {
			return false
		}
	}
	return true
}

// quantityComparisonOperands reports two quantities of one numeric carrier in
// the same unit coordinates, whether either is named or constrained: a
// comparison reads two valid values, so the carrier order is the order of the
// quantities. A unit with a negative Scale reverses that order and stays out.
// Rules: rules/types/units.md — §§ 21.1(2), 27.4(1); rules/types/contracts.md — § 13.1;
// rules/compiler/semantic_ir.md — § 20(1).
func quantityComparisonOperands(operator string, left, right Type) bool {
	return isComparisonOperator(operator) && isNumericType(left) && isNumericType(right) &&
		hasUnitSemantics(left) && hasUnitSemantics(right) && sameNumericCarrier(left, right) &&
		(sameConcreteType(left, right) || sameUnitCoordinates(left, right)) && quantityScaleOrdered(left)
}

// convertedQuantityOperand is the type the right operand has when the operation
// runs: `+`, `-` and `%` convert it to the unit of the left operand when a
// proven conversion plan was recorded for it.
// Rules: rules/types/units.md — "Exact fixed conversions"; rules/foundations/operators.md — § 30(3).
func (a *Analyzer) convertedQuantityOperand(operator string, left, right Type, expr ast.Expression) Type {
	if _, planned := a.unitConversionPlans[expr]; planned && (operator == "+" || operator == "-" || operator == "%") && quantityArithmeticOperands(operator, left, right) {
		return left
	}
	return right
}

// plainCarrierType is the built-in number below a quantity: `float64` for
// `type Length float64<m>`.
// Rules: rules/types/units.md — § 27; rules/compiler/semantic_ir.md — § 20(1).
func plainCarrierType(quantity Type) Type {
	carrier := UnnamedQuantity(floatCarrierOf(quantity))
	carrier.Unit, carrier.Dimension, carrier.UnitSemantics = "", Dimension{}, UnitSemantics{}
	return carrier
}

// assignedOperandType is the type that shapes the literal value of an
// assignment to target. `=` stores the literal, so it takes the target's type.
// A compound operator only computes with it: `length *= 2.0` scales by a plain
// number, and the operand of a constrained target is a number of its carrier,
// since the contracts apply to the result.
// Rules: rules/types/types.md — "Context shaping"; rules/types/units.md — § 27;
// rules/foundations/operators.md — §§ 84(3), 86(1); rules/types/contracts.md — § 12(3).
func assignedOperandType(stmt *ast.AssignmentStatement, target Type) Type {
	operator, compound := compoundAssignmentOperators[stmt.Operator]
	untyped := isUntypedNumericExpression(stmt.Value)
	if !compound || !isNumericType(target) || !untyped && !isQuantityLiteralExpression(stmt.Value) || operator == "<<" || operator == ">>" {
		return target
	}
	if untyped && (operator == "*" || operator == "/") && hasUnitSemantics(target) {
		return plainCarrierType(target)
	}
	return compoundOperandCarrier(target)
}

// compoundOperandCarrier is the type of a literal beside a constrained integer
// or float in a compound assignment: the target without its contracts. Any
// other target is its own operand type.
// Rules: rules/types/contracts.md — § 12(3); rules/foundations/operators.md — § 86(1).
func compoundOperandCarrier(target Type) Type {
	switch {
	case !hasContracts(target) || !isIntegerType(target) && target.Kind != FloatType:
		return target
	case hasUnitSemantics(target):
		return UnnamedQuantity(target)
	}
	return floatCarrierOf(target)
}

// staticQuantityConstant evaluates the quantity forms of a static initializer.
// The constant of a quantity is the number in its own unit, so a literal is its
// number; an expression with a unit conversion of its own is not that number
// and stays outside the scalar evaluator.
// Rules: rules/types/units.md — §§ 16, 28; rules/compiler/compile_time_evaluation.md — §§ 2(3), 47;
// rules/declarations/static.md — §§ 15-16.
func (a *Analyzer) staticQuantityConstant(expr ast.Expression, visiting map[string]bool, identifier compileTimeIdentifierResolver, expression compileTimeExpressionResolver) (DefaultConstant, compileTimeOutcome, bool) {
	if _, converted := a.unitConversionPlans[expr]; converted {
		return DefaultConstant{}, compileTimeNotConstant, true
	}
	if _, converted := a.ExplicitUnitConversionOf(expr); converted {
		return DefaultConstant{}, compileTimeNotConstant, true
	}
	literal, ok := expr.(*ast.QuantityLiteral)
	if !ok {
		return DefaultConstant{}, compileTimeNotConstant, false
	}
	typ, known := a.ResolvedTypeOf(expr)
	if !known || !isNumericType(typ) {
		return DefaultConstant{}, compileTimeNotConstant, true
	}
	value, outcome := a.semanticCompileTimeConstantResolving(literal.Value, visiting, plainCarrierType(typ), identifier, expression)
	return value, outcome, true
}
