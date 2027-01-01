package semantic

import (
	"fmt"
	"math"
	"math/big"
	"slices"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildNamedArrayDefault materializes the canonical prevalidated fixed-array
// default in its carrier and then publishes the nominal value. The carrier
// builder retains compact construction and the element's resolved default;
// it cannot substitute a representation zero for a constrained element.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/types/default_values.md — §§ 4, 9(8), 28;
// rules/types/contracts.md — §§ 9(4), 9(6)–(8), 12(1).
func (fb *functionBuilder) buildNamedArrayDefault(typ sema.Type, resolution sema.DefaultResolution, loc Location) (builtValue, error) {
	if resolution.Kind != sema.ArrayDefault || sema.DefaultValueOf(typ).Kind == sema.NoDefault {
		return builtValue{}, fb.unsupported("unproved named array default for "+typ.Name, lexer.Token{File: loc.File, Line: loc.Line, Column: loc.Column})
	}
	if fb.owner.copyClassificationOf(typ) != sema.CopyTrivial || !fb.owner.triviallyDestructible(typ) {
		return builtValue{}, fb.unsupported("named array default requires a represented nominal ownership transfer", lexer.Token{File: loc.File, Line: loc.Line, Column: loc.Column})
	}
	carrier := typ
	for carrier.Named && carrier.NamedBase != nil {
		carrier = *carrier.NamedBase
	}
	if carrier.Named || carrier.Declared {
		return builtValue{}, fb.unsupported("unresolved named array default carrier for "+typ.Name, lexer.Token{File: loc.File, Line: loc.Line, Column: loc.Column})
	}
	if _, fixed := sema.FixedArrayLength(carrier); !fixed {
		return builtValue{}, fb.unsupported("named dynamic-array default requires its ownership/default plan", lexer.Token{File: loc.File, Line: loc.Line, Column: loc.Column})
	}
	value, err := fb.buildResolvedDefaultPlan(carrier, resolution, loc, true)
	if err != nil {
		return builtValue{}, err
	}
	target, err := fb.owner.internType(typ)
	if err != nil {
		return builtValue{}, err
	}
	if slices.ContainsFunc(typ.Contracts, func(contract sema.Contract) bool { _, in := contract.(sema.MembershipContract); return in }) {
		// Sema took the default from the list itself (contracts.md § 7(4)).
		op := Operation{Kind: OpNamedConstructValidated, Operands: []ValueID{value.id}, Location: loc}
		for index := range typ.Contracts {
			op.ContractSequence = append(op.ContractSequence, ContractSequenceEntry{EffectiveIndex: index, Kind: sema.ContractKindName(typ.Contracts[index]), Proof: ContractProofProvenTrue})
		}
		return fb.result(op, target), nil
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, target), nil
}

// verifyNamedArrayDefaultContracts independently checks the static contracts on
// a default's nominal wrapper. An implicit default gives every element the
// same value, so unique permits only zero or one element; an explicit one is
// proved from its distinct constant elements. The existing
// array/default verifiers retain responsibility for element type/materialization.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/types/contracts.md — §§ 9(4), 9(6)–(8), 12(1).
func verifyNamedArrayDefaultContracts(module *Module, op Operation, named Type, defs map[ValueID]Operation) error {
	carrier, ok := module.Types.Lookup(integerCarrierOf(module.Types, named.Base))
	if !ok || carrier.Kind != TypeArray {
		return fmt.Errorf("named array default has no fixed-array carrier")
	}
	length, ok := parseCanonicalArrayLength(carrier.Length)
	if !ok {
		return fmt.Errorf("named array default has no canonical extent")
	}
	for _, fact := range named.Contracts {
		holds := false
		switch fact.Kind {
		case "notEmpty":
			holds = length.Sign() > 0
		case "unique":
			holds = length.Cmp(big.NewInt(1)) <= 0 || distinctArrayConstant(op.Operands, defs)
		case "minLen", "maxLen", "exactLen":
			limit, valid := new(big.Int).SetString(fact.Length, 10)
			if valid && limit.Sign() >= 0 {
				switch fact.Kind {
				case "minLen":
					holds = length.Cmp(limit) >= 0
				case "maxLen":
					holds = length.Cmp(limit) <= 0
				case "exactLen":
					holds = length.Cmp(limit) == 0
				}
			}
		}
		if !holds {
			return fmt.Errorf("named array default of %s violates contract #%d %s", named.Identity, fact.DeclarationIndex, fact.Kind)
		}
	}
	return nil
}

// distinctArrayConstant reports whether the array value is constructed from
// scalar constants that are pairwise different.
// Rules: rules/types/contracts.md — § 9(8);
// rules/types/default_values.md — § 7(4).
func distinctArrayConstant(array []ValueID, defs map[ValueID]Operation) bool {
	if len(array) != 1 || defs[array[0]].Kind != OpArrayConstruct {
		return false
	}
	var seen []Operation
	for _, element := range defs[array[0]].Operands {
		constant := defs[element]
		for constant.Kind == OpNamedConvert && len(constant.Operands) == 1 {
			constant = defs[constant.Operands[0]]
		}
		for _, other := range seen {
			if !distinctScalarConstants(constant, other) {
				return false
			}
		}
		seen = append(seen, constant)
	}
	return true
}

// distinctScalarConstants reports whether two operations are constants of one
// kind with provably different values. Floats are compared by bits except for
// the equal signed zeros; NaN never proves anything.
// Rules: rules/types/contracts.md — §§ 9(8), 10.
func distinctScalarConstants(left, right Operation) bool {
	if left.Kind != right.Kind {
		return false
	}
	switch left.Kind {
	case OpConstInt:
		return left.Integer != nil && right.Integer != nil && left.Integer.Cmp(right.Integer) != 0
	case OpConstBool:
		return left.Bool != nil && right.Bool != nil && *left.Bool != *right.Bool
	case OpConstString:
		return left.String != right.String
	case OpConstFloat:
		if left.Float == nil || right.Float == nil || left.Float.Format != right.Float.Format {
			return false
		}
		number := func(value FloatConstant) float64 {
			if value.Format == 32 {
				return float64(math.Float32frombits(uint32(value.Bits)))
			}
			return math.Float64frombits(value.Bits)
		}
		a, b := number(*left.Float), number(*right.Float)
		return a < b || a > b
	}
	return false
}
