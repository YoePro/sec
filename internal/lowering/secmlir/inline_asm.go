package secmlir

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/ir/semantic"
)

// inlineAsmSchemaVersion is the first schema with sec.asm.
const inlineAsmSchemaVersion = 20

// emitInlineAsm prints one sec.asm: the template and the fixed-register
// inputs, outputs and declared clobbers in source order, then the sections of
// § 158 that the asm has. The operation has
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
	sections, err := e.asmSections(function, facts)
	if err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.asm\"(%s) {text = %s, inputs = %s, outputs = %s, clobbers = %s%s} ",
		strings.Join(operands, ", "), mlirString(facts.Template), mlirStringList(facts.Inputs), mlirStringList(facts.Outputs), mlirStringList(facts.Clobbers), sections)
	return e.finishTypedOperation(op, values)
}

// asmSections prints the attributes that only some asm have: aliases,
// immediates, symbols, memory ranges, trusted claims, stack and noreturn.
// Rules: rules/platform/inline_assembly.md — §§ 158.2–158.8.
func (e *emitter) asmSections(function *semantic.Function, facts *semantic.InlineAsmFacts) (string, error) {
	var out strings.Builder
	list := func(name string, items []string) {
		if len(items) != 0 {
			fmt.Fprintf(&out, ", %s = %s", name, mlirStringList(items))
		}
	}
	aliases := func(name string, items []string) {
		if slices.ContainsFunc(items, func(item string) bool { return item != "" }) {
			list(name, items)
		}
	}
	aliases("input_aliases", facts.InputAliases)
	aliases("output_aliases", facts.OutputAliases)
	dictionary := func(name string, entries []string) {
		if len(entries) != 0 {
			fmt.Fprintf(&out, ", %s = {%s}", name, strings.Join(entries, ", "))
		}
	}
	var immediates, symbols []string
	for _, immediate := range facts.Immediates {
		immediates = append(immediates, fmt.Sprintf("%s = %s : i128", mlirString(immediate.Name), immediate.Value))
	}
	dictionary("immediates", immediates)
	for _, symbol := range facts.Symbols {
		target := e.functions[symbol.Function]
		if symbol.Static != 0 {
			target = e.staticSymbol(symbol.Static)
		}
		if target == "" {
			return "", fmt.Errorf("asm symbol %s in %s names no function of the module", symbol.Name, function.ID)
		}
		symbols = append(symbols, fmt.Sprintf("%s = @%s", mlirString(symbol.Name), target))
	}
	dictionary("symbols", symbols)
	list("memory", facts.Memory)
	list("trusted_claims", facts.Claims)
	if facts.Stack != nil {
		if !facts.Stack.IsInt64() {
			return "", &UnsupportedLoweringError{Feature: "asm with a stack bound of " + facts.Stack.String() + " bytes", Function: function.ID}
		}
		fmt.Fprintf(&out, ", stack = %s : i64", facts.Stack)
	}
	if facts.NoReturn {
		out.WriteString(", noreturn")
	}
	return out.String(), nil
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
