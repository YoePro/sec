package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema/constant"
)

// RoundedConversionPlan is the compiler-resolved explicit numeric or unit
// conversion with a RoundingMode (MD-047): result = round(value * Factor +
// Offset) by Mode, applied exactly once to the exact mathematical value, then
// checked against the target carrier. Proof says why no runtime check is
// needed; a Checked plan fails with ConversionError.OutOfRange under try,
// and a binary-float source first with NonFinite.
//
// Rules:
//   - rules/types/units.md — "Explicit rounding"
//   - rules/library/core-library.md — § 10.3 "Rounding modes"
type RoundedConversionPlan struct {
	Source, Target Type
	Mode           string
	Factor, Offset *big.Rat
	// Logarithmic is the exact transform when it is not affine; Factor and
	// Offset are then nil (units.md §§ 22.3, 22.5(2)).
	Logarithmic *LogarithmicConversion
	// Constant is the rounded result of a compile-time constant source for an
	// integer target, Decimal the (coefficient, scale) of a decimal one and
	// Value the exact value of a binary-float one, -0.0 with NegativeZero.
	Constant     *big.Int
	Decimal      *DecimalValue
	Value        *big.Rat
	NegativeZero bool
	// FixedScale is the declared scale of a fixed-scale decimal target: the
	// one rounding places the exact value on that grid (contracts.md § 16).
	FixedScale *int32
	// Minimum and Maximum bound a proven integer-domain conversion.
	Minimum, Maximum *big.Int
	Checked          bool
}

// RoundedConversionOf returns the rounding plan of an explicit conversion.
func (a *Analyzer) RoundedConversionOf(call ast.Expression) (RoundedConversionPlan, bool) {
	if a == nil || call == nil {
		return RoundedConversionPlan{}, false
	}
	plan, ok := a.roundedConversions[call]
	return plan, ok
}

// isRoundingModeArgument recognizes the second argument of a rounded
// conversion syntactically, so a factor-provided unit conversion keeps its
// own path.
func (a *Analyzer) isRoundingModeArgument(expr ast.Expression) bool {
	member, ok := expr.(*ast.MemberExpression)
	if !ok {
		return false
	}
	path, ok := typePathFromExpression(member.Object)
	if !ok {
		return false
	}
	_, declared := a.types["RoundingMode"]
	return declared && a.resolveTypeName(path) == "RoundingMode"
}

// inferRoundedConversion implements `T(value, RoundingMode.M)` and
// `T<U>(value, RoundingMode.M)`; expr is the call or conversion node that keys
// the plan. Contracts of the target follow the rounding and range check.
// Rules: rules/types/units.md — § 30; rules/types/contracts.md — §§ 12–13.
func (a *Analyzer) inferRoundedConversion(expr ast.Expression, valueExpr, modeExpr ast.Expression, target Type) (Type, expressionValue) {
	if call, ok := expr.(*ast.CallExpression); ok {
		delete(a.resolvedNamedContractConversions, call)
	}
	result, display := a.planRoundedConversion(expr, valueExpr, modeExpr, target)
	if result.Kind != InvalidType && !a.finishRoundedContracts(expr, valueExpr, result) {
		return Type{Kind: InvalidType}, display
	}
	return result, display
}

// planRoundedConversion resolves the unit transform, the single rounding and
// the intrinsic failures of a rounded conversion.
// Rules: rules/types/units.md — §§ 22.5, 30.
func (a *Analyzer) planRoundedConversion(expr ast.Expression, valueExpr, modeExpr ast.Expression, target Type) (Type, expressionValue) {
	display := expressionValue{Display: expr.String()}
	invalid := Type{Kind: InvalidType}
	delete(a.roundedConversions, expr)
	delete(a.checkedConversions, expr)
	delete(a.fallibleConversionRelations, expr)
	token := expressionToken(expr)
	mode, ok := a.roundingModeArgument(modeExpr)
	source, _ := a.inferExpression(valueExpr)
	if !ok || source.Kind == InvalidType {
		return invalid, display
	}
	if !isNumericType(source) || !isNumericType(target) || !a.canExplicitConvert(target, source) {
		a.addErrorAtToken(token, "cannot convert %s to %s", typeDisplayName(source), typeDisplayName(target))
		return invalid, display
	}
	if (hasUnitSemantics(target) || hasUnitSemantics(source)) && !a.validateExplicitUnitConversion(token, target, source) {
		return invalid, display
	}
	factor, offset := big.NewRat(1, 1), big.NewRat(0, 1)
	if hasUnitSemantics(target) && hasUnitSemantics(source) {
		transform, coordinates := explicitUnitTransform(effectiveUnitSemantics(source), effectiveUnitSemantics(target))
		if !coordinates {
			a.addErrorAtToken(token, "cannot convert %s to %s: the units have no fixed relation", typeDisplayName(source), typeDisplayName(target))
			return invalid, display
		}
		if transform.logarithmic != nil {
			if !a.resolveRoundedLogarithm(expr, valueExpr, transform, target, source, mode) {
				return invalid, display
			}
			return target, display
		}
		factor, offset = transform.factor, transform.offset
	}
	plan := RoundedConversionPlan{Source: source, Target: target, Mode: mode, Factor: factor, Offset: offset}
	if fixed, declared := fixedDecimalScaleContract(target); declared && target.Kind == DecimalType {
		plan.FixedScale = &fixed.Value
	}
	if !isIntegerType(target) {
		if !a.resolveRoundedCarrier(expr, valueExpr, plan) {
			return invalid, display
		}
		return target, display
	}
	low, high, bounded := scalarIntegerDomain(target)
	convert := func(value *big.Rat) *big.Int {
		rounded, _ := roundRat(new(big.Rat).Add(new(big.Rat).Mul(value, factor), offset), mode)
		return rounded
	}
	if exact, constant := a.exactQuantityDecimalValue(valueExpr); source.Kind == DecimalType {
		minimum, maximum := low, high
		if !bounded {
			minimum, maximum, _ = scalarIntegerDomain(portableDomainType(target, 64))
		}
		var result *big.Int
		known, outside := false, false
		if constant {
			result, known, outside = roundedDecimalConstant(exact, factor, offset, mode, minimum, maximum)
		}
		if outside || known && bounded && (result.Cmp(low) < 0 || result.Cmp(high) > 0) {
			if result != nil && result.BitLen() <= 1024 {
				a.addErrorAtToken(token, "%s rounds to %s, which is outside %s", valueExpr.String(), result.String(), typeDisplayName(target))
			} else {
				a.addErrorAtToken(token, "constant rounded conversion from %s to %s fails with ConversionError.OutOfRange", typeDisplayName(source), typeDisplayName(target))
			}
			return invalid, display
		}
		if !constant {
			// The bounded quantity resolver also preserves saved transformed
			// coordinates and signed reads of them. Its decimal literal path
			// refuses extreme rational expansion rather than reinterpreting it.
			if value, saved := a.exactQuantityValue(valueExpr); saved {
				result, known = convert(value), true
			}
		}
		if known && bounded && (result.Cmp(low) < 0 || result.Cmp(high) > 0) {
			if result != nil && result.BitLen() <= 1024 {
				a.addErrorAtToken(token, "%s rounds to %s, which is outside %s", valueExpr.String(), result.String(), typeDisplayName(target))
			} else {
				a.addErrorAtToken(token, "constant rounded conversion from %s to %s fails with ConversionError.OutOfRange", typeDisplayName(source), typeDisplayName(target))
			}
			return invalid, display
		}
		if known {
			plan.Constant = result
		} else {
			plan.Checked = true
		}
	} else if value, constant := a.exactQuantityValue(valueExpr); constant {
		result := convert(value)
		if bounded && (result.Cmp(low) < 0 || result.Cmp(high) > 0) {
			a.addErrorAtToken(token, "%s rounds to %s, which is outside %s", valueExpr.String(), result.String(), typeDisplayName(target))
			return invalid, display
		}
		plan.Constant = result
	} else if minimum, maximum, known := a.scalarValueInterval(valueExpr, source); known && isIntegerType(source) {
		first, second := convert(new(big.Rat).SetInt(minimum)), convert(new(big.Rat).SetInt(maximum))
		if first.Cmp(second) > 0 {
			first, second = second, first
		}
		if bounded && first.Cmp(low) >= 0 && second.Cmp(high) <= 0 {
			plan.Minimum, plan.Maximum = first, second
		} else {
			plan.Checked = true
		}
	} else {
		plan.Checked = true
	}
	a.roundedConversions[expr] = plan
	if plan.Checked {
		conversion := checkedConversion{source: source, target: target, failure: ConversionFailureOutOfRange}
		if source.Kind == FloatType {
			// A NaN or infinite source has no rounded integer: it fails with
			// NonFinite before the range check (units.md § 22.5 failure
			// table; float conversion priority NonFinite, OutOfRange).
			conversion.failure = ConversionFailureNonFinite
			conversion.failures = []ConversionFailureKind{ConversionFailureNonFinite, ConversionFailureOutOfRange}
		}
		a.checkedConversions[expr] = conversion
		a.fallibleConversionRelations[expr] = conversion.failure
	} else {
		delete(a.checkedConversions, expr)
		delete(a.fallibleConversionRelations, expr)
	}
	return target, display
}

// resolveRoundedLogarithm plans `T<U>(value, RoundingMode.M)` through a log or
// exp: the exact mathematical result is rounded once to the target. A
// constant is decided by certified enclosures; otherwise the conversion keeps
// the failures its value interval does not exclude.
//
// Rules: rules/types/units.md — §§ 22.3, 22.5(2)–(3), 22.5(11), 30(4)–(5).
func (a *Analyzer) resolveRoundedLogarithm(expr, valueExpr ast.Expression, transform unitTransform, target, source Type, mode string) bool {
	token := expressionToken(expr)
	plan := RoundedConversionPlan{Source: source, Target: target, Mode: mode, Logarithmic: transform.logarithmic}
	if fixed, declared := fixedDecimalScaleContract(target); declared && target.Kind == DecimalType {
		plan.FixedScale = &fixed.Value
	}
	if value, constant := a.constantCoordinate(valueExpr, source); constant {
		if !transform.inDomain(value) {
			a.reportLogarithmDomain(expr, valueExpr.String()+" is "+ratDisplay(value), target, source)
			return false
		}
		if !isIntegerType(target) {
			return a.resolveLogarithmicCarrierConstant(expr, valueExpr, transform, plan, value)
		}
		result, known := transform.nearest(value, mode)
		for _, width := range a.conversionWidths() {
			if !known || finiteRangeExceeded(portableDomainType(target, width), result) {
				text := "a value"
				if known {
					text = ratDisplay(result)
				}
				a.addErrorAtTokenWithMetadata(token, "", "Use a wider numeric carrier or a larger target unit.",
					"%s rounds to %s, which is outside %s (%s)", valueExpr.String(), text, typeDisplayName(target), ConversionFailureOutOfRange)
				return false
			}
		}
		plan.Constant = new(big.Int).Set(result.Num())
		a.roundedConversions[expr] = plan
		return true
	}
	if a.provenOutsideLogarithm(expr, valueExpr, transform, target, source) {
		return false
	}
	found := map[ConversionFailureKind]bool{}
	relation := map[ConversionFailureKind]bool{}
	for _, width := range a.conversionWidths() {
		targetAt, sourceAt := portableDomainType(target, width), portableDomainType(source, width)
		var low, high *big.Int
		if isIntegerType(source) {
			low, high, _ = a.scalarValueInterval(valueExpr, sourceAt)
		}
		at := plan
		at.Target = targetAt
		for _, failure := range a.roundedLogarithmFailures(transform, at, sourceAt, low, high) {
			found[failure] = true
		}
		low, high, _ = scalarIntegerDomain(sourceAt)
		for _, failure := range a.roundedLogarithmFailures(transform, at, sourceAt, low, high) {
			relation[failure] = true
		}
	}
	if failures := orderedConversionFailures(found); len(failures) != 0 {
		plan.Checked = true
		a.checkedConversions[expr] = checkedConversion{source: source, target: target, failure: failures[0], failures: failures}
	}
	if failures := orderedConversionFailures(relation); len(failures) != 0 {
		a.fallibleConversionRelations[expr] = failures[0]
	}
	a.roundedConversions[expr] = plan
	return true
}

// resolveLogarithmicCarrierConstant decides a constant rounded conversion
// through a log or exp whose target is a decimal or a binary float.
//
// Rules: rules/types/units.md — §§ 22.5(1)–(3), 30(4)–(5).
func (a *Analyzer) resolveLogarithmicCarrierConstant(expr, valueExpr ast.Expression, transform unitTransform, plan RoundedConversionPlan, value *big.Rat) bool {
	switch a.roundLogarithmicConstant(transform, &plan, value) {
	case logarithmRounded:
		a.roundedConversions[expr] = plan
		return true
	case logarithmOutside:
		a.addErrorAtTokenWithMetadata(expressionToken(expr), "", "Use a wider numeric carrier or a larger target unit.",
			"%s rounds to a value outside %s (%s)", valueExpr.String(), typeDisplayName(plan.Target), ConversionFailureOutOfRange)
	default:
		a.reportCapabilityUnavailable(expressionToken(expr),
			"The magnitude of the result is beyond what this compiler evaluates. Use a value nearer to the reference, or a target with a fixed scale.",
			"%s converted to %s cannot be evaluated at compile time", valueExpr.String(), typeDisplayName(plan.Target))
	}
	return false
}

// logarithmRounding is the outcome of rounding one exact logarithmic result.
type logarithmRounding uint8

const (
	logarithmRounded logarithmRounding = iota
	logarithmOutside
	logarithmUndecided
)

// roundLogarithmicConstant rounds the exact result once into the plan's decimal
// or binary-float target. A rational result is rounded as it is; an irrational
// one is enclosed until both ends of the enclosure round alike, so no
// intermediate log or pow is ever rounded.
//
// Rules: rules/types/units.md — §§ 22.3(3)–(4), 22.5(1)–(3), 30(4).
func (a *Analyzer) roundLogarithmicConstant(transform unitTransform, plan *RoundedConversionPlan, value *big.Rat) logarithmRounding {
	outcome := func(inside bool) logarithmRounding {
		if inside {
			return logarithmRounded
		}
		return logarithmOutside
	}
	// An offset says that a zero result has a known sign: a logarithm that is
	// zero is +0, whatever the sign of a zero source would mean elsewhere.
	attempt := *plan
	attempt.Offset = big.NewRat(1, 1)
	round := func(of *big.Rat) (RoundedConversionPlan, bool) {
		rounded := attempt
		inside := a.roundCarrierConstant(&rounded, of, 0)
		return rounded, inside
	}
	accept := func(rounded RoundedConversionPlan) {
		plan.Decimal, plan.Value, plan.NegativeZero = rounded.Decimal, rounded.Value, rounded.NegativeZero
	}
	exact, exactness := transform.exact(value)
	if exactness == constant.ExactRational {
		rounded, inside := round(exact)
		accept(rounded)
		return outcome(inside)
	}
	enclose, extreme := transform.enclosure(value)
	result := logarithmUndecided
	if constant.SettleRounding(enclose, func(low, high *big.Rat) bool {
		if low.Sign() != high.Sign() || low.Sign() == 0 {
			return false
		}
		first, firstInside := round(low)
		second, secondInside := round(high)
		if firstInside != secondInside || firstInside && !first.sameRounding(second) {
			return false
		}
		accept(first)
		result = outcome(firstInside)
		return true
	}) {
		return result
	}
	switch {
	case *extreme > 0:
		return logarithmOutside
	case *extreme < 0 && (plan.Target.Kind == FloatType || plan.FixedScale != nil && *plan.FixedScale < 1<<15):
		// Nonzero, and far below the smallest value of the target.
		tiny := new(big.Rat).SetFrac(big.NewInt(int64(transform.logarithmic.target.scale.Sign())), new(big.Int).Lsh(big.NewInt(1), 1<<17))
		rounded, inside := round(tiny)
		accept(rounded)
		return outcome(inside)
	}
	return logarithmUndecided
}

// sameRounding reports that two roundings of one plan gave the same value.
//
// Rules: rules/types/units.md — § 30(4).
func (plan RoundedConversionPlan) sameRounding(other RoundedConversionPlan) bool {
	if plan.Decimal != nil || other.Decimal != nil {
		return plan.Decimal != nil && other.Decimal != nil && plan.Decimal.Scale == other.Decimal.Scale && plan.Decimal.Coefficient.Cmp(other.Decimal.Coefficient) == 0
	}
	if plan.Value != nil || other.Value != nil {
		return plan.Value != nil && other.Value != nil && plan.Value.Cmp(other.Value) == 0 && plan.NegativeZero == other.NegativeZero
	}
	// The width of the target is not selected yet, so no value is published.
	return true
}

// roundedLogarithmFailures classifies a run-time rounded conversion through a log
// or exp. Rounding removes PrecisionLoss; a decimal or binary-float target can
// still be left at either end of the source interval.
//
// Rules: rules/types/units.md — §§ 22.1(2)–(4), 22.3(1)–(4), 22.5(11), 30(5).
func (a *Analyzer) roundedLogarithmFailures(transform unitTransform, plan RoundedConversionPlan, source Type, low, high *big.Int) []ConversionFailureKind {
	if isIntegerType(plan.Target) {
		return logarithmicConversionFailures(transform, plan.Target, source, low, high, plan.Mode)
	}
	found := map[ConversionFailureKind]bool{ConversionFailureNonFinite: source.Kind == FloatType, ConversionFailureOutOfRange: low == nil}
	if low == nil {
		found[ConversionFailureInvalidDomain] = transform.logarithmic.Path == LogarithmicFromLinear
		return orderedConversionFailures(found)
	}
	for _, end := range []*big.Int{low, high} {
		bound := new(big.Rat).SetInt(end)
		if !transform.inDomain(bound) {
			// The domain starts at the first integer on the positive side.
			found[ConversionFailureInvalidDomain] = true
			bound.SetInt64(int64(transform.logarithmic.source.scale.Sign()))
		}
		at := plan
		if a.roundLogarithmicConstant(transform, &at, bound) != logarithmRounded || at.FixedScale == nil && !wholeDigitsFit(at) {
			found[ConversionFailureOutOfRange] = true
		}
	}
	return orderedConversionFailures(found)
}

// wholeDigitsFit reports that every whole number up to a rounded decimal end of
// an interval fits the coefficient, so no value between the ends loses a digit.
//
// Rules: rules/types/units.md — § 30(5); rules/foundations/operators.md — § 27.2(3).
func wholeDigitsFit(plan RoundedConversionPlan) bool {
	if plan.Decimal == nil {
		return true
	}
	value, known := decimalValueRat(*plan.Decimal)
	limit := new(big.Int).Lsh(big.NewInt(1), uint(decimalCoefficientBits(plan.Target)-1))
	return known && value.Abs(value).Cmp(new(big.Rat).SetInt(limit)) < 0
}
