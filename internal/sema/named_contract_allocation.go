package sema

import "sec/internal/ast"

// namedConversionAllocationCovered recognizes only recorded, represented pure
// carrier/predicate plans. The allocation walk still visits every operand, so
// conversion purity cannot erase a source call, cleanup or allocation effect.
// Unknown collection equality/ownership and decimal plans stay conservative.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§14–17,22;
// rules/memory/allocation.md — §§24,29.
func (a *Analyzer) namedConversionAllocationCovered(call *ast.CallExpression) bool {
	if _, ok := a.resolvedNamedConversions[call]; ok {
		return true
	}
	plan, ok := a.resolvedNamedContractConversions[call]
	if !ok || plan.Unavailable != "" {
		return false
	}
	switch plan.CarrierType.Kind {
	case IntType, UintType, FloatType, StringType:
		return true
	case ArrayType:
		if element := plan.CarrierType.Element; element == nil || !TriviallyDestructible(*element) || !TriviallyCopyable(*element) {
			return false
		}
		for _, predicate := range plan.Predicates {
			if predicate.Kind != "Unique" {
				return false
			}
			element := plan.CarrierType.Element
			if element == nil || !TriviallyDestructible(*element) {
				return false
			}
			switch element.Kind {
			case IntType, UintType, CharType, RuneType, BoolType, FloatType, EnumType:
			default:
				// A resolved element equality compares in place.
				if predicate.Equality == nil {
					return false
				}
			}
		}
		return true
	default:
		return false
	}
}
