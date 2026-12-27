package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildResolvedOperatorWithFailure lowers compiler-resolved operators and
// explicit failure routing, consuming safe integer-literal constants before
// operand materialization. It retains named-contract lowering boundaries and
// ordinary checked operations when no proof eliminates failure.
// Rules: rules/compiler/semantic_ir.md — §58;
// rules/errors/runtime_checks.md — §§5.1,7;
// rules/errors/errorhandling.md — §§9,11–13.
func (fb *functionBuilder) buildResolvedOperatorWithFailure(expr ast.Expression, arithmeticTry *sema.ResolvedTry, localTry *ast.TryExpression) (builtValue, error) {
	resolved, ok := fb.owner.analyzer.ResolvedOperatorOf(expr)
	if !ok {
		if value, handled, err := fb.buildShapedFloatSign(expr); handled {
			return value, err
		}
		return builtValue{}, fb.unsupported("unresolved or unsupported operator", expressionToken(expr))
	}
	if prefix, isPrefix := expr.(*ast.PrefixExpression); isPrefix && resolved.Kind == sema.ResolvedDecimalUnaryPlus {
		// operators.md § 15.1: decimal unary plus preserves value, scale and
		// type, so it is the SSA identity of its operand, like float unary
		// plus; a constrained or fixed-scale operand needs no new check.
		operand, err := fb.owner.internType(resolved.LeftType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.buildExpr(prefix.Right, operand)
	}
	// A value of a constrained named type is created only through a checked
	// conversion; an operator result in that type would need its own contract
	// check (contracts.md § 12(3)) and stays a named boundary until then.
	if resolved.Decimal != nil && resolved.Decimal.FixedScale != nil {
		// MD-049 § 12(4): T op T is placed exactly on T's grid and checked
		// against T's contracts before publication.
		return fb.buildFixedScaleDecimalOperator(expr, resolved, arithmeticTry, localTry)
	}
	if plan, planned := fb.owner.analyzer.ResolvedConstrainedOperatorOf(expr); planned {
		return fb.buildConstrainedOperator(expr, resolved, plan, arithmeticTry, localTry)
	}
	if len(resolved.ResultType.Contracts) > 0 && resolved.ResultType.Kind != sema.BoolType {
		return builtValue{}, fb.unsupported("operator result of constrained type "+resolved.ResultType.Name+" without a contract check", expressionToken(expr))
	}
	switch resolved.Kind {
	case sema.ResolvedStructCompareEQ, sema.ResolvedStructCompareNE, sema.ResolvedUnionCompareEQ, sema.ResolvedUnionCompareNE,
		sema.ResolvedArrayCompareEQ, sema.ResolvedArrayCompareNE:
		return fb.buildStructEquality(expr, resolved)
	}
	if predicate, ok := durationComparePredicate(resolved.Kind); ok {
		return fb.buildDurationComparison(expr, resolved, predicate)
	}
	leftType, err := fb.owner.internType(resolved.LeftType)
	if err != nil {
		return builtValue{}, err
	}
	resultType, err := fb.owner.internType(resolved.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	if resolved.NegatedIntegerConstant != "" {
		// runtime_checks.md §§5.1,7: Sema proved this literal representable.
		// Materialize the exact value without rebuilding a dead checked edge
		// or evaluating a positive intermediate outside the signed range.
		value, valid := new(big.Int).SetString(resolved.NegatedIntegerConstant, 10)
		if !valid {
			return builtValue{}, fb.unsupported("invalid proven integer negation", expressionToken(expr))
		}
		return fb.result(Operation{Kind: OpConstInt, Integer: value, Location: locationFromExpression(expr)}, resultType), nil
	}
	// operators.md § 17(7)–(8): a mixed-width operator works on its common
	// wider operand type; each operand is built in its source type and the
	// narrower one widens exactly before the operation.
	operandType := leftType
	if resolved.OperandType != nil {
		if operandType, err = fb.owner.internType(*resolved.OperandType); err != nil {
			return builtValue{}, err
		}
	}
	if resolved.Decimal != nil {
		boundary := resolved
		if resolved.OperandType != nil {
			boundary.LeftType, boundary.RightType = *resolved.OperandType, resolved.OperandType
		}
		if value, handled, err := fb.decimalOperatorBoundary(expr, boundary, operandType, resultType); handled {
			return value, err
		}
	}
	var leftExpr, rightExpr ast.Expression
	switch expression := expr.(type) {
	case *ast.PrefixExpression:
		leftExpr = expression.Right
	case *ast.InfixExpression:
		leftExpr, rightExpr = expression.Left, expression.Right
	default:
		return builtValue{}, fb.unsupported("operator expression", expressionToken(expr))
	}
	// From package 14 a try operand is built in evaluation order like any
	// other: its failure edge leaves before the operator, and a later operand
	// is built on its success continuation (errorhandling.md § 11).
	if _, ok := leftExpr.(*ast.TryExpression); ok && fb.owner.maxPackage < 14 {
		return builtValue{}, fb.unsupported("try arithmetic", expressionToken(leftExpr))
	}
	if _, ok := rightExpr.(*ast.TryExpression); ok && fb.owner.maxPackage < 14 {
		return builtValue{}, fb.unsupported("try arithmetic", expressionToken(rightExpr))
	}
	left, err := fb.buildExpr(leftExpr, leftType)
	if err != nil {
		return builtValue{}, err
	}
	loc := locationFromExpression(expr)
	var right builtValue
	if rightExpr != nil {
		rightType, err := fb.owner.internType(*resolved.RightType)
		if err != nil {
			return builtValue{}, err
		}
		if right, err = fb.buildExpr(rightExpr, rightType); err != nil {
			return builtValue{}, err
		}
	}
	// A quantity operator works on the numeric carriers and publishes its
	// result in the expression's quantity type (Sema's unit algebra);
	// operand conversions between units were already applied by their plans
	// (semantic_ir.md § 20(1), (4)).
	publish := TypeID(0)
	types := fb.owner.module.Types
	if quantityIdentity(types, left.typ) != "" || rightExpr != nil && quantityIdentity(types, right.typ) != "" || quantityIdentity(types, resultType) != "" {
		left = fb.readCarrier(left, loc)
		if rightExpr != nil {
			right = fb.readCarrier(right, loc)
		}
		// An integer operand of a decimal operator widens below.
		mixed := resolved.Decimal != nil && resolved.Decimal.IntegerOperand != 0
		if rightExpr != nil && left.typ != right.typ && !mixed {
			return builtValue{}, fb.unsupported("operator on quantities of different numeric carriers", expressionToken(expr))
		}
		publish, resultType, operandType = resultType, integerCarrierOf(types, resultType), integerCarrierOf(types, operandType)
		if contextual, ok := fb.owner.analyzer.ResolvedTypeOf(expr); ok && isQuantitySemaType(contextual) {
			if id, err := fb.owner.internType(contextual); err == nil && integerCarrierOf(types, id) == resultType {
				publish = id
			}
		}
	}
	if kind := resolved.LeftType.Kind; rightExpr != nil && (kind == sema.CharType || kind == sema.RuneType) {
		// operators.md § 43: named char and rune values compare as their
		// builtin scalar; the nominal identity adds no operation.
		if left, err = fb.readCharacterBase(left, kind, loc); err != nil {
			return builtValue{}, err
		}
		if right, err = fb.readCharacterBase(right, kind, loc); err != nil {
			return builtValue{}, err
		}
	}
	if rightExpr != nil {
		right = fb.shiftCount(resolved, right, loc)
	}
	if resolved.OperandType != nil && rightExpr != nil {
		left, right = fb.widenOperand(left, operandType, loc), fb.widenOperand(right, operandType, loc)
	}
	rawIntegerOperand := 0
	if resolved.Decimal != nil && rightExpr != nil {
		// operators.md § 17(9a): a typed integer operand whose every value
		// Sema proved exact becomes the exact decimal at scale 0 here; any
		// other integer stays raw and the operation widens it, failing with
		// PrecisionExhausted for a value with no exact coefficient.
		switch side := resolved.Decimal.IntegerOperand; {
		case side != 0 && !resolved.Decimal.IntegerOperandExact:
			rawIntegerOperand = side
		case side == 1:
			left = fb.result(Operation{Kind: OpDecimalConvert, Operands: []ValueID{left.id}, Location: loc}, right.typ)
		case side == 2:
			right = fb.result(Operation{Kind: OpDecimalConvert, Operands: []ValueID{right.id}, Location: loc}, left.typ)
		}
	}
	if rightExpr != nil {
		fb.captureEqualityOperands(expr, left, right)
	}
	operands := []ValueID{left.id}
	if rightExpr != nil {
		operands = append(operands, right.id)
	}
	if resolved.Kind == sema.ResolvedFloatUnaryPlus {
		// Floating unary plus preserves value, signed zero and NaN, so it is
		// the SSA identity (package20.md § 20).
		return left, nil
	}
	op := Operation{Operands: operands, Location: loc, Operator: operatorSpelling(expr), DecimalIntegerOperand: rawIntegerOperand}
	if !semanticOperatorKind(resolved, &op) {
		return builtValue{}, fb.unsupported("operator "+string(resolved.Kind), expressionToken(expr))
	}
	if op.Kind == OpFloatCompare {
		op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, operandType, op)
	}
	var value builtValue
	if resolved.RuntimeCheck || resolved.ShiftCountProven {
		// A proven shift keeps the checked operation (Semantic IR has no
		// unchecked shift); its failure edge is dead.
		if value, err = fb.emitCheckedOperator(op, resultType, arithmeticTry, localTry, expr); err != nil {
			return builtValue{}, err
		}
	} else {
		value = fb.result(op, resultType)
	}
	if publish != 0 {
		return fb.publishCarrier(value, publish, loc), nil
	}
	return value, nil
}

// readCharacterBase reads a named char or rune as its builtin type; a value
// that already has it is unchanged.
// Rules: rules/compiler/semantic_ir.md — § 7(4).
func (fb *functionBuilder) readCharacterBase(value builtValue, kind sema.TypeKind, loc Location) (builtValue, error) {
	name := "rune"
	if kind == sema.CharType {
		name = "char"
	}
	base, err := fb.owner.internType(sema.Type{Name: name, Kind: kind})
	if err != nil {
		return builtValue{}, err
	}
	return fb.readAs(value, base, loc), nil
}

// shiftCount reads a named or constrained shift count as its integer carrier:
// the count is never a value of the result, and only its integer value matters.
// Rules: rules/foundations/operators.md — § 37(2)–(3); rules/compiler/semantic_ir.md — § 7(4).
func (fb *functionBuilder) shiftCount(resolved sema.ResolvedOperator, count builtValue, loc Location) builtValue {
	switch resolved.Kind {
	case sema.ResolvedIntegerShiftLeftUnsignedChecked, sema.ResolvedIntegerShiftLeftSignedChecked,
		sema.ResolvedIntegerShiftRightUnsignedChecked, sema.ResolvedIntegerShiftRightSignedChecked:
		return fb.readAs(count, integerCarrierOf(fb.owner.module.Types, count.typ), loc)
	}
	return count
}
