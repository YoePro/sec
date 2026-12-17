package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildFixedScaleDecimalConversion lowers a runtime conversion into a
// constrained fixed-scale decimal type T with grid S (MD-049 § 15(3)) under
// try. The source is evaluated once and widened exactly to decimal128;
// decimal.rescale places it at S without rounding (dropped nonzero digits
// are ConversionError.PrecisionLoss, a coefficient beyond 128 bits
// OutOfRange); a 64-bit carrier then checks the coefficient at S against
// its signed range (OutOfRange) before the exact narrowing. T's value
// contracts follow in source order (ConversionError.Contract), and only a
// value that passed every check becomes a T with exactly (coefficient, S).
// An integer source wider than the decimal128 coefficient is range-checked
// as an integer first, which needs S >= 0.
//
// Rules:
//   - rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — § 15(3)
//   - rules/types/contracts.md — §§ 12, 13, 13.1
//   - rules/types/types.md — § 25
func (fb *functionBuilder) buildFixedScaleDecimalConversion(call *ast.CallExpression, plan sema.ResolvedNamedContractConversion) (builtValue, error) {
	types := fb.owner.module.Types
	token := call.Token
	loc := location(token)
	scale := *plan.FixedScale
	point, protected := fb.failurePoint(call)
	if !protected {
		return builtValue{}, fb.unsupported("checked conversion into "+plan.TargetType.Name+" outside try", token)
	}
	targetType, err := fb.owner.internType(plan.TargetType)
	if err != nil {
		return builtValue{}, err
	}
	carrier := integerCarrierOf(types, targetType)
	wide, err := fb.owner.internType(sema.Type{Name: "decimal128", Kind: sema.DecimalType})
	if err != nil {
		return builtValue{}, err
	}
	if !isPlainDecimalType(types, carrier) {
		return builtValue{}, fmt.Errorf("fixed-scale decimal %s has no decimal carrier", plan.TargetType.Name)
	}
	carrierBits := 64
	if carrier == wide {
		carrierBits = 128
	}
	sourceType, err := fb.owner.internType(plan.SourceType)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	errorType, err := fb.owner.internType(point.ErrorType)
	if err != nil {
		return builtValue{}, err
	}
	definition, ok := fb.owner.unionDefinition(errorType)
	if !ok {
		return builtValue{}, fb.unsupported("ConversionError union definition", token)
	}
	variant := func(name sema.ConversionFailureKind) (UnionVariantIndex, error) {
		for index, candidate := range definition.Variants {
			if candidate.Name == string(name) && candidate.Kind == UnionVariantEmpty {
				return UnionVariantIndex(index), nil
			}
		}
		return 0, fb.unsupported("ConversionError."+string(name), token)
	}
	// failIf routes reason to the try when condition holds and continues
	// where it does not.
	failIf := func(condition builtValue, reason sema.ConversionFailureKind) error {
		index, err := variant(reason)
		if err != nil {
			return err
		}
		failure, next := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: failure.ID}, {Block: next.ID}}, Location: loc})
		fb.current = failure
		fb.routeFailure(call, fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: index, Location: loc}, errorType), loc)
		fb.current = next
		return nil
	}
	// checkedConvert converts after a check that already excludes its
	// PrecisionLoss; the verified checked form keeps that reason's edge.
	checkedConvert := func(value builtValue, target TypeID) (builtValue, error) {
		numeric := sema.ResolvedNumericConversionPlan{SourceType: plan.SourceType, TargetType: plan.CarrierType,
			Failures: []sema.ConversionFailureKind{sema.ConversionFailurePrecisionLoss}, RuntimeCheck: true}
		return fb.buildCheckedConversionWith(call, numeric, point, target, func() (builtValue, error) { return value, nil }, Operation{Kind: OpDecimalConvert})
	}

	value, err := fb.buildExpr(call.Arguments[0], sourceType)
	if err != nil {
		return builtValue{}, err
	}
	value = fb.readDecimalCarrier(value, call)
	switch {
	case isPlainDecimalType(types, value.typ):
		if value.typ != wide {
			value = fb.result(Operation{Kind: OpDecimalConvert, Operands: []ValueID{value.id}, Location: loc}, wide)
		}
	case isBuiltinIntegerType(types, value.typ):
		integer, _ := types.Lookup(value.typ)
		bits := int(integer.BitWidth)
		if bits == 0 {
			bits = 64
		}
		magnitude := bits
		if integer.Signed {
			magnitude--
		}
		if magnitude <= 127 {
			value = fb.result(Operation{Kind: OpDecimalConvert, Operands: []ValueID{value.id}, Location: loc}, wide)
			break
		}
		if scale < 0 {
			return builtValue{}, fb.unsupported("conversion of a wider-than-128-bit integer into "+plan.TargetType.Name+" with a negative fixed scale", token)
		}
		// n·10^S fits the carrier coefficient exactly when n does within
		// [ceil(min/10^S), floor(max/10^S)].
		power := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
		limit := new(big.Int).Lsh(big.NewInt(1), uint(carrierBits-1))
		high := new(big.Int).Quo(new(big.Int).Sub(limit, big.NewInt(1)), power)
		low := new(big.Int).Neg(new(big.Int).Quo(limit, power))
		compare := func(predicate IntegerComparePredicate, bound *big.Int) builtValue {
			constant := fb.result(Operation{Kind: OpConstInt, Integer: bound, Location: loc}, value.typ)
			return fb.result(Operation{Kind: OpIntCompare, IntegerCompare: predicate, Operands: []ValueID{value.id, constant.id}, Location: loc}, boolType)
		}
		if integer.Signed {
			if err := failIf(compare(IntegerCompareLT, low), sema.ConversionFailureOutOfRange); err != nil {
				return builtValue{}, err
			}
		}
		if err := failIf(compare(IntegerCompareGT, high), sema.ConversionFailureOutOfRange); err != nil {
			return builtValue{}, err
		}
		if value, err = checkedConvert(value, wide); err != nil {
			return builtValue{}, err
		}
	default:
		return builtValue{}, fb.unsupported("conversion into "+plan.TargetType.Name+" from "+plan.SourceType.Name, token)
	}

	// Exact placement on the grid S.
	scaleType, err := fb.owner.internType(sema.Type{Name: "int32", Kind: sema.IntType})
	if err != nil {
		return builtValue{}, err
	}
	target := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(int64(scale)), Location: loc}, scaleType)
	placed := fb.newValue(wide, OwnershipImmediate, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	exhausted := fb.newValue(boolType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpDecimalRescale, Operands: []ValueID{value.id, target.id}, Results: []Value{placed, failed, exhausted}, Location: loc})
	failure, success := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: failure.ID}, {Block: success.ID}}, Location: loc})
	fb.current = failure
	if err := failIf(builtValue{id: exhausted.ID, typ: boolType}, sema.ConversionFailureOutOfRange); err != nil {
		return builtValue{}, err
	}
	lossIndex, err := variant(sema.ConversionFailurePrecisionLoss)
	if err != nil {
		return builtValue{}, err
	}
	fb.routeFailure(call, fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: lossIndex, Location: loc}, errorType), loc)
	fb.current = success
	value = builtValue{id: placed.ID, typ: wide}

	if carrier != wide {
		limit := new(big.Int).Lsh(big.NewInt(1), 63)
		bound := func(coefficient *big.Int) builtValue {
			decimal := DecimalConstant{Coefficient: coefficient, Scale: scale, Lexeme: fmt.Sprintf("%se%d", coefficient, -int64(scale))}
			return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: loc}, wide)
		}
		compare := func(predicate IntegerComparePredicate, right builtValue) builtValue {
			return fb.result(Operation{Kind: OpDecimalCompare, IntegerCompare: predicate, Operands: []ValueID{value.id, right.id}, Location: loc}, boolType)
		}
		if err := failIf(compare(IntegerCompareLT, bound(new(big.Int).Neg(limit))), sema.ConversionFailureOutOfRange); err != nil {
			return builtValue{}, err
		}
		if err := failIf(compare(IntegerCompareGT, bound(new(big.Int).Sub(limit, big.NewInt(1)))), sema.ConversionFailureOutOfRange); err != nil {
			return builtValue{}, err
		}
		if value, err = checkedConvert(value, carrier); err != nil {
			return builtValue{}, err
		}
	}

	if err := fb.emitFixedScaleChecksWith(value, carrier, scale, plan.DecimalChecks, loc, func(check sema.FixedScaleDecimalCheck) error {
		predicate := sema.ResolvedContractPredicate{Kind: check.Kind, DeclarationIndex: check.DeclarationIndex}
		violation, err := fb.contractViolationError(point.ErrorType, predicate, token, loc)
		if err != nil {
			return err
		}
		fb.routeFailure(call, violation, loc)
		return nil
	}); err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, targetType), nil
}
