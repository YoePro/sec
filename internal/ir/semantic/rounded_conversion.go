package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildRoundedConversion lowers an explicit conversion with a RoundingMode
// (MD-047) from Sema's resolved plan. The rounding is applied once to the
// exact mathematical value, so:
//
//   - a constant source is the already rounded const.int of the target;
//   - an integer source under an identity transform (factor 1, offset 0) is
//     integral, rounding leaves it unchanged and the conversion is the
//     ordinary integer conversion: numeric.convert-exact with the plan's
//     value-interval proof, or numeric.convert-checked under try whose
//     failure edge routes ConversionError.OutOfRange;
//   - a binary-float source rounds once in its own format with float.round of
//     the mode's kind, which is exact, and the integral result converts
//     checked under try with NonFinite before OutOfRange.
//
// A non-identity unit transform, a decimal runtime source and a unit-typed
// conversion expression stay named boundaries; none of them is approximated
// by rounding an intermediate value.
//
// Rules:
//   - rules/types/units.md — § 30 "Explicit rounding"
//   - rules/library/core-library.md — § 10.3 "Rounding modes"
//   - rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 44, 48–54, 71
func (fb *functionBuilder) buildRoundedConversion(call *ast.CallExpression, plan sema.RoundedConversionPlan) (builtValue, error) {
	targetType, err := fb.owner.internType(plan.Target)
	if err != nil {
		return builtValue{}, err
	}
	if !checkedConversionInteger(fb.owner.module, targetType) {
		return builtValue{}, fb.unsupported("rounded conversion to "+plan.Target.Name, call.Token)
	}
	point, protected := fb.failurePoint(call)
	loc := location(call.Token)
	if plan.Constant != nil {
		// The constant rounds into the target domain (Sema rejects one
		// outside it): no runtime check and no failure edge.
		if protected {
			fb.failures.routed[call] = true
		}
		return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(plan.Constant), Location: loc}, targetType), nil
	}
	sourceType, err := fb.owner.internType(plan.Source)
	if err != nil {
		return builtValue{}, err
	}
	if !identityRoundingTransform(plan) {
		return builtValue{}, fb.unsupported("rounded conversion with a unit scale or offset", call.Token)
	}
	if typeHasKind(fb.owner.module.Types, sourceType, TypeFloat) {
		return fb.buildFloatRoundedConversion(call, plan, sourceType, targetType, point, protected)
	}
	if !checkedConversionInteger(fb.owner.module, sourceType) {
		return builtValue{}, fb.unsupported("rounded conversion from "+plan.Source.Name+" (a decimal source needs a decimal rounding operation)", call.Token)
	}
	conversion := sema.ResolvedIntegerConversion{SourceType: plan.Source, TargetType: plan.Target}
	if plan.Checked {
		if !protected {
			return builtValue{}, fb.unsupported("checked rounded conversion "+plan.Source.Name+" to "+plan.Target.Name+" (needs try)", call.Token)
		}
		return fb.buildCheckedIntegerConversion(call, conversion, point)
	}
	if protected {
		// The proven interval fits the target: the point has no failure edge.
		fb.failures.routed[call] = true
	}
	value, err := fb.buildExpr(call.Arguments[0], sourceType)
	if err != nil {
		return builtValue{}, err
	}
	if value.typ == targetType {
		return value, nil
	}
	return fb.result(Operation{Kind: OpNumericConvertExact, Operands: []ValueID{value.id}, ConversionProof: &ConversionProof{Basis: numericValueIntervalProof}, Location: loc}, targetType), nil
}

// identityRoundingTransform reports a plan whose exact transform is the
// identity (no unit scale or offset).
// Rules: rules/types/units.md — § 30(4).
func identityRoundingTransform(plan sema.RoundedConversionPlan) bool {
	one := big.NewRat(1, 1)
	return (plan.Factor == nil || plan.Factor.Cmp(one) == 0) && (plan.Offset == nil || plan.Offset.Sign() == 0)
}

// floatRoundKindOf maps a core RoundingMode case to its float.round kind.
// Rules: rules/types/units.md — § 30(4) table; rules/library/core-library.md — § 10.3.
var floatRoundKindOf = map[string]string{
	"NearestEven":         "nearest-even",
	"NearestAwayFromZero": "nearest-away",
	"TowardZero":          "truncate",
	"AwayFromZero":        "away-from-zero",
	"Ceil":                "ceiling",
	"Floor":               "floor",
}

// buildFloatRoundedConversion rounds a binary-float value once by the mode
// and converts the integral result with numeric.convert-checked. The
// rounding is exact in the source format, so the conversion can no longer
// lose precision: its failures are NonFinite (NaN or an infinity) and
// OutOfRange, in that priority; the success edge consumes the candidate.
// Rules: rules/types/units.md — §§ 22.5, 30; rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 41, 67, 71–72.
func (fb *functionBuilder) buildFloatRoundedConversion(call *ast.CallExpression, plan sema.RoundedConversionPlan, sourceType, targetType TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	kind, known := floatRoundKindOf[plan.Mode]
	if !known {
		return builtValue{}, fb.unsupported("rounding mode "+plan.Mode, call.Token)
	}
	if !protected {
		return builtValue{}, fb.unsupported("checked rounded conversion "+plan.Source.Name+" to "+plan.Target.Name+" (needs try)", call.Token)
	}
	failures := fb.owner.analyzer.CheckedConversionFailuresOf(call)
	numeric := sema.ResolvedNumericConversionPlan{SourceType: plan.Source, TargetType: plan.Target, Failures: failures, RuntimeCheck: true}
	return fb.buildCheckedNumericConversionOperand(call, numeric, point, sourceType, targetType, func() (builtValue, error) {
		value, err := fb.buildExpr(call.Arguments[0], sourceType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.result(Operation{Kind: OpFloatRound, FloatCore: kind, Operands: []ValueID{value.id}, Location: location(call.Token)}, sourceType), nil
	})
}
