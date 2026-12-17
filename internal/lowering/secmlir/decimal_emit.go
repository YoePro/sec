package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// emitDecimalOperation writes a checked decimal operator with the Sema plan
// as typed attributes: kind, coefficient width, preferred-scale rule, the
// nearest-exact scale policy, nearest-even quotient rounding or truncating
// remainder, and the canonical ArithmeticError failure reasons. Results are
// (candidate, failed, reason) like checked integer arithmetic.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v17.md — §§ 3, 6;
// rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 12(4)–12(5).
func (e *emitter) emitDecimalOperation(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	facts := operation.DecimalOperation
	if facts == nil {
		return fmt.Errorf("%s without its decimal plan", operation.Kind)
	}
	name, kind := "sec.decimal.binary_checked", string(facts.Kind)
	if operation.Kind == semantic.OpDecimalNegChecked {
		name, kind = "sec.decimal.unary", "neg"
	}
	if err := e.emitResults(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"%s\"(", name)
	for index, operand := range operation.Operands {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(valueName(operand))
	}
	failures := make([]string, len(facts.Failures))
	for index, reason := range facts.Failures {
		failures[index] = mlirString(string(reason))
	}
	fmt.Fprintf(&e.out, ") <{coefficient_bits = %d : i32, failures = [%s], kind = %s, preferred_scale = %s",
		facts.CoefficientBits, strings.Join(failures, ", "), mlirString(kind), mlirString(facts.PreferredScale))
	if facts.RoundsInexactQuotient {
		e.out.WriteString(`, quotient = "nearest-even"`)
	}
	if facts.TruncatingRemainder {
		e.out.WriteString(`, remainder = "truncating"`)
	}
	if operation.DecimalIntegerOperand != 0 {
		// operators.md § 17(9a): the raw integer operand (0 left, 1 right)
		// is widened by the operation itself.
		fmt.Fprintf(&e.out, ", integer_operand = %d : i32", operation.DecimalIntegerOperand-1)
	}
	if facts.FixedScale != nil {
		// MD-049 § 12(4): the exact result is placed on the type's grid S.
		fmt.Fprintf(&e.out, `, fixed_scale = %d : i32, scale_policy = "fixed-scale"}>`, *facts.FixedScale)
	} else {
		e.out.WriteString(`, scale_policy = "nearest-exact"}>`)
	}
	if operation.TryHandlerKind != "" || operation.MatchID != 0 {
		e.out.WriteByte(' ')
		e.emitOperationAttributes(operation, false)
	}
	e.out.WriteString(" : (")
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	if err := e.emitResultTypes(operation.Results); err != nil {
		return err
	}
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

// emitDecimalIntegerCompare writes sec.decimal.cmp of a decimal and a raw
// typed integer whose values are not all exact in the coefficient: the
// comparison reads the integer's exact value (operators.md § 17(9a)).
// Rules: rules/foundations/operators.md — §§ 17(9a), 27.1(7).
func (e *emitter) emitDecimalIntegerCompare(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if err := e.emitResults(operation); err != nil {
		return err
	}
	e.out.WriteString(`"sec.decimal.cmp"(`)
	for index, operand := range operation.Operands {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(valueName(operand))
	}
	fmt.Fprintf(&e.out, ") <{integer_operand = %d : i32, predicate = %s}>", operation.DecimalIntegerOperand-1, mlirString(string(operation.IntegerCompare)))
	if operation.TryHandlerKind != "" || operation.MatchID != 0 {
		e.out.WriteByte(' ')
		e.emitOperationAttributes(operation, false)
	}
	e.out.WriteString(" : (")
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	if err := e.emitResultTypes(operation.Results); err != nil {
		return err
	}
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}
