package semantic

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/sema"
)

// Decimal operators in Semantic IR (P21 §§ 16–20, 25–28; MD-066 §§ 3–6,
// MD-067 § 7). Each operation carries Sema's immutable plan: coefficient
// width, preferred-scale rule, nearest-exact scale selection, nearest-even
// rounding of an inexact quotient, truncating remainder and the
// ArithmeticError variants it can produce. Checked operations share the
// (result, failed, reason) CFG of checked integer arithmetic; a rounded
// quotient is a success, never a failure.
//
// Rules:
//   - rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 3–7, 12(3)–12(4)
//   - rules/mlir/semantic-ir/sec_semantic_ir_decimal_package21.md
//   - rules/foundations/operators.md — "Decimal arithmetic", "Decimal division"

const (
	OpDecimalNegChecked    OpKind = "decimal.neg-checked"
	OpDecimalBinaryChecked OpKind = "decimal.binary-checked"
	OpDecimalCompare       OpKind = "decimal.compare"
	// OpDecimalWiden converts a decimal exactly to decimal128: the 64-bit
	// coefficient sign-extends and the scale is kept (operators.md § 17(7)).
	OpDecimalWiden OpKind = "decimal.widen"
	// OpDecimalScale reads the signed int32 representation scale of a
	// decimal or decimal128 value (core-library.md §§ 10.1, 10.4).
	OpDecimalScale OpKind = "decimal.scale"
)

// DecimalBinaryKind is the arithmetic of decimal.binary-checked.
type DecimalBinaryKind string

const (
	DecimalBinaryAdd       DecimalBinaryKind = "add"
	DecimalBinarySubtract  DecimalBinaryKind = "sub"
	DecimalBinaryMultiply  DecimalBinaryKind = "mul"
	DecimalBinaryDivide    DecimalBinaryKind = "div"
	DecimalBinaryRemainder DecimalBinaryKind = "rem"
)

// DecimalOperationFacts is the detached Sema plan of one decimal operation.
// Rules: rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — § 12(3).
type DecimalOperationFacts struct {
	Kind            DecimalBinaryKind
	CoefficientBits int
	// PreferredScale is max-operand-scale, sum-of-operand-scales or
	// operand-scale (MD-066 § 3(2)).
	PreferredScale string
	// RoundsInexactQuotient: division rounds once with nearest-even at the
	// finest admissible scale and succeeds (MD-066 § 5).
	RoundsInexactQuotient bool
	// TruncatingRemainder: q = trunc(a / b), r = a - q*b exactly (§ 4(2)).
	TruncatingRemainder bool
	// Failures are the ArithmeticError reasons the operation can produce.
	Failures []ArithmeticFailureReason
	// FixedScale is the grid S of a fixed-scale named result type T
	// (MD-049 § 12(4)): the operands are on S and the exact result is
	// placed on S without rounding, or fails with PrecisionExhausted.
	FixedScale *int32
}

var decimalBinaryKinds = map[sema.ResolvedOperatorKind]DecimalBinaryKind{
	sema.ResolvedDecimalAddChecked:       DecimalBinaryAdd,
	sema.ResolvedDecimalSubtractChecked:  DecimalBinarySubtract,
	sema.ResolvedDecimalMultiplyChecked:  DecimalBinaryMultiply,
	sema.ResolvedDecimalDivideChecked:    DecimalBinaryDivide,
	sema.ResolvedDecimalRemainderChecked: DecimalBinaryRemainder,
}

var decimalComparePredicates = map[sema.ResolvedOperatorKind]IntegerComparePredicate{
	sema.ResolvedDecimalCompareEQ: IntegerCompareEQ, sema.ResolvedDecimalCompareNE: IntegerCompareNE,
	sema.ResolvedDecimalCompareLT: IntegerCompareLT, sema.ResolvedDecimalCompareLE: IntegerCompareLE,
	sema.ResolvedDecimalCompareGT: IntegerCompareGT, sema.ResolvedDecimalCompareGE: IntegerCompareGE,
}

// decimalFailureReasons maps Sema's ArithmeticError variant names to reasons.
var decimalFailureReasons = map[string]ArithmeticFailureReason{
	"Overflow": ArithmeticFailureReasonOverflow, "DivisionByZero": ArithmeticFailureDivisionByZero,
	"ScaleOverflow": ArithmeticFailureScaleOverflow, "PrecisionExhausted": ArithmeticFailurePrecisionExhausted,
}

// decimalOperatorKind selects the decimal Semantic IR operation of a
// Sema-resolved decimal operator and copies its plan.
// Rules: rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — § 12(3).
func decimalOperatorKind(resolved sema.ResolvedOperator, op *Operation) bool {
	if resolved.Decimal == nil {
		return false
	}
	if predicate, ok := decimalComparePredicates[resolved.Kind]; ok {
		op.Kind, op.IntegerCompare = OpDecimalCompare, predicate
		return true
	}
	facts := &DecimalOperationFacts{
		CoefficientBits:       resolved.Decimal.CoefficientBits,
		PreferredScale:        string(resolved.Decimal.PreferredScale),
		RoundsInexactQuotient: resolved.Decimal.RoundsInexactQuotient,
		TruncatingRemainder:   resolved.Decimal.TruncatingRemainder,
	}
	if resolved.Decimal.FixedScale != nil {
		scale := *resolved.Decimal.FixedScale
		facts.FixedScale = &scale
	}
	for _, variant := range resolved.Decimal.PossibleFailures {
		reason, ok := decimalFailureReasons[variant]
		if !ok {
			return false
		}
		facts.Failures = append(facts.Failures, reason)
	}
	if resolved.Kind == sema.ResolvedDecimalNegateChecked {
		op.Kind, op.DecimalOperation = OpDecimalNegChecked, facts
		return true
	}
	kind, ok := decimalBinaryKinds[resolved.Kind]
	if !ok {
		return false
	}
	facts.Kind = kind
	op.Kind, op.DecimalOperation = OpDecimalBinaryChecked, facts
	return true
}

// decimalOperatorBoundary admits decimal operators over the primitive
// carriers (and quantities over one shared decimal carrier) and materializes
// Sema's folded exact result. A typed integer operand whose every value is
// exact in the coefficient is admitted and widened by the caller (operators.md
// § 17(9a)); one that may not be exact, or an integer mixed with a named or
// fixed-scale decimal (MD-049), stays a named boundary.
// Rules: rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 3, 12(3);
// rules/compiler/semantic_ir.md — "Unsupported lowerings".
func (fb *functionBuilder) decimalOperatorBoundary(expr ast.Expression, resolved sema.ResolvedOperator, leftType, resultType TypeID) (builtValue, bool, error) {
	types := fb.owner.module.Types
	if side := resolved.Decimal.IntegerOperand; side != 0 && resolved.RightType != nil {
		// operators.md § 17(9a): a typed integer operand widens exactly to
		// the other operand's plain decimal type at scale 0.
		other := *resolved.RightType
		if side == 2 {
			other = resolved.LeftType
		}
		decimalType, err := fb.owner.internType(other)
		if err != nil {
			return builtValue{}, true, err
		}
		// A decimal quantity computes on its carrier, like the other
		// quantity operators.
		carrier := integerCarrierOf(types, decimalType)
		if !isPlainDecimalType(types, carrier) || carrier != decimalType && quantityIdentity(types, decimalType) == "" {
			return builtValue{}, true, fb.unsupported("decimal operator with an integer operand and a named or fixed-scale decimal", expressionToken(expr))
		}
	} else {
		operandsPlain := isPlainDecimalType(types, leftType)
		if resolved.RightType != nil {
			rightType, err := fb.owner.internType(*resolved.RightType)
			if err != nil {
				return builtValue{}, true, err
			}
			// Quantities over the same decimal carrier (decimal<m> / decimal<s>,
			// decimal<s> * decimal) compute on that carrier; the quantity path
			// reads both operands as the carrier and publishes Sema's unit result.
			sameCarrier := integerCarrierOf(types, rightType) == integerCarrierOf(types, leftType) &&
				(quantityIdentity(types, leftType) != "" || quantityIdentity(types, rightType) != "") &&
				isPlainDecimalType(types, integerCarrierOf(types, leftType)) &&
				(quantityIdentity(types, leftType) != "" || integerCarrierOf(types, leftType) == leftType) &&
				(quantityIdentity(types, rightType) != "" || integerCarrierOf(types, rightType) == rightType)
			operandsPlain = operandsPlain && (rightType == leftType || sameCarrier)
		}
		if !operandsPlain {
			return builtValue{}, true, fb.unsupported("decimal operator with a mixed-width or named-decimal operand", expressionToken(expr))
		}
	}
	if constant := resolved.Decimal.Constant; constant != nil && isPlainDecimalType(types, resultType) {
		// A folded constant takes its contextual decimal type when that is
		// the same or a wider plain decimal (`let x: decimal128 := -2.5`):
		// the exact value widens without an operation (operators.md § 17(7)).
		if contextual, ok := fb.owner.analyzer.ResolvedTypeOf(expr); ok {
			if id, err := fb.owner.internType(contextual); err == nil && isPlainDecimalType(types, id) && decimalCoefficientBitsOf(types, id) >= decimalCoefficientBitsOf(types, resultType) {
				resultType = id
			}
		}
		value := sema.DefaultConstant{Decimal: &sema.DecimalValue{Coefficient: constant.Coefficient, Scale: constant.Scale}, Lexeme: expr.String()}
		decimal, err := fb.decimalFromSemaConstant(value, resultType)
		if err != nil {
			return builtValue{}, true, err
		}
		return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: locationFromExpression(expr)}, resultType), true, nil
	}
	return builtValue{}, false, nil
}

// formatDecimalOperation prints the kind, operands and plan facts.
// Rules: rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — § 12(4).
func formatDecimalOperation(out *strings.Builder, op Operation) {
	facts := op.DecimalOperation
	if facts == nil {
		out.WriteString(" <missing decimal plan>")
		return
	}
	if facts.Kind != "" {
		fmt.Fprintf(out, " %s", facts.Kind)
	}
	for index, operand := range op.Operands {
		if index > 0 {
			out.WriteByte(',')
		}
		fmt.Fprintf(out, " %%%d", operand)
	}
	fmt.Fprintf(out, " {coefficient-bits=%d, preferred-scale=%s", facts.CoefficientBits, facts.PreferredScale)
	if facts.FixedScale != nil {
		fmt.Fprintf(out, ", fixed-scale=%d", *facts.FixedScale)
	}
	if op.DecimalIntegerOperand != 0 {
		fmt.Fprintf(out, ", integer-operand=%d", op.DecimalIntegerOperand)
	}
	if facts.RoundsInexactQuotient {
		out.WriteString(", quotient=nearest-even")
	}
	if facts.TruncatingRemainder {
		out.WriteString(", remainder=truncating")
	}
	out.WriteString(", failures=[")
	for index, reason := range facts.Failures {
		if index > 0 {
			out.WriteString(", ")
		}
		out.WriteString(string(reason))
	}
	out.WriteString("]}")
}

// isPlainDecimalType admits the primitive decimal carriers; named and
// fixed-scale decimals keep their own scale/contract obligations (MD-049).
// Rules: rules/memory/layout.md — § 19.
func isPlainDecimalType(types *TypeTable, id TypeID) bool {
	return typeHasKind(types, id, TypeDecimal, TypeDecimal128)
}

// decimalCoefficientBitsOf is the coefficient width of a primitive decimal.
// Rules: rules/memory/layout.md — § 19(1).
func decimalCoefficientBitsOf(types *TypeTable, id TypeID) int {
	if typeHasKind(types, id, TypeDecimal128) {
		return 128
	}
	return 64
}

// verifyDecimalIntegerOperand checks the raw integer operand of a decimal
// operator or comparison (operators.md § 17(9a)): a builtin integer at
// position 1 or 2 of a binary form, never on a fixed-scale operation, and an
// arithmetic plan that lists the PrecisionExhausted of its widening.
// Rules: rules/foundations/operators.md — §§ 17(9a), 27.4(2).
func verifyDecimalIntegerOperand(types *TypeTable, op Operation, values map[ValueID]Value) error {
	side := op.DecimalIntegerOperand
	if (op.Kind != OpDecimalBinaryChecked && op.Kind != OpDecimalCompare) || len(op.Operands) != 2 || side < 1 || side > 2 ||
		!isBuiltinIntegerType(types, values[op.Operands[side-1]].Type) {
		return fmt.Errorf("%s integer operand %d is not a builtin integer of a binary decimal operation", op.Kind, side)
	}
	if op.Kind == OpDecimalCompare {
		return nil
	}
	facts := op.DecimalOperation
	if facts == nil || facts.FixedScale != nil || !slices.Contains(facts.Failures, ArithmeticFailurePrecisionExhausted) {
		return fmt.Errorf("%s with an integer operand needs a plain plan listing PrecisionExhausted", op.Kind)
	}
	return nil
}

// verifyDecimalOperation checks operand/result types, the plan's preferred
// scale rule, division rounding and remainder flags, and the failure set.
// Rules: rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 3(2), 5, 7(3), 12(4).
func verifyDecimalOperation(types *TypeTable, op Operation, values map[ValueID]Value) error {
	if op.DecimalIntegerOperand != 0 {
		if err := verifyDecimalIntegerOperand(types, op, values); err != nil {
			return err
		}
	}
	if op.Kind == OpDecimalCompare {
		decimalType := values[op.Operands[0]].Type
		if op.DecimalIntegerOperand == 1 && len(op.Operands) == 2 {
			decimalType = values[op.Operands[1]].Type
		}
		if !validIntegerComparePredicate(op.IntegerCompare) || len(op.Operands) != 2 || len(op.Results) != 1 ||
			!isPlainDecimalType(types, decimalType) ||
			(op.DecimalIntegerOperand == 0 && values[op.Operands[0]].Type != values[op.Operands[1]].Type) ||
			!typeHasKind(types, op.Results[0].Type, TypeBool) {
			return fmt.Errorf("invalid decimal.compare")
		}
		return nil
	}
	operands := 2
	if op.Kind == OpDecimalNegChecked {
		operands = 1
	}
	facts := op.DecimalOperation
	if facts == nil || len(op.Operands) != operands || len(op.Results) != 3 {
		return fmt.Errorf("invalid %s", op.Kind)
	}
	operandType := values[op.Operands[0]].Type
	if op.DecimalIntegerOperand == 1 {
		operandType = values[op.Operands[1]].Type
	}
	if !isPlainDecimalType(types, operandType) || op.Results[0].Type != operandType ||
		(operands == 2 && op.DecimalIntegerOperand == 0 && values[op.Operands[1]].Type != operandType) ||
		!typeHasKind(types, op.Results[1].Type, TypeBool) || !isFailureReasonType(types, op.Results[2].Type) {
		return fmt.Errorf("invalid %s operand or result types", op.Kind)
	}
	if facts.CoefficientBits != decimalCoefficientBitsOf(types, operandType) {
		return fmt.Errorf("%s coefficient width %d does not match its type", op.Kind, facts.CoefficientBits)
	}
	wantScale := string(sema.DecimalPreferredMaxScale)
	switch {
	case op.Kind == OpDecimalNegChecked:
		wantScale = string(sema.DecimalPreferredOperandScale)
	case facts.Kind == DecimalBinaryMultiply:
		wantScale = string(sema.DecimalPreferredSumScale)
	}
	if op.Kind == OpDecimalBinaryChecked {
		switch facts.Kind {
		case DecimalBinaryAdd, DecimalBinarySubtract, DecimalBinaryMultiply, DecimalBinaryDivide, DecimalBinaryRemainder:
		default:
			return fmt.Errorf("invalid decimal.binary-checked kind %q", facts.Kind)
		}
	}
	if facts.PreferredScale != wantScale {
		return fmt.Errorf("%s preferred scale %q, want %q", op.Kind, facts.PreferredScale, wantScale)
	}
	// A fixed-scale quotient is exact on S or fails (MD-049 § 12(4)).
	rounds := facts.Kind == DecimalBinaryDivide && facts.FixedScale == nil
	if facts.RoundsInexactQuotient != rounds || facts.TruncatingRemainder != (facts.Kind == DecimalBinaryRemainder) {
		return fmt.Errorf("%s rounding/remainder policy does not match kind %q", op.Kind, facts.Kind)
	}
	divides := facts.Kind == DecimalBinaryDivide || facts.Kind == DecimalBinaryRemainder
	seenZero := false
	for _, reason := range facts.Failures {
		switch reason {
		case ArithmeticFailurePrecisionExhausted:
		case ArithmeticFailureScaleOverflow:
			if facts.FixedScale != nil {
				return fmt.Errorf("%s on a fixed scale cannot overflow the scale", op.Kind)
			}
		case ArithmeticFailureDivisionByZero:
			seenZero = true
			if !divides {
				return fmt.Errorf("%s cannot divide by zero", op.Kind)
			}
		case ArithmeticFailureReasonOverflow:
			if facts.Kind != DecimalBinaryDivide || facts.FixedScale != nil {
				return fmt.Errorf("%s: only division reports generic Overflow", op.Kind)
			}
		default:
			return fmt.Errorf("%s has invalid failure reason %q", op.Kind, reason)
		}
	}
	if divides && !seenZero {
		return fmt.Errorf("%s must list division-by-zero", op.Kind)
	}
	return nil
}

// verifyDecimalWiden checks an exact decimal-to-decimal128 widening.
// Rules: rules/foundations/operators.md — § 17(7).
func verifyDecimalWiden(types *TypeTable, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 1 || len(op.Results) != 1 || !typeHasKind(types, values[op.Operands[0]].Type, TypeDecimal) || !typeHasKind(types, op.Results[0].Type, TypeDecimal128) {
		return fmt.Errorf("decimal.widen converts one decimal to decimal128")
	}
	return nil
}

// verifyDecimalScale checks a Scale read: one decimal-family operand and
// an integer result.
// Rules: rules/library/core-library.md — §§ 10.1, 10.4.
func verifyDecimalScale(types *TypeTable, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 1 || len(op.Results) != 1 || !typeHasKind(types, values[op.Operands[0]].Type, TypeDecimal, TypeDecimal128) || !isIntegerCarrierType(types, op.Results[0].Type) {
		return fmt.Errorf("decimal.scale reads the int32 scale of one decimal value")
	}
	return nil
}

// buildDecimalScale reads value.Scale of a decimal or decimal128 value.
// Rules: rules/library/core-library.md — §§ 10.1, 10.4; rules/types/types.md — § 12.1(1).
func (fb *functionBuilder) buildDecimalScale(expr *ast.MemberExpression, typeID TypeID) (builtValue, error) {
	source, err := fb.buildObservedValue(expr.Object, 0)
	if err != nil {
		return builtValue{}, err
	}
	return fb.result(Operation{Kind: OpDecimalScale, Operands: []ValueID{source.id}, Location: location(expr.Property.Token)}, typeID), nil
}

// widenOperand converts value exactly to the wider operand type of a
// mixed-width operator: a decimal widens with decimal.widen, a fixed-width
// integer or binary float with numeric.convert-exact under the compiler's
// own widening proof. A value already of the target type is unchanged.
// Rules: rules/foundations/operators.md — § 17(7)–(8).
func (fb *functionBuilder) widenOperand(value builtValue, target TypeID, loc Location) builtValue {
	if value.typ == target {
		return value
	}
	if typeHasKind(fb.owner.module.Types, target, TypeDecimal128) {
		return fb.result(Operation{Kind: OpDecimalWiden, Operands: []ValueID{value.id}, Location: loc}, target)
	}
	return fb.result(Operation{Kind: OpNumericConvertExact, Operands: []ValueID{value.id}, ConversionProof: &compilerWideningProof, Location: loc}, target)
}
