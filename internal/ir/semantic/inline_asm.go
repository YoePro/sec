package semantic

import (
	"fmt"
	"io"
	"math/big"
	"slices"

	"sec/internal/ast"
	"sec/internal/platform/assembly"
	"sec/internal/sema"
)

// OpInlineAsm is one resolved structured inline-assembly operation: the
// target assembly text with its compiler-visible contract. Operands are the
// inputs in source order, then the address and size of each memory range;
// Results are the outputs, each a new low-level value bound to its source
// output name. It is observable: it is never removed because its outputs are
// unused. An asm with noreturn is followed by a synthesized unreachable.
// Rules: rules/platform/inline_assembly.md — §§ 12, 15, 17-18, 30, 37-40, 42, 158;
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
	// InputAliases and OutputAliases name the operands in the template, one
	// for each operand and empty without a name.
	InputAliases  []string             `json:",omitempty"`
	OutputAliases []string             `json:",omitempty"`
	Immediates    []InlineAsmImmediate `json:",omitempty"`
	Symbols       []InlineAsmSymbol    `json:",omitempty"`
	// Memory is the access of each declared range: read, write or readwrite.
	Memory []string `json:",omitempty"`
	// Stack is the largest extra stack in bytes, or nil without a contract.
	Stack *big.Int `json:",omitempty"`
	// NoReturn says that control never leaves the asm at its end.
	NoReturn bool `json:",omitempty"`
	// Claims are trusted effect attributes of the source, without @.
	Claims []string `json:",omitempty"`
}

// InlineAsmImmediate is a compile-time value that the template names.
// Rules: rules/platform/inline_assembly.md — § 158.7.
type InlineAsmImmediate struct {
	Name  string
	Value *big.Int
}

// InlineAsmSymbol is the function or static storage that the template names.
// Rules: rules/platform/inline_assembly.md — § 158.2.
type InlineAsmSymbol struct {
	Name     string
	Function FunctionID `json:",omitempty"`
	Static   StaticID   `json:",omitempty"`
}

// asmNoReturnReason is the reason of the unreachable after such an asm.
const asmNoReturnReason = "asm-noreturn"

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
	facts := &InlineAsmFacts{Target: resolved.Target, Dialect: resolved.Dialect, UnknownMemory: resolved.UnknownMemory, Calls: resolved.Text.Calls, RawEncoding: resolved.Text.RawEncoding,
		Stack: resolved.Stack, NoReturn: resolved.NoReturn, Claims: resolved.Claims}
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
	operand := func(expression ast.Expression, role string) error {
		if expression == nil {
			return fb.unsupported(role+" without a value", stmt.Token)
		}
		typ, ok := fb.owner.analyzer.ResolvedTypeOf(expression)
		if !ok {
			return fmt.Errorf("%s has no resolved type", role)
		}
		id, err := fb.owner.internType(typ)
		if err != nil {
			return err
		}
		value, err := fb.buildExpr(expression, id)
		if err != nil {
			return err
		}
		operation.Operands = append(operation.Operands, value.id)
		return nil
	}
	for _, input := range block.Inputs {
		if input.Register == assembly.ImmediateOperand {
			continue // a value of the contract, never computed at run time
		}
		if err := operand(input.Value, "asm input "+input.Register); err != nil {
			return err
		}
		facts.Inputs = append(facts.Inputs, input.Register)
		facts.InputAliases = append(facts.InputAliases, input.Name)
	}
	for _, immediate := range resolved.Immediates {
		facts.Immediates = append(facts.Immediates, InlineAsmImmediate{Name: immediate.Name, Value: immediate.Value})
	}
	if err := fb.buildAsmSymbols(block, resolved, facts); err != nil {
		return err
	}
	for _, footprint := range block.Memory {
		for _, expression := range []ast.Expression{footprint.Address, footprint.Size} {
			if err := operand(expression, "asm memory "+footprint.Access); err != nil {
				return err
			}
		}
		facts.Memory = append(facts.Memory, footprint.Access)
	}
	type boundOutput struct {
		binding sema.BindingID
		value   Value
	}
	var outputs []boundOutput
	for _, output := range block.Outputs {
		if output.Name == "" {
			continue // a bare register exposes no value: see asmWrites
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
		facts.OutputAliases = append(facts.OutputAliases, output.Name)
		operation.Results = append(operation.Results, value)
		outputs = append(outputs, boundOutput{binding: fact.ID, value: value})
	}
	facts.Clobbers = asmClobbers(block)
	if !slices.ContainsFunc(append(slices.Clone(facts.InputAliases), facts.OutputAliases...), func(name string) bool { return name != "" }) {
		facts.InputAliases, facts.OutputAliases = nil, nil
	}
	fb.emit(operation)
	if facts.NoReturn {
		fb.emit(Operation{Kind: OpUnreachable, Synthesized: true, Reason: asmNoReturnReason, Location: operation.Location})
		fb.current = nil
		return nil
	}
	// § 30: each output is available only after the operation completes.
	for _, output := range outputs {
		fb.bindings[output.binding] = binding{value: output.value.ID, typ: output.value.Type}
	}
	return nil
}

// asmClobbers are the declared clobbers and the registers of outputs without a
// name: such a register is written, and its value is not visible in Sec.
// Rules: rules/platform/inline_assembly.md — §§ 37, 39, 158.1.
func asmClobbers(block *ast.AsmBlock) []string {
	clobbers := slices.Clone(block.Clobbers)
	for _, output := range block.Outputs {
		if output.Name == "" && !slices.Contains(clobbers, output.Register) {
			clobbers = append(clobbers, output.Register)
		}
	}
	return clobbers
}

// buildAsmSymbols gives each symbol alias its function or static. The module
// then holds what the alias names, as it does for any other reference.
// Rules: rules/platform/inline_assembly.md — § 158.2; rules/compiler/linking.md — §§ 39–42.
func (fb *functionBuilder) buildAsmSymbols(block *ast.AsmBlock, resolved sema.ResolvedInlineAsm, facts *InlineAsmFacts) error {
	for index, symbol := range resolved.Symbols {
		found := InlineAsmSymbol{Name: symbol.Name}
		reference := block.Symbols[index].Reference
		if symbol.Static != nil {
			identifier, plain := reference.(*ast.Identifier)
			if member, qualified := reference.(*ast.MemberExpression); qualified {
				identifier, plain = member.Property, true
			}
			if !plain {
				return fmt.Errorf("asm symbol %s does not name its static", symbol.Name)
			}
			static, ok, err := fb.staticOfIdentifier(identifier)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("asm symbol %s has no resolved static", symbol.Name)
			}
			found.Static = static.ID
		} else {
			function := *symbol.Function
			if isGenericInstance(function) {
				spec, err := fb.owner.demandSpecialization(&ast.CallExpression{Token: symbol.Token}, function)
				if err != nil {
					return err
				}
				found.Function = spec.id
			} else {
				if err := fb.owner.declareImportedCallee(function, symbol.Token); err != nil {
					return err
				}
				found.Function = functionID(function, fb.owner.module.Types)
			}
		}
		facts.Symbols = append(facts.Symbols, found)
	}
	return nil
}

// formatInlineAsm prints the contract of an asm.
// Rules: rules/compiler/semantic_ir.md — § 10; rules/platform/inline_assembly.md — § 158.
func formatInlineAsm(out io.Writer, op Operation) {
	facts := op.InlineAsm
	named := func(aliases []string, index int) string {
		if index >= len(aliases) || aliases[index] == "" {
			return ""
		}
		return aliases[index] + ": "
	}
	fmt.Fprintf(out, " %q", facts.Template)
	for index, input := range facts.Inputs {
		fmt.Fprintf(out, " %s(%s%%%d)", input, named(facts.InputAliases, index), op.Operands[index])
	}
	for _, immediate := range facts.Immediates {
		fmt.Fprintf(out, " imm(%s: %s)", immediate.Name, immediate.Value)
	}
	outputs := make([]string, len(facts.Outputs))
	for index, output := range facts.Outputs {
		outputs[index] = named(facts.OutputAliases, index) + output
	}
	fmt.Fprintf(out, " outputs=%v clobbers=%v", outputs, facts.Clobbers)
	for _, symbol := range facts.Symbols {
		if symbol.Static != 0 {
			fmt.Fprintf(out, " symbol(%s: @%d)", symbol.Name, symbol.Static)
		} else {
			fmt.Fprintf(out, " symbol(%s: %q)", symbol.Name, symbol.Function)
		}
	}
	for index, access := range facts.Memory {
		at := len(facts.Inputs) + 2*index
		fmt.Fprintf(out, " %s(%%%d, %%%d)", access, op.Operands[at], op.Operands[at+1])
	}
	if facts.Stack != nil {
		fmt.Fprintf(out, " stack=%s", facts.Stack)
	}
	for _, claim := range facts.Claims {
		fmt.Fprintf(out, " trusted=@%s", claim)
	}
	if facts.NoReturn {
		fmt.Fprint(out, " noreturn")
	}
	if facts.Dialect != "" {
		fmt.Fprintf(out, " dialect=%q", facts.Dialect)
	}
	if facts.Calls || facts.RawEncoding {
		fmt.Fprint(out, " opaque")
	}
}

// verifyInlineAsm checks that the retained contract matches the operation's
// operands and results and that unsafe provenance is present.
// Rules: rules/platform/inline_assembly.md — §§ 12, 15, 37, 40, 47, 107, 111.
func verifyInlineAsm(module *Module, op Operation, values map[ValueID]Value, functions map[FunctionID]*Function) error {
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
	if len(facts.Inputs)+2*len(facts.Memory) != len(op.Operands) || len(facts.Outputs) != len(op.Results) || len(op.Successors) != 0 {
		return fmt.Errorf("asm registers do not match its operands and results")
	}
	if facts.InputAliases != nil && len(facts.InputAliases) != len(facts.Inputs) || facts.OutputAliases != nil && len(facts.OutputAliases) != len(facts.Outputs) {
		return fmt.Errorf("asm aliases do not match its operands and results")
	}
	if facts.NoReturn && len(facts.Outputs) != 0 {
		return fmt.Errorf("asm with noreturn has an output")
	}
	if facts.Stack != nil && facts.Stack.Sign() < 0 {
		return fmt.Errorf("asm has a negative stack bound")
	}
	names := append(slices.Clone(facts.InputAliases), facts.OutputAliases...)
	for _, immediate := range facts.Immediates {
		if immediate.Value == nil {
			return fmt.Errorf("asm immediate %s has no value", immediate.Name)
		}
		names = append(names, immediate.Name)
	}
	for _, symbol := range facts.Symbols {
		_, static := staticOf(module, symbol.Static)
		if function := functions[symbol.Function] != nil; symbol.Name == "" || function == static || symbol.Static != 0 && symbol.Function != "" {
			return fmt.Errorf("asm symbol %q does not name one function or static of the module", symbol.Name)
		}
		names = append(names, symbol.Name)
	}
	seen := map[string]bool{}
	for _, name := range names {
		if name != "" && seen[name] {
			return fmt.Errorf("asm alias %s is declared twice", name)
		}
		seen[name] = true
	}
	for index, access := range facts.Memory {
		if access != "read" && access != "write" && access != "readwrite" {
			return fmt.Errorf("asm memory has unknown access %q", access)
		}
		at := len(facts.Inputs) + 2*index
		address, _ := module.Types.Lookup(values[op.Operands[at]].Type)
		size, _ := module.Types.Lookup(values[op.Operands[at+1]].Type)
		if address.Kind != TypeRawPointer || size.Kind != TypeInt && size.Kind != TypeUint && size.Kind != TypeByte {
			return fmt.Errorf("asm memory %s needs an address and a size in bytes", access)
		}
	}
	return nil
}

// verifyAsmContinuation checks that an asm with noreturn is followed by its
// unreachable, and that no other unreachable claims that reason.
// Rules: rules/platform/inline_assembly.md — § 158.4; rules/compiler/semantic_ir.md — § 57.
func verifyAsmContinuation(block *Block) error {
	for index, op := range block.Operations {
		ends := op.Kind == OpInlineAsm && op.InlineAsm != nil && op.InlineAsm.NoReturn
		next := index+1 < len(block.Operations) && block.Operations[index+1].Kind == OpUnreachable && block.Operations[index+1].Reason == asmNoReturnReason
		if ends != next {
			return fmt.Errorf("asm with noreturn and its unreachable do not belong together")
		}
	}
	return nil
}
