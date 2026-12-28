package semantic

import (
	"fmt"
	"math"
	"math/big"
	"strconv"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildFixedScaleDecimalConversion lowers a runtime conversion into a
// constrained fixed-scale decimal type T with grid S (MD-049 § 15(3)). Under
// try each failure is its ConversionError; without try T(value) panics with
// ContractFailure, since the scale is a contract of T like its ranges
// (MD-131). The source is evaluated once and widened exactly to decimal128;
// decimal.rescale places it at S without rounding (dropped nonzero digits
// are ConversionError.PrecisionLoss, a coefficient beyond 128 bits
// OutOfRange); a 64-bit carrier then checks the coefficient at S against
// its signed range (OutOfRange) before the exact narrowing. T's value
// contracts follow in source order (ConversionError.Contract), and only a
// value that passed every check becomes a T with exactly (coefficient, S).
// An integer source wider than the decimal128 coefficient is range-checked
// as an integer first, or, for S < 0, checked for a multiple of 10^-S. A
// binary float is checked for finiteness (NonFinite) and for a multiple of
// the grid step by an exact remainder (PrecisionLoss), then compared with the
// ends of the grid in its own format (OutOfRange), before it is widened.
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
	var errorType TypeID
	var definition UnionDefinition
	if protected {
		if errorType, err = fb.owner.internType(point.ErrorType); err != nil {
			return builtValue{}, err
		}
		known := false
		if definition, known = fb.owner.unionDefinition(errorType); !known {
			return builtValue{}, fb.unsupported("ConversionError union definition", token)
		}
	}
	variant := func(name sema.ConversionFailureKind) (UnionVariantIndex, error) {
		for index, candidate := range definition.Variants {
			if candidate.Name == string(name) && candidate.Kind == UnionVariantEmpty {
				return UnionVariantIndex(index), nil
			}
		}
		return 0, fb.unsupported("ConversionError."+string(name), token)
	}
	// fail ends the current block with reason.
	fail := func(reason sema.ConversionFailureKind) error {
		if !protected {
			return fb.emitPanic(diagnostics.PanicReasonContractFailure, "", false, loc)
		}
		index, err := variant(reason)
		if err != nil {
			return err
		}
		fb.routeFailure(call, fb.result(Operation{Kind: OpUnionConstruct, UnionVariant: index, Location: loc}, errorType), loc)
		return nil
	}
	// failIf fails with reason when condition holds and continues where it
	// does not.
	failIf := func(condition builtValue, reason sema.ConversionFailureKind) error {
		failure, next := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: failure.ID}, {Block: next.ID}}, Location: loc})
		fb.current = failure
		if err := fail(reason); err != nil {
			return err
		}
		fb.current = next
		return nil
	}
	// checkedConvert converts with decimal.convert after checks that already
	// exclude its failures; the verified checked form keeps an edge per reason.
	checkedConvert := func(value builtValue, target TypeID) (builtValue, error) {
		failures := []sema.ConversionFailureKind{sema.ConversionFailurePrecisionLoss}
		if typeHasKind(types, value.typ, TypeFloat) {
			failures = floatToDecimalFailures
		}
		candidate, failed := fb.newValue(target, OwnershipImmediate, loc), fb.newValue(boolType, OwnershipImmediate, loc)
		results, names := []Value{candidate, failed}, []string{}
		for _, name := range failures {
			results, names = append(results, fb.newValue(boolType, OwnershipImmediate, loc)), append(names, string(name))
		}
		fb.emit(Operation{Kind: OpDecimalConvert, Operands: []ValueID{value.id}, Results: results, ConversionFailures: names, Location: loc})
		failure, success := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: failure.ID}, {Block: success.ID}}, Location: loc})
		fb.current = failure
		last := len(failures) - 1
		for index, reason := range failures[:last] {
			if err := failIf(builtValue{id: results[2+index].ID, typ: boolType}, reason); err != nil {
				return builtValue{}, err
			}
		}
		if err := fail(failures[last]); err != nil {
			return builtValue{}, err
		}
		fb.current = success
		return builtValue{id: candidate.ID, typ: target}, nil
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
			if value, err = fb.wideIntegerOnNegativeGrid(value, scale, bits, carrierBits, boolType, failIf, loc); err != nil {
				return builtValue{}, err
			}
			if value, err = checkedConvert(value, wide); err != nil {
				return builtValue{}, err
			}
			break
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
	case typeHasKind(types, value.typ, TypeFloat):
		if err := fb.checkFloatOnGrid(value, scale, carrierBits, boolType, failIf, token, loc); err != nil {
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
	if err := fail(sema.ConversionFailurePrecisionLoss); err != nil {
		return builtValue{}, err
	}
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

	return fb.finishFixedScaleContracts(call, plan, value, targetType, point, protected)
}

// finishFixedScaleContracts constructs the fixed-scale decimal T from its
// carrier value, already placed at T's scale, and checks T's value contracts
// in declaration order. A violation goes to the conversion's try, or is the
// ContractFailure panic without one.
// Rules: rules/types/contracts.md — §§ 12, 13.1, 16(4); rules/types/units.md — § 30(5).
func (fb *functionBuilder) finishFixedScaleContracts(call *ast.CallExpression, plan sema.ResolvedNamedContractConversion, value builtValue, targetType TypeID, point sema.TryFailurePoint, protected bool) (builtValue, error) {
	token := call.Token
	loc := location(token)
	if len(plan.DecimalChecks) == 0 {
		// The scale is T's only contract and the placement of the value proved it.
		return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, targetType), nil
	}
	return fb.emitFixedScaleChecksWith(value, value.typ, targetType, *plan.FixedScale, plan.DecimalChecks, loc, func(check sema.FixedScaleDecimalCheck) error {
		if !protected {
			return fb.emitPanic(diagnostics.PanicReasonContractFailure, "", false, loc)
		}
		predicate := sema.ResolvedContractPredicate{Kind: check.Kind, DeclarationIndex: check.DeclarationIndex}
		violation, err := fb.contractViolationError(point.ErrorType, predicate, token, loc)
		if err != nil {
			return err
		}
		fb.routeFailure(call, violation, loc)
		return nil
	})
}

// gridEnds returns the least and greatest value of a grid with scale <= 0 and
// carrierBits wide coefficients, and whether both fit a signed integer of
// sourceBits.
// Rules: rules/types/contracts.md — § 16.
func gridEnds(scale int32, carrierBits, sourceBits int) (*big.Int, *big.Int, bool) {
	if -int64(scale) > int64(sourceBits) {
		return nil, nil, false
	}
	step := new(big.Int).Exp(big.NewInt(10), big.NewInt(-int64(scale)), nil)
	limit := new(big.Int).Lsh(big.NewInt(1), uint(carrierBits-1))
	low := new(big.Int).Neg(new(big.Int).Mul(limit, step))
	high := new(big.Int).Mul(new(big.Int).Sub(limit, big.NewInt(1)), step)
	return low, high, low.BitLen() < sourceBits
}

// wideIntegerOnNegativeGrid requires an integer of bits width to be a
// multiple of 10^-scale, the step of a negative-scale grid, and then to lie
// between the ends of the grid. A step beyond the type's own range divides
// only zero.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — § 15(3);
// rules/types/types.md — § 45A(3).
func (fb *functionBuilder) wideIntegerOnNegativeGrid(value builtValue, scale int32, bits, carrierBits int, boolType TypeID, failIf func(builtValue, sema.ConversionFailureKind) error, loc Location) (builtValue, error) {
	constant := func(number *big.Int) builtValue {
		return fb.result(Operation{Kind: OpConstInt, Integer: number, Location: loc}, value.typ)
	}
	remainder := value
	// bits/3 decimal digits exceed every value of the type.
	if digits := -int64(scale); digits <= int64(bits/3) {
		step := new(big.Int).Exp(big.NewInt(10), big.NewInt(digits), nil)
		if step.BitLen() < bits {
			var err error
			op := Operation{Kind: OpIntBinaryChecked, IntegerBinary: IntegerCheckedRemainder, Operator: "%", Operands: []ValueID{value.id, constant(step).id}, Location: loc}
			if remainder, err = fb.emitCheckedOperator(op, value.typ, nil, nil, nil); err != nil {
				return builtValue{}, err
			}
		}
	}
	off := fb.result(Operation{Kind: OpIntCompare, IntegerCompare: IntegerCompareNE, Operands: []ValueID{remainder.id, constant(new(big.Int)).id}, Location: loc}, boolType)
	if err := failIf(off, sema.ConversionFailurePrecisionLoss); err != nil {
		return builtValue{}, err
	}
	low, high, reachable := gridEnds(scale, carrierBits, bits)
	if !reachable {
		return value, nil // the grid ends lie beyond the integer type
	}
	integer, _ := fb.owner.module.Types.Lookup(value.typ)
	for _, end := range []struct {
		predicate IntegerComparePredicate
		bound     *big.Int
	}{{IntegerCompareLT, low}, {IntegerCompareGT, high}} {
		if end.predicate == IntegerCompareLT && !integer.Signed {
			continue
		}
		outside := fb.result(Operation{Kind: OpIntCompare, IntegerCompare: end.predicate, Operands: []ValueID{value.id, constant(end.bound).id}, Location: loc}, boolType)
		if err := failIf(outside, sema.ConversionFailureOutOfRange); err != nil {
			return builtValue{}, err
		}
	}
	return value, nil
}

// checkFloatOnGrid requires a finite binary float that is a multiple of
// 10^-scale. A float is m × 2^e, so at S >= 0 it lies on the grid exactly when
// it is a multiple of 2^-S, and at S < 0 when it is a multiple of 10^-S, which
// no nonzero float of the format is once 5^-S exceeds its significand. The
// floating remainder is exact and both divisors are values of the format. The
// ends of the grid are rounded inwards to the format, which keeps the exact
// comparison for every float.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — § 15(3);
// rules/types/types.md — § 45A(3); rules/foundations/operators.md — § 23.
func (fb *functionBuilder) checkFloatOnGrid(value builtValue, scale int32, carrierBits int, boolType TypeID, failIf func(builtValue, sema.ConversionFailureKind) error, token lexer.Token, loc Location) error {
	types := fb.owner.module.Types
	float := func(op Operation, result TypeID) builtValue {
		op.Location = loc
		op.FloatSemantics = resolvedFloatSemantics(types, value.typ, op)
		return fb.result(op, result)
	}
	format, known := fb.owner.floatFormat(value.typ)
	if !known {
		return fb.unsupported("fixed-scale conversion from a float without a resolved binary format", token)
	}
	constant := func(number float64) builtValue {
		bits := math.Float64bits(number)
		if format == 32 {
			bits = uint64(math.Float32bits(float32(number)))
		}
		return float(Operation{Kind: OpConstFloat, FloatLexeme: strconv.FormatFloat(number, 'g', -1, int(format)), Float: &FloatConstant{Bits: bits, Format: format, Canonical: true}}, value.typ)
	}
	finite := float(Operation{Kind: OpFloatClassify, FloatCore: "finite", Operands: []ValueID{value.id}}, boolType)
	infinite := fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{finite.id}, Location: loc}, boolType)
	if err := failIf(infinite, sema.ConversionFailureNonFinite); err != nil {
		return err
	}
	smallest, largest := int32(1074), int32(22)
	if format == 32 {
		smallest, largest = 149, 10
	}
	remainder := value
	switch {
	case scale >= smallest:
		remainder = constant(0) // every value of the format is a multiple of 2^-scale
	case scale >= 0:
		remainder = float(Operation{Kind: OpFloatBinary, FloatBinary: FloatBinaryRem, Operands: []ValueID{value.id, constant(math.Ldexp(1, -int(scale))).id}}, value.typ)
	case -scale <= largest:
		remainder = float(Operation{Kind: OpFloatBinary, FloatBinary: FloatBinaryRem, Operands: []ValueID{value.id, constant(math.Pow10(-int(scale))).id}}, value.typ)
	}
	off := float(Operation{Kind: OpFloatCompare, IntegerCompare: IntegerCompareNE, Operands: []ValueID{remainder.id, constant(0).id}}, boolType)
	if err := failIf(off, sema.ConversionFailurePrecisionLoss); err != nil {
		return err
	}
	limit := new(big.Int).Lsh(big.NewInt(1), uint(carrierBits-1))
	low, lowFinite := gridEndInFormat(new(big.Int).Neg(limit), scale, format)
	high, highFinite := gridEndInFormat(new(big.Int).Sub(limit, big.NewInt(1)), scale, format)
	if lowFinite {
		below := float(Operation{Kind: OpFloatCompare, IntegerCompare: IntegerCompareLT, Operands: []ValueID{value.id, constant(low).id}}, boolType)
		if err := failIf(below, sema.ConversionFailureOutOfRange); err != nil {
			return err
		}
	}
	if highFinite {
		above := float(Operation{Kind: OpFloatCompare, IntegerCompare: IntegerCompareGT, Operands: []ValueID{value.id, constant(high).id}}, boolType)
		return failIf(above, sema.ConversionFailureOutOfRange)
	}
	return nil
}

// gridEndInFormat rounds coefficient × 10^-scale toward zero to a float of
// format bits. It reports false when the end lies beyond every finite value,
// where no float can be outside the grid.
// Rules: rules/types/types.md — § 45A(3); rules/mlir/packages/sec-mlir-dialect_package20.md — § 18.
func gridEndInFormat(coefficient *big.Int, scale int32, format uint16) (float64, bool) {
	if scale < -400 {
		return 0, false
	}
	if scale > 400 {
		return 0, true // the grid ends below the least subnormal value
	}
	exact := decimalConstantRat(DecimalConstant{Coefficient: coefficient, Scale: scale})
	magnitude := new(big.Rat).Abs(exact)
	var rounded, next float64
	if format == 32 {
		single, _ := magnitude.Float32()
		rounded, next = float64(single), float64(math.Nextafter32(single, 0))
	} else {
		rounded, _ = magnitude.Float64()
		next = math.Nextafter(rounded, 0)
	}
	if math.IsInf(rounded, 0) {
		return 0, false
	}
	if new(big.Rat).SetFloat64(rounded).Cmp(magnitude) > 0 {
		rounded = next
	}
	if exact.Sign() < 0 {
		rounded = -rounded
	}
	return rounded, true
}
