package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// Decimal core member operations (core-library.md §§ 10.2, 10.5) on a plain
// decimal or decimal128 value:
//   - OpDecimalAbs yields the magnitude at the same scale and whether it
//     failed (only the minimum coefficient, OverflowError.Overflow).
//   - OpDecimalRoundTo rounds once by RoundingMode to the exact requested
//     int32 scale and yields whether it failed (PrecisionExhausted only).
//   - OpDecimalIntegral rounds once by RoundingMode to a mathematical integer
//     at the nearest exact scale to 0 (Floor/Ceiling/Truncate/Round).
//   - OpDecimalNormalize removes exact trailing coefficient zeros; a zero
//     becomes scale 0.
//
// Rules: rules/library/core-library.md — §§ 10.2, 10.5.
const (
	OpDecimalAbs       OpKind = "decimal.abs"
	OpDecimalRoundTo   OpKind = "decimal.round-to"
	OpDecimalIntegral  OpKind = "decimal.integral"
	OpDecimalNormalize OpKind = "decimal.normalize"
)

// verifyDecimalCoreOperation checks the operand and result shapes of the
// decimal core member operations and their rounding kinds.
// Rules: rules/library/core-library.md — §§ 10.3, 10.5.
func verifyDecimalCoreOperation(types *TypeTable, op Operation, values map[ValueID]Value) error {
	operands, results, rounds := 1, 1, false
	switch op.Kind {
	case OpDecimalAbs:
		results = 2
	case OpDecimalRoundTo:
		operands, results, rounds = 2, 2, true
	case OpDecimalIntegral:
		rounds = true
	}
	if len(op.Operands) != operands || len(op.Results) != results {
		return fmt.Errorf("invalid %s arity", op.Kind)
	}
	valueType := values[op.Operands[0]].Type
	if !isPlainDecimalType(types, valueType) || op.Results[0].Type != valueType {
		return fmt.Errorf("%s must produce its plain decimal operand's type", op.Kind)
	}
	if results == 2 && !typeHasKind(types, op.Results[1].Type, TypeBool) {
		return fmt.Errorf("%s failure flag must be bool", op.Kind)
	}
	if operands == 2 && !isIntegerCarrierType(types, values[op.Operands[1]].Type) {
		return fmt.Errorf("%s requested scale must be int32", op.Kind)
	}
	if rounds != floatRoundKinds[op.RoundingMode] || (!rounds && op.RoundingMode != "") {
		return fmt.Errorf("invalid %s rounding %q", op.Kind, op.RoundingMode)
	}
	return nil
}

// decimalCoreIntegralModes are the fixed roundings of the integral members.
var decimalCoreIntegralModes = map[string]string{"Floor": "floor", "Ceiling": "ceiling", "Truncate": "truncate", "Round": "nearest-even"}

// buildDecimalCoreMember lowers a decimal core property or method from Sema's
// resolved member plan: the receiver, then the arguments left to right, then
// the member's operation on the receiver's plain decimal carrier. A named
// receiver is read through named.convert. A T-producing member of a
// fixed-scale decimal T follows its MD-049 § 12(7) FixedScaleMemberPlan:
// Min/Max/Clamp select one of their T operands unchanged, Floor/Ceiling/
// Truncate/Round place the integral result exactly on T's grid S (a
// coefficient that does not fit fails as ArithmeticError.PrecisionExhausted
// under the checked-operation panic rules) and Abs keeps the scale; unless
// the plan proves the result valid, T's contracts are checked before the T
// value is published. A runtime RoundingMode argument dispatches over the
// enum cases, rounding exactly once. ToInt* converts exactly or by its mode;
// ToFloat* rounds once by nearest-even or its mode (decimal.to-float).
// Rules: rules/library/core-library.md — §§ 10.2, 10.5, 10A(3); rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 21–26;
// rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — § 12(7).
func (fb *functionBuilder) buildDecimalCoreMember(expr ast.Expression, member *ast.MemberExpression, arguments []ast.Expression) (builtValue, bool, error) {
	plan, ok := fb.owner.analyzer.ResolvedDecimalMemberPlanOf(expr)
	if !ok || plan.MemberID == "" || plan.Name == "Scale" {
		return builtValue{}, false, nil
	}
	token := member.Property.Token
	loc := location(token)
	if len(plan.Operands) == 0 {
		return builtValue{}, true, fb.unsupported("decimal "+plan.Name+" without its receiver operand", token)
	}
	types := fb.owner.module.Types
	receiverType, err := fb.owner.internType(plan.Operands[0].Type)
	if err != nil {
		return builtValue{}, true, err
	}
	carrier := integerCarrierOf(types, receiverType)
	if !typeHasKind(types, carrier, TypeDecimal, TypeDecimal128) {
		return builtValue{}, true, fb.unsupported("decimal "+plan.Name+" receiver without a decimal carrier", token)
	}
	resultType, err := fb.owner.internType(plan.ResultType)
	if err != nil {
		return builtValue{}, true, err
	}
	// valueType is the member's value result: T of Result[T, E] or the result.
	valueType := resultType
	if plan.ResultType.Kind == sema.ResultType && len(plan.ResultType.TypeArgs) == 2 {
		if valueType, err = fb.owner.internType(plan.ResultType.TypeArgs[0]); err != nil {
			return builtValue{}, true, err
		}
	}
	fixed := plan.FixedScale
	decimalResult := typeHasKind(types, valueType, TypeDecimal, TypeDecimal128)
	if decimalResult && valueType != carrier {
		if fixed == nil || integerCarrierOf(types, valueType) != carrier {
			return builtValue{}, true, fb.unsupported("decimal "+plan.Name+" producing named "+plan.ResultType.Name+" without a fixed-scale member plan", token)
		}
		if !fixed.Proven && fixed.Unavailable != "" {
			return builtValue{}, true, fb.unsupported("decimal "+plan.Name+" on fixed-scale "+plan.Operands[0].Type.Name+": "+fixed.Unavailable, token)
		}
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, true, err
	}
	receiver, err := fb.buildExpr(member.Object, receiverType)
	if err != nil {
		return builtValue{}, true, err
	}
	if receiver.typ != receiverType {
		return builtValue{}, true, fb.unsupported("decimal "+plan.Name+" receiver of another type", token)
	}
	read := func(value builtValue) builtValue {
		if value.typ == carrier {
			return value
		}
		return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, carrier)
	}
	value := read(receiver)
	compare := func(predicate IntegerComparePredicate, left, right builtValue) builtValue {
		return fb.result(Operation{Kind: OpDecimalCompare, IntegerCompare: predicate, Operands: []ValueID{read(left).id, read(right).id}, Location: loc}, boolType)
	}
	zero := func() builtValue {
		decimal := DecimalConstant{Coefficient: big.NewInt(0), Scale: 0, Lexeme: "0e0"}
		return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: loc}, carrier)
	}
	operand := func(index int, typeID TypeID) (builtValue, error) {
		if index >= len(arguments) {
			return builtValue{}, fb.unsupported("decimal "+plan.Name+" without its argument", token)
		}
		built, err := fb.buildExpr(arguments[index], typeID)
		if err == nil && built.typ != typeID {
			err = fb.unsupported("decimal "+plan.Name+" argument of another type", token)
		}
		return built, err
	}
	scaleOperand := func() (builtValue, error) {
		scaleType, err := fb.owner.internType(sema.Type{Name: "int32", Kind: sema.IntType})
		if err != nil {
			return builtValue{}, err
		}
		return operand(0, scaleType)
	}
	// publish turns a carrier result into the member's value type: the
	// carrier itself, or T after grid placement and T's contract checks.
	publish := func(result builtValue, onGrid bool) (builtValue, error) {
		if valueType == carrier {
			return result, nil
		}
		if !onGrid {
			placed, err := fb.decimalPlaceOnGrid(result, fixed.Scale, plan.Name, loc)
			if err != nil {
				return builtValue{}, err
			}
			result = placed
		}
		if !fixed.Proven && len(fixed.Checks) > 0 {
			var contractPoint *sema.TryFailurePoint
			if point, routed := fb.contractFailurePoint(expr); routed {
				contractPoint = &point
			}
			if err := fb.emitFixedScaleContractChecks(result, carrier, fixed.Scale, fixed.Checks, contractPoint, expr, loc); err != nil {
				return builtValue{}, err
			}
		}
		return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{result.id}, Location: loc}, valueType), nil
	}
	switch plan.Name {
	case "ToInt", "ToInt32", "ToInt64", "ToInt128", "ToFloat", "ToFloat32", "ToFloat64":
		result, err := fb.buildDecimalToIntegerMember(plan, value, arguments, resultType, boolType, token)
		return result, true, err
	case "IsZero":
		return compare(IntegerCompareEQ, value, zero()), true, nil
	case "IsPositive":
		return compare(IntegerCompareGT, value, zero()), true, nil
	case "IsNegative":
		return compare(IntegerCompareLT, value, zero()), true, nil
	case "IsInteger":
		truncated := fb.result(Operation{Kind: OpDecimalIntegral, RoundingMode: "truncate", Operands: []ValueID{value.id}, Location: loc}, carrier)
		return compare(IntegerCompareEQ, truncated, value), true, nil
	case "Sign":
		result, err := fb.buildDecimalSign(value, compare, zero, resultType, loc)
		return result, true, err
	case "Floor", "Ceiling", "Truncate", "Round":
		mode := floatRoundKindOf[plan.RoundingMode]
		if mode == "" || mode != decimalCoreIntegralModes[plan.Name] {
			return builtValue{}, true, fb.unsupported("decimal "+plan.Name+" rounding "+plan.RoundingMode, token)
		}
		integral := fb.result(Operation{Kind: OpDecimalIntegral, RoundingMode: mode, Operands: []ValueID{value.id}, Location: loc}, carrier)
		result, err := publish(integral, false)
		return result, true, err
	case "Normalize":
		result, err := publish(fb.result(Operation{Kind: OpDecimalNormalize, Operands: []ValueID{value.id}, Location: loc}, carrier), false)
		return result, true, err
	case "Min", "Max":
		other, err := operand(0, receiverType)
		if err != nil {
			return builtValue{}, true, err
		}
		if valueType != receiverType {
			return builtValue{}, true, fb.unsupported("decimal "+plan.Name+" result of another type than its operands", token)
		}
		// The receiver wins a tie: the other operand is taken only when it
		// is strictly smaller (Min) or greater (Max). The selected operand is
		// returned unchanged, so a fixed-scale T needs no construction.
		predicate := IntegerCompareLT
		if plan.Name == "Max" {
			predicate = IntegerCompareGT
		}
		return fb.decimalChoose(compare(predicate, other, receiver), other, receiver, receiverType, loc), true, nil
	case "Abs":
		magnitude := fb.newValue(carrier, OwnershipImmediate, loc)
		failed := fb.newValue(boolType, OwnershipImmediate, loc)
		fb.emit(Operation{Kind: OpDecimalAbs, Operands: []ValueID{value.id}, Results: []Value{magnitude, failed}, Location: loc})
		result, err := fb.decimalCoreResult(plan, resultType, builtValue{id: failed.ID, typ: boolType}, nil, "Overflow", "", func() (builtValue, error) {
			return publish(builtValue{id: magnitude.ID, typ: carrier}, true)
		}, token)
		return result, true, err
	case "Clamp":
		minimum, err := operand(0, receiverType)
		if err != nil {
			return builtValue{}, true, err
		}
		maximum, err := operand(1, receiverType)
		if err != nil {
			return builtValue{}, true, err
		}
		if valueType != receiverType {
			return builtValue{}, true, fb.unsupported("decimal Clamp result of another type than its operands", token)
		}
		invalid := compare(IntegerCompareGT, minimum, maximum)
		errorBlock, valid := fb.newBlock(), fb.newBlock()
		join := fb.newBlock()
		joined := fb.newValue(resultType, OwnershipImmediate, loc)
		join.Parameters = []Value{joined}
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{invalid.id}, Successors: []BranchTarget{{Block: errorBlock.ID}, {Block: valid.ID}}, Location: loc})
		fb.current = errorBlock
		failure, err := fb.decimalCoreError(plan, resultType, "InvalidRange", token)
		if err != nil {
			return builtValue{}, true, err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{failure.id}}}, Location: loc})
		fb.current = valid
		raised := fb.decimalChoose(compare(IntegerCompareLT, receiver, minimum), minimum, receiver, receiverType, loc)
		clamped := fb.decimalChoose(compare(IntegerCompareGT, raised, maximum), maximum, raised, receiverType, loc)
		success := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{clamped.id}, Location: loc}, resultType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{success.id}}}, Location: loc})
		fb.current = join
		return builtValue{id: joined.ID, typ: resultType}, true, nil
	case "RoundTo":
		scale, err := scaleOperand()
		if err != nil {
			return builtValue{}, true, err
		}
		var rounded, failed builtValue
		if plan.RoundingArgument >= 0 && plan.RoundingMode == "" {
			rounded, failed, err = fb.decimalRoundToDispatch(plan, value, scale, arguments, carrier, boolType, token)
			if err != nil {
				return builtValue{}, true, err
			}
		} else {
			mode := floatRoundKindOf[plan.RoundingMode]
			if mode == "" {
				return builtValue{}, true, fb.unsupported("decimal RoundTo rounding "+plan.RoundingMode, token)
			}
			roundedValue := fb.newValue(carrier, OwnershipImmediate, loc)
			failedValue := fb.newValue(boolType, OwnershipImmediate, loc)
			fb.emit(Operation{Kind: OpDecimalRoundTo, RoundingMode: mode, Operands: []ValueID{value.id, scale.id}, Results: []Value{roundedValue, failedValue}, Location: loc})
			rounded, failed = builtValue{id: roundedValue.ID, typ: carrier}, builtValue{id: failedValue.ID, typ: boolType}
		}
		result, err := fb.decimalCoreResult(plan, resultType, failed, nil, "PrecisionExhausted", "", func() (builtValue, error) {
			return publish(rounded, true)
		}, token)
		return result, true, err
	case "Rescale":
		scale, err := scaleOperand()
		if err != nil {
			return builtValue{}, true, err
		}
		rescaled := fb.newValue(carrier, OwnershipImmediate, loc)
		failed := fb.newValue(boolType, OwnershipImmediate, loc)
		exhausted := fb.newValue(boolType, OwnershipImmediate, loc)
		fb.emit(Operation{Kind: OpDecimalRescale, Operands: []ValueID{value.id, scale.id}, Results: []Value{rescaled, failed, exhausted}, Location: loc})
		result, err := fb.decimalCoreResult(plan, resultType, builtValue{id: failed.ID, typ: boolType}, &builtValue{id: exhausted.ID, typ: boolType}, "PrecisionExhausted", "PrecisionLoss", func() (builtValue, error) {
			return publish(builtValue{id: rescaled.ID, typ: carrier}, true)
		}, token)
		return result, true, err
	}
	return builtValue{}, true, fb.unsupported("decimal core member "+plan.Name, token)
}

// decimalRoundToDispatch rounds by a runtime RoundingMode argument: the mode
// is evaluated after the scale (source order) and compared with each enum
// case in declaration order; exactly one decimal.round-to with that case's
// fixed mode runs, and its (value, failed) pair joins.
// Rules: rules/library/core-library.md — §§ 10.3, 10.5(2)-(3); rules/mlir/packages/sec-mlir-dialect_package21.md — § 26.
func (fb *functionBuilder) decimalRoundToDispatch(plan sema.ResolvedDecimalMemberPlan, value, scale builtValue, arguments []ast.Expression, carrier, boolType TypeID, token lexer.Token) (builtValue, builtValue, error) {
	loc := location(token)
	join := fb.newBlock()
	rounded := fb.newValue(carrier, OwnershipImmediate, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	join.Parameters = []Value{rounded, failed}
	err := fb.dispatchRoundingMode(plan, arguments, boolType, token, func(mode string) {
		fb.decimalRoundToInto(join, mode, value, scale, carrier, boolType, loc)
	})
	if err != nil {
		return builtValue{}, builtValue{}, err
	}
	fb.current = join
	return builtValue{id: rounded.ID, typ: carrier}, builtValue{id: failed.ID, typ: boolType}, nil
}

// decimalRoundToInto emits one decimal.round-to with a fixed mode and
// branches its (value, failed) pair to join.
// Rules: rules/library/core-library.md — § 10.5(2)-(3).
func (fb *functionBuilder) decimalRoundToInto(join *Block, mode string, value, scale builtValue, carrier, boolType TypeID, loc Location) {
	rounded := fb.newValue(carrier, OwnershipImmediate, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpDecimalRoundTo, RoundingMode: mode, Operands: []ValueID{value.id, scale.id}, Results: []Value{rounded, failed}, Location: loc})
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{rounded.ID, failed.ID}}}, Location: loc})
}

// decimalPlaceOnGrid represents a carrier value exactly at the fixed scale S
// of T (MD-049 § 12(4)): decimal.rescale never rounds, and a coefficient
// that does not fit (or digits the grid cannot hold) fails as
// ArithmeticError.PrecisionExhausted under the checked-operation panic
// rules, like T op T.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(4), 12(7).
func (fb *functionBuilder) decimalPlaceOnGrid(value builtValue, scale int32, operator string, loc Location) (builtValue, error) {
	scaleType, err := fb.owner.internType(sema.Type{Name: "int32", Kind: sema.IntType})
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	target := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(int64(scale)), Location: loc}, scaleType)
	placed := fb.newValue(value.typ, OwnershipImmediate, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	exhausted := fb.newValue(boolType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpDecimalRescale, Operands: []ValueID{value.id, target.id}, Results: []Value{placed, failed, exhausted}, Location: loc})
	failure, success := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: failure.ID}, {Block: success.ID}}, Location: loc})
	fb.current = failure
	reasonType := fb.owner.module.Types.Intern(Type{Kind: TypeArithmeticFailureReason, Name: "ArithmeticFailureReason"})
	reason := fb.result(Operation{Kind: OpArithmeticFailureReasonConstant, FailureReason: ArithmeticFailurePrecisionExhausted, Location: loc}, reasonType)
	fb.emit(Operation{Kind: OpArithmeticFailure, Operands: []ValueID{reason.id}, FailureCategory: ArithmeticFailureOverflow, Operator: operator, Location: loc})
	fb.current = success
	return builtValue{id: placed.ID, typ: value.typ}, nil
}

// buildDecimalSign yields -1, 0 or 1 in the member's int result type
// according to the mathematical sign of the receiver.
// Rules: rules/library/core-library.md — § 10.2 "Sign".
func (fb *functionBuilder) buildDecimalSign(receiver builtValue, compare func(IntegerComparePredicate, builtValue, builtValue) builtValue, zero func() builtValue, intType TypeID, loc Location) (builtValue, error) {
	if !isIntegerCarrierType(fb.owner.module.Types, intType) {
		return builtValue{}, fmt.Errorf("decimal Sign needs an integer result type")
	}
	constant := func(value int64) builtValue {
		return fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(value), Location: loc}, intType)
	}
	negative := compare(IntegerCompareLT, receiver, zero())
	positive := compare(IntegerCompareGT, receiver, zero())
	magnitude := fb.decimalChoose(positive, constant(1), constant(0), intType, loc)
	return fb.decimalChoose(negative, constant(-1), magnitude, intType, loc), nil
}

// decimalChoose selects yes when condition holds and no otherwise, through a
// conditional branch into a join block parameter.
// Rules: rules/compiler/semantic_ir.md — "Control flow".
func (fb *functionBuilder) decimalChoose(condition, yes, no builtValue, typeID TypeID, loc Location) builtValue {
	taken, other, join := fb.newBlock(), fb.newBlock(), fb.newBlock()
	joined := fb.newValue(typeID, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: taken.ID}, {Block: other.ID}}, Location: loc})
	for _, edge := range []struct {
		block *Block
		value builtValue
	}{{taken, yes}, {other, no}} {
		fb.current = edge.block
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{edge.value.id}}}, Location: loc})
	}
	fb.current = join
	return builtValue{id: joined.ID, typ: typeID}
}

// decimalCoreError builds Err(E.caseName) of the member's declared Result.
// Rules: rules/library/core-library.md — § 10.5; rules/errors/errorhandling.md — § 3.
func (fb *functionBuilder) decimalCoreError(plan sema.ResolvedDecimalMemberPlan, resultType TypeID, caseName string, token lexer.Token) (builtValue, error) {
	errorType, err := fb.owner.internType(plan.ErrorType)
	if err != nil {
		return builtValue{}, err
	}
	definition, ok := fb.owner.enumDefinition(errorType)
	if !ok {
		return builtValue{}, fb.unsupported("decimal "+plan.Name+" error enum definition", token)
	}
	caseID, ok := enumCaseIDByName(definition, caseName)
	if !ok {
		return builtValue{}, fb.unsupported("decimal "+plan.Name+" error case "+caseName, token)
	}
	loc := location(token)
	value := fb.result(Operation{Kind: OpEnumConstant, EnumCase: caseID, Location: loc}, errorType)
	return fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{value.id}, Location: loc}, resultType), nil
}

// decimalCoreResult builds the member's Result from a failure flag: Ok of the
// value success builds on the success edge, otherwise Err(primary), or Err(secondary) when a second flag
// exists and is false (Rescale: exhausted selects PrecisionExhausted over
// PrecisionLoss).
// Rules: rules/library/core-library.md — §§ 10.1, 10.5; rules/errors/errorhandling.md — § 3.
func (fb *functionBuilder) decimalCoreResult(plan sema.ResolvedDecimalMemberPlan, resultType TypeID, failed builtValue, which *builtValue, primary, secondary string, success func() (builtValue, error), token lexer.Token) (builtValue, error) {
	loc := location(token)
	failure, successBlock, join := fb.newBlock(), fb.newBlock(), fb.newBlock()
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.id}, Successors: []BranchTarget{{Block: failure.ID}, {Block: successBlock.ID}}, Location: loc})
	fb.current = failure
	cases := []struct {
		name  string
		block *Block
	}{{primary, failure}}
	if which != nil {
		first, second := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{which.id}, Successors: []BranchTarget{{Block: first.ID}, {Block: second.ID}}, Location: loc})
		cases = []struct {
			name  string
			block *Block
		}{{primary, first}, {secondary, second}}
	}
	for _, edge := range cases {
		fb.current = edge.block
		errResult, err := fb.decimalCoreError(plan, resultType, edge.name, token)
		if err != nil {
			return builtValue{}, err
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{errResult.id}}}, Location: loc})
	}
	fb.current = successBlock
	value, err := success()
	if err != nil {
		return builtValue{}, err
	}
	okResult := fb.result(Operation{Kind: OpResultOk, Operands: []ValueID{value.id}, Location: loc}, resultType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{okResult.id}}}, Location: loc})
	fb.current = join
	return builtValue{id: joined.ID, typ: resultType}, nil
}
