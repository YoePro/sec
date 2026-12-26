package semantic

import (
	"math"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
	"sec/internal/sema/constant"
)

// buildExplicitUnitConversion lowers `T<U>(value)`, `<U>(value)` and a carrier
// change of a quantity from Sema's plan. The transform is applied to the
// carrier value as one exact expression and the result is published in the
// target quantity:
//
//   - a constant result is the constant of the target, without a check;
//   - an integer target uses unit.to-integer "exact" (or no operation when the
//     coordinate and carrier are unchanged);
//   - a decimal target converts the carrier and then applies unit.convert, the
//     decimal operators value*factor + offset (units.md § 28(5));
//   - a binary float in its own format needs Sema's exactness proof.
//
// Every other pair is one unit.round of the exact rational result, without a
// rounding. A logarithm or exponential of a runtime value stays a named
// boundary: no approximate operation stands in for the exact result.
//
// Rules: rules/types/units.md — §§ 22.4(2)–(3), 28(5), 30(5), 41;
// rules/compiler/semantic_ir.md — § 20(3)–(6).
func (fb *functionBuilder) buildExplicitUnitConversion(expr ast.Expression, plan sema.ExplicitUnitConversionPlan) (builtValue, error) {
	token := expressionToken(expr)
	loc := location(token)
	types := fb.owner.module.Types
	name := sema.TypeDisplayName(plan.Source) + " to " + sema.TypeDisplayName(plan.Target)
	argument := conversionArgument(expr)
	targetType, err := fb.owner.internType(plan.Target)
	if err != nil {
		return builtValue{}, err
	}
	targetCarrier := integerCarrierOf(types, targetType)
	point, protected := fb.failurePoint(expr)
	if len(plan.Failures) == 0 && protected {
		fb.failures.routed[expr] = true
	}
	if plan.Literal {
		value, err := fb.buildExpr(argument, targetCarrier)
		if err != nil {
			return builtValue{}, err
		}
		return fb.publishCarrier(value, targetType, loc), nil
	}
	if plan.Constant != nil && (plan.Logarithmic != nil || isBuiltinIntegerType(types, targetCarrier) || typeHasKind(types, targetCarrier, TypeFloat)) {
		value, err := fb.unitConstant(plan.Constant, targetCarrier, expr)
		if err != nil {
			return builtValue{}, err
		}
		return fb.publishCarrier(value, targetType, loc), nil
	}
	if plan.Logarithmic != nil {
		return builtValue{}, fb.unsupported("run-time logarithmic unit conversion "+name+" ("+string(plan.Logarithmic.Path)+")", token)
	}
	sourceType, err := fb.owner.internType(plan.Source)
	if err != nil {
		return builtValue{}, err
	}
	sourceCarrier := integerCarrierOf(types, sourceType)
	identity := plan.Factor.Cmp(big.NewRat(1, 1)) == 0 && plan.Offset.Sign() == 0
	operand := func() (builtValue, error) {
		value, err := fb.buildExpr(argument, sourceType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.readCarrier(value, loc), nil
	}
	sourceDecimal, targetDecimal := isPlainDecimalType(types, sourceCarrier), isPlainDecimalType(types, targetCarrier)
	facts := func() *UnitConversionFacts {
		return &UnitConversionFacts{Source: quantityIdentity(types, sourceType), Target: quantityIdentity(types, targetType)}
	}
	switch {
	case identity && sourceCarrier == targetCarrier && len(plan.Failures) == 0:
		value, err := operand()
		if err != nil {
			return builtValue{}, err
		}
		return fb.publishCarrier(value, targetType, loc), nil
	case isBuiltinIntegerType(types, targetCarrier) && (sourceDecimal || isBuiltinIntegerType(types, sourceCarrier)):
		conversion := unitToInteger{facts: facts(), mode: unitExactMode, factor: plan.Factor, offset: plan.Offset, minimum: plan.Minimum, maximum: plan.Maximum}
		if len(plan.Failures) != 0 {
			// The operation reports the range first and then a fraction; a
			// reason Sema excluded is simply never set.
			conversion.checked = true
			conversion.failures = []sema.ConversionFailureKind{sema.ConversionFailureOutOfRange, sema.ConversionFailurePrecisionLoss}
		}
		value, err := fb.buildUnitToInteger(expr, argument, plan.Source, plan.Target, sourceType, targetCarrier, conversion, point, protected)
		if err != nil {
			return builtValue{}, err
		}
		return fb.publishCarrier(value, targetType, loc), nil
	case targetDecimal && (sourceDecimal || isBuiltinIntegerType(types, sourceCarrier)) && (identity || len(plan.Failures) == 0):
		var value builtValue
		if len(plan.Failures) != 0 {
			if !protected {
				return builtValue{}, fb.unsupported("checked unit conversion "+name+" (needs try)", token)
			}
			numeric := sema.ResolvedNumericConversionPlan{SourceType: plan.Source, TargetType: plan.Target, Failures: plan.Failures, RuntimeCheck: true}
			value, err = fb.buildCheckedConversionWith(expr, numeric, point, targetCarrier, operand, Operation{Kind: OpDecimalConvert})
		} else if value, err = operand(); err == nil && value.typ != targetCarrier {
			value = fb.result(Operation{Kind: OpDecimalConvert, Operands: []ValueID{value.id}, Location: loc}, targetCarrier)
		}
		if err != nil {
			return builtValue{}, err
		}
		if !identity {
			plans := facts()
			plans.Factor, plans.Offset, plans.Proof = plan.Factor.RatString(), plan.Offset.RatString(), unitConversionProofs[TypeDecimal]
			op := Operation{Kind: OpUnitConvert, Operands: []ValueID{value.id}, UnitConversion: plans, Operator: "unit-conversion", Location: loc}
			if value, err = fb.emitCheckedOperator(op, targetCarrier, nil, nil, nil); err != nil {
				return builtValue{}, err
			}
		}
		return fb.publishCarrier(value, targetType, loc), nil
	case sourceCarrier == targetCarrier && len(plan.Failures) == 0 && typeHasKind(types, targetCarrier, TypeFloat):
		carrier, _ := types.Lookup(targetCarrier)
		if binaryUnitTransform(plan.Factor, plan.Offset, carrier.BitWidth) {
			value, err := operand()
			if err != nil {
				return builtValue{}, err
			}
			plans := facts()
			plans.Factor, plans.Offset, plans.Proof = plan.Factor.RatString(), plan.Offset.RatString(), unitConversionProofs[TypeFloat]
			value = fb.result(Operation{Kind: OpUnitConvert, Operands: []ValueID{value.id}, UnitConversion: plans, Operator: "unit-conversion", Location: loc}, targetCarrier)
			return fb.publishCarrier(value, targetType, loc), nil
		}
	}
	value, err := fb.buildUnitRound(expr, argument, unitRound{
		source: plan.Source, target: plan.Target, mode: unitExactMode, factor: plan.Factor, offset: plan.Offset,
		failures: plan.Failures, minimum: plan.Minimum, maximum: plan.Maximum,
	}, targetType, point, protected)
	if err != nil {
		return builtValue{}, err
	}
	return fb.publishCarrier(value, targetType, loc), nil
}

// conversionArgument is the one operand of an explicit conversion.
// Rules: rules/types/units.md — § 32.
func conversionArgument(expr ast.Expression) ast.Expression {
	if call, ok := expr.(*ast.CallExpression); ok {
		return call.Arguments[0]
	}
	return expr.(*ast.ConversionExpression).Value
}

// unitConstant builds the exact constant Sema evaluated for a conversion. A
// decimal takes the shortest scale that holds the value.
// Rules: rules/types/units.md — § 22.5(1)–(3).
func (fb *functionBuilder) unitConstant(value *big.Rat, carrier TypeID, expr ast.Expression) (builtValue, error) {
	types, token := fb.owner.module.Types, expressionToken(expr)
	loc := location(token)
	typ, _ := types.Lookup(carrier)
	switch {
	case isBuiltinIntegerType(types, carrier) && value.IsInt():
		return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(value.Num()), Location: loc}, carrier), nil
	case typ.Kind == TypeFloat:
		bits, exact := binaryFloatBits(value, typ.BitWidth)
		if exact {
			return fb.result(Operation{Kind: OpConstFloat, FloatLexeme: expr.String(), Float: &FloatConstant{Bits: bits, Format: typ.BitWidth, Canonical: true}, Location: loc}, carrier), nil
		}
	case isPlainDecimalType(types, carrier):
		coefficient, scale, rounded, ok := constant.NearestDecimal(value, fb.decimalBits(carrier))
		if ok && !rounded {
			decimal := DecimalConstant{Coefficient: coefficient, Scale: int32(scale), Lexeme: expr.String()}
			return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: loc}, carrier), nil
		}
	}
	return builtValue{}, fb.unsupported("constant unit conversion to "+typ.Name, token)
}

// binaryFloatBits is the encoding of a rational the format holds exactly.
// Rules: rules/types/units.md — § 22.5(1)–(2).
func binaryFloatBits(value *big.Rat, width uint16) (uint64, bool) {
	if width == 32 {
		nearest, exact := value.Float32()
		return uint64(math.Float32bits(nearest)), exact
	}
	nearest, exact := value.Float64()
	return math.Float64bits(nearest), exact
}
