package sema

import (
	"math/big"

	"sec/internal/ast"
)

// enumNominalConversionType types an explicit conversion between an enum and
// a named type over the same enum. Such a conversion never leaves the enum's
// value domain, so it has no EnumValueError: a constrained target checks its
// contracts and fails with ConversionError.Contract, and every other direction
// only changes nominal identity.
//
// Rules:
//   - rules/types/contracts.md — §§ 12, 13, 13.1
//   - rules/declarations/enums.md — "Conversions"
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–13, 29
func (a *Analyzer) enumNominalConversionType(call *ast.CallExpression, target, source Type) (Type, bool) {
	if target.Kind != EnumType || source.Kind != EnumType {
		return Type{}, false
	}
	if call == nil {
		return target, true
	}
	a.expressionTypes[call] = target
	delete(a.resolvedNamedContractConversions, call)
	delete(a.resolvedNamedConversions, call)
	carrier := a.namedRepresentation(target)
	switch {
	case hasContracts(target):
		runtime := a.runtimeContractConversion(call)
		if runtime {
			a.recordContractConversionEffect(call)
		}
		a.recordEnumContractConversion(call, target, source, carrier, runtime)
	case hasContracts(source) && sameConcreteType(target, carrier):
		if a.resolvedNamedConversions == nil {
			a.resolvedNamedConversions = map[*ast.CallExpression]ResolvedNamedConversion{}
		}
		a.resolvedNamedConversions[call] = ResolvedNamedConversion{SourceType: source, TargetType: target}
	}
	return target, true
}

// recordEnumContractConversion publishes the plan of a conversion into a
// constrained named enum: no intrinsic step, then each membership contract as
// the integer values of its members, so an alias matches every case of the
// same value. A constant argument was proved by checkNominalMembershipValue.
// Rules: rules/types/contracts.md — §§ 5, 12, 13.1; rules/declarations/enums.md — § 7;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–14.
func (a *Analyzer) recordEnumContractConversion(call *ast.CallExpression, target, source, carrier Type, runtime bool) {
	plan := ResolvedNamedContractConversion{SourceType: source, CarrierType: carrier, TargetType: target, ErrorType: a.types["ConversionError"]}
	if !sameConcreteType(source, carrier) {
		plan.Unavailable = "conversion from " + typeDisplayName(source) + " without first converting to " + typeDisplayName(carrier)
	}
	for index, contract := range target.Contracts {
		if plan.Unavailable != "" {
			break
		}
		membership, ok := contract.(MembershipContract)
		if !ok {
			plan.Unavailable = contractProofKind(contract) + " contract on an enum carrier"
			break
		}
		predicate := resolvedContractPredicate(target, index)
		predicate.Kind = "In"
		for _, member := range membership.Values {
			value, ok := EnumMemberInteger(target, member)
			if !ok {
				plan.Unavailable = "enum membership value without an integer value"
				break
			}
			predicate.Values = append(predicate.Values, value)
		}
		plan.Predicates = append(plan.Predicates, predicate)
	}
	a.publishNamedContractProofs(call, plan)
	if runtime || plan.Unavailable != "" {
		return
	}
	plan = a.resolvedNamedContractConversions[call]
	for index := range plan.ContractProofs {
		plan.ContractProofs[index].Class = ContractProvenTrue
	}
	a.resolvedNamedContractConversions[call] = plan
}

// EnumMemberInteger returns the integer value of an enum member recorded as a
// contract operand of typ; a string-backed enum has none.
// Rules: rules/types/contracts.md — § 5; rules/declarations/enums.md — § 7.
func EnumMemberInteger(typ Type, member DefaultConstant) (*big.Int, bool) {
	if member.Kind != EnumType || member.Nominal.Member == "" {
		return nil, false
	}
	declared, ok := typ.EnumConsts[member.Nominal.Member]
	if !ok || declared.Value == nil {
		return nil, false
	}
	return new(big.Int).Set(declared.Value), true
}

// constantEnumConversion reports an argument whose enum member is known at
// compile time, which checkNominalMembershipValue already decided.
// Rules: rules/types/contracts.md — § 12(1).
func (a *Analyzer) constantEnumConversion(target Type, argument ast.Expression) bool {
	if target.Kind != EnumType {
		return false
	}
	value, outcome := a.semanticCompileTimeConstantVisiting(argument, map[string]bool{}, target)
	return outcome == compileTimeEvaluated && defaultConstantCompatible(target, value)
}
