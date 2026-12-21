package sema

import (
	"math/big"

	"sec/internal/ast"
)

// recordStringContractConversion snapshots every contract of a named string
// into the ordered conversion predicate sequence while Sema owns type facts:
// length families with their exact bound and membership with its decoded
// members, freely combined. A different family or an intrinsic source
// conversion stays explicitly unavailable.
// Rules: rules/types/contracts.md — §§ 5, 9(4)–(7), 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 10, 14–15.
func (a *Analyzer) recordStringContractConversion(plan *ResolvedNamedContractConversion, source Type) {
	if !IsStringValueType(source) {
		plan.Unavailable = "intrinsic conversion to string before string contracts"
		return
	}
	var predicates []ResolvedContractPredicate
	for index, contract := range plan.TargetType.Contracts {
		predicate := resolvedContractPredicate(plan.TargetType, index)
		predicate.Kind = contractProofKind(contract)
		supported := false
		switch c := contract.(type) {
		case LengthContract:
			if supported = isLengthContractName(c.Name) && c.Value != nil && c.Value.Sign() >= 0; supported {
				predicate.Length = new(big.Int).Set(c.Value)
			}
		case MarkerContract:
			supported = c.Name == "notEmpty"
		case MembershipContract:
			supported = len(c.Values) > 0
			for _, member := range c.Values {
				supported = supported && member.Kind == StringType
				predicate.Texts = append(predicate.Texts, member.String)
			}
		}
		if !supported {
			plan.Unavailable = "string " + predicate.Kind + " contract without a resolved predicate plan"
			return
		}
		predicates = append(predicates, predicate)
	}
	plan.Predicates = predicates
}

// recordStringLiteralContractConversion publishes the plan of a string literal
// converted into a constrained named string. The literal was already checked
// against every contract, so each one is proven and no runtime check remains.
// Rules: rules/types/contracts.md — §§ 5, 9, 12(1);
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 17.
func (a *Analyzer) recordStringLiteralContractConversion(call *ast.CallExpression, target, source Type) bool {
	if target.Kind != StringType || !hasContracts(target) || len(call.Arguments) != 1 {
		return false
	}
	if _, literal := call.Arguments[0].(*ast.StringLiteral); !literal {
		return false
	}
	carrier, ok := a.namedScalarCarrier(target)
	if !ok {
		return false
	}
	plan := ResolvedNamedContractConversion{SourceType: source, CarrierType: carrier, TargetType: target, ErrorType: a.types["ConversionError"]}
	a.recordStringContractConversion(&plan, source)
	plan.ContractProofs = namedContractProofs(plan, nil)
	if plan.Unavailable == "" {
		for index := range plan.ContractProofs {
			plan.ContractProofs[index].Class = ContractProvenTrue
		}
	}
	a.resolvedNamedContractConversions[call] = plan
	return true
}
