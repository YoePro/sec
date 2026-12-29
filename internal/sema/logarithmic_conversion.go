package sema

import (
	"fmt"
	"math/big"

	"sec/internal/sema/constant"
)

// ConversionFailureInvalidDomain is a finite real input outside the
// mathematical domain of the conversion, such as the logarithm of a
// nonpositive linear quantity.
//
// Rules: rules/types/units.md — § 22.5(11)–(12).
const ConversionFailureInvalidDomain ConversionFailureKind = "InvalidDomain"

// UnitLogReference is the validated linear reference domain of a referenced
// logarithmic level, apart from the dimensionless coordinate unit. A
// reference-free ratio has none; it is never given an implicit 1.
//
// Rules: rules/types/units.md — §§ 22.1(3), 22.2(3)–(5), 22.4(2).
type UnitLogReference struct {
	// Canonical is the exact value times the linear Scale of Unit.
	Canonical     *big.Rat
	Value         *big.Rat
	Unit, Carrier string
	Dimension     Dimension
	Kind          string
}

// unitLogReference copies the retained Reference facts of a declaration.
// Rules: rules/types/units.md — § 22.2(5).
func unitLogReference(unit UnitDefinition) *UnitLogReference {
	if unit.Transform != LogarithmicUnitTransform || unit.ReferenceCanonical == nil {
		return nil
	}
	return &UnitLogReference{
		Canonical: cloneRat(unit.ReferenceCanonical), Value: cloneRat(unit.ReferenceValue),
		Unit: unit.ReferenceUnit, Carrier: unit.ReferenceCarrier,
		Dimension: unit.ReferenceDimension, Kind: unit.ReferenceKind,
	}
}

// LogarithmicPath names the mapping of a conversion with a logarithmic side.
type LogarithmicPath string

const (
	LogarithmicFromLinear   LogarithmicPath = "linear-to-logarithmic"
	LogarithmicToLinear     LogarithmicPath = "logarithmic-to-linear"
	LogarithmicLevelToLevel LogarithmicPath = "level-to-level"
	LogarithmicRatioToRatio LogarithmicPath = "ratio-to-ratio"
)

// logarithmicSide is one side of a conversion plan: a logarithmic coordinate
// (Base, Factor and Reference, 1 for a ratio mapping) or a linear one (Scale).
type logarithmicSide struct {
	base, factor, reference, scale *big.Rat
}

// LogarithmicConversion is the exact specialized transform of an explicit
// conversion whose mapping is not affine. Level and ratio conversions compose
// the coordinates directly, without a linear intermediate.
//
// Rules: rules/types/units.md — §§ 22.1(2)–(3), 22.3(1)–(4), 22.4(1).
type LogarithmicConversion struct {
	Path           LogarithmicPath
	source, target logarithmicSide
}

// logarithmicDomain is the linear quantity domain a unit measures.
// Rules: rules/types/units.md — § 22.2(3)–(4).
type logarithmicDomain struct {
	dimension   Dimension
	kind        string
	logarithmic bool
	referenced  bool
}

// logarithmicDomainOf reads the domain from a level's Reference, or from the
// dimension and Kind of a linear unit.
// Rules: rules/types/units.md — § 22.2(3)–(4).
func logarithmicDomainOf(unit UnitSemantics, dimension Dimension) logarithmicDomain {
	if unit.Transform != LogarithmicUnitTransform {
		return logarithmicDomain{dimension: dimension, kind: unit.Kind}
	}
	if unit.LogReference == nil {
		return logarithmicDomain{logarithmic: true}
	}
	return logarithmicDomain{dimension: unit.LogReference.Dimension, kind: unit.LogReference.Kind, logarithmic: true, referenced: true}
}

// logarithmicDomainMismatch explains why two units with at least one
// logarithmic transform share no linear quantity domain; an empty reason means
// they do. The coordinate units are dimensionless, so only the reference
// domains are compared.
//
// Rules: rules/types/units.md — §§ 22.2(3)–(4), 22.3(1)–(4), 37(6).
func logarithmicDomainMismatch(target, source UnitSemantics, targetDimension, sourceDimension Dimension) (reason, help string) {
	to, from := logarithmicDomainOf(target, targetDimension), logarithmicDomainOf(source, sourceDimension)
	if to.logarithmic && from.logarithmic && to.referenced != from.referenced {
		level, ratio := target, source
		if from.referenced {
			level, ratio = source, target
		}
		return fmt.Sprintf("%s is a level relative to %s, but %s is a ratio without Reference", unitDisplayName(level), logReferenceDisplay(level), unitDisplayName(ratio)),
			"A ratio has no physical reference and none is assumed. Convert through a unit that declares the Reference explicitly."
	}
	for _, side := range []UnitSemantics{target, source} {
		if side.Transform != LogarithmicUnitTransform && (side.Role == UnitPointRolePoint || side.Offset != nil && side.Offset.Sign() != 0) {
			return fmt.Sprintf("%s is a point with an origin, not a free linear quantity", unitDisplayName(side)),
				"Use a linear unit without Origin and Offset for the quantity."
		}
	}
	if !to.dimension.Equal(from.dimension) {
		return fmt.Sprintf("%s measures %s, but %s measures %s", unitDisplayName(source), logDomainDisplay(source, from), unitDisplayName(target), logDomainDisplay(target, to)),
			"Use a unit whose Reference or Dimension describes the same linear quantity."
	}
	if to.kind != "" && from.kind != "" && to.kind != from.kind && !to.dimension.IsZero() {
		return fmt.Sprintf("%s measures %s, but %s measures %s", unitDisplayName(source), logDomainDisplay(source, from), unitDisplayName(target), logDomainDisplay(target, to)),
			"Different known Kinds are not bridged by an equal dimension. Use a unit of the same Kind or a declared conversion function."
	}
	return "", ""
}

// linearConversionMismatch names the first condition that two linear or affine
// units fail: dimension, point role or origin, with a correction.
//
// Rules: rules/types/units.md — §§ 21.1(4)–(5), 23, 37(1), 37(6).
func linearConversionMismatch(target, source UnitSemantics, targetDimension, sourceDimension Dimension) (reason, help string) {
	if !targetDimension.Equal(sourceDimension) {
		return fmt.Sprintf("%s measures dimension %s, but %s measures dimension %s", quantityUnitDisplay(source), CanonicalDimensionDisplay(sourceDimension), quantityUnitDisplay(target), CanonicalDimensionDisplay(targetDimension)),
			"A conversion never changes what is measured. Use units of the same dimension, or multiply or divide by a quantity that supplies the missing one."
	}
	if !unitRoleCompatible(target, source) {
		point, difference := source, target
		if target.Role == UnitPointRolePoint {
			point, difference = target, source
		}
		return fmt.Sprintf("%s is a point relative to %s, but %s is a difference or a free quantity", quantityUnitDisplay(point), point.Origin, quantityUnitDisplay(difference)),
			"Subtract two points to get a difference, or add a difference to a point."
	}
	origin := func(unit UnitSemantics) string {
		if unit.Origin == "" {
			return "no declared origin"
		}
		return "origin " + unit.Origin
	}
	return fmt.Sprintf("%s has %s, but %s has %s", quantityUnitDisplay(source), origin(source), quantityUnitDisplay(target), origin(target)),
		"Points convert only within one declared Origin. Use a unit with the same Origin."
}

// quantityUnitDisplay names a unit, or says that a value has none.
// Rules: rules/types/units.md — § 37(2).
func quantityUnitDisplay(unit UnitSemantics) string {
	if unit.Named == "" && unit.Source == "" {
		return "a value without unit"
	}
	return unitDisplayName(unit)
}

// unitDisplayName spells a unit reference `<U>` for a diagnostic.
// Rules: rules/types/units.md — § 37(2).
func unitDisplayName(unit UnitSemantics) string {
	name := unit.Named
	if name == "" {
		name = unit.Source
	}
	return "<" + name + ">"
}

// logReferenceDisplay spells a Reference with its value and unit.
// Rules: rules/types/units.md — § 37(6).
func logReferenceDisplay(unit UnitSemantics) string {
	reference := unit.LogReference
	if reference == nil {
		return "no Reference"
	}
	text := reference.Value.RatString()
	if exact, _, ok := constant.NearestDecimalText(reference.Value, 128); ok {
		text = exact
	}
	if reference.Unit != "" {
		text += "<" + reference.Unit + ">"
	}
	return "Reference " + text
}

// logDomainDisplay names the dimension and Kind of a linear domain.
// Rules: rules/types/units.md — § 37(6).
func logDomainDisplay(unit UnitSemantics, domain logarithmicDomain) string {
	text := "dimension " + CanonicalDimensionDisplay(domain.dimension)
	if domain.kind != "" {
		text += ", Kind " + domain.kind
	}
	if domain.logarithmic {
		text += " (" + logReferenceDisplay(unit) + ")"
	}
	return text
}

// unitTransform is the exact coordinate mapping of an explicit conversion:
// affine (target = source*Factor + Offset) or logarithmic.
//
// Rules: rules/types/units.md — §§ 21.1, 22.3, 22.4(1).
type unitTransform struct {
	factor, offset *big.Rat
	logarithmic    *LogarithmicConversion
}

// explicitUnitTransform resolves the mapping between two compatible units.
// Two logarithmic units whose base ratio and reference ratio have rational
// logarithms relate affinely, such as dBm to dBW (l - 30); every other
// logarithmic pair keeps its specialized transform. Implicit conversion never
// uses it (§ 22.3(6)).
//
// Rules: rules/types/units.md — §§ 21.1, 22.3(1)–(6), 22.5(3).
func explicitUnitTransform(source, target UnitSemantics) (unitTransform, bool) {
	if factor, offset, ok := unitConversionCoordinates(source, target); ok {
		return unitTransform{factor: factor, offset: offset}, true
	}
	from, fromLogarithmic, okFrom := logarithmicSideOf(source)
	to, toLogarithmic, okTo := logarithmicSideOf(target)
	if !okFrom || !okTo {
		return unitTransform{}, false
	}
	conversion := &LogarithmicConversion{source: from, target: to}
	switch {
	case !fromLogarithmic:
		conversion.Path = LogarithmicFromLinear
	case !toLogarithmic:
		conversion.Path = LogarithmicToLinear
	default:
		conversion.Path = LogarithmicRatioToRatio
		if source.LogReference != nil {
			conversion.Path = LogarithmicLevelToLevel
		}
		slope, slopeExact := constant.RationalLogarithm(from.base, to.base)
		shift, shiftExact := constant.RationalLogarithm(new(big.Rat).Quo(from.reference, to.reference), to.base)
		if slopeExact == constant.ExactRational && shiftExact == constant.ExactRational {
			factor := new(big.Rat).Mul(new(big.Rat).Quo(to.factor, from.factor), slope)
			return unitTransform{factor: factor, offset: new(big.Rat).Mul(to.factor, shift)}, true
		}
	}
	return unitTransform{logarithmic: conversion}, true
}

// logarithmicSideOf reads validated facts; incomplete metadata has no plan.
// Rules: rules/types/units.md — §§ 22.1(1), 22.4(2).
func logarithmicSideOf(unit UnitSemantics) (logarithmicSide, bool, bool) {
	one := big.NewRat(1, 1)
	if unit.Transform != LogarithmicUnitTransform {
		scale := unit.Scale
		if scale == nil {
			scale = one
		}
		return logarithmicSide{scale: scale}, false, scale.Sign() != 0 && unit.Role != UnitPointRolePoint
	}
	if unit.LogBase == nil || unit.LogBase.Sign() <= 0 || unit.LogBase.Cmp(one) == 0 || unit.LogFactor == nil || unit.LogFactor.Sign() == 0 {
		return logarithmicSide{}, true, false
	}
	side := logarithmicSide{base: unit.LogBase, factor: unit.LogFactor, reference: one}
	if unit.LogReference != nil {
		side.reference = unit.LogReference.Canonical
	} else if unit.Reference != "" {
		return logarithmicSide{}, true, false // An invalid Reference was diagnosed.
	}
	return side, true, side.reference.Sign() > 0
}

// inDomain reports q > 0 for the linear source of a logarithm. A logarithmic
// coordinate of either sign is always valid.
//
// Rules: rules/types/units.md — §§ 22.1(2), 22.1(4), 22.3(1).
func (t unitTransform) inDomain(value *big.Rat) bool {
	return t.logarithmic == nil || t.logarithmic.Path != LogarithmicFromLinear ||
		value.Sign()*t.logarithmic.source.scale.Sign() > 0
}

// exact evaluates the transform of a value in its domain as one mathematical
// expression, deciding whether the result is rational.
//
// Rules: rules/types/units.md — §§ 22.1(2)–(3), 22.3(3)–(4), 22.5(1)–(3).
func (t unitTransform) exact(value *big.Rat) (*big.Rat, constant.Exactness) {
	if t.logarithmic == nil {
		result := new(big.Rat).Mul(value, t.factor)
		return result.Add(result, t.offset), constant.ExactRational
	}
	source, target := t.logarithmic.source, t.logarithmic.target
	switch t.logarithmic.Path {
	case LogarithmicFromLinear:
		quantity := new(big.Rat).Quo(new(big.Rat).Mul(value, source.scale), target.reference)
		logarithm, exactness := constant.RationalLogarithm(quantity, target.base)
		if exactness != constant.ExactRational {
			return nil, exactness
		}
		return logarithm.Mul(logarithm, target.factor), exactness
	case LogarithmicToLinear:
		power, exactness := constant.RationalPower(source.base, new(big.Rat).Quo(value, source.factor))
		if exactness != constant.ExactRational {
			return nil, exactness
		}
		power = new(big.Rat).Mul(power, source.reference)
		return power.Quo(power, target.scale), exactness
	}
	// l_t = F_t * log_Bt((R_s/R_t) * B_s^(p/q)) with l_s/F_s = p/q; the q-th
	// power of the argument is rational.
	ratio := new(big.Rat).Quo(source.reference, target.reference)
	exponent := new(big.Rat).Quo(value, source.factor)
	if exponent.Sign() == 0 {
		logarithm, exactness := constant.RationalLogarithm(ratio, target.base)
		if exactness != constant.ExactRational {
			return nil, exactness
		}
		return logarithm.Mul(logarithm, target.factor), exactness
	}
	slope, slopeExact := constant.RationalLogarithm(source.base, target.base)
	shift, shiftExact := constant.RationalLogarithm(ratio, target.base)
	if slopeExact == constant.ExactnessUnresolved || shiftExact == constant.ExactnessUnresolved {
		return nil, constant.ExactnessUnresolved
	}
	if slopeExact == constant.ExactRational && shiftExact == constant.ExactRational {
		result := new(big.Rat).Add(shift, new(big.Rat).Mul(exponent, slope))
		return result.Mul(result, target.factor), constant.ExactRational
	}
	if (slopeExact == constant.ExactRational) != (shiftExact == constant.ExactRational) {
		return nil, constant.Irrational // rational + irrational
	}
	degree := new(big.Rat).SetInt(exponent.Denom())
	left, leftExact := constant.RationalPower(ratio, degree)
	right, rightExact := constant.RationalPower(source.base, new(big.Rat).SetInt(exponent.Num()))
	if leftExact != constant.ExactRational || rightExact != constant.ExactRational {
		return nil, constant.ExactnessUnresolved
	}
	logarithm, exactness := constant.RationalLogarithm(new(big.Rat).Mul(left, right), target.base)
	if exactness != constant.ExactRational {
		return nil, exactness
	}
	logarithm.Quo(logarithm, degree)
	return logarithm.Mul(logarithm, target.factor), exactness
}

// position returns a rational on the same side of every multiple of
// 1/divisor as the proven irrational result, from certified enclosures. The
// second result is +1 or -1 when the magnitude lies beyond the compile-time
// bound: too large, or a nonzero value of tiny magnitude.
//
// Rules: rules/types/units.md — §§ 22.3(3), 22.5(1)–(3).
func (t unitTransform) position(value *big.Rat, divisor int64) (*big.Rat, int, bool) {
	enclose, extreme := t.enclosure(value)
	result, ok := constant.SeparateBoundaries(divisor, enclose)
	return result, *extreme, ok
}

// enclosure returns the certified enclosures of the result at rising precision.
// When the magnitude of an exponential lies beyond the compile-time bound the
// function fails, and the second result says whether it is too large (+1) or a
// nonzero value of tiny magnitude (-1).
//
// Rules: rules/types/units.md — §§ 22.3(3), 22.5(1)–(3).
func (t unitTransform) enclosure(value *big.Rat) (func(precision uint) (constant.Enclosure, bool), *int) {
	source, target := t.logarithmic.source, t.logarithmic.target
	extreme := 0
	return func(precision uint) (constant.Enclosure, bool) {
		logarithm := func(of *big.Rat) constant.Enclosure { return constant.NaturalLogarithm(of, precision) }
		switch t.logarithmic.Path {
		case LogarithmicFromLinear:
			quantity := new(big.Rat).Quo(new(big.Rat).Mul(value, source.scale), target.reference)
			return logarithm(quantity).Scale(target.factor).Quotient(logarithm(target.base))
		case LogarithmicToLinear:
			magnitude := new(big.Rat).Quo(source.reference, new(big.Rat).Abs(target.scale))
			exponent := logarithm(source.base).Scale(new(big.Rat).Quo(value, source.factor)).Add(logarithm(magnitude))
			power, direction, bounded := constant.Exponential(exponent, precision)
			if !bounded {
				extreme = direction
				return constant.Enclosure{}, false
			}
			return power.Scale(new(big.Rat).SetInt64(int64(target.scale.Sign()))), true
		}
		ratio := new(big.Rat).Quo(source.reference, target.reference)
		sum := logarithm(ratio).Add(logarithm(source.base).Scale(new(big.Rat).Quo(value, source.factor)))
		return sum.Scale(target.factor).Quotient(logarithm(target.base))
	}, &extreme
}
