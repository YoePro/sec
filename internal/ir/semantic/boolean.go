package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// buildBooleanOperator lowers the bool-valued operators that Sema resolves
// outside the integer operator facts: `&&` and `||` through their
// short-circuit flow, `!` on bool, and range membership. It reports whether
// the expression was one of them.
func (fb *functionBuilder) buildBooleanOperator(expr ast.Expression) (builtValue, bool, error) {
	switch expression := expr.(type) {
	case *ast.InfixExpression:
		if flow, ok := fb.owner.analyzer.ResolvedLogicalFlowOf(expression); ok {
			value, err := fb.buildLogical(expression, flow)
			return value, true, err
		}
		if plan, ok := fb.owner.analyzer.ResolvedRangeMembershipOf(expression); ok {
			value, err := fb.buildRangeMembership(expression, plan)
			return value, true, err
		}
		if resolved, ok := fb.owner.analyzer.ResolvedOperatorOf(expression); ok && fb.owner.maxPackage >= 14 &&
			(resolved.Kind == sema.ResolvedMembershipCompare || resolved.Kind == sema.ResolvedNegatedMembershipCompare) {
			if resolved.RightType != nil {
				if _, dynamic := sema.ResolveDynamicArrayPlan(*resolved.RightType); dynamic {
					if !fb.owner.lowersDynamicArrays() {
						return builtValue{}, true, fb.unsupported("membership over an owning dynamic array before P18", expression.Token)
					}
					value, handled, err := fb.buildSequenceMembership(expression, resolved)
					if !handled {
						return builtValue{}, true, fb.unsupported("dynamic-array membership element equality", expression.Token)
					}
					return value, true, err
				}
			}
			if fb.owner.maxPackage >= sliceLoweringPackage && resolved.RightType != nil && sourceSliceType(*resolved.RightType) {
				return fb.buildSequenceMembership(expression, resolved)
			}
			if value, handled, err := fb.buildFixedArrayMembership(expression, resolved); handled {
				return value, true, err
			}
		}
	case *ast.PrefixExpression:
		if resolved, ok := fb.owner.analyzer.ResolvedOperatorOf(expression); ok && resolved.Kind == sema.ResolvedBoolNot {
			boolType, err := fb.boolType()
			if err != nil {
				return builtValue{}, true, err
			}
			operand, err := fb.buildCondition(expression.Right)
			if err != nil {
				return builtValue{}, true, err
			}
			return fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{operand.id}, Operator: "!", Location: location(expression.Token)}, boolType), true, nil
		}
	}
	return builtValue{}, false, nil
}

// buildCondition builds a truth value: a bool, or a value of a named type over
// bool, which is read as its bool. The operators and statements that take one
// see an ordinary bool.
// Rules: rules/control-flow/flowcontrol_if.md — § 4; rules/foundations/operators.md — § 37.
func (fb *functionBuilder) buildCondition(expr ast.Expression) (builtValue, error) {
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	condition, err := fb.buildExpr(expr, 0)
	if err != nil {
		return builtValue{}, err
	}
	carrier := condition.typ
	for {
		typ, ok := fb.owner.module.Types.Lookup(carrier)
		if !ok || typ.Kind != TypeNamed {
			break
		}
		carrier = typ.Base
	}
	if carrier != boolType {
		return builtValue{}, fb.unsupported("non-boolean condition", expressionToken(expr))
	}
	return fb.readAs(condition, boolType, location(expressionToken(expr))), nil
}

// buildLogical lowers `left && right` and `left || right` with guaranteed
// left-to-right short-circuit evaluation. The left operand is evaluated first;
// on the short-circuit edge it is itself the result (false for `&&`, true for
// `||`), so the merge block receives it unchanged, and the right operand is
// evaluated only on the other edge. Sema's ResolvedLogicalFlow selects the
// constant forms: when the left operand is a proven short-circuit the right
// operand is never built, and when it is proven not to short-circuit the
// right operand is the result.
//
// Rules:
//   - rules/foundations/operators.md — "Short-circuit evaluation"
//   - rules/control-flow/flowcontrol_while.md — § 5; rules/control-flow/flowcontrol_if.md — §§ 4–6
//   - rules/compiler/semantic_ir.md — § 67(2) value-producing branches merge through typed block parameters
func (fb *functionBuilder) buildLogical(expr *ast.InfixExpression, flow sema.ResolvedLogicalFlow) (builtValue, error) {
	if err := validateResolvedLogicalFlow(flow); err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	left, err := fb.buildCondition(expr.Left)
	if err != nil {
		return builtValue{}, err
	}
	switch flow.RHSExecution {
	case sema.LogicalRHSNever:
		return left, nil
	case sema.LogicalRHSAlways:
		return fb.buildCondition(expr.Right)
	}
	loc := location(expr.Token)
	rhs := fb.newBlock()
	merge := fb.newBlock()
	result := fb.newValue(boolType, OwnershipImmediate, loc)
	merge.Parameters = []Value{result}
	shortCircuit := BranchTarget{Block: merge.ID, Arguments: []ValueID{left.id}}
	successors := []BranchTarget{{Block: rhs.ID}, shortCircuit}
	if !flow.EvaluateRHSWhenLeft {
		successors = []BranchTarget{shortCircuit, {Block: rhs.ID}}
	}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{left.id}, Successors: successors, Operator: flow.Operator, Location: loc})
	fb.current = rhs
	depth := len(fb.temporaries)
	right, err := fb.buildCondition(expr.Right)
	if err != nil {
		return builtValue{}, err
	}
	// The conditionally evaluated operand is its temporaries' scope: they end
	// when it does, before the merge (owner decision 2026-11-06; P17-40).
	if err := fb.endRegionTemporaries(depth); err != nil {
		return builtValue{}, err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{right.id}}}, Operator: flow.Operator, Location: loc})
	fb.current = merge
	return builtValue{id: result.ID, typ: boolType}, nil
}

// buildRangeMembership lowers `value in lower..upper` (or `..<`) over an
// integer, char, rune, binary float or decimal type, or a named type over one. The value is evaluated first and the present bounds
// left to right, each exactly once; the lower bound is inclusive and the
// upper bound inclusive or exclusive. When the lower test fails it is itself
// the false result, so only one merge is needed. `not in` negates the result
// after the test completes.
//
// Rules:
//   - rules/foundations/operators.md — "Membership expression", "Range membership", "Inclusive range", "Exclusive upper range"
func (fb *functionBuilder) buildRangeMembership(expr *ast.InfixExpression, plan sema.ResolvedRangeMembership) (builtValue, error) {
	rangeExpr, ok := expr.Right.(*ast.RangeExpression)
	if !ok || (!plan.HasStart && !plan.HasEnd) {
		return builtValue{}, fb.unsupported("range membership without bounds", expr.Token)
	}
	valueType, err := fb.owner.internType(plan.ValueType)
	if err != nil {
		return builtValue{}, err
	}
	// Built-in integers, named integers, char and rune compare as integers
	// (char and rune unsigned, MD-105); binary floats with the ordered P20 predicates, so a
	// NaN value or bound is never contained (operators.md § 65(5)).
	carrier := integerCarrierOf(fb.owner.module.Types, valueType)
	floating := typeHasKind(fb.owner.module.Types, carrier, TypeFloat)
	decimal := typeHasKind(fb.owner.module.Types, carrier, TypeDecimal) || typeHasKind(fb.owner.module.Types, carrier, TypeDecimal128)
	// Decimals compare by value, whatever their scales. A named or constrained
	// value compares through its carrier, as its ordinary ordered comparisons do.
	if !isComparableScalarType(fb.owner.module.Types, carrier) && !floating && !decimal {
		return builtValue{}, fb.unsupported("range membership over "+plan.ValueType.Name, expr.Token)
	}
	compare := func(predicate IntegerComparePredicate, left, right ValueID, loc Location) Operation {
		op := Operation{Kind: OpIntCompare, IntegerCompare: predicate, Operands: []ValueID{left, right}, Operator: expr.Operator, Location: loc}
		if floating {
			op.Kind = OpFloatCompare
			op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, carrier, op)
		}
		if decimal {
			op.Kind = OpDecimalCompare
		}
		return op
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	loc := location(expr.Token)
	read := func(value builtValue) builtValue {
		if floating || decimal || typeHasKind(fb.owner.module.Types, carrier, TypeChar) || typeHasKind(fb.owner.module.Types, carrier, TypeRune) {
			return fb.readAs(value, carrier, loc)
		}
		return value
	}
	value, err := fb.buildExpr(expr.Left, valueType)
	if err != nil {
		return builtValue{}, err
	}
	value = read(value)
	bound := func(bound ast.Expression) (builtValue, error) {
		built, err := fb.buildExpr(bound, valueType)
		if err == nil && built.typ != valueType {
			return builtValue{}, fb.unsupported("range bound of a different type", expressionToken(bound))
		}
		if err != nil {
			return builtValue{}, err
		}
		return read(built), nil
	}
	var start, end builtValue
	if plan.HasStart {
		if start, err = bound(rangeExpr.Start); err != nil {
			return builtValue{}, err
		}
	}
	if plan.HasEnd {
		if end, err = bound(rangeExpr.End); err != nil {
			return builtValue{}, err
		}
	}
	var lower, upper builtValue
	if plan.HasStart {
		lower = fb.result(compare(IntegerCompareGE, value.id, start.id, loc), boolType)
	}
	if plan.HasEnd {
		predicate := IntegerCompareLE
		if plan.Exclusive {
			predicate = IntegerCompareLT
		}
		upper = fb.result(compare(predicate, value.id, end.id, loc), boolType)
	}
	result := lower
	switch {
	case !plan.HasStart:
		result = upper
	case plan.HasEnd:
		merge := fb.newBlock()
		contained := fb.newValue(boolType, OwnershipImmediate, loc)
		merge.Parameters = []Value{contained}
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{lower.id}, Successors: []BranchTarget{
			{Block: merge.ID, Arguments: []ValueID{upper.id}}, {Block: merge.ID, Arguments: []ValueID{lower.id}},
		}, Operator: expr.Operator, Location: loc})
		fb.current = merge
		result = builtValue{id: contained.ID, typ: boolType}
	}
	if plan.Negated {
		return fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{result.id}, Operator: expr.Operator, Location: loc}, boolType), nil
	}
	return result, nil
}

func (fb *functionBuilder) boolType() (TypeID, error) {
	return fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
}
