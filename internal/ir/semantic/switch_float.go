package semantic

import (
	"sec/internal/lexer"
	"sec/internal/sema"
)

// switchCompare emits the comparison of the resolved subject representation.
// Primitive float equality and range/relational membership are ordered: NaN
// matches none of them, so the existing source-ordered dispatch reaches the
// next case or default. P20 strict semantics preserve signed-zero equality,
// infinities and the selected scalar format, with no fast-math assumptions.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–10,39;
// rules/foundations/operators.md — comparisons;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §§20–27,63–69.
func (fb *functionBuilder) switchCompare(predicate IntegerComparePredicate, left, right builtValue, boolType TypeID, loc Location) builtValue {
	if scalar, known := floatScalarType(fb.owner.module.Types, left.typ); known && scalar.Kind == TypeFloat {
		op := Operation{Kind: OpFloatCompare, IntegerCompare: predicate, Operands: []ValueID{left.id, right.id}, Location: loc}
		op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, left.typ, op)
		return fb.result(op, boolType)
	}
	return fb.forCompare(predicate, left, right, boolType, loc)
}

// switchOrder emits an ordered case comparison: the direct scalar comparison,
// or the operator Sema resolved for the subject type.
// Rules: rules/control-flow/flowcontrol_switch.md — §§ 8, 10, 25–26;
// rules/foundations/operators.md — comparisons.
func (fb *functionBuilder) switchOrder(comparisons *sema.ResolvedSwitchFlow, operator string, predicate IntegerComparePredicate, left, right builtValue, boolType TypeID, token lexer.Token) (builtValue, error) {
	loc := location(token)
	if comparisons == nil {
		return fb.switchCompare(predicate, left, right, boolType, loc), nil
	}
	resolved, ok := comparisons.Order[operator]
	if !ok {
		return builtValue{}, fb.unsupported("ordered switch case over "+typeName(comparisons.SubjectType), token)
	}
	if order, text := stringOrderPredicates[resolved.Kind]; text {
		return fb.stringOrder(order, fb.readStringValue(left, token), fb.readStringValue(right, token), boolType, loc)
	}
	op := Operation{Operands: []ValueID{left.id, right.id}, Location: loc, Operator: operator}
	if !semanticOperatorKind(resolved, &op) {
		return builtValue{}, fb.unsupported("switch case operator "+string(resolved.Kind), token)
	}
	if op.Kind == OpFloatCompare {
		op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, left.typ, op)
	}
	return fb.result(op, boolType), nil
}
