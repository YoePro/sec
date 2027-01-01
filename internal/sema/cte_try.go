package sema

import "sec/internal/ast"

// tryOperand executes fallible string materialization using evaluator-owned
// storage, and checked conversions using their resolved Sec error channel.
// Resource exhaustion remains an evaluator abort outside Sec try handlers;
// explicit runtime allocator calls are still forbidden, never substituted.
// Rules: rules/compiler/compile_time_evaluation.md — §§24–25,33,46,49(5);
// rules/foundations/operators.md — String concatenation.
// rules/types/types.md — Explicit conversions.
func (x *cteExecutor) tryOperand(expr ast.Expression) (DefaultConstant, bool) {
	if plan, ok := x.a.StringConcatPlanOf(expr); ok && plan.Runtime {
		value, ok := x.eval(expr)
		if !ok {
			return DefaultConstant{}, false
		}
		if value.Kind != StringType {
			x.fail(cteImplementationGap, expressionToken(expr), "string concatenation did not establish text during compile-time evaluation")
			return DefaultConstant{}, false
		}
		typ := x.a.intrinsicGenericType("Result", x.a.types["string"], plan.Allocation.FailureType)
		return variantValue(typ, "Ok", &value), true
	}
	if literal, ok := expr.(*ast.SetLiteral); ok && len(literal.Elements) > 0 {
		// collections.md §15.1A(5): protected construction reports
		// CollectionError; the evaluator's transient set never allocates
		// from a target allocator, so only bounded capacity can fail.
		value, exceeded, ok := x.setLiteral(literal)
		if !ok {
			return DefaultConstant{}, false
		}
		failureType := x.a.types["CollectionError"]
		if exceeded {
			failure := x.collectionError("CapacityExceeded")
			return variantValue(x.a.intrinsicGenericType("Result", value.Aggregate.Type, failureType), "Err", &failure), true
		}
		return variantValue(x.a.intrinsicGenericType("Result", value.Aggregate.Type, failureType), "Ok", &value), true
	}
	if x.a.checkedConstruction(expr) {
		// The construction fails with the plain ContractError of a value check.
		value, ok := x.evalUnchecked(expr)
		if !ok {
			return DefaultConstant{}, false
		}
		if failure := x.constructionFailure(expr, value); failure != nil {
			return variantValue(Type{Kind: ResultType}, "Err", failure), true
		}
		return variantValue(Type{Kind: ResultType}, "Ok", &value), x.failure == nil
	}
	if call, target, ok := x.conversionTarget(expr); ok {
		value, failure, ok := x.checkedConversion(call, target)
		if !ok {
			return DefaultConstant{}, false
		}
		if failure != nil {
			return variantValue(Type{Kind: ResultType}, "Err", failure), true
		}
		return variantValue(Type{Kind: ResultType}, "Ok", &value), true
	}
	return x.eval(expr)
}
