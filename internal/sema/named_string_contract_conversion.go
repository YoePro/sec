package sema

import (
	"math/big"
	"strings"
)

// recordStringContractConversion snapshots the shared immutable string-length
// plan into the ordered conversion predicate sequence while Sema owns type facts.
// A different family or intrinsic source conversion stays explicitly unavailable.
// Rules: rules/types/contracts.md — §§ 9(4)–(7), 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 10, 14–15.
func (a *Analyzer) recordStringContractConversion(plan *ResolvedNamedContractConversion, source Type) {
	if !IsStringValueType(source) {
		plan.Unavailable = "intrinsic conversion to string before length contracts"
		return
	}
	shared, supported := StringLengthContractPlan(plan.TargetType)
	if !supported {
		plan.Unavailable = "string contract family without a resolved length predicate plan"
		return
	}
	for index, requirement := range shared.Requirements() {
		predicate := resolvedContractPredicate(plan.TargetType, index)
		predicate.Kind = strings.ToUpper(requirement.Kind[:1]) + requirement.Kind[1:]

		if requirement.Kind != "notEmpty" {
			predicate.Length, _ = new(big.Int).SetString(requirement.Bound, 10)
		}
		plan.Predicates = append(plan.Predicates, predicate)
	}
}
