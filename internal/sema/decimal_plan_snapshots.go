package sema

import "math/big"

// decimalPlanTypeSnapshot retains nested result/reference decimal contracts in
// addition to the scalar/unit facts of the canonical conversion snapshot.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§24–26.
func decimalPlanTypeSnapshot(typ Type) Type {
	result := decimalConversionTypeSnapshot(typ)
	if typ.Element != nil {
		element := decimalPlanTypeSnapshot(*typ.Element)
		result.Element = &element
	}
	for index, arg := range typ.TypeArgs {
		result.TypeArgs[index] = decimalPlanTypeSnapshot(arg)
	}
	return result
}

// cloneDecimalPlanOperands owns source evidence independently of both producer
// maps and previous query results, including exact arbitrary-precision values.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func cloneDecimalPlanOperands(operands []DecimalPlanOperand) []DecimalPlanOperand {
	result := append([]DecimalPlanOperand(nil), operands...)
	for index := range result {
		result[index].Type = decimalPlanTypeSnapshot(result[index].Type)
		result[index].Integer = cloneConversionInteger(result[index].Integer)
		if result[index].Decimal != nil {
			value := *result[index].Decimal
			value.Coefficient = cloneConversionInteger(value.Coefficient)
			result[index].Decimal = &value
		}
	}
	return result
}

// cloneDecimalOperatorPlan detaches all policy, constant, error and type facts.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func cloneDecimalOperatorPlan(plan ResolvedDecimalOperatorPlan) ResolvedDecimalOperatorPlan {
	plan.Operands = cloneDecimalPlanOperands(plan.Operands)
	plan.ResultType = decimalPlanTypeSnapshot(plan.ResultType)
	plan.ErrorType = decimalPlanTypeSnapshot(plan.ErrorType)
	plan.Effects = append([]EffectKind(nil), plan.Effects...)
	plan.Semantics.PossibleFailures = append([]string(nil), plan.Semantics.PossibleFailures...)
	if plan.Semantics.FixedScale != nil {
		value := *plan.Semantics.FixedScale
		plan.Semantics.FixedScale = &value
	}
	if plan.Semantics.Constant != nil {
		value := *plan.Semantics.Constant
		value.Coefficient = cloneConversionInteger(value.Coefficient)
		plan.Semantics.Constant = &value
	}
	return plan
}

// cloneDecimalMemberPlan detaches the existing named-grid/contract checks and
// nested result/error types along with operand, effect and constant evidence.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§24–26.
func cloneDecimalMemberPlan(plan ResolvedDecimalMemberPlan) ResolvedDecimalMemberPlan {
	plan.Operands = cloneDecimalPlanOperands(plan.Operands)
	plan.ResultType = decimalPlanTypeSnapshot(plan.ResultType)
	plan.ErrorType = decimalPlanTypeSnapshot(plan.ErrorType)
	plan.Effects = append([]EffectKind(nil), plan.Effects...)
	if plan.ScaleUpdate != nil {
		update := *plan.ScaleUpdate
		update.LeftType, update.ResultType = decimalPlanTypeSnapshot(update.LeftType), decimalPlanTypeSnapshot(update.ResultType)
		if update.RightType != nil {
			right := decimalPlanTypeSnapshot(*update.RightType)
			update.RightType = &right
		}
		if update.OperandType != nil {
			operand := decimalPlanTypeSnapshot(*update.OperandType)
			update.OperandType = &operand
		}
		plan.ScaleUpdate = &update
	}
	if plan.FixedScale != nil {
		fixed := *plan.FixedScale
		fixed.Checks = append([]FixedScaleDecimalCheck(nil), fixed.Checks...)
		for index := range fixed.Checks {
			check := &fixed.Checks[index]
			check.Low, check.High = cloneConversionInteger(check.Low), cloneConversionInteger(check.High)
			check.Members = append([]*big.Int(nil), check.Members...)
			for i, value := range check.Members {
				check.Members[i] = cloneConversionInteger(value)
			}
		}
		plan.FixedScale = &fixed
	}
	return plan
}
