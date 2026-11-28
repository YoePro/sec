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
// were checked by Sema; nothing is re-derived here. A runtime quantity
// operand needs the unit-quantity representation of semantic_ir.md § 20 and
// stops at a named boundary.
// Rules: rules/types/temporal.md — § 5; rules/compiler/semantic_ir.md — § 20(5)-(6).
func (fb *functionBuilder) buildDurationConversion(expr ast.Expression, plan sema.DurationConversionPlan) (builtValue, error) {
	token := expressionToken(expr)
	if plan.Nanoseconds == nil {
		return builtValue{}, fb.unsupported("runtime quantity-to-duration conversion (needs unit quantity representation, semantic_ir.md § 20)", token)
	}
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
	nanoseconds := fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(plan.Nanoseconds), Location: loc}, fieldType)
	op := Operation{Kind: OpStructConstruct, Location: loc, Operands: []ValueID{nanoseconds.id},
		StructOrigins: []StructFieldOrigin{StructOriginExplicit}, StructActions: []StructFieldAction{StructActionCopyTrivial}}
	return fb.result(op, typeID), nil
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
