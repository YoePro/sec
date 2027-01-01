package semantic

import (
	"math/big"

	"sec/internal/sema"
)

// ContractCapability describes an implementation boundary, not a proof that a
// particular value satisfies a contract. StaticOnly requires Sema to discharge
// the predicate; it never authorizes emitting a successful runtime check.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14–17.
type ContractCapability struct {
	Kind       string
	Runtime    bool
	StaticOnly bool
	Dependency string
}

// NamedContractCapabilities returns a fresh, deterministic per-family map for
// the actual carrier representation. It reuses the track's scalar equality
// admission for Unique. Availability of ordinary slice/array operations alone
// does not establish named conversion, ownership or contract length plans.
// No source evaluation, type interning or proof elimination occurs here.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 14–16;
// rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md — § 9.
func NamedContractCapabilities(types *TypeTable, carrier TypeID) []ContractCapability {
	kinds := []string{"Range", "In", "Odd", "Even", "MultipleOf", "Finite", "MinLen", "MaxLen", "ExactLen", "NotEmpty", "MinByteLen", "MaxByteLen", "ExactByteLen", "Unique", "Regex"}
	result := make([]ContractCapability, len(kinds))
	var typ Type
	var known bool
	if types != nil {
		typ, known = types.Lookup(carrier)
	}
	for i, kind := range kinds {
		c := ContractCapability{Kind: kind, Dependency: "contract family has no resolved predicate for this carrier"}
		if !known {
			c.Dependency = "contract carrier is not represented"
		} else {
			switch typ.Kind {
			case TypeInt, TypeUint, TypeByte:
				switch kind {
				case "Range", "In", "Odd", "Even", "MultipleOf":
					c.Runtime, c.Dependency = true, ""
				}
			case TypeEnum:
				if kind == "In" {
					c.Runtime, c.Dependency = true, ""
				}
			case TypeFloat:
				if typ.BitWidth == 32 || typ.BitWidth == 64 {
					switch kind {
					case "Range", "In", "Finite":
						c.Runtime, c.Dependency = true, ""
					}
				} else {
					c.Dependency = "float contract requires a selected binary32/binary64 format"
				}
			case TypeArray:
				length, valid := new(big.Int).SetString(typ.Length, 10)
				if !valid || length.Sign() < 0 {
					c.Dependency = "fixed-array contract requires a resolved nonnegative extent"
					break
				}
				switch kind {
				case "MinLen", "MaxLen", "ExactLen", "NotEmpty":
					c.StaticOnly, c.Dependency = true, "fixed-array length contract requires Sema's extent proof"
				case "Unique":
					if length.Cmp(big.NewInt(1)) <= 0 {
						c.StaticOnly, c.Dependency = true, "fixed-array unique requires Sema's zero/single-element proof"
					} else if _, represented := contractElementEqualityCarrier(types, typ.Element); represented {
						c.Runtime, c.Dependency = true, ""
					} else {
						c.Dependency = "unique contract requires resolved direct-element semantic equality and represented nominal carrier reads"
					}
				}
			case TypeString:
				switch kind {
				case "MinLen", "MaxLen", "ExactLen", "NotEmpty", "MinByteLen", "MaxByteLen", "ExactByteLen", "In":
					c.Runtime, c.Dependency = true, ""
				}
			case TypeSharedSlice, TypeMutableSlice, TypeDynamicArray:
				c.Dependency = "collection contract requires named-carrier length/equality and failure-ownership plans"
			case TypeDecimal, TypeDecimal128:
				// A fixed-scale decimal type keeps its MD-049 grid plan; a
				// variable-scale carrier checks membership numerically.
				if kind == "In" {
					c.Runtime, c.Dependency = true, ""
				} else {
					c.Dependency = "decimal contract requires the resolved decimal predicate plan"
				}
			}
		}
		if kind == "Regex" {
			c.Runtime, c.StaticOnly, c.Dependency = false, false, "regex contract execution is undefined pending MD-010"
		}
		result[i] = c
	}
	return result
}

// namedContractReadiness preflights every recorded runtime predicate before
// source evaluation or CFG emission. A static-only capability cannot stand in
// for a missing Sema proof. Existing unavailable plan evidence takes priority.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–17, 18.
func namedContractReadiness(types *TypeTable, carrier TypeID, plan sema.ResolvedNamedContractConversion) string {
	if plan.Unavailable != "" {
		return plan.Unavailable
	}
	for index, proof := range plan.ContractProofs {
		if proof.EffectiveIndex != index {
			return "contract proof sequence is not in effective declaration order"
		}
		switch proof.Class {
		case sema.ContractProvenTrue, sema.ContractRuntimeCheck:
		case sema.ContractProvenFalse:
			return "statically invalid " + proof.Kind + " contract requires a source diagnostic"
		case sema.ContractUnavailableDependency:
			return proof.Kind + ": " + proof.Unavailable
		default:
			return "unknown contract proof class"
		}
	}
	capabilities := NamedContractCapabilities(types, carrier)
	typ, known := types.Lookup(carrier)
	if !known {
		return "contract carrier is not represented"
	}
	for _, predicate := range plan.Predicates {
		if predicate.Kind == "In" && (typ.Kind == TypeUnion && len(predicate.Variants) != 0 || len(predicate.Members) != 0 && predicate.Equality != nil) {
			continue
		}
		var capability *ContractCapability
		for i := range capabilities {
			if capabilities[i].Kind == predicate.Kind {
				capability = &capabilities[i]
				break
			}
		}
		if capability == nil {
			return "unknown contract predicate " + predicate.Kind
		}
		if !capability.Runtime && (predicate.Kind != "Unique" || predicate.Equality == nil || typ.Kind != TypeArray) {
			return predicate.Kind + ": " + capability.Dependency
		}
		if typ.Kind == TypeFloat && predicate.FormatBits != typ.BitWidth || typ.Kind != TypeFloat && predicate.FormatBits != 0 {
			return predicate.Kind + ": predicate format does not match the carrier"
		}
		if typ.Kind == TypeString && predicate.Kind == "In" {
			if len(predicate.Texts) == 0 {
				return "In: missing resolved text members"
			}
			continue
		}
		if typ.Kind == TypeString && predicate.Kind != "NotEmpty" && (predicate.Length == nil || predicate.Length.Sign() < 0) {
			return predicate.Kind + ": missing resolved nonnegative length bound"
		}
		if predicate.Kind == "MultipleOf" && (predicate.Divisor == nil || predicate.Divisor.Sign() == 0) {
			return "MultipleOf: missing resolved nonzero divisor"
		}
	}
	return ""
}

// namedContractPredicateProven permits only the recorded true proof of this
// exact effective condition to suppress CFG construction. No ordinal is changed
// and source/intrinsic conversion still runs before the predicate sequence.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 11–13, 17–18.
func namedContractPredicateProven(plan sema.ResolvedNamedContractConversion, predicate sema.ResolvedContractPredicate) bool {
	for _, proof := range plan.ContractProofs {
		if proof.EffectiveIndex == predicate.EffectiveIndex && proof.Kind == predicate.Kind {
			return proof.Class == sema.ContractProvenTrue
		}
	}
	return false
}
