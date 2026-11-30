package sema

import "sec/internal/ast"

// recordResolvedCompoundAssignment publishes the underlying operator of an
// numeric compound assignment and its arithmetic panic effect. `value++` and
// `value--` arrive here as `+= 1` and `-= 1`.
//
// Rules:
//   - rules/foundations/operators.md — § 17(7)-(11), "Compound assignment", "Compound arithmetic failure", "Increment and decrement aliases"
//   - rules/errors/panic.md — arithmetic panic effects
func (a *Analyzer) recordResolvedCompoundAssignment(stmt *ast.AssignmentStatement, target Type, value Type) {
	if a == nil || stmt == nil {
		return
	}
	operator, ok := compoundAssignmentOperators[stmt.Operator]
	if !ok {
		return
	}
	// An untyped numeric operand takes the target's type, as in `count += 1`
	// on a uint: the literal is shaped by context, never a mixed-type
	// operation (types.md "Context shaping").
	// A shift count is the exception: it keeps its own integer type, since
	// only the left operand decides the result (operators.md § 37(2)–(3)).
	shift := operator == "<<" || operator == ">>"
	if !shift && !sameConcreteType(target, value) && isUntypedNumericExpression(stmt.Value) && a.canInitializeUnrecorded(target, value, stmt.Value) {
		value = target
	}
	sourceTarget, sourceValue := target, value
	common, widened := a.widenedNumericOperandType(operator, target, value)
	if widened {
		target, value = common, common
	}
	publish := func(resolved ResolvedOperator) {
		if widened {
			operand := common
			right := sourceValue
			resolved.OperandType = &operand
			resolved.LeftType, resolved.RightType = sourceTarget, &right
		}
		a.resolvedCompoundAssignments[stmt] = resolved
		a.recordArithmeticPanicEffect(resolved, stmt.Token)
	}
	if floating, ok := resolvedFloatInfixOperator(operator, target, value, target); ok {
		// `x op= y` on a float is exactly `x op y` (operators.md
		// "Compound assignment"); floating operators never fail.
		floating.Float = a.resolvedFloatOperationFacts(floating)
		publish(floating)
		return
	}
	// Decimal compound arithmetic has the same coefficient/scale policy as
	// its binary operator; no AST node is reanalyzed or evaluated here.
	expression := &ast.InfixExpression{Token: stmt.Token, Left: stmt.Target, Operator: operator, Right: stmt.Value}
	if decimal, ok := a.resolvedDecimalInfixOperator(expression, target, value, target); ok {
		publish(decimal)
		return
	}
	resolved, ok := resolvedIntegerInfixOperator(operator, target, value, target)
	if !ok {
		return
	}
	resolved = a.proveShiftCount(resolved, stmt.Target, stmt.Value)
	publish(resolved)
}

// ResolvedCompoundAssignmentOf returns the underlying numeric operator of a
// compound assignment statement.
//
// Rules:
//   - rules/foundations/operators.md — "Compound assignment"
func (a *Analyzer) ResolvedCompoundAssignmentOf(stmt *ast.AssignmentStatement) (ResolvedOperator, bool) {
	if a == nil || stmt == nil {
		return ResolvedOperator{}, false
	}
	resolved, ok := a.resolvedCompoundAssignments[stmt]
	if !ok {
		return ResolvedOperator{}, false
	}
	if resolved.OperandType != nil {
		operand := *resolved.OperandType
		resolved.OperandType = &operand
	}
	if resolved.Decimal != nil {
		decimal := *resolved.Decimal
		decimal.PossibleFailures = append([]string(nil), decimal.PossibleFailures...)
		if decimal.FixedScale != nil {
			scale := *decimal.FixedScale
			decimal.FixedScale = &scale
		}
		if decimal.Constant != nil {
			constant := *decimal.Constant
			constant.Coefficient = cloneConversionInteger(constant.Coefficient)
			decimal.Constant = &constant
		}
		resolved.Decimal = &decimal
	}
	right := *resolved.RightType
	resolved.RightType = &right
	return resolved, true
}
