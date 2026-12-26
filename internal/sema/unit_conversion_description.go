package sema

import (
	"math/big"
	"strings"

	"sec/internal/ast"
)

// UnitConversionFact is one named fact of a resolved explicit unit conversion
// for tooling. Presenters neither derive nor repeat the conversion rules.
//
// Rules: rules/types/units.md — §§ 37(6), 38, 40(4).
type UnitConversionFact struct{ Name, Value string }

// DescribeUnitConversion explains the plan Sema chose for an explicit
// conversion of a quantity, with or without a RoundingMode. It reports false
// for an expression without a plan, including every rejected conversion.
//
// Rules: rules/types/units.md — §§ 22.4(1), 37(6), 38;
// rules/tooling/lsp.md — "Hover".
func (a *Analyzer) DescribeUnitConversion(expr ast.Expression) ([]UnitConversionFact, bool) {
	var source, target Type
	var transform unitTransform
	var failures []ConversionFailureKind
	constant, minimum, maximum := "", (*big.Int)(nil), (*big.Int)(nil)
	rounding := "none, the result is exact"
	if plan, ok := a.ExplicitUnitConversionOf(expr); ok {
		if plan.Literal {
			return nil, false
		}
		source, target, failures = plan.Source, plan.Target, plan.Failures
		transform = unitTransform{factor: plan.Factor, offset: plan.Offset, logarithmic: plan.Logarithmic}
		minimum, maximum = plan.Minimum, plan.Maximum
		if plan.Constant != nil {
			constant = ratDisplay(plan.Constant)
		}
	} else if plan, ok := a.RoundedConversionOf(expr); ok && (hasUnitSemantics(plan.Source) || hasUnitSemantics(plan.Target)) {
		source, target = plan.Source, plan.Target
		transform = unitTransform{factor: plan.Factor, offset: plan.Offset, logarithmic: plan.Logarithmic}
		minimum, maximum = plan.Minimum, plan.Maximum
		rounding = "RoundingMode." + plan.Mode + ", once, of the exact result"
		if plan.Checked {
			failures = a.CheckedConversionFailuresOf(expr)
		}
		if plan.Constant != nil {
			constant = plan.Constant.String()
		} else if exact, known := a.exactQuantityValue(expr); known {
			constant = ratDisplay(exact)
		}
	} else {
		return nil, false
	}
	facts := []UnitConversionFact{
		{"Conversion", typeDisplayName(source) + " to " + typeDisplayName(target)},
		{"Transform", transformDisplay(transform)},
	}
	for _, side := range []struct {
		name string
		typ  Type
	}{{"Source", source}, {"Target", target}} {
		if unit := effectiveUnitSemantics(side.typ); unit.Transform == LogarithmicUnitTransform {
			facts = append(facts, UnitConversionFact{side.name + " quantity", logDomainDisplay(unit, logarithmicDomainOf(unit, side.typ.Dimension))})
		}
	}
	facts = append(facts, UnitConversionFact{"Rounding", rounding})
	switch {
	case constant != "":
		facts = append(facts, UnitConversionFact{"Value", constant + " (known at compile time)"})
	case minimum != nil && maximum != nil:
		facts = append(facts, UnitConversionFact{"Range", minimum.String() + "..=" + maximum.String()})
	}
	if len(failures) != 0 {
		facts = append(facts, UnitConversionFact{"May fail with", conversionFailureList(failures) + " (requires try)"})
	}
	return facts, true
}

// transformDisplay spells the exact mapping of a coordinate x.
// Rules: rules/types/units.md — §§ 21.1, 22.1(2)–(3), 22.3(3)–(4).
func transformDisplay(transform unitTransform) string {
	if transform.logarithmic == nil {
		text := "x"
		if transform.factor.Cmp(big.NewRat(1, 1)) != 0 {
			text += " * " + ratDisplay(transform.factor)
		}
		if sign := transform.offset.Sign(); sign > 0 {
			text += " + " + ratDisplay(transform.offset)
		} else if sign < 0 {
			text += " - " + ratDisplay(new(big.Rat).Neg(transform.offset))
		}
		if text == "x" {
			return "x, the same coordinate"
		}
		return text
	}
	source, target := transform.logarithmic.source, transform.logarithmic.target
	quantity := func(side logarithmicSide) string {
		text := side.base.RatString() + "^(x / " + ratDisplay(side.factor) + ")"
		if side.reference.Cmp(big.NewRat(1, 1)) != 0 {
			text = ratDisplay(side.reference) + " * " + text
		}
		return text
	}
	var argument string
	switch transform.logarithmic.Path {
	case LogarithmicToLinear:
		text := quantity(source)
		if target.scale.Cmp(big.NewRat(1, 1)) != 0 {
			text += " / " + ratDisplay(target.scale)
		}
		return text
	case LogarithmicFromLinear:
		argument = "x"
		if source.scale.Cmp(big.NewRat(1, 1)) != 0 {
			argument += " * " + ratDisplay(source.scale)
		}
	default:
		argument = quantity(source)
	}
	if target.reference.Cmp(big.NewRat(1, 1)) != 0 {
		argument += " / " + ratDisplay(target.reference)
	}
	return strings.TrimSpace(ratDisplay(target.factor) + " * log base " + target.base.RatString() + " of (" + argument + ")")
}
