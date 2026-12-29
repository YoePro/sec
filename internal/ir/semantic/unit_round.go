package semantic

import (
	"fmt"
	"math/big"
	"strings"

	"sec/internal/ast"
	"sec/internal/sema"
)

// OpUnitRound is the exact value*Factor + Offset of an integer, decimal or
// binary-float carrier, rounded at most once into a decimal or binary-float
// candidate, or from a binary float into an integer one. RoundingMode is a
// rounding kind or "exact", which reports an unrepresentable result as
// PrecisionLoss. Its results are the candidate, failed and one flag per
// ConversionFailures entry; a conversion Sema proved to succeed has only the
// candidate. NaN and the infinities keep their category in a float candidate.
//
// Rules: rules/types/units.md — §§ 22.5(1)–(3), 30(4)–(5);
// rules/types/types.md — § 25.3(3)–(4); rules/compiler/semantic_ir.md — § 20(5)-(6).
const OpUnitRound OpKind = "unit.round"

// unitRound is one unit.round plan with the failures Sema could not exclude.
type unitRound struct {
	source, target   sema.Type
	mode             string
	factor, offset   *big.Rat
	failures         []sema.ConversionFailureKind
	minimum, maximum *big.Int
	fixedScale       *int32
}

// unitRoundFailures is the complete failure list of a source, candidate and
// mode, in runtime priority. A decimal candidate has no range without a mode:
// whatever it cannot hold is a loss of precision.
// Rules: rules/types/types.md — § 25(9); rules/types/units.md — § 30(5).
func unitRoundFailures(types *TypeTable, source, candidate TypeID, mode string) []sema.ConversionFailureKind {
	var failures []sema.ConversionFailureKind
	if typeHasKind(types, source, TypeFloat) && !typeHasKind(types, candidate, TypeFloat) {
		failures = append(failures, sema.ConversionFailureNonFinite)
	}
	if mode != unitExactMode || !isPlainDecimalType(types, candidate) {
		failures = append(failures, sema.ConversionFailureOutOfRange)
	}
	if mode == unitExactMode {
		failures = append(failures, sema.ConversionFailurePrecisionLoss)
	}
	return failures
}

// buildUnitRound emits one unit.round from the carrier of argument to the
// carrier of targetType. A plan with failures branches on every reason to the
// conversion's try point; a reason Sema excluded is simply never set.
// Rules: rules/types/units.md — §§ 22.5, 30(4)–(5).
func (fb *functionBuilder) buildUnitRound(expr, argument ast.Expression, plan unitRound, targetType TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	token := expressionToken(expr)
	loc := location(token)
	types := fb.owner.module.Types
	sourceType, err := fb.owner.internType(plan.source)
	if err != nil {
		return builtValue{}, err
	}
	sourceCarrier, targetCarrier := integerCarrierOf(types, sourceType), integerCarrierOf(types, targetType)
	name := sema.TypeDisplayName(plan.source) + " to " + sema.TypeDisplayName(plan.target)
	if !unitRoundPair(types, sourceCarrier, targetCarrier) {
		return builtValue{}, fb.unsupported("exact conversion "+name, token)
	}
	facts := &UnitConversionFacts{
		Source: quantityIdentity(types, sourceType), Target: quantityIdentity(types, targetType),
		Factor: plan.factor.RatString(), Offset: plan.offset.RatString(), FixedScale: plan.fixedScale,
	}
	if plan.minimum != nil && plan.maximum != nil {
		facts.Minimum, facts.Maximum = plan.minimum.String(), plan.maximum.String()
	}
	operation := Operation{Kind: OpUnitRound, RoundingMode: plan.mode, UnitConversion: facts, Location: loc}
	operand := func() (builtValue, error) {
		value, err := fb.buildExpr(argument, sourceType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.readCarrier(value, loc), nil
	}
	if len(plan.failures) != 0 {
		if !protected {
			return builtValue{}, fb.unsupported("checked conversion "+name+" (needs try)", token)
		}
		numeric := sema.ResolvedNumericConversionPlan{SourceType: plan.source, TargetType: plan.target,
			Failures: unitRoundFailures(types, sourceCarrier, targetCarrier, plan.mode), RuntimeCheck: true}
		return fb.buildCheckedConversionWith(expr, numeric, point, targetCarrier, operand, operation)
	}
	if protected {
		fb.failures.routed[expr] = true
	}
	value, err := operand()
	if err != nil {
		return builtValue{}, err
	}
	operation.Operands = []ValueID{value.id}
	return fb.result(operation, targetCarrier), nil
}

// buildRoundedCarrier lowers a rounded conversion whose target is a decimal or
// a binary float, or whose source is a unit-bearing binary float: the constant
// Sema rounded, the unchanged value of an identity conversion, or one
// unit.round.
// Rules: rules/types/units.md — §§ 22.5, 30(4)–(5); rules/types/types.md — § 25.3(4).
func (fb *functionBuilder) buildRoundedCarrier(expr, argument ast.Expression, plan sema.RoundedConversionPlan, targetType TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	token := expressionToken(expr)
	loc := location(token)
	types := fb.owner.module.Types
	targetCarrier := integerCarrierOf(types, targetType)
	if plan.Logarithmic != nil && plan.Decimal == nil && plan.Value == nil {
		return builtValue{}, fb.unsupported("run-time logarithmic unit conversion with a rounding mode ("+string(plan.Logarithmic.Path)+")", token)
	}
	mode, known := floatRoundKindOf[plan.Mode]
	if !known {
		return builtValue{}, fb.unsupported("rounding mode "+plan.Mode, token)
	}
	sourceType, err := fb.owner.internType(plan.Source)
	if err != nil {
		return builtValue{}, err
	}
	var value builtValue
	switch {
	case plan.Decimal != nil:
		decimal := DecimalConstant{Coefficient: new(big.Int).Set(plan.Decimal.Coefficient), Scale: plan.Decimal.Scale, Lexeme: expr.String()}
		value = fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: loc}, targetCarrier)
	case plan.Value != nil:
		if value, err = fb.unitConstant(plan.Value, targetCarrier, expr); err == nil && plan.NegativeZero {
			value = fb.result(Operation{Kind: OpFloatNeg, Operands: []ValueID{value.id}, Location: loc}, targetCarrier)
		}
	case identityRoundingTransform(plan) && plan.FixedScale == nil && !plan.Checked && integerCarrierOf(types, sourceType) == targetCarrier:
		if value, err = fb.buildExpr(argument, sourceType); err == nil {
			value = fb.readCarrier(value, loc)
		}
	default:
		value, err = fb.buildUnitRound(expr, argument, unitRound{
			source: plan.Source, target: plan.Target, mode: mode, factor: plan.Factor, offset: plan.Offset,
			failures: fb.owner.analyzer.CheckedConversionFailuresOf(expr), minimum: plan.Minimum, maximum: plan.Maximum, fixedScale: plan.FixedScale,
		}, targetType, point, protected)
	}
	if err != nil {
		return builtValue{}, err
	}
	if !plan.Checked && protected {
		fb.failures.routed[expr] = true
	}
	return fb.publishRounded(expr, value, targetType, point, protected)
}

// publishRounded gives a rounded carrier value its quantity or named identity.
// A constrained target checks its contracts first, unless Sema already decided
// them for a constant.
// Rules: rules/types/contracts.md — §§ 12, 13.1; rules/compiler/semantic_ir.md — § 20(3).
func (fb *functionBuilder) publishRounded(expr ast.Expression, value builtValue, targetType TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	call, isCall := expr.(*ast.CallExpression)
	if isCall {
		if plan, checked := fb.owner.analyzer.ResolvedNamedContractConversionOf(call); checked {
			carrierType, err := fb.owner.internType(plan.CarrierType)
			if err != nil {
				return builtValue{}, err
			}
			if plan.Unavailable == "" && plan.FixedScale != nil {
				return fb.finishFixedScaleContracts(call, plan, value, targetType, point, protected)
			}
			if plan.Unavailable == "" {
				plan.Unavailable = namedContractReadiness(fb.owner.module.Types, carrierType, plan)
			}
			if plan.Unavailable != "" {
				return builtValue{}, fb.unsupported("checked conversion into "+plan.TargetType.Name+": "+plan.Unavailable, call.Token)
			}
			return fb.constructValidated(call, plan, value, carrierType, targetType, point, protected)
		}
	}
	return fb.publishCarrier(value, targetType, location(expressionToken(expr))), nil
}

// unitRoundPair reports the carriers unit.round converts between.
// Rules: rules/types/units.md — § 30(4).
func unitRoundPair(types *TypeTable, source, candidate TypeID) bool {
	fromFloat := typeHasKind(types, source, TypeFloat)
	if !fromFloat && !isBuiltinIntegerType(types, source) && !isPlainDecimalType(types, source) {
		return false
	}
	return typeHasKind(types, candidate, TypeFloat) || isPlainDecimalType(types, candidate) || fromFloat && isBuiltinIntegerType(types, candidate)
}

// verifyUnitRound checks unit.round: its plan, the carrier pair, the mode, and
// either no failures or the complete ordered list of the pair with one bool
// flag each.
// Rules: rules/types/units.md — § 30; rules/compiler/semantic_ir.md — §§ 17, 20(5)-(6).
func verifyUnitRound(module *Module, op Operation, values map[ValueID]Value) error {
	if err := verifyUnitConversionFacts(module, op); err != nil {
		return err
	}
	if len(op.Operands) != 1 || len(op.Results) == 0 {
		return fmt.Errorf("unit.round requires one operand and a candidate")
	}
	source, candidate := values[op.Operands[0]].Type, op.Results[0].Type
	if !unitRoundPair(module.Types, source, candidate) {
		return fmt.Errorf("unit.round requires a plain numeric operand and a decimal or binary-float candidate, or an integer candidate of a binary float")
	}
	if op.UnitConversion.FixedScale != nil && (op.RoundingMode == unitExactMode || !isPlainDecimalType(module.Types, candidate)) {
		return fmt.Errorf("a fixed scale requires a rounded decimal candidate")
	}
	known := op.RoundingMode == unitExactMode
	for _, kind := range floatRoundKindOf {
		known = known || kind == op.RoundingMode
	}
	if !known {
		return fmt.Errorf("unit.round has unknown rounding %q", op.RoundingMode)
	}
	if len(op.ConversionFailures) == 0 {
		if len(op.Results) != 1 {
			return fmt.Errorf("a proven unit.round yields only its candidate")
		}
		return nil
	}
	var want []string
	for _, failure := range unitRoundFailures(module.Types, source, candidate, op.RoundingMode) {
		want = append(want, string(failure))
	}
	if got := strings.Join(op.ConversionFailures, ","); got != strings.Join(want, ",") || len(op.Results) != 2+len(want) {
		return fmt.Errorf("unit.round reports %s with one flag each, got %q", strings.Join(want, ","), got)
	}
	for _, flag := range op.Results[1:] {
		if !typeHasKind(module.Types, flag.Type, TypeBool) {
			return fmt.Errorf("unit.round requires bool failure flags")
		}
	}
	return nil
}
