package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// emitStringValue prints the P23 phase-A observations of string values:
// sec.string.byte_len, sec.string.rune_len over a !sec.string value and
// sec.string.equals. Unlike the MD-126 Place form they need no slice schema.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 10, 12, 34.
func (e *emitter) emitStringValue(op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	mnemonic := map[semantic.OpKind]string{
		semantic.OpStringByteLength: "sec.string.byte_len",
		semantic.OpStringRuneLength: "sec.string.rune_len",
		semantic.OpStringEquals:     "sec.string.equals",
	}[op.Kind]
	if mnemonic == "" {
		return fmt.Errorf("invalid %s", op.Kind)
	}
	if err := e.emitResults(op); err != nil {
		return err
	}
	operands := make([]string, len(op.Operands))
	for i, operand := range op.Operands {
		operands[i] = valueName(operand)
	}
	fmt.Fprintf(&e.out, "\"%s\"(%s) ", mnemonic, strings.Join(operands, ", "))
	if extras := operationAttributes(op, false); len(extras) != 0 {
		fmt.Fprintf(&e.out, "{%s} ", strings.Join(extras, ", "))
	}
	return e.finishTypedOperation(op, values)
}

// isStringValueOperand reports a string.rune-len over a string value.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — § 10.
func (e *emitter) isStringValueOperand(op semantic.Operation, values map[semantic.ValueID]semantic.Value) bool {
	if len(op.Operands) != 1 {
		return false
	}
	typ, ok := e.module.Types.Lookup(values[op.Operands[0]].Type)
	return ok && typ.Kind == semantic.TypeString
}
