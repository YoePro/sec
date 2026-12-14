package sema

import (
	"math/big"

	"sec/internal/ast"
)

// FixedScaleMemberPlan is the MD-049 § 12(7) construction plan of one call
// of a T-producing inherited member on a fixed-scale decimal T.
//
//   - Selection: Min, Max and Clamp return one of their T operands
//     unchanged, which is already a proven T; nothing is constructed.
//   - Proven: the type-level contracts make an invalid result impossible
//     (for example Floor of a T whose range bounds are whole numbers), so the
//     result needs no runtime check.
//   - Otherwise the result is placed exactly on T's grid (PrecisionExhausted
//     when the coefficient does not fit) and Checks run in canonical source
//     order; a failure follows the checked-operation panic rules, as for
//     T op T. Unavailable names a contract the checks cannot express, which
//     lowering keeps as a named boundary rather than an unchecked T.
//
// Abs keeps its OverflowError channel for the coefficient minimum; the plan
// covers only the grid and contract checks.
//
// Rules:
//   - rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(1), 12(4), 12(7)
//   - rules/library/core-library.md — §§ 10.2(4), (6), (7); 10A(3)
type FixedScaleMemberPlan struct {
	Method      string
	Scale       int32
	Selection   bool
	Proven      bool
	Checks      []FixedScaleDecimalCheck
	Unavailable string
}

// FixedScaleMemberPlanOf returns the recorded plan of a member call.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md §§12(1),12(4),12(7); rules/library/core-library.md §§10.2(4),(6),(7),10A(3).
func (a *Analyzer) FixedScaleMemberPlanOf(call *ast.CallExpression) (FixedScaleMemberPlan, bool) {
	if a == nil || call == nil {
		return FixedScaleMemberPlan{}, false
	}
	plan, ok := a.fixedScaleMemberPlans[call]
	return plan, ok
}

// recordFixedScaleMemberPlan records the fixed-scale construction decision for one checked member call.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md §§12(1),12(4),12(7); rules/library/core-library.md §§10.2(4),(6),(7),10A(3).
func (a *Analyzer) recordFixedScaleMemberPlan(call *ast.CallExpression, typ Type, method string) {
	if a.fixedScaleMemberPlans == nil {
		a.fixedScaleMemberPlans = map[*ast.CallExpression]FixedScaleMemberPlan{}
	}
	a.fixedScaleMemberPlans[call] = fixedScaleMemberPlan(typ, method)
}

// fixedScaleMemberPlan decides selection, static proof or checked
// construction for method on the fixed-scale type typ.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md §§12(1),12(4),12(7); rules/library/core-library.md §§10.2(4),(6),(7),10A(3).
func fixedScaleMemberPlan(typ Type, method string) FixedScaleMemberPlan {
	scale, _ := fixedDecimalScaleContract(typ)
	plan := FixedScaleMemberPlan{Method: method, Scale: scale.Value}
	switch method {
	case "Min", "Max", "Clamp":
		plan.Selection, plan.Proven = true, true
		return plan
	}
	checks, unavailable := FixedScaleDecimalChecksOf(typ)
	if unavailable == "" {
		switch method {
		case "Floor", "Ceiling", "Truncate", "Round":
			plan.Proven = integralRoundingStaysValid(method, scale.Value, checks)
		case "Abs":
			plan.Proven = absoluteValueStaysValid(checks)
		}
	} else if method != "Abs" && scale.Value <= 0 {
		// Every value of a non-positive scale is already a whole number, so
		// the integral roundings are the identity whatever the contracts.
		plan.Proven = true
	}
	if !plan.Proven {
		plan.Checks, plan.Unavailable = checks, unavailable
	}
	return plan
}

// integralRoundingStaysValid proves that Floor, Ceiling, Truncate or Round
// of every valid T is again a valid T. With S <= 0 every value is a whole
// number and the rounding is the identity. Otherwise the result is a whole
// number between floor(v) and ceil(v) (Truncate: between 0 and v), so it
// satisfies a range whose bounds are whole numbers and a membership whose
// members are whole numbers. The coefficient cannot overflow when the
// direction the rounding moves is bounded by a contract (Truncate only
// shrinks the magnitude).
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md §§12(1),12(4),12(7); rules/library/core-library.md §§10.2(4),(6),(7),10A(3).
func integralRoundingStaysValid(method string, scale int32, checks []FixedScaleDecimalCheck) bool {
	if scale <= 0 {
		return true
	}
	unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	whole := func(coefficient *big.Int) bool {
		return new(big.Int).Rem(coefficient, unit).Sign() == 0
	}
	boundedBelow, boundedAbove := false, false
	for _, check := range checks {
		switch check.Kind {
		case "Range":
			if check.Low != nil {
				if !whole(check.Low) {
					return false
				}
				boundedBelow = true
			}
			if check.High != nil {
				if !whole(check.High) {
					return false
				}
				boundedAbove = true
			}
		case "In":
			for _, member := range check.Members {
				if !whole(member) {
					return false
				}
			}
			boundedBelow, boundedAbove = true, true
		default:
			return false
		}
	}
	switch method {
	case "Floor":
		return boundedBelow
	case "Ceiling":
		return boundedAbove
	case "Round":
		return boundedBelow && boundedAbove
	}
	return true
}

// absoluteValueStaysValid proves that |v| of every valid T is again a valid
// T: a range [L, H] is closed under Abs when L >= 0 (identity) or when
// both sides are bounded and -L <= H; a membership when it holds |m| for
// every member m. Abs keeps the scale, so the grid never changes.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md §§12(1),12(4),12(7); rules/library/core-library.md §§10.2(4),(6),(7),10A(3).
func absoluteValueStaysValid(checks []FixedScaleDecimalCheck) bool {
	for _, check := range checks {
		switch check.Kind {
		case "Range":
			if check.Low != nil && check.Low.Sign() >= 0 {
				continue
			}
			if check.Low == nil || check.High == nil || new(big.Int).Neg(check.Low).Cmp(check.High) > 0 {
				return false
			}
		case "In":
			members := map[string]bool{}
			for _, member := range check.Members {
				members[member.String()] = true
			}
			for _, member := range check.Members {
				if !members[new(big.Int).Abs(member).String()] {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}
