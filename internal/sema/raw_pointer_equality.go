package sema

const (
	ResolvedRawPointerCompareEQ ResolvedOperatorKind = "raw-pointer-compare-eq"
	ResolvedRawPointerCompareNE ResolvedOperatorKind = "raw-pointer-compare-ne"
)

// resolvedRawPointerEquality records address-identity equality of two
// compatible RawPtr operands after Sema has validated the expression. It
// cannot fail, needs no unsafe context and proves no dereferenceability.
// Rules: rules/memory/raw_pointers.md — §§ 16(1)-(5), 39(4).
func resolvedRawPointerEquality(operator string, left, right, result Type) (ResolvedOperator, bool) {
	if left.Kind != RawPtrType || right.Kind != RawPtrType || result.Kind != BoolType {
		return ResolvedOperator{}, false
	}
	kind := ResolvedRawPointerCompareEQ
	switch operator {
	case "==":
	case "!=":
		kind = ResolvedRawPointerCompareNE
	default:
		return ResolvedOperator{}, false
	}
	return ResolvedOperator{Kind: kind, LeftType: left, RightType: &right, ResultType: result, FailureBehavior: OperatorDoesNotFail}, true
}
