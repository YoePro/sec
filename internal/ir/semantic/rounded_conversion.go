package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildRoundedConversion lowers an explicit conversion with a RoundingMode
// (MD-047) from Sema's resolved plan, written as a call T(value, mode) or as
// a conversion expression T<U>(value, mode). The rounding is applied once to
// the exact mathematical value, so:
//
//   - a constant source is the already rounded const.int of the target;
//   - a non-identity unit transform (scale or offset) of an integer or
//     decimal source is one unit.to-integer: the exact rational
//     value*factor+offset rounds once by the mode and is range-checked;
//   - an integer source under an identity transform (factor 1, offset 0) is
//     integral, rounding leaves it unchanged and the conversion is the
//     ordinary integer conversion: numeric.convert-exact with the plan's
//     value-interval proof, or numeric.convert-checked under try whose
//     failure edge routes ConversionError.OutOfRange;
//   - a binary-float source rounds once in its own format with float.round of
//     the mode's kind, which is exact, and the integral result converts
//     checked under try with NonFinite before OutOfRange;
//   - a decimal source rounds exactly with decimal.to-integer.
//
// A binary-float source under a non-identity transform stays a named
// boundary: its exact rational transform is the MD-048 exactness work, and
// it is never approximated by rounding an intermediate value.
//
// Rules:
//   - rules/types/units.md — § 30 "Explicit rounding"
//   - rules/library/core-library.md — § 10.3 "Rounding modes"
//   - rules/compiler/semantic_ir.md — § 20(5)-(6)
//   - rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 44, 48–54, 71
func (fb *functionBuilder) buildRoundedConversion(expr, argument ast.Expression, plan sema.RoundedConversionPlan) (builtValue, error) {
	token := expressionToken(expr)
	targetType, err := fb.owner.internType(plan.Target)
	if err != nil {
		return builtValue{}, err
	}
	targetCarrier := integerCarrierOf(fb.owner.module.Types, targetType)
	if !checkedConversionInteger(fb.owner.module, targetCarrier) {
		return builtValue{}, fb.unsupported("rounded conversion to "+plan.Target.Name, token)
	}
	point, protected := fb.failurePoint(expr)
	loc := location(token)
	if plan.Constant != nil {
		// The constant rounds into the target domain (Sema rejects one
		// outside it): no runtime check and no failure edge.
		if protected {
			fb.failures.routed[expr] = true
		}
		if targetCarrier != targetType {
			constant := fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(plan.Constant), Location: loc}, targetCarrier)
			return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{constant.id}, Location: loc}, targetType), nil
		}
		return fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(plan.Constant), Location: loc}, targetType), nil
	}
	sourceType, err := fb.owner.internType(plan.Source)
	if err != nil {
		return builtValue{}, err
	}
	sourceCarrier := integerCarrierOf(fb.owner.module.Types, sourceType)
	call, isCall := expr.(*ast.CallExpression)
	if !identityRoundingTransform(plan) || !isCall || targetCarrier != targetType {
		if typeHasKind(fb.owner.module.Types, sourceCarrier, TypeFloat) {
			if !identityRoundingTransform(plan) {
				return builtValue{}, fb.unsupported("rounded conversion of a binary float with a unit scale or offset (exact rational transform)", token)
			}
			if !isCall || targetCarrier != targetType || sourceCarrier != sourceType {
				return builtValue{}, fb.unsupported("rounded conversion of a unit-bearing binary float", token)
			}
		} else {
			return fb.buildUnitRoundedConversion(expr, argument, plan, sourceType, targetType, point, protected)
		}
	}
	if typeHasKind(fb.owner.module.Types, sourceType, TypeFloat) {
		return fb.buildFloatRoundedConversion(call, plan, sourceType, targetType, point, protected)
	}
	if isPlainDecimalType(fb.owner.module.Types, sourceCarrier) {
		return fb.buildDecimalRoundedConversion(call, plan, sourceType, targetType, point, protected)
	}
	if !checkedConversionInteger(fb.owner.module, sourceType) {
		return builtValue{}, fb.unsupported("rounded conversion from "+plan.Source.Name, token)
	}
	conversion := sema.ResolvedIntegerConversion{SourceType: plan.Source, TargetType: plan.Target}
	if plan.Checked {
		if !protected {
			return builtValue{}, fb.unsupported("checked rounded conversion "+plan.Source.Name+" to "+plan.Target.Name+" (needs try)", token)
		}
		return fb.buildCheckedIntegerConversion(call, conversion, point)
	}
	if protected {
		// The proven interval fits the target: the point has no failure edge.
		fb.failures.routed[expr] = true
	}
	value, err := fb.buildExpr(argument, sourceType)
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

// OpDecimalToInteger rounds a decimal or decimal128 value once to an
// integral value by its RoundingMode and converts that exact integer to the
// integer candidate type: results candidate, failed and one reason flag per
// ConversionFailures entry (OutOfRange; a decimal is always finite and the
// rounding leaves nothing to lose). The rounding is exact and happens once,
// never through an intermediate value.
// Rules: rules/types/units.md — §§ 22.5, 30; rules/library/core-library.md — § 10.3;
// rules/foundations/operators.md — § 27.
const OpDecimalToInteger OpKind = "decimal.to-integer"

// buildDecimalRoundedConversion lowers T(decimalValue, RoundingMode.M) at
// run time to decimal.to-integer under the conversion's try point; the
// failure edge routes ConversionError.OutOfRange and the success edge
// consumes the candidate.
// Rules: rules/types/units.md — § 30; rules/mlir/packages/sec-mlir-dialect_package21.md — decimal lowering.
func (fb *functionBuilder) buildDecimalRoundedConversion(call *ast.CallExpression, plan sema.RoundedConversionPlan, sourceType, targetType TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	kind, known := floatRoundKindOf[plan.Mode]
	if !known {
		return builtValue{}, fb.unsupported("rounding mode "+plan.Mode, call.Token)
	}
	if !protected {
		return builtValue{}, fb.unsupported("checked rounded conversion "+plan.Source.Name+" to "+plan.Target.Name+" (needs try)", call.Token)
	}
	failures := fb.owner.analyzer.CheckedConversionFailuresOf(call)
	numeric := sema.ResolvedNumericConversionPlan{SourceType: plan.Source, TargetType: plan.Target, Failures: failures, RuntimeCheck: true}
	return fb.buildCheckedConversionWith(call, numeric, point, targetType, func() (builtValue, error) {
		value, err := fb.buildExpr(call.Arguments[0], sourceType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.readDecimalCarrier(value, call), nil
	}, Operation{Kind: OpDecimalToInteger, RoundingMode: kind})
}

// readDecimalCarrier reads a named decimal value as its decimal carrier with
// one named.convert (nominal identity has no bits); a plain decimal is
// returned unchanged.
// Rules: rules/types/types.md — §§ 22.1, 26.
func (fb *functionBuilder) readDecimalCarrier(value builtValue, call *ast.CallExpression) builtValue {
	carrier := integerCarrierOf(fb.owner.module.Types, value.typ)
	if carrier == value.typ {
		return value
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(call.Token)}, carrier)
}

// verifyDecimalToInteger checks decimal.to-integer: one plain decimal or
// decimal128 operand, a known rounding kind, an integer candidate, a bool
// failed flag and exactly the OutOfRange reason flag.
// Rules: rules/types/units.md — § 30; rules/compiler/semantic_ir.md — § 17.
func verifyDecimalToInteger(module *Module, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 1 || !isPlainDecimalType(module.Types, values[op.Operands[0]].Type) {
		return fmt.Errorf("decimal.to-integer requires one decimal or decimal128 operand")
	}
	known := false
	for _, kind := range floatRoundKindOf {
		known = known || kind == op.RoundingMode
	}
	if !known {
		return fmt.Errorf("decimal.to-integer has unknown rounding %q", op.RoundingMode)
	}
	// An exact conversion (types.md § 25) truncates and adds PrecisionLoss
	// for a fractional value, after OutOfRange.
	exact := len(op.ConversionFailures) == 2 && op.ConversionFailures[1] == string(sema.ConversionFailurePrecisionLoss)
	if len(op.ConversionFailures) == 0 || op.ConversionFailures[0] != string(sema.ConversionFailureOutOfRange) ||
		(len(op.ConversionFailures) != 1 && !exact) || len(op.Results) != 2+len(op.ConversionFailures) {
		return fmt.Errorf("decimal.to-integer yields a candidate, failed and the OutOfRange reason (then PrecisionLoss when exact)")
	}
	if exact && op.RoundingMode != "truncate" {
		return fmt.Errorf("an exact decimal.to-integer truncates")
	}
	if !checkedConversionInteger(module, op.Results[0].Type) {
		return fmt.Errorf("decimal.to-integer requires an integer candidate and bool flags")
	}
	for _, flag := range op.Results[1:] {
		if !typeHasKind(module.Types, flag.Type, TypeBool) {
			return fmt.Errorf("decimal.to-integer requires an integer candidate and bool flags")
		}
	}
	return nil
}
