package sema

import "math/big"

// cloneContractPredicates detaches provenance, exact CTE operands and member
// slices so public plan queries cannot mutate later conversion/getter checks.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9–10,12.
func cloneContractPredicates(source []ResolvedContractPredicate) []ResolvedContractPredicate {
	predicates := make([]ResolvedContractPredicate, len(source))
	for index, predicate := range source {
		copied := predicate
		if predicate.Origin != nil {
			origin := *predicate.Origin
			copied.Origin = &origin
		}
		if predicate.Length != nil {
			copied.Length = new(big.Int).Set(predicate.Length)
		}
		if predicate.Min != nil {
			copied.Min = new(big.Int).Set(predicate.Min)
		}
		if predicate.Max != nil {
			copied.Max = new(big.Int).Set(predicate.Max)
		}
		if predicate.Divisor != nil {
			copied.Divisor = new(big.Int).Set(predicate.Divisor)
		}
		if predicate.MinBits != nil {
			bits := *predicate.MinBits
			copied.MinBits = &bits
		}
		if predicate.MaxBits != nil {
			bits := *predicate.MaxBits
			copied.MaxBits = &bits
		}
		if predicate.Equality != nil {
			// The nested plans are immutable after resolution.
			part := *predicate.Equality
			copied.Equality = &part
		}
		copied.Variants = append([]int(nil), predicate.Variants...)
		copied.FloatValues = append([]uint64(nil), predicate.FloatValues...)
		if predicate.DecimalValues != nil {
			copied.DecimalValues = make([]ResolvedDecimalValue, len(predicate.DecimalValues))
			for position, value := range predicate.DecimalValues {
				copied.DecimalValues[position] = ResolvedDecimalValue{Coefficient: new(big.Int).Set(value.Coefficient), Scale: value.Scale}
			}
		}
		copied.Texts = append([]string(nil), predicate.Texts...)
		copied.Values = make([]*big.Int, len(predicate.Values))
		for position, value := range predicate.Values {
			copied.Values[position] = new(big.Int).Set(value)
		}
		predicates[index] = copied
	}
	return predicates
}
