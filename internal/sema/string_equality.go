package sema

const (
	ResolvedStringCompareEQ ResolvedOperatorKind = "string-compare-eq"
	ResolvedStringCompareNE ResolvedOperatorKind = "string-compare-ne"
)

// resolvedStringEquality records eager, non-fallible, non-allocating ordinal
// content equality over builtin string operands after Sema has validated the
// source expression. Named string types keep their own resolution.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 12;
// rules/foundations/operators.md — "Evaluation order".
func resolvedStringEquality(operator string, left, right, result Type) (ResolvedOperator, bool) {
	if left.Kind != StringType || right.Kind != StringType || result.Kind != BoolType || left.Name != "string" || right.Name != "string" {
		return ResolvedOperator{}, false
	}
	kind := ResolvedStringCompareEQ
	switch operator {
	case "==":
	case "!=":
		kind = ResolvedStringCompareNE
	default:
		return ResolvedOperator{}, false
	}
	return ResolvedOperator{Kind: kind, LeftType: left, RightType: &right, ResultType: result, FailureBehavior: OperatorDoesNotFail}, true
}
