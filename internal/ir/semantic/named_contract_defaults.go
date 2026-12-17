package semantic

import (
	"fmt"
	"math/big"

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
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, target), nil
}

// verifyNamedArrayDefaultContracts independently checks the static contracts on
// a default's nominal wrapper. All array elements receive the same canonical
// element default, so unique permits only zero or one element. The existing
// array/default verifiers retain responsibility for element type/materialization.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 21;
// rules/types/contracts.md — §§ 9(4), 9(6)–(8), 12(1).
func verifyNamedArrayDefaultContracts(module *Module, named Type) error {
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
			holds = length.Cmp(big.NewInt(1)) <= 0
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
