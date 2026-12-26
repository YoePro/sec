package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildDurationConversion lowers a duration conversion Sema resolved for an
// explicit duration(q) call or a contextual quantity literal. Duration is the
// core struct holding its int64 nanoseconds; a constant plan materializes
// struct.construct of the exact nanosecond value Sema computed once with its
// single rounding (temporal.md § 5, MD-015). The plan's proof and rounding
// were checked by Sema; nothing is re-derived here. A runtime integer or
// decimal quantity converts with one unit.to-integer into the int64
// nanosecond count: factor = nanoseconds per unit, rounded once by the plan's
// mode or exact without one, proven by Sema's bounded domain or checked under
// try with ConversionError (OutOfRange, then PrecisionLoss without a mode).
// A binary-float quantity uses unit.round, whose NaN and infinities fail with
// NonFinite (MD-048).
// Rules: rules/types/temporal.md — § 5; rules/compiler/semantic_ir.md — § 20(5)-(6).
func (fb *functionBuilder) buildDurationConversion(expr ast.Expression, plan sema.DurationConversionPlan) (builtValue, error) {
	token := expressionToken(expr)
	typ, typed := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !typed || !sema.IsCoreDurationType(typ) {
		if core, ok := fb.owner.analyzer.CoreDurationType(); ok {
			typ, typed = core, true
		}
	}
	if !typed || !sema.IsCoreDurationType(typ) || len(typ.Fields) != 1 || typ.Fields[0].Name != "_nanoseconds" {
		return builtValue{}, fb.unsupported("duration conversion without the core duration struct", token)
	}
	typeID, err := fb.owner.internType(typ)
	if err != nil {
		return builtValue{}, err
	}
	fieldType, err := fb.owner.internType(typ.Fields[0].Type)
	if err != nil {
		return builtValue{}, err
	}
	loc := locationFromExpression(expr)
	var nanoseconds builtValue
	if plan.Nanoseconds != nil {
		nanoseconds = fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(plan.Nanoseconds), Location: loc}, fieldType)
	} else {
		nanoseconds, err = fb.buildRuntimeDurationNanoseconds(expr, plan, typ.Fields[0].Type, fieldType)
		if err != nil {
			return builtValue{}, err
		}
	}
	op := Operation{Kind: OpStructConstruct, Location: loc, Operands: []ValueID{nanoseconds.id},
		StructOrigins: []StructFieldOrigin{StructOriginExplicit}, StructActions: []StructFieldAction{StructActionCopyTrivial}}
	return fb.result(op, typeID), nil
}

// buildRuntimeDurationNanoseconds converts the runtime quantity argument of
// an explicit duration(q[, mode]) to its int64 nanosecond count with one
// unit.to-integer, or unit.round for a binary float (temporal.md § 5.6(3): one rounding of the exact count,
// then the range check).
// Rules: rules/types/temporal.md — §§ 5.6-5.7; rules/compiler/semantic_ir.md — § 20(5)-(6).
func (fb *functionBuilder) buildRuntimeDurationNanoseconds(expr ast.Expression, plan sema.DurationConversionPlan, field sema.Type, fieldType TypeID) (builtValue, error) {
	token := expressionToken(expr)
	call, ok := expr.(*ast.CallExpression)
	if !ok || len(call.Arguments) == 0 || plan.NanosecondsPerUnit == nil {
		return builtValue{}, fb.unsupported("runtime duration conversion outside an explicit duration(q) call", token)
	}
	sourceType, err := fb.owner.internType(plan.Source)
	if err != nil {
		return builtValue{}, err
	}
	mode := unitExactMode
	if plan.Rounding != "" {
		kind, known := floatRoundKindOf[plan.Rounding]
		if !known {
			return builtValue{}, fb.unsupported("rounding mode "+plan.Rounding, token)
		}
		mode = kind
	}
	point, protected := fb.failurePoint(expr)
	if typeHasKind(fb.owner.module.Types, integerCarrierOf(fb.owner.module.Types, sourceType), TypeFloat) {
		return fb.buildUnitRound(expr, call.Arguments[0], unitRound{
			source: plan.Source, target: field, mode: mode, factor: plan.NanosecondsPerUnit, offset: new(big.Rat),
			failures: fb.owner.analyzer.CheckedConversionFailuresOf(expr), minimum: plan.Minimum, maximum: plan.Maximum,
		}, fieldType, point, protected)
	}
	conversion := unitToInteger{
		facts:  &UnitConversionFacts{Source: quantityIdentity(fb.owner.module.Types, sourceType)},
		mode:   mode,
		factor: plan.NanosecondsPerUnit,
	}
	switch plan.Proof {
	case sema.DurationConversionChecked:
		conversion.checked = true
		conversion.failures = fb.owner.analyzer.CheckedConversionFailuresOf(expr)
	case sema.DurationConversionBoundedDomain:
		conversion.minimum, conversion.maximum = plan.Minimum, plan.Maximum
	default:
		return builtValue{}, fb.unsupported("runtime duration conversion with proof "+string(plan.Proof), token)
	}
	return fb.buildUnitToInteger(expr, call.Arguments[0], plan.Source, field, sourceType, fieldType, conversion, point, protected)
}

// durationComparePredicate maps a resolved duration comparison to the signed
// integer predicate over the nanosecond counts.
// Rules: rules/types/temporal.md — § 5.5.
func durationComparePredicate(kind sema.ResolvedOperatorKind) (IntegerComparePredicate, bool) {
	predicate, ok := map[sema.ResolvedOperatorKind]IntegerComparePredicate{
		sema.ResolvedDurationCompareEQ: IntegerCompareEQ, sema.ResolvedDurationCompareNE: IntegerCompareNE,
		sema.ResolvedDurationCompareLT: IntegerCompareLT, sema.ResolvedDurationCompareLE: IntegerCompareLE,
		sema.ResolvedDurationCompareGT: IntegerCompareGT, sema.ResolvedDurationCompareGE: IntegerCompareGE,
	}[kind]
	return predicate, ok
}

// buildDurationComparison evaluates both duration operands left to right,
// reads each one's int64 nanosecond field and compares them signed. Duration
// has no arithmetic operators in Sec 0.1, so this never fails.
// Rules: rules/types/temporal.md — § 5.5; rules/compiler/semantic_ir.md — § 58.
func (fb *functionBuilder) buildDurationComparison(expr ast.Expression, resolved sema.ResolvedOperator, predicate IntegerComparePredicate) (builtValue, error) {
	infix, ok := expr.(*ast.InfixExpression)
	if !ok || resolved.RightType == nil || len(resolved.LeftType.Fields) != 1 {
		return builtValue{}, fb.unsupported("duration comparison without two core duration operands", expressionToken(expr))
	}
	durationType, err := fb.owner.internType(resolved.LeftType)
	if err != nil {
		return builtValue{}, err
	}
	nanosecondsType, err := fb.owner.internType(resolved.LeftType.Fields[0].Type)
	if err != nil {
		return builtValue{}, err
	}
	resultType, err := fb.owner.internType(resolved.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	loc := locationFromExpression(expr)
	operands := make([]ValueID, 0, 2)
	for _, side := range []ast.Expression{infix.Left, infix.Right} {
		value, err := fb.buildExpr(side, durationType)
		if err != nil {
			return builtValue{}, err
		}
		field := fb.result(Operation{Kind: OpStructExtractField, Operands: []ValueID{value.id}, StructField: 0,
			StructActions: []StructFieldAction{StructActionCopyTrivial}, Location: loc}, nanosecondsType)
		operands = append(operands, field.id)
	}
	return fb.result(Operation{Kind: OpIntCompare, IntegerCompare: predicate, Operands: operands, Location: loc}, resultType), nil
}
