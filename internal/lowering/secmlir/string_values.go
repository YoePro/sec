package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// emitStringValue prints the P23 phase-A observations of string values:
// sec.string.byte_len, sec.string.rune_len over a !sec.string value,
// sec.string.equals, the ordinal compare/starts_with/ends_with/contains and the
// rune-position index_of/last_index_of (index and found results) and the
// byte_at/decode_next payload reads (has, element, next offset). Unlike the MD-126 Place form they need no slice schema.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 10, 12, 34.
func (e *emitter) emitStringValue(op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	mnemonic := map[semantic.OpKind]string{
		semantic.OpStringByteLength:        "sec.string.byte_len",
		semantic.OpStringRuneLength:        "sec.string.rune_len",
		semantic.OpStringEquals:            "sec.string.equals",
		semantic.OpStringCompare:           "sec.string.compare",
		semantic.OpStringStartsWith:        "sec.string.starts_with",
		semantic.OpStringEndsWith:          "sec.string.ends_with",
		semantic.OpStringContains:          "sec.string.contains",
		semantic.OpStringIndexOf:           "sec.string.index_of",
		semantic.OpStringLastIndexOf:       "sec.string.last_index_of",
		semantic.OpStringByteAt:            "sec.string.byte_at",
		semantic.OpStringDecodeNext:        "sec.string.decode_next",
		semantic.OpStringSubrangeUnchecked: "sec.string.subrange_unchecked",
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

// emitStringMaterialize prints one verified concatenation materialization:
// the selected allocation context first, then the evaluated segments in
// source order, with their kinds, the compiler-known formatter of each
// builtin-formatted interpolation hole, the failure mode and, for the panic
// form, the canonical panic reason. The result is !sec.string (panic) or the
// Result[string, StringError] carrier (try); no allocator is chosen.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 19, 21-22, 34.
func (e *emitter) emitStringMaterialize(function *semantic.Function, op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	facts := op.StringMaterialization
	if facts == nil || op.AllocationContext == nil || len(op.Operands) != len(facts.Segments)+1 {
		return fmt.Errorf("string.materialize in %s lacks its verified facts", function.ID)
	}
	if e.schemaVersion < 15 {
		return &UnsupportedLoweringError{Feature: "string materialization requires schema 15 allocation contexts", Function: function.ID}
	}
	if err := e.emitResults(op); err != nil {
		return err
	}
	operands := make([]string, len(op.Operands))
	for i, operand := range op.Operands {
		operands[i] = valueName(operand)
	}
	kinds := make([]string, len(facts.Segments))
	for i, kind := range facts.Segments {
		kinds[i] = mlirString(string(kind))
	}
	properties := []string{"segment_kinds = [" + strings.Join(kinds, ", ") + "]", "failure = " + mlirString(string(facts.Failure))}
	if facts.Formatters != nil {
		formatters := make([]string, len(facts.Formatters))
		for i, formatter := range facts.Formatters {
			formatters[i] = mlirString(formatter)
		}
		properties = append(properties, "formatters = ["+strings.Join(formatters, ", ")+"]")
	}
	if facts.PanicReasonID != 0 {
		properties = append(properties, fmt.Sprintf("panic_reason = %d : i32", facts.PanicReasonID))
	}
	fmt.Fprintf(&e.out, "\"sec.string.materialize\"(%s) <{%s}> ", strings.Join(operands, ", "), strings.Join(properties, ", "))
	return e.finishTypedOperation(op, values)
}
