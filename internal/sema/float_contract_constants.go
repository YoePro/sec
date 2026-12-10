package sema

import (
	"math"

	"sec/internal/ast"
)

// floatContractConstant is the outcome of one associated float constant of a
// contract-constrained float type: the value, or why it is unavailable.
type floatContractConstant struct {
	Value       DefaultConstant
	Restriction string
}

// contractDerivedFloatConstant derives T.Min, T.Max, T.Epsilon, T.Infinity,
// T.NegativeInfinity and T.NaN of a constrained binary float from its
// effective contracts (inherited ones included):
//   - Min/Max are the least/greatest representable finite carrier values the
//     contracts admit: range endpoints round inward to the carrier lattice
//     (an exclusive maximum steps strictly below), several ranges intersect,
//     and a membership set selects its least/greatest admitted member;
//   - Epsilon keeps the carrier definition and exists only when it is admitted;
//   - a non-finite constant exists only when no range or finite contract
//     excludes it and every membership set names it (classified by spelling,
//     never by an ordered comparison with NaN).
//
// Rules: rules/library/core-library.md — § 9.4(6);
// rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md — § 7(1)–(5).
func contractDerivedFloatConstant(typ Type, member string) (floatContractConstant, bool) {
	bits := typ.FloatBits
	if typ.Kind != FloatType || (bits != 32 && bits != 64) {
		return floatContractConstant{}, false
	}
	maximum, epsilon := math.MaxFloat64, math.Ldexp(1, -52)
	if bits == 32 {
		maximum, epsilon = math.MaxFloat32, math.Ldexp(1, -23)
	}
	ranged, finite := false, false
	var memberships []MembershipContract
	for _, contract := range typ.Contracts {
		switch c := contract.(type) {
		case RangeContract:
			ranged = true
		case MarkerContract:
			finite = finite || c.Name == "finite"
		case MembershipContract:
			memberships = append(memberships, c)
		}
	}
	unavailable := func(restriction string) (floatContractConstant, bool) {
		return floatContractConstant{Restriction: restriction}, true
	}
	switch member {
	case "Infinity", "NegativeInfinity", "NaN":
		if ranged || finite {
			return unavailable("a range or finite contract excludes non-finite values")
		}
		spelling := map[string]string{"Infinity": "+Inf", "NegativeInfinity": "-Inf", "NaN": "NaN"}[member]
		for _, membership := range memberships {
			named := false
			for _, value := range membership.Values {
				if value.Exact == nil && value.Kind == FloatType && value.Lexeme == spelling {
					named = true
				}
			}
			if !named {
				return unavailable("its membership set does not contain " + member)
			}
		}
		value := map[string]float64{"Infinity": math.Inf(1), "NegativeInfinity": math.Inf(-1), "NaN": math.NaN()}[member]
		constant, _ := compileTimeFloatValue(value, bits)
		return floatContractConstant{Value: constant}, true
	case "Epsilon":
		constant, ok := binaryFloatConstant(epsilon, bits)
		if !ok || !defaultConstantSatisfies(typ, constant) {
			return unavailable("the carrier epsilon does not satisfy its contracts")
		}
		return floatContractConstant{Value: constant}, true
	case "Min", "Max":
	default:
		return floatContractConstant{}, false
	}
	if len(memberships) > 0 {
		var best *DefaultConstant
		for _, value := range memberships[0].Values {
			if value.Exact == nil || !defaultConstantSatisfies(typ, value) {
				continue
			}
			candidate := value
			if best == nil || member == "Min" && candidate.Exact.Cmp(best.Exact) < 0 || member == "Max" && candidate.Exact.Cmp(best.Exact) > 0 {
				best = &candidate
			}
		}
		if best == nil {
			return unavailable("no finite value admitted by its contracts")
		}
		return floatContractConstant{Value: *best}, true
	}
	lower, _ := binaryFloatConstant(-maximum, bits)
	upper, _ := binaryFloatConstant(maximum, bits)
	for _, contract := range typ.Contracts {
		c, ok := contract.(RangeContract)
		if !ok {
			continue
		}
		if c.ExactMin != nil {
			candidate, found := binaryFloatAtOrAbove(c.ExactMin, bits)
			if !found {
				return unavailable("its range admits no finite " + typeDisplayName(typ) + " value")
			}
			if candidate.Exact.Cmp(lower.Exact) > 0 {
				lower = candidate
			}
		}
		if c.ExactMax != nil {
			candidate, found := binaryFloatAtOrBelow(c.ExactMax, bits, c.Exclusive)
			if !found {
				return unavailable("its range admits no finite " + typeDisplayName(typ) + " value")
			}
			if candidate.Exact.Cmp(upper.Exact) < 0 {
				upper = candidate
			}
		}
	}
	result := lower
	if member == "Max" {
		result = upper
	}
	if lower.Exact.Cmp(upper.Exact) > 0 || !defaultConstantSatisfies(typ, result) {
		return unavailable("no finite value admitted by its contracts")
	}
	return floatContractConstant{Value: result}, true
}

// FloatAssociatedConstantOf returns the contract-derived value of an
// associated float constant read `T.Min`/`T.Max`/`T.Epsilon` on a
// constrained float type, as the canonical float literal spelling consumed
// by Semantic IR. Unconstrained reads have no entry: their value is the
// carrier constant.
// Rules: rules/library/core-library.md — § 9.4(6).
func (a *Analyzer) FloatAssociatedConstantOf(expr *ast.MemberExpression) (string, bool) {
	if a == nil || expr == nil {
		return "", false
	}
	value, ok := a.floatContractConstants[expr]
	return value.Lexeme, ok
}
