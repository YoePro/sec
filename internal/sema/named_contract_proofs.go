package sema

import (
	"math/big"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// ContractProofClass separates established value facts from runtime obligations
// and missing implementation facts. An unavailable check never proves success.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 17.
type ContractProofClass string

const (
	ContractProvenTrue            ContractProofClass = "ProvenTrue"
	ContractProvenFalse           ContractProofClass = "ProvenFalse"
	ContractRuntimeCheck          ContractProofClass = "RuntimeCheck"
	ContractUnavailableDependency ContractProofClass = "UnavailableDependency"
)

// ResolvedContractProof retains one effective contract's position and original
// declaration token even when no runtime predicate is required. EffectiveIndex
// refers to the canonical effective sequence, not a renumbered public payload.
// Runtime payload indices remain those of ResolvedContractPredicate.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 17.
type ResolvedContractProof struct {
	Kind           string
	EffectiveIndex int
	Origin         ResolvedContractOrigin
	Source         lexer.Token
	Class          ContractProofClass
	Unavailable    string
}

// publishNamedContractProofs records proof facts while Sema still owns constant
// bindings. Only its canonical integer constant/satisfaction and fixed-extent
// queries establish static facts; no builder or read-only query evaluates AST.
// Runtime operand plans are retained. The builder may elide only the matching
// true proof, without renumbering later failures or suppressing an intrinsic
// conversion.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–13, 17;
// rules/types/contracts.md — §§ 9, 12, 13.1.
func (a *Analyzer) publishNamedContractProofs(call *ast.CallExpression, plan ResolvedNamedContractConversion) {
	var constant *big.Int
	if len(call.Arguments) == 1 {
		constant, _ = a.integerConstantValue(call.Arguments[0])
	}
	plan.ContractProofs = namedContractProofs(plan, constant)
	if plan.Unavailable == "" && len(call.Arguments) == 1 {
		if value, known := a.constantAggregateConversion(plan.TargetType, call.Arguments[0]); known {
			for index, contract := range plan.TargetType.Contracts {
				single := plan.TargetType
				single.Contracts = []Contract{contract}
				plan.ContractProofs[index].Class, plan.ContractProofs[index].Unavailable = ContractProvenFalse, ""
				if aggregateDefaultSatisfies(single, value) {
					plan.ContractProofs[index].Class = ContractProvenTrue
				}
			}
		}
	}
	for _, proof := range plan.ContractProofs {
		if proof.Class != ContractProvenFalse {
			continue
		}
		token := expressionToken(call.Arguments[0])
		reported := false
		for _, err := range a.errors {
			if err.ID == diagnostics.ValueViolatesContract && err.File == token.File && err.Line == token.Line && err.Column == token.Column {
				reported = true
				break
			}
		}
		if !reported {
			a.addContractError(token, plan.TargetType.Contracts[proof.EffectiveIndex], diagnostics.ValueViolatesContract,
				"use a value satisfying every contract of the named type",
				"known value violates %s contract of %s", proof.Kind, typeDisplayName(plan.TargetType))
		}
		break
	}
	a.resolvedNamedContractConversions[call] = plan
}

// namedContractProofs classifies each effective condition using resolved facts,
// never by reinterpreting a source expression or making unavailable work pass.
// The result is deliberately conservative: a runtime condition may stay checked
// even if a future proof engine could establish that it is redundant.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 14, 17.
func namedContractProofs(plan ResolvedNamedContractConversion, constant *big.Int) []ResolvedContractProof {
	proofs := make([]ResolvedContractProof, 0, len(plan.TargetType.Contracts))
	length, fixed := FixedArrayLength(plan.CarrierType)
	for index, contract := range plan.TargetType.Contracts {
		proof := ResolvedContractProof{Kind: contractProofKind(contract), EffectiveIndex: index, Source: contractSource(contract)}
		proof.Origin, _ = ResolvedContractOriginOf(plan.TargetType, index)
		switch {
		case plan.Unavailable != "":
			proof.Class, proof.Unavailable = ContractUnavailableDependency, plan.Unavailable
		case constant != nil && (isBuiltinConversionInteger(plan.CarrierType) || plan.CarrierType.Name == "byte"):
			proof.Class = integerContractProof(plan.CarrierType, contract, constant)
		case fixed && plan.CarrierType.Kind == ArrayType:
			switch c := contract.(type) {
			case LengthContract:
				if c.Value == nil {
					proof.Class, proof.Unavailable = ContractUnavailableDependency, "fixed extent contract has no resolved length"
				} else if knownLengthSatisfiesContract(length, c) {
					proof.Class = ContractProvenTrue
				} else {
					proof.Class = ContractProvenFalse
				}
			case MembershipContract:
				proof.Class = ContractRuntimeCheck
			case MarkerContract:
				switch c.Name {
				case "notEmpty":
					if length.Sign() > 0 {
						proof.Class = ContractProvenTrue
					} else {
						proof.Class = ContractProvenFalse
					}
				case "unique":
					if length.Cmp(big.NewInt(1)) <= 0 {
						proof.Class = ContractProvenTrue
					} else {
						proof.Class = ContractRuntimeCheck
					}
				}
			}
		default:
			for _, predicate := range plan.Predicates {
				if predicate.EffectiveIndex == index {
					proof.Class = ContractRuntimeCheck
					if predicate.Kind == "MultipleOf" && predicate.Divisor != nil && new(big.Int).Abs(predicate.Divisor).Cmp(big.NewInt(1)) == 0 {
						proof.Class = ContractProvenTrue
					}
					break
				}
			}
		}
		if proof.Class == "" {
			proof.Class, proof.Unavailable = ContractUnavailableDependency, "contract has no resolved predicate or static proof"
		}
		if proof.Class == ContractUnavailableDependency && proof.Unavailable == "" {
			proof.Unavailable = "contract operands are not resolved for a static proof"
		}
		proofs = append(proofs, proof)
	}
	return proofs
}

// contractProofKind names the canonical family without parsing source text.
// Rules: rules/types/contracts.md — §§ 4–10, 13.1.
func contractProofKind(contract Contract) string {
	switch c := contract.(type) {
	case RangeContract:
		return "Range"
	case MembershipContract:
		return "In"
	case MultipleOfContract:
		return "MultipleOf"
	case LengthContract:
		if c.Name != "" {
			return strings.ToUpper(c.Name[:1]) + c.Name[1:]
		}
	case MarkerContract:
		if c.Name != "" {
			return strings.ToUpper(c.Name[:1]) + c.Name[1:]
		}
	case RegexContract:
		return "Regex"
	case ScaleContract:
		return "Scale"
	}
	return "Unknown"
}

// ContractKindName is the canonical family name of a contract.
// Rules: rules/types/contracts.md — §§ 4–10, 13.1.
func ContractKindName(contract Contract) string { return contractProofKind(contract) }

// integerContractProof uses canonical satisfaction only when the resolved
// contract's complete operands exist; ignored/unknown clauses are not proofs.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9, 14, 17;
// rules/types/contracts.md — §§ 4–7.
func integerContractProof(carrier Type, contract Contract, value *big.Int) ContractProofClass {
	switch c := contract.(type) {
	case RangeContract:
		if c.Min == nil && c.MinLexeme != "" || c.Max == nil && c.MaxLexeme != "" {
			return ContractUnavailableDependency
		}
	case MembershipContract:
		for _, member := range c.Values {
			if member.Integer == nil {
				return ContractUnavailableDependency
			}
		}
	case MultipleOfContract:
		if c.Value == nil || c.Value.Sign() == 0 {
			return ContractUnavailableDependency
		}
	case MarkerContract:
		if c.Name != "odd" && c.Name != "even" {
			return ContractUnavailableDependency
		}
	default:
		return ContractUnavailableDependency
	}
	carrier.Contracts = []Contract{contract}
	if defaultConstantSatisfies(carrier, DefaultConstant{Kind: carrier.Kind, Integer: value}) {
		return ContractProvenTrue
	}
	return ContractProvenFalse
}
