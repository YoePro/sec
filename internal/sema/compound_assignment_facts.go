package sema

import "sec/internal/ast"

// recordResolvedCompoundAssignment publishes the underlying operator of an
// numeric compound assignment and its arithmetic panic effect. `value++` and
// `value--` arrive here as `+= 1` and `-= 1`.
//
// Rules:
//   - rules/foundations/operators.md — § 17(7)-(11), "Compound assignment", "Compound arithmetic failure", "Increment and decrement aliases"
//   - rules/types/units.md — § 27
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
	// A plain number that scales a quantity keeps its plain type.
	_, plain := compoundQuantityScaling(operator, target, value)
	if !shift && !plain && !sameConcreteType(target, value) && isUntypedNumericExpression(stmt.Value) && a.canInitializeUnrecorded(target, value, stmt.Value) {
		value = compoundOperandCarrier(target)
	}
	value = a.convertedQuantityOperand(operator, target, value, stmt.Value)
	sourceTarget, sourceValue := target, value
	common, widened := a.widenedNumericOperandType(operator, target, value)
	if widened {
		target, value = common, common
	}
	if hasContracts(sourceTarget) && !widened && a.recordConstrainedUpdate(stmt, operator, target, value) {
		return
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

// ResolvedConstrainedUpdate is the plan of `p op= value` on a constrained named
// integer or float: Operation applies the underlying operator in the carrier
// type, and Contracts checks its result against every contract of the target
// before the validated value is stored. A failed check never stores.
//
// Rules:
//   - rules/types/contracts.md — § 12(2)–(3)
//   - rules/foundations/operators.md — "Compound assignment"
type ResolvedConstrainedUpdate struct {
	Operation ResolvedOperator
	Contracts ResolvedNamedContractConversion
}

// constrainedOperation plans `target op value` for a constrained named integer
// or float whose operands read as their carrier; an empty right operand means
// the unary operator. A shift count keeps its own integer type. It reports
// false for every other carrier, which keeps its own rule.
// Rules: rules/types/contracts.md — §§ 12(3), 13.1; rules/foundations/operators.md — §§ 98, 99(5).
func (a *Analyzer) constrainedOperation(expression ast.Expression, operator string, target Type, value *Type) (ResolvedConstrainedUpdate, bool) {
	if !hasContracts(target) || !isIntegerType(target) && target.Kind != FloatType || !unitPreservingOperation(operator, target, value) {
		return ResolvedConstrainedUpdate{}, false
	}
	carrierOf := func(typ Type) Type {
		typ = floatCarrierOf(typ)
		// The number below a quantity: its unit was checked above.
		typ.Unit, typ.Dimension, typ.UnitSemantics = "", Dimension{}, UnitSemantics{}
		return typ
	}
	carrier := carrierOf(target)
	var resolved ResolvedOperator
	ok := false
	infix, _ := expression.(*ast.InfixExpression)
	switch {
	case value == nil && operator == "-" && carrier.Kind == FloatType:
		resolved, ok = ResolvedOperator{Kind: ResolvedFloatNegate, LeftType: carrier, ResultType: carrier, FailureBehavior: OperatorDoesNotFail}, true
		resolved.Float = a.resolvedFloatOperationFacts(resolved)
	case value == nil && operator == "-" && carrier.Kind == IntType:
		resolved, ok = ResolvedOperator{Kind: ResolvedIntegerNegateChecked, LeftType: carrier, ResultType: carrier, RuntimeCheck: true, FailureBehavior: OperatorArithmeticFailure}, true
	case value == nil && operator == "~" && carrier.Kind != FloatType:
		resolved, ok = ResolvedOperator{Kind: ResolvedIntegerBitNot, LeftType: carrier, ResultType: carrier, FailureBehavior: OperatorDoesNotFail}, true
	case value == nil || infix == nil:
	case carrier.Kind == FloatType:
		if resolved, ok = resolvedFloatInfixOperator(operator, carrier, carrierOf(*value), carrier); ok {
			resolved.Float = a.resolvedFloatOperationFacts(resolved)
		}
	default:
		if resolved, ok = resolvedIntegerInfixOperator(operator, carrier, carrierOf(*value), carrier); ok {
			resolved = a.proveShiftCount(resolved, infix.Left, infix.Right)
			resolved.ArithmeticProvenSafe = a.proveIntegerArithmeticSafe(infix, resolved)
		}
	}
	if !ok {
		return ResolvedConstrainedUpdate{}, false
	}
	plan := ResolvedNamedContractConversion{SourceType: carrier, CarrierType: carrier, TargetType: target, ErrorType: a.types["ContractError"]}
	a.completeScalarContractPlan(&plan, carrier, true, nil)
	plan.ContractProofs = namedContractProofs(plan, nil)
	if infix != nil {
		a.proveResultRange(infix, &plan)
	}
	return ResolvedConstrainedUpdate{Operation: resolved, Contracts: plan}, true
}

// unitPreservingOperation reports that `target op value` keeps the unit of
// target without converting an operand: sums and remainders of one unit, and
// scaling by a plain number. A target without a unit takes only plain values.
// Rules: rules/types/units.md — §§ 28, 31.
func unitPreservingOperation(operator string, target Type, value *Type) bool {
	quantity := func(typ Type) bool { return hasUnitSemantics(typ) || !typ.Dimension.IsZero() }
	if value == nil {
		return !quantity(target) || operator == "-"
	}
	if !quantity(target) {
		return !quantity(*value)
	}
	switch operator {
	case "+", "-", "%":
		return quantity(*value) && effectiveUnitSemantics(target).Identity == effectiveUnitSemantics(*value).Identity
	case "*", "/":
		return !quantity(*value)
	}
	return false
}

// proveResultRange discharges the integer Range contracts that every value of
// `left op right` satisfies, from the operands' static intervals. Only the
// operators whose interval is computed from their operands take part: any other
// expression would fall back to the range of its own type, the very fact to
// be proven.
// Rules: rules/errors/runtime_checks.md — Static proof and check elimination;
// rules/types/contracts.md — § 13.1.
func (a *Analyzer) proveResultRange(infix *ast.InfixExpression, plan *ResolvedNamedContractConversion) {
	switch infix.Operator {
	case "+", "-", "*", "/":
	default:
		return
	}
	if !isIntegerType(plan.CarrierType) {
		return
	}
	minimum, maximum, known := a.integerInterval(infix)
	if !known || minimum == nil || maximum == nil {
		return
	}
	for index := range plan.ContractProofs {
		proof := &plan.ContractProofs[index]
		if proof.Class != ContractRuntimeCheck || proof.EffectiveIndex >= len(plan.TargetType.Contracts) {
			continue
		}
		bounds, isRange := plan.TargetType.Contracts[proof.EffectiveIndex].(RangeContract)
		if !isRange || bounds.Min == nil && bounds.Max == nil {
			continue
		}
		if bounds.Min != nil && minimum.Cmp(bounds.Min) < 0 {
			continue
		}
		if bounds.Max != nil && (maximum.Cmp(bounds.Max) > 0 || bounds.Exclusive && maximum.Cmp(bounds.Max) == 0) {
			continue
		}
		proof.Class = ContractProvenTrue
	}
}

// contractsMayFail reports whether a contract of the result is still checked
// at run time.
// Rules: rules/types/contracts.md — § 13.1.
func (u ResolvedConstrainedUpdate) contractsMayFail() bool {
	for _, proof := range u.Contracts.ContractProofs {
		if proof.Class != ContractProvenTrue {
			return true
		}
	}
	return false
}

// recordConstrainedOperator publishes the plan of an operator whose result is
// a new value of a constrained named integer or float, and returns the
// operator with its source operand types.
// Rules: rules/foundations/operators.md — §§ 98(2), 99(3)–(5); rules/types/contracts.md — § 13.1.
func (a *Analyzer) recordConstrainedOperator(expr ast.Expression, operator string, left Type, right *Type, result Type) (ResolvedOperator, bool) {
	if !sameConcreteType(left, result) || !hasContracts(result) {
		return ResolvedOperator{}, false
	}
	if isUntypedNumericExpression(expr) {
		// A constant shaped by its context is checked at compile time.
		return ResolvedOperator{}, false
	}
	shift := operator == "<<" || operator == ">>"
	if right != nil && !shift && !sameConcreteType(left, *right) {
		return ResolvedOperator{}, false
	}
	operation, ok := a.constrainedOperation(expr, operator, result, right)
	if !ok {
		return ResolvedOperator{}, false
	}
	operation.Contracts.ErrorType = a.types["ConversionError"]
	if a.constrainedOperators == nil {
		a.constrainedOperators = map[ast.Expression]ResolvedConstrainedUpdate{}
	}
	a.constrainedOperators[expr] = operation
	resolved := operation.Operation
	resolved.LeftType, resolved.RightType, resolved.ResultType = left, right, result
	return resolved, true
}

// ResolvedConstrainedOperatorOf returns the plan of an operator that produces
// a new value of a constrained named integer or float; it never infers one.
// Rules: rules/foundations/operators.md — § 99(5).
func (a *Analyzer) ResolvedConstrainedOperatorOf(expr ast.Expression) (ResolvedConstrainedUpdate, bool) {
	if a == nil || expr == nil {
		return ResolvedConstrainedUpdate{}, false
	}
	operation, ok := a.constrainedOperators[expr]
	if !ok {
		return ResolvedConstrainedUpdate{}, false
	}
	return operation.clone(), true
}

// clone detaches a published plan from the analyzer's own copy.
// Rules: rules/compiler/semantic_ir.md — § 58.
func (u ResolvedConstrainedUpdate) clone() ResolvedConstrainedUpdate {
	if u.Operation.RightType != nil {
		right := *u.Operation.RightType
		u.Operation.RightType = &right
	}
	u.Contracts.Predicates = cloneContractPredicates(u.Contracts.Predicates)
	u.Contracts.ContractProofs = append([]ResolvedContractProof(nil), u.Contracts.ContractProofs...)
	return u
}

// recordConstrainedUpdate publishes the plan of a compound update of a
// constrained named integer or float.
// Rules: rules/types/contracts.md — § 12(3); rules/errors/panic.md — arithmetic panic effects.
func (a *Analyzer) recordConstrainedUpdate(stmt *ast.AssignmentStatement, operator string, target, value Type) bool {
	expression := &ast.InfixExpression{Token: stmt.Token, Left: stmt.Target, Operator: operator, Right: stmt.Value}
	update, ok := a.constrainedOperation(expression, operator, target, &value)
	if !ok {
		return false
	}
	resolved := update.Operation
	if a.constrainedUpdates == nil {
		a.constrainedUpdates = map[*ast.AssignmentStatement]ResolvedConstrainedUpdate{}
	}
	a.constrainedUpdates[stmt] = update
	operands := resolved
	right := value
	operands.LeftType, operands.RightType, operands.ResultType = target, &right, target
	a.resolvedCompoundAssignments[stmt] = operands
	a.recordArithmeticPanicEffect(resolved, stmt.Token)
	return true
}

// ResolvedConstrainedUpdateOf returns the plan of a compound update of a
// constrained named integer or float; it never infers one.
// Rules: rules/types/contracts.md — § 12(3).
func (a *Analyzer) ResolvedConstrainedUpdateOf(stmt *ast.AssignmentStatement) (ResolvedConstrainedUpdate, bool) {
	if a == nil || stmt == nil {
		return ResolvedConstrainedUpdate{}, false
	}
	update, ok := a.constrainedUpdates[stmt]
	if !ok {
		return ResolvedConstrainedUpdate{}, false
	}
	return update.clone(), true
}
