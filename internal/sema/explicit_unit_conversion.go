package sema

import (
	"fmt"
	"math/big"
	"slices"

	"sec/internal/ast"
	"sec/internal/sema/constant"
)

// ExplicitUnitConversionPlan is the compiler-resolved plan of one explicit
// conversion without a RoundingMode, `T<U>(value)`, `<U>(value)` or a carrier
// change of a quantity. The result is the exact value of the whole transform;
// nothing is rounded. Failures lists what a runtime check may still find
// (requires try); it is empty when the conversion is proven.
//
// Rules:
//   - rules/types/units.md — §§ 22.3–22.5, 29, 30(5), 40(4), 45–46
//   - rules/types/types.md — § 25(5), § 25(7) "Explicit conversions"
type ExplicitUnitConversionPlan struct {
	Source, Target Type
	// Factor and Offset are the exact affine transform; nil for Logarithmic.
	Factor, Offset *big.Rat
	Logarithmic    *LogarithmicConversion
	// Literal marks a plain numeric literal shaped to the target carrier: its
	// value is the coordinate, `int32<W>(1500)`.
	Literal bool
	// Constant is the exact result of a compile-time constant source.
	Constant *big.Rat
	// Minimum and Maximum bound the proven result of an integer source.
	Minimum, Maximum *big.Int
	Failures         []ConversionFailureKind
}

// ExplicitUnitConversionOf returns the plan of an explicit unit conversion.
// Rules: rules/types/units.md — § 40(4).
func (a *Analyzer) ExplicitUnitConversionOf(expr ast.Expression) (ExplicitUnitConversionPlan, bool) {
	if a == nil || expr == nil {
		return ExplicitUnitConversionPlan{}, false
	}
	plan, ok := a.explicitUnitConversions[expr]
	return plan, ok
}

// conversionFailureOrder is the runtime priority of ConversionError variants.
// Rules: rules/mlir/normative-sync/sec_float_numeric_sync_v1.md — § 12.
var conversionFailureOrder = []ConversionFailureKind{
	ConversionFailureNonFinite, ConversionFailureInvalidDomain, ConversionFailureOutOfRange, ConversionFailurePrecisionLoss,
}

// resolveExplicitUnitConversion plans the conversion expr of valueExpr, whose
// units validateExplicitUnitConversion accepted, and records whether it needs
// try. It reports handled=false for a plain numeric literal and a contract
// target, which keep their literal shaping and contract paths, and ok=false
// after diagnosing a conversion that is known to fail.
//
// Rules:
//   - rules/types/units.md — §§ 22.5(2), 22.5(11), 30(5)
//   - rules/types/types.md — § 25(7), § 25(9–11)
func (a *Analyzer) resolveExplicitUnitConversion(expr, valueExpr ast.Expression, target, source Type) (handled, ok bool) {
	delete(a.explicitUnitConversions, expr)
	if !isNumericType(target) || !isNumericType(source) || len(target.Contracts) != 0 {
		return false, true
	}
	if !hasUnitSemantics(source) && isUntypedNumericExpression(valueExpr) {
		a.explicitUnitConversions[expr] = ExplicitUnitConversionPlan{Source: source, Target: target, Literal: true, Factor: big.NewRat(1, 1), Offset: new(big.Rat)}
		return false, true
	}
	delete(a.checkedConversions, expr)
	delete(a.fallibleConversionRelations, expr)
	transform := unitTransform{factor: big.NewRat(1, 1), offset: new(big.Rat)}
	if hasUnitSemantics(source) && hasUnitSemantics(target) {
		resolved, known := explicitUnitTransform(effectiveUnitSemantics(source), effectiveUnitSemantics(target))
		if !known {
			a.addErrorAtToken(expressionToken(expr), "cannot convert %s to %s: the units have no fixed relation", typeDisplayName(source), typeDisplayName(target))
			return true, false
		}
		transform = resolved
	}
	plan := ExplicitUnitConversionPlan{Source: source, Target: target, Factor: transform.factor, Offset: transform.offset, Logarithmic: transform.logarithmic}
	if value, constant := a.constantCoordinate(valueExpr, source); constant {
		result, failed := a.constantUnitConversion(expr, valueExpr, value, transform, target, source)
		if failed {
			return true, false
		}
		plan.Constant = result
	} else {
		if a.provenOutsideLogarithm(expr, valueExpr, transform, target, source) {
			return true, false
		}
		failures, minimum, maximum := a.unitConversionFailures(transform, target, source, valueExpr, true)
		plan.Failures, plan.Minimum, plan.Maximum = failures, minimum, maximum
	}
	a.explicitUnitConversions[expr] = plan
	if len(plan.Failures) != 0 {
		a.checkedConversions[expr] = checkedConversion{source: source, target: target, failure: plan.Failures[0], failures: plan.Failures}
	}
	// try may protect a conversion whose relation can fail even where this
	// value is proven, as for unitless conversions.
	if relation, _, _ := a.unitConversionFailures(transform, target, source, valueExpr, false); len(relation) != 0 {
		a.fallibleConversionRelations[expr] = relation[0]
	}
	return true, true
}

// constantCoordinate is the exact compile-time value of a conversion operand
// in its own coordinates; a binary-float value is the value its format holds.
//
// Rules: rules/types/units.md — § 22.5(1); rules/types/types.md — § 25(7).
func (a *Analyzer) constantCoordinate(expr ast.Expression, source Type) (*big.Rat, bool) {
	if source.Kind == FloatType {
		if source.FloatBits != 32 && source.FloatBits != 64 || source.Name == "float" && a.scalarPlanWidthBits == 0 {
			return nil, false
		}
		value, known := a.exactQuantityValue(expr)
		if !known {
			finite, floating := a.numericFloatConstantOf(expr, source)
			if !floating || finite.value == nil {
				return nil, false
			}
			value = finite.value
		}
		return nearestFloatRat(value, source.FloatBits)
	}
	if value, known := a.exactQuantityValue(expr); known {
		return value, true
	}
	if source.Kind == DecimalType {
		return a.decimalConstantValue(expr)
	}
	if a.numericConstantExpressionImmutable(expr) {
		if low, high, known := a.scalarValueInterval(expr, source); known && low.Cmp(high) == 0 {
			return new(big.Rat).SetInt(low), true
		}
	}
	return nil, false
}

// nearestFloatRat is the value a finite rational takes in a binary format.
// Rules: rules/types/types.md — "Context shaping".
func nearestFloatRat(value *big.Rat, bits int) (*big.Rat, bool) {
	if bits == 32 {
		nearest, _ := value.Float32()
		return constant.FloatExact(float64(nearest), 32)
	}
	nearest, _ := value.Float64()
	return constant.FloatExact(nearest, 64)
}

// conversionWidths lists the plan widths a target-sized type is judged at.
// Rules: rules/types/types.md — § 25.1(2).
func (a *Analyzer) conversionWidths() []uint16 {
	if a.scalarPlanWidthBits != 0 {
		return []uint16{a.scalarPlanWidthBits}
	}
	return []uint16{32, 64}
}

// constantUnitConversion evaluates a constant conversion exactly and
// diagnoses an invalid domain, a result outside the target and an inexact
// result. It never approximates: a value it cannot decide is diagnosed too.
//
// Rules: rules/types/units.md — §§ 22.5(1)–(3), 22.5(11), 30(5).
func (a *Analyzer) constantUnitConversion(expr, valueExpr ast.Expression, value *big.Rat, transform unitTransform, target, source Type) (*big.Rat, bool) {
	if !transform.inDomain(value) {
		a.reportLogarithmDomain(expr, valueExpr.String()+" is "+ratDisplay(value), target, source)
		return nil, true
	}
	result, exactness := transform.exact(value)
	failure := ConversionFailurePrecisionLoss
	text := "is not a rational number"
	switch exactness {
	case constant.ExactRational:
		text = "is " + ratDisplay(result)
		failure = ""
		for _, width := range a.conversionWidths() {
			if failure == "" {
				failure = finiteNumericConversionFailure(portableDomainType(target, width), result)
			}
		}
	default:
		position, extreme, known := transform.position(value, 1)
		switch {
		case known:
			for _, width := range a.conversionWidths() {
				if finiteRangeExceeded(portableDomainType(target, width), position) {
					failure = ConversionFailureOutOfRange
				}
			}
			text = "is about " + position.FloatString(6)
		case extreme > 0 && target.Kind != DecimalType:
			failure, text = ConversionFailureOutOfRange, "is too large"
		case extreme < 0 && target.Kind != DecimalType:
			text = "is too close to zero"
		case exactness == constant.ExactnessUnresolved:
			a.addErrorAtTokenWithMetadata(expressionToken(expr), "",
				"The compiler never rounds a unit conversion silently. Use a smaller value or an explicit RoundingMode.",
				"cannot establish the exact value of %s in %s", expr.String(), typeDisplayName(target))
			return nil, true
		}
	}
	if failure == "" {
		return result, false
	}
	help := "Use a numeric carrier that can represent the result, or choose the rounding with a RoundingMode argument, for example RoundingMode.NearestEven."
	reason := "cannot represent it exactly"
	if failure == ConversionFailureOutOfRange {
		help, reason = "Use a wider numeric carrier or a larger target unit.", "cannot hold it"
	}
	a.addErrorAtTokenWithMetadata(expressionToken(expr), "", help,
		"cannot convert %s from %s to %s: the exact result %s, and %s %s (%s)",
		valueExpr.String(), typeDisplayName(source), typeDisplayName(target), text, numericCarrierName(target), reason, failure)
	return nil, true
}

// ratDisplay spells a finite decimal as such and any other value as p/q.
// Rules: rules/types/units.md — § 37(2).
func ratDisplay(value *big.Rat) string {
	if value.Num().BitLen()+value.Denom().BitLen() > 512 {
		return "about " + new(big.Float).SetPrec(64).SetRat(value).Text('g', 10)
	}
	if finiteDecimalRat(value) {
		digits := 0
		for scaled := new(big.Rat).Set(value); !scaled.IsInt(); digits++ {
			scaled.Mul(scaled, big.NewRat(10, 1))
		}
		return value.FloatString(digits)
	}
	return value.RatString()
}

// finiteRangeExceeded reports a value outside the finite range of an integer
// or binary-float target. A decimal target has no such range: a value it
// cannot hold is a precision loss.
// Rules: rules/types/units.md — § 22.5(11).
func finiteRangeExceeded(target Type, value *big.Rat) bool {
	return finiteNumericConversionFailure(target, value) == ConversionFailureOutOfRange
}

// provenOutsideLogarithm diagnoses an integer source whose whole proven
// interval lies outside the domain of the logarithm.
// Rules: rules/types/units.md — §§ 22.3(1), 22.5(11).
func (a *Analyzer) provenOutsideLogarithm(expr, valueExpr ast.Expression, transform unitTransform, target, source Type) bool {
	if transform.logarithmic == nil || transform.logarithmic.Path != LogarithmicFromLinear || !isIntegerType(source) {
		return false
	}
	low, high, known := a.scalarValueInterval(valueExpr, source)
	if !known || transform.inDomain(new(big.Rat).SetInt(low)) || transform.inDomain(new(big.Rat).SetInt(high)) {
		return false
	}
	a.reportLogarithmDomain(expr, fmt.Sprintf("%s holds %s..%s", valueExpr.String(), low, high), target, source)
	return true
}

// reportLogarithmDomain names units, failing condition and Reference.
// Rules: rules/types/units.md — § 37(6).
func (a *Analyzer) reportLogarithmDomain(expr ast.Expression, value string, target, source Type) {
	to := effectiveUnitSemantics(target)
	reference := "a ratio"
	if to.LogReference != nil {
		reference = "a level with " + logDomainDisplay(to, logarithmicDomainOf(to, target.Dimension))
	}
	a.addErrorAtTokenWithMetadata(expressionToken(expr), "",
		"A logarithm exists only for a quantity greater than zero, and the sign is never dropped. Convert a positive quantity.",
		"cannot convert %s to %s, %s: %s, which has no logarithm (%s)",
		typeDisplayName(source), typeDisplayName(target), reference, value, ConversionFailureInvalidDomain)
}

// unitConversionFailures classifies a runtime conversion by mathematical
// cause at every plan width. With useValues the proven interval of an integer
// operand narrows the result, whose bounds are returned when it cannot fail;
// otherwise the complete source type decides.
//
// Rules:
//   - rules/types/units.md — §§ 22.5(11), 28(5), 29, 46
//   - rules/types/types.md — § 25(5), "Exact integer conversion proof"
func (a *Analyzer) unitConversionFailures(transform unitTransform, target, source Type, valueExpr ast.Expression, useValues bool) ([]ConversionFailureKind, *big.Int, *big.Int) {
	found := map[ConversionFailureKind]bool{}
	var minimum, maximum *big.Int
	for _, width := range a.conversionWidths() {
		targetAt, sourceAt := portableDomainType(target, width), portableDomainType(source, width)
		var low, high *big.Int
		if isIntegerType(source) {
			var known bool
			if useValues {
				low, high, known = a.scalarValueInterval(valueExpr, sourceAt)
			} else {
				low, high, known = scalarIntegerDomain(sourceAt)
			}
			if !known {
				low, high = nil, nil
			}
		}
		var failures []ConversionFailureKind
		if transform.logarithmic != nil {
			failures = logarithmicConversionFailures(transform, targetAt, sourceAt, low, high, "")
		} else {
			failures = a.affineConversionFailures(transform, targetAt, sourceAt, low, high, valueExpr, useValues)
			if len(failures) == 0 && low != nil && isIntegerType(target) {
				first, _ := transform.exact(new(big.Rat).SetInt(low))
				last, _ := transform.exact(new(big.Rat).SetInt(high))
				if first.Cmp(last) > 0 {
					first, last = last, first
				}
				if minimum == nil || first.Num().Cmp(minimum) < 0 {
					minimum = first.Num()
				}
				if maximum == nil || last.Num().Cmp(maximum) > 0 {
					maximum = last.Num()
				}
			}
		}
		for _, failure := range failures {
			found[failure] = true
		}
	}
	ordered := orderedConversionFailures(found)
	if len(ordered) != 0 {
		return ordered, nil, nil
	}
	return nil, minimum, maximum
}

// orderedConversionFailures lists the found variants in runtime priority.
// Rules: rules/mlir/normative-sync/sec_float_numeric_sync_v1.md — § 12.
func orderedConversionFailures(found map[ConversionFailureKind]bool) []ConversionFailureKind {
	var ordered []ConversionFailureKind
	for _, failure := range conversionFailureOrder {
		if found[failure] {
			ordered = append(ordered, failure)
		}
	}
	return ordered
}

// affineConversionFailures classifies target = source*factor + offset. The
// identity transform follows the ordinary carrier conversion; a decimal
// result with a finite factor follows the decimal operators (§ 28(5)).
//
// Rules: rules/types/units.md — §§ 21.1, 28(5), 29, 30(5).
func (a *Analyzer) affineConversionFailures(transform unitTransform, target, source Type, low, high *big.Int, valueExpr ast.Expression, useValues bool) []ConversionFailureKind {
	outOfRange, inexact := ConversionFailureOutOfRange, ConversionFailurePrecisionLoss
	identity := transform.factor.Cmp(big.NewRat(1, 1)) == 0 && transform.offset.Sign() == 0
	if isIntegerType(source) && isIntegerType(target) {
		var failures []ConversionFailureKind
		if identity && sameNumericCarrier(target, source) {
			return nil
		}
		if low == nil {
			failures = append(failures, outOfRange)
		} else {
			for _, bound := range []*big.Int{low, high} {
				value, _ := transform.exact(new(big.Rat).SetInt(bound))
				if finiteRangeExceeded(target, value) && !slices.Contains(failures, outOfRange) {
					failures = append(failures, outOfRange)
				}
			}
			if _, _, bounded := scalarIntegerDomain(target); !bounded {
				failures = []ConversionFailureKind{outOfRange}
			}
		}
		if !transform.factor.IsInt() || !transform.offset.IsInt() {
			failures = append(failures, inexact)
		}
		return failures
	}
	if identity {
		failures, _ := numericConversionFailures(target, source, low, high)
		return failures
	}
	finite := finiteDecimalRat(transform.factor) && finiteDecimalRat(transform.offset)
	switch {
	case target.Kind == DecimalType && source.Kind == DecimalType:
		if finite && decimalCoefficientBits(target) >= decimalCoefficientBits(source) {
			return nil
		}
		return []ConversionFailureKind{inexact}
	case target.Kind == DecimalType && isIntegerType(source):
		if finite && low != nil {
			bound := new(big.Int).Lsh(big.NewInt(1), decimalCoefficientBits(target)-1)
			fits := true
			for _, value := range []*big.Int{low, high} {
				coefficient := new(big.Rat).SetInt(value)
				for _, part := range []*big.Rat{transform.factor, transform.offset} {
					// value*10^digits must fit so that every value has an
					// exact coefficient, whatever its trailing zeros.
					for scaled := new(big.Rat).Set(part); !scaled.IsInt(); scaled.Mul(scaled, big.NewRat(10, 1)) {
						coefficient.Mul(coefficient, big.NewRat(10, 1))
					}
				}
				scaled := new(big.Rat).Mul(coefficient, new(big.Rat).Abs(transform.factor))
				scaled.Abs(scaled).Add(scaled, new(big.Rat).Abs(transform.offset))
				fits = fits && new(big.Rat).Abs(coefficient).Cmp(new(big.Rat).SetInt(bound)) < 0 && scaled.Cmp(new(big.Rat).SetInt(bound)) < 0
			}
			if fits && transform.offset.Sign() == 0 {
				return nil
			}
		}
		return []ConversionFailureKind{inexact}
	case target.Kind == DecimalType:
		return []ConversionFailureKind{ConversionFailureNonFinite, inexact}
	case source.Kind == FloatType && isIntegerType(target):
		return []ConversionFailureKind{ConversionFailureNonFinite, outOfRange, inexact}
	case source.Kind == FloatType && target.Kind == FloatType && useValues && source.FloatBits == target.FloatBits:
		if lower, upper, known := a.floatingInterval(valueExpr, source); known &&
			constant.FloatAffineIntervalExact(lower, upper, transform.factor, new(big.Rat), source.FloatBits) &&
			constant.FloatAffineIntervalExact(lower, upper, transform.factor, transform.offset, source.FloatBits) {
			return nil
		}
	}
	return []ConversionFailureKind{outOfRange, inexact}
}

// logarithmicConversionFailures classifies a conversion through a log or exp.
// Its result is irrational for almost every operand, so without a rounding
// mode it can always lose precision. The transforms are monotonic: the
// endpoints of an integer interval bound the result.
//
// Rules: rules/types/units.md — §§ 22.1(2)–(4), 22.3(1)–(4), 22.5(11).
func logarithmicConversionFailures(transform unitTransform, target, source Type, low, high *big.Int, mode string) []ConversionFailureKind {
	found := map[ConversionFailureKind]bool{ConversionFailurePrecisionLoss: mode == "", ConversionFailureNonFinite: source.Kind == FloatType}
	if transform.logarithmic.Path == LogarithmicFromLinear {
		// The domain starts at the first integer on the positive side.
		one := big.NewInt(int64(transform.logarithmic.source.scale.Sign()))
		if low == nil {
			found[ConversionFailureInvalidDomain] = true
		} else {
			if !transform.inDomain(new(big.Rat).SetInt(low)) {
				low, found[ConversionFailureInvalidDomain] = one, true
			}
			if !transform.inDomain(new(big.Rat).SetInt(high)) {
				high, found[ConversionFailureInvalidDomain] = one, true
			}
		}
	}
	if target.Kind != DecimalType {
		if low == nil {
			found[ConversionFailureOutOfRange] = true
		} else {
			for _, bound := range []*big.Int{low, high} {
				value, inside := transform.nearest(new(big.Rat).SetInt(bound), mode)
				if !inside || finiteRangeExceeded(target, value) {
					found[ConversionFailureOutOfRange] = true
				}
			}
			if isIntegerType(target) && target.MinInteger == nil {
				found[ConversionFailureOutOfRange] = true
			}
		}
	}
	return orderedConversionFailures(found)
}

// nearest returns the result for range checks: rounded by mode when given,
// otherwise a rational on the same side of every integer. It fails when the
// magnitude is beyond the compile-time bound.
//
// Rules: rules/types/units.md — §§ 22.5(2)–(3), 30(4).
func (t unitTransform) nearest(value *big.Rat, mode string) (*big.Rat, bool) {
	result, exactness := t.exact(value)
	if exactness != constant.ExactRational {
		position, extreme, known := t.position(value, 2)
		if !known {
			if extreme >= 0 {
				return nil, false
			}
			// A nonzero value far below every half.
			position = big.NewRat(int64(t.logarithmic.target.scale.Sign()), 1<<32)
		}
		result = position
	}
	if mode != "" {
		rounded, ok := roundRat(result, mode)
		if !ok {
			return nil, false
		}
		return new(big.Rat).SetInt(rounded), true
	}
	return result, true
}

// convertedUnitInteger applies the recorded transform of an explicit unit
// conversion to one integer value, for the compile-time evaluators. known is
// false when expr has a plan whose result is not that integer.
//
// Rules: rules/types/units.md — §§ 22.5(1), 30(4)–(5).
func (a *Analyzer) convertedUnitInteger(expr ast.Expression, value *big.Int) (result *big.Int, known bool) {
	transform := unitTransform{}
	mode := ""
	if rounded, ok := a.roundedConversions[expr]; ok {
		transform = unitTransform{factor: rounded.Factor, offset: rounded.Offset, logarithmic: rounded.Logarithmic}
		mode = rounded.Mode
	} else if plan, ok := a.explicitUnitConversions[expr]; ok {
		transform = unitTransform{factor: plan.Factor, offset: plan.Offset, logarithmic: plan.Logarithmic}
	} else {
		return value, true
	}
	operand := new(big.Rat).SetInt(value)
	if !transform.inDomain(operand) {
		return nil, false
	}
	if mode == "" {
		exact, exactness := transform.exact(operand)
		if exactness != constant.ExactRational || !exact.IsInt() {
			return nil, false
		}
		return new(big.Int).Set(exact.Num()), true
	}
	nearest, ok := transform.nearest(operand, mode)
	if !ok {
		return nil, false
	}
	return new(big.Int).Set(nearest.Num()), true
}

// conversionOperand is the one operand of a conversion without rounding mode.
// Rules: rules/types/units.md — § 32.
func conversionOperand(expr ast.Expression) ast.Expression {
	switch node := expr.(type) {
	case *ast.ConversionExpression:
		if node.Rounding == nil {
			return node.Value
		}
	case *ast.CallExpression:
		if len(node.Arguments) == 1 {
			return node.Arguments[0]
		}
	}
	return nil
}

// isUnitOrTypeConversion reports a compiler-known conversion: `T(value)`,
// `T<U>(value)`, or `<U>(value)` that no declared function resolves.
// Rules: rules/types/units.md — §§ 31(6), 32.
func (a *Analyzer) isUnitOrTypeConversion(expr ast.Expression) bool {
	if a.isExplicitConversionExpression(expr) {
		return true
	}
	call, ok := expr.(*ast.CallExpression)
	if !ok {
		return false
	}
	_, unit := call.Callee.(*ast.UnitReferenceExpression)
	_, declared := a.ResolvedCallTarget(call)
	return unit && !declared
}
