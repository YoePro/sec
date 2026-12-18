package sema

import (
	"fmt"
	"math/big"
)

// FixedScaleDecimalCheck is one value contract of a fixed-scale decimal type
// T, expressed on T's grid: a value of T is c × 10^(-S), so every check is a
// condition on the coefficient c. A Range check admits Low <= c <= High (a nil
// side is vacuous: the coefficient width already enforces it); a Membership
// check admits c in Members (members off the grid can never match and are
// left out). DeclarationIndex is the public ContractError ordinal: the
// contract's source position in its declaring type (its origin, so an
// inherited clause keeps its owner's ordinal and the scale clause counts in
// source order). FactIndex is its position among T's contracts without the
// scale clauses, which is the Semantic IR ContractFacts index. Kind is its
// ContractKind spelling.
// Rules: rules/types/contracts.md — §§ 4, 5, 16(4); rules/types/default_values.md — § 65A(2);
// rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(1), 12(4).
type FixedScaleDecimalCheck struct {
	Kind             string
	DeclarationIndex int
	FactIndex        int
	Low, High        *big.Int
	Members          []*big.Int
}

// FixedScaleDecimalChecksOf returns the value-contract checks a new value of
// the fixed-scale decimal type typ must pass after it is placed exactly on
// its grid (MD-049 § 12(4) step 4), in canonical source order. unavailable
// names a contract this form cannot express yet; the caller then keeps a
// named boundary instead of publishing an unchecked T.
func FixedScaleDecimalChecksOf(typ Type) ([]FixedScaleDecimalCheck, string) {
	scale, fixed := fixedDecimalScaleContract(typ)
	if !fixed {
		return nil, "type has no fixed decimal scale"
	}
	if scale.Value > maxFixedScaleMagnitude || scale.Value < -maxFixedScaleMagnitude {
		return nil, fmt.Sprintf("contract checks at scale %d beyond ±%d", scale.Value, maxFixedScaleMagnitude)
	}
	width := scale.Width
	if width == 0 {
		width = int(decimalCoefficientBits(typ))
	}
	limitMax, limitMin := decimalCoefficientLimits(width)
	lowest := new(big.Int).Neg(limitMin)
	var checks []FixedScaleDecimalCheck
	facts := 0
	for index, contract := range typ.Contracts {
		declaration := index
		if origin, ok := ResolvedContractOriginOf(typ, index); ok {
			declaration = origin.DeclarationIndex
		}
		switch c := contract.(type) {
		case ScaleContract:
			continue
		case RangeContract:
			check := FixedScaleDecimalCheck{Kind: "Range", DeclarationIndex: declaration, FactIndex: facts}
			if c.ExactMin != nil {
				if low := ratCeil(scaledRat(c.ExactMin, scale.Value)); low.Cmp(lowest) > 0 {
					check.Low = low
				}
			}
			if c.ExactMax != nil {
				scaled := scaledRat(c.ExactMax, scale.Value)
				high := ratFloor(scaled)
				if c.Exclusive {
					high = new(big.Int).Sub(ratCeil(scaled), big.NewInt(1))
				}
				if high.Cmp(limitMax) < 0 {
					check.High = high
				}
			}
			checks = append(checks, check)
			facts++
		case MembershipContract:
			check := FixedScaleDecimalCheck{Kind: "In", DeclarationIndex: declaration, FactIndex: facts}
			for _, member := range c.Values {
				if member.Exact == nil {
					return nil, "membership value without an exact decimal value"
				}
				scaled := scaledRat(member.Exact, scale.Value)
				if !scaled.IsInt() {
					continue
				}
				coefficient := new(big.Int).Set(scaled.Num())
				if coefficient.Cmp(lowest) < 0 || coefficient.Cmp(limitMax) > 0 {
					continue
				}
				check.Members = append(check.Members, coefficient)
			}
			checks = append(checks, check)
			facts++
		default:
			return nil, fmt.Sprintf("%T on a fixed-scale decimal", contract)
		}
	}
	return checks, ""
}
