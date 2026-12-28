package sema

import (
	"math/big"
	"slices"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/sema/constant"
)

// resolveRoundedCarrier plans `T(value, RoundingMode.M)` with a decimal or
// binary-float target: the exact mathematical result is rounded once to a
// value of the target. A constant source is decided here; otherwise only
// OutOfRange, and NonFinite of a float source converted to a decimal, can
// still fail.
//
// Rules: rules/types/units.md — §§ 22.5(1)–(3), 30(4)–(5);
// rules/types/types.md — §§ 25.3(3)–(4), 25(10–11).
func (a *Analyzer) resolveRoundedCarrier(expr, valueExpr ast.Expression, plan RoundedConversionPlan) bool {
	token := expressionToken(expr)
	source, target := plan.Source, plan.Target
	if value, known := a.constantCoordinate(valueExpr, source); known {
		exact := new(big.Rat).Add(new(big.Rat).Mul(value, plan.Factor), plan.Offset)
		if !a.roundCarrierConstant(&plan, exact, a.preferredDecimalScale(valueExpr, source)) {
			a.addErrorAtTokenWithMetadata(token, "", "Use a wider numeric carrier or a larger target unit.",
				"%s rounds to a value outside %s (%s)", valueExpr.String(), typeDisplayName(target), ConversionFailureOutOfRange)
			return false
		}
		a.roundedConversions[expr] = plan
		return true
	}
	var failures []ConversionFailureKind
	for _, width := range a.conversionWidths() {
		for _, failure := range a.roundedCarrierFailures(plan, portableDomainType(target, width), portableDomainType(source, width), valueExpr) {
			if !slices.Contains(failures, failure) {
				failures = append(failures, failure)
			}
		}
	}
	plan.Checked = len(failures) != 0
	a.roundedConversions[expr] = plan
	if plan.Checked {
		a.checkedConversions[expr] = checkedConversion{source: source, target: target, failure: failures[0], failures: failures}
		a.fallibleConversionRelations[expr] = failures[0]
	}
	return true
}

// preferredDecimalScale is the source scale an exact decimal result stays
// nearest to: the scale of a decimal constant, otherwise 0.
// Rules: rules/types/types.md — § 25(8); rules/mlir/packages/sec-mlir-dialect_package21.md — § 23.
func (a *Analyzer) preferredDecimalScale(expr ast.Expression, source Type) int {
	if source.Kind != DecimalType {
		return 0
	}
	if exact, known := a.exactQuantityDecimalValue(expr); known {
		return int(exact.Scale)
	}
	if exact, known := a.decimalExactConstant(expr); known {
		return int(exact.Scale)
	}
	return 0
}

// roundCarrierConstant rounds an exact constant into the plan's target and
// reports false when it lies outside. A zero of a binary-float source has no
// known sign here, so it stays with the run-time operation, and so does a
// result whose float width the target has not selected.
// Rules: rules/types/units.md — § 30(4)–(5); rules/types/types.md — § 25(10).
func (a *Analyzer) roundCarrierConstant(plan *RoundedConversionPlan, exact *big.Rat, preferred int) bool {
	round := func(value *big.Rat) *big.Int {
		rounded, _ := roundRat(value, plan.Mode)
		return rounded
	}
	if plan.Target.Kind == DecimalType && plan.FixedScale != nil {
		coefficient := round(new(big.Rat).Mul(exact, constant.PowerOfTen(int(*plan.FixedScale))))
		limit := new(big.Int).Lsh(big.NewInt(1), uint(decimalCoefficientBits(plan.Target)-1))
		if coefficient.Cmp(limit) >= 0 || coefficient.Cmp(new(big.Int).Neg(limit)) < 0 {
			return false
		}
		plan.Decimal = &DecimalValue{Coefficient: coefficient, Scale: *plan.FixedScale}
		return true
	}
	if plan.Target.Kind == DecimalType {
		coefficient, scale, ok := constant.RoundDecimal(exact, preferred, int(decimalCoefficientBits(plan.Target)), round)
		if !ok {
			return false
		}
		plan.Decimal = &DecimalValue{Coefficient: coefficient, Scale: int32(scale)}
		return true
	}
	widths := a.conversionWidths()
	if plan.Target.Name != "float" {
		widths = []uint16{uint16(plan.Target.FloatBits)}
	}
	for _, width := range widths {
		rounded, ok := constant.RoundFloat(exact, int(width), round)
		if !ok {
			return false
		}
		if len(widths) == 1 && (exact.Sign() != 0 || plan.Offset.Sign() != 0 || plan.Source.Kind != FloatType) {
			plan.Value, plan.NegativeZero = rounded, rounded.Sign() == 0 && exact.Sign() < 0
		}
	}
	return true
}

// roundedCarrierFailures classifies a run-time rounded conversion into a
// decimal or binary-float target of a resolved width.
// Rules: rules/types/units.md — § 30(5); rules/types/types.md — § 25.3(3).
func (a *Analyzer) roundedCarrierFailures(plan RoundedConversionPlan, target, source Type, valueExpr ast.Expression) []ConversionFailureKind {
	outOfRange := []ConversionFailureKind{ConversionFailureOutOfRange}
	fits := func(bounds ...*big.Rat) bool {
		for _, bound := range bounds {
			attempt := plan
			attempt.Target = target
			exact := new(big.Rat).Add(new(big.Rat).Mul(bound, plan.Factor), plan.Offset)
			if !a.roundCarrierConstant(&attempt, exact, 0) {
				return false
			}
		}
		return true
	}
	identity := plan.Factor.Cmp(big.NewRat(1, 1)) == 0 && plan.Offset.Sign() == 0
	switch {
	case isIntegerType(source):
		// Rounding is monotonic, and a decimal holds every smaller integer
		// part of an interval whose ends it holds.
		low, high, known := a.scalarValueInterval(valueExpr, source)
		if known && fits(new(big.Rat).SetInt(low), new(big.Rat).SetInt(high)) && (target.Kind == FloatType || plan.FixedScale != nil || wholeIntervalFits(plan, target, low, high)) {
			return nil
		}
		return outOfRange
	case source.Kind == FloatType && target.Kind == DecimalType:
		return []ConversionFailureKind{ConversionFailureNonFinite, ConversionFailureOutOfRange}
	case source.Kind == FloatType:
		if source.FloatBits != 32 && source.FloatBits != 64 {
			return outOfRange
		}
		largest := new(big.Int).Lsh(big.NewInt(1), 1024)
		largest.Sub(largest, new(big.Int).Lsh(big.NewInt(1), 1024-53))
		if source.FloatBits == 32 {
			largest = new(big.Int).Lsh(big.NewInt(1), 128)
			largest.Sub(largest, new(big.Int).Lsh(big.NewInt(1), 128-24))
		}
		bound := new(big.Rat).SetInt(largest)
		if fits(bound, new(big.Rat).Neg(bound)) {
			return nil
		}
		return outOfRange
	case target.Kind == DecimalType && plan.FixedScale == nil && identity && decimalCoefficientBits(target) >= decimalCoefficientBits(source):
		return nil
	}
	return outOfRange
}

// wholeIntervalFits reports that every whole part of the converted interval
// fits the coefficient at scale 0, so no digit of it can be lost.
// Rules: rules/types/units.md — § 30(5); rules/foundations/operators.md — § 27.2(3).
func wholeIntervalFits(plan RoundedConversionPlan, target Type, low, high *big.Int) bool {
	limit := new(big.Rat).SetInt(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(decimalCoefficientBits(target)-1)), big.NewInt(1)))
	for _, end := range []*big.Int{low, high} {
		value := new(big.Rat).Mul(new(big.Rat).SetInt(end), plan.Factor)
		if value.Add(value, plan.Offset).Abs(value).Cmp(limit) > 0 {
			return false
		}
	}
	return true
}

// finishRoundedContracts applies the declared contracts of a constrained
// target to a rounded conversion: a constant result is decided here and a
// run-time one is checked after the rounding and range check. It reports
// false after a diagnostic.
//
// Rules: rules/types/contracts.md — §§ 12, 13, 13.1; rules/types/units.md — § 30(5).
func (a *Analyzer) finishRoundedContracts(expr, valueExpr ast.Expression, target Type) bool {
	if !hasContracts(target) || onlyScaleContract(target) {
		return true
	}
	plan := a.roundedConversions[expr]
	violated := Contract(nil)
	switch {
	case plan.Constant != nil:
		violated, _ = firstViolatedContract(target, DefaultConstant{Kind: IntType, Integer: plan.Constant, Lexeme: plan.Constant.String()})
	case plan.Decimal != nil:
		exact, known := decimalValueRat(*plan.Decimal)
		if !known {
			return a.reportRoundedContractGap(expr, target)
		}
		violated, _ = firstViolatedContract(target, DefaultConstant{Kind: DecimalType, Exact: exact, Lexeme: valueExpr.String()})
	case plan.Value != nil:
		width := target.FloatBits
		if target.Name == "float" || width == 0 {
			width = int(a.ScalarPlanWidthBits())
		}
		if width != 32 && width != 64 {
			return a.reportRoundedContractGap(expr, target)
		}
		value, _ := plan.Value.Float64()
		if index := firstViolatedFloatContract(target, value, uint16(width)); index >= 0 {
			violated = target.Contracts[index]
		}
	default:
		call, ok := expr.(*ast.CallExpression)
		if !ok {
			return a.reportRoundedContractGap(expr, target)
		}
		a.expressionTypes[call] = target
		a.recordContractConversionEffect(call)
		carrier := target
		for carrier.Named && carrier.NamedBase != nil {
			carrier = *carrier.NamedBase
		}
		a.recordNamedContractConversion(call, target, carrier)
		return true
	}
	if violated == nil {
		return true
	}
	a.addContractError(expressionToken(valueExpr), violated, diagnostics.ValueViolatesContract,
		"use a value satisfying every contract of the named type",
		"%s, rounded by RoundingMode.%s, violates %s of %s", valueExpr.String(), plan.Mode, describeContract(violated), typeDisplayName(target))
	return false
}

// reportRoundedContractGap names a rounded conversion whose contracts have no
// run-time plan in this compiler.
// Rules: rules/tooling/diagnostics.md — implementation capability boundary.
func (a *Analyzer) reportRoundedContractGap(expr ast.Expression, target Type) bool {
	a.reportCapabilityUnavailable(expressionToken(expr),
		"Convert to the plain carrier type with the RoundingMode first, then convert that value to the constrained type.",
		"rounded conversion to constrained %s is not implemented yet", typeDisplayName(target))
	return false
}

// onlyScaleContract reports a type whose only contract is the scale its
// rounding already placed the value on.
// Rules: rules/types/contracts.md — § 16; rules/types/units.md — § 30(4).
func onlyScaleContract(target Type) bool {
	return !slices.ContainsFunc(target.Contracts, func(contract Contract) bool {
		_, scale := contract.(ScaleContract)
		return !scale
	})
}
