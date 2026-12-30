package semantic

import (
	"fmt"
	"slices"

	"sec/internal/ast"
	"sec/internal/sema"
)

// OpInlineAsm is one resolved structured inline-assembly operation: the
// target assembly text with its compiler-visible contract. Operands are the
// fixed-register inputs in source order; Results are the fixed-register
// outputs, each a new low-level value bound to its source output name. It is
// observable: it is never removed because its outputs are unused.
// Rules: rules/platform/inline_assembly.md — §§ 12, 15, 17-18, 30, 37-40, 42;
// rules/compiler/semantic_ir.md — § 10.
const OpInlineAsm OpKind = "asm"

// InlineAsmFacts is the source contract of an OpInlineAsm. Registers are the
// source spellings; the target resolves them in Sec MLIR verification.
// Clobbers are exactly the declared ones, memory included; nothing is implied.
type InlineAsmFacts struct {
	Template string
	Inputs   []string `json:",omitempty"`
	Outputs  []string `json:",omitempty"`
	Clobbers []string `json:",omitempty"`
	// Target and Dialect say what the text is written for (§§ 9–10).
	Target  string `json:",omitempty"`
	Dialect string `json:",omitempty"`
	// UnknownMemory is the memory clobber. Calls and RawEncoding say that the
	// text can reach code that nothing here describes. Any other effect of
	// the asm is unknown, so the absence of a fact proves nothing (§ 105).
	UnknownMemory bool `json:",omitempty"`
	Calls         bool `json:",omitempty"`
	RawEncoding   bool `json:",omitempty"`
}

// buildInlineAsm lowers a structured or instruction-only asm statement inside
// a lexical unsafe block. Inputs keep their Sema types (no implicit
// conversion, § 23); outputs take the type Sema bound to their names.
// Rules: rules/platform/inline_assembly.md — §§ 12, 17, 23, 30-31, 40, 42.
func (fb *functionBuilder) buildInlineAsm(stmt *ast.AsmStatement) error {
	if len(fb.unsafeScopes) == 0 {
		return fb.unsupported("asm outside a retained unsafe block", stmt.Token)
	}
	authorizedAt := fb.unsafeScopes[len(fb.unsafeScopes)-1]
	resolved, ok := fb.owner.analyzer.ResolvedInlineAsmOf(stmt)
	if !ok {
		return fmt.Errorf("asm at %d:%d has no resolved contract", stmt.Token.Line, stmt.Token.Column)
	}
	facts := &InlineAsmFacts{Target: resolved.Target, Dialect: resolved.Dialect, UnknownMemory: resolved.UnknownMemory, Calls: resolved.Text.Calls, RawEncoding: resolved.Text.RawEncoding}
	operation := Operation{Kind: OpInlineAsm, InlineAsm: facts, UnsafeAuthorization: &authorizedAt, Location: location(stmt.Token)}
	if stmt.Block == nil {
		if stmt.Template == nil {
			return fb.unsupported("asm without a template", stmt.Token)
		}
		facts.Template = stmt.Template.Value
		fb.emit(operation)
		return nil
	}
	block := stmt.Block
	if block.Template == nil {
		return fb.unsupported("asm block without a template", stmt.Token)
	}
	facts.Template = block.Template.Value
	for _, input := range block.Inputs {
		if input.Value == nil {
			return fb.unsupported("asm input without a value", stmt.Token)
		}
		typ, ok := fb.owner.analyzer.ResolvedTypeOf(input.Value)
		if !ok {
			return fmt.Errorf("asm input %s has no resolved type", input.Register)
		}
		id, err := fb.owner.internType(typ)
		if err != nil {
			return err
		}
		value, err := fb.buildExpr(input.Value, id)
		if err != nil {
			return err
		}
		facts.Inputs = append(facts.Inputs, input.Register)
		operation.Operands = append(operation.Operands, value.id)
	}
	type boundOutput struct {
		binding sema.BindingID
		value   Value
	}
	var outputs []boundOutput
	for _, output := range block.Outputs {
		if output.Name == "" {
			return fb.unsupported("asm output without a name", stmt.Token)
		}
		fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(output.Token.File, output.Token.Line, output.Token.Column)
		if !ok {
			return fmt.Errorf("asm output %s has no resolved binding", output.Name)
		}
		id, err := fb.owner.internType(fact.Type)
		if err != nil {
			return err
		}
		value := fb.newValue(id, OwnershipImmediate, location(output.Token))
		facts.Outputs = append(facts.Outputs, output.Register)
		operation.Results = append(operation.Results, value)
		outputs = append(outputs, boundOutput{binding: fact.ID, value: value})
	}
	facts.Clobbers = append(facts.Clobbers, block.Clobbers...)
	fb.emit(operation)
	// § 30: each output is available only after the operation completes.
	for _, output := range outputs {
		fb.bindings[output.binding] = binding{value: output.value.ID, typ: output.value.Type}
	}
	return nil
}

// verifyInlineAsm checks that the retained contract matches the operation's
// operands and results and that unsafe provenance is present.
// Rules: rules/platform/inline_assembly.md — §§ 12, 15, 37, 40, 47, 107, 111.
func verifyInlineAsm(op Operation) error {
	facts := op.InlineAsm
	if facts == nil || facts.Template == "" {
		return fmt.Errorf("asm requires its template and contract")
	}
	if op.UnsafeAuthorization == nil {
		return fmt.Errorf("asm requires its unsafe authorization")
	}
	if facts.UnknownMemory != slices.Contains(facts.Clobbers, "memory") || (facts.Target == "") != (facts.Dialect == "") {
		return fmt.Errorf("asm facts do not match its contract")
	}
	if len(facts.Inputs) != len(op.Operands) || len(facts.Outputs) != len(op.Results) || len(op.Successors) != 0 {
		return fmt.Errorf("asm registers do not match its operands and results")
	}
	return nil
}
