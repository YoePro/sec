package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// inlineAsmSchemaVersion is the first schema with sec.asm.
const inlineAsmSchemaVersion = 20

// emitInlineAsm prints one sec.asm: the template and the fixed-register
// inputs, outputs and declared clobbers in source order. The operation has
// side effects, so it stays observable when its outputs are unused; the
// verifier resolves the registers against the module's target.
// Rules: rules/platform/inline_assembly.md — §§ 15, 18, 30, 37-40, 42.
func (e *emitter) emitInlineAsm(function *semantic.Function, op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	facts := op.InlineAsm
	if facts == nil {
		return fmt.Errorf("asm in %s lacks its contract", function.ID)
	}
	if e.schemaVersion < inlineAsmSchemaVersion {
		return &UnsupportedLoweringError{Feature: "inline asm requires schema 20", Function: function.ID}
	}
	if len(op.Results) > 0 {
		if err := e.emitResults(op); err != nil {
			return err
		}
	}
	operands := make([]string, len(op.Operands))
	for i, operand := range op.Operands {
		operands[i] = valueName(operand)
	}
	fmt.Fprintf(&e.out, "\"sec.asm\"(%s) {text = %s, inputs = %s, outputs = %s, clobbers = %s} ",
		strings.Join(operands, ", "), mlirString(facts.Template), mlirStringList(facts.Inputs), mlirStringList(facts.Outputs), mlirStringList(facts.Clobbers))
	return e.finishTypedOperation(op, values)
}

// mlirStringList prints an array of string attributes.
// Rules: rules/platform/inline_assembly.md — §§ 15, 18, 37.
func mlirStringList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = mlirString(item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
