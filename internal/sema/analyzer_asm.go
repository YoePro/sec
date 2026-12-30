package sema

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/platform/assembly"
)

// ResolvedInlineAsm is what the selected plan makes of one asm statement. The
// semantic IR, lowering and tooling read it instead of the template.
// Rules: rules/platform/inline_assembly.md — §§ 9–10, 47, 107, 131.
type ResolvedInlineAsm struct {
	// Target and Dialect are empty without a selected plan.
	Target, Dialect string
	// UnknownMemory is the memory clobber: any memory may be read or written.
	UnknownMemory bool
	// Text is what the template shows. Every other effect is unknown.
	Text assembly.Facts
}

// ResolvedInlineAsmOf returns the resolved contract of an asm statement that
// follows the rules.
// Rules: rules/platform/inline_assembly.md — §§ 107, 131.
func (a *Analyzer) ResolvedInlineAsmOf(stmt *ast.AsmStatement) (ResolvedInlineAsm, bool) {
	if a == nil {
		return ResolvedInlineAsm{}, false
	}
	resolved, ok := a.resolvedInlineAsm[stmt]
	return resolved, ok
}

// AssemblerErrors places an error of the target's assembler in every asm
// statement with that template. offset is a byte offset in the template.
// Rules: rules/platform/inline_assembly.md — §§ 123, 125, 127–128.
func (a *Analyzer) AssemblerErrors(template string, offset int, message string) []Error {
	var found []Error
	for stmt, resolved := range a.resolvedInlineAsm {
		literal := stmt.Template
		if stmt.Block != nil {
			literal = stmt.Block.Template
		}
		if literal == nil || literal.Value != template {
			continue
		}
		found = append(found, selectionError(asmTemplateToken(literal.Token, offset, 1), diagnostics.AsmRejectedByAssembler,
			"The assembler for "+resolved.Target+" ("+resolved.Dialect+") does not accept this. Correct the instruction or its operands.", "the assembler rejects the asm: %s", message))
	}
	slices.SortFunc(found, func(left, right Error) int {
		return cmp.Or(strings.Compare(left.File, right.File), left.Line-right.Line, left.Column-right.Column)
	})
	return found
}

// asmTarget is the assembly target of the plan. The compiler's host has no
// part in it.
// Rules: rules/platform/inline_assembly.md — §§ 8–9, 129.
func (a *Analyzer) asmTarget() assembly.Target {
	plan := a.targetCapabilityPlan
	return assembly.Target{OS: a.planTargetOS, Arch: a.planTargetArch, Features: plan.CPU.Features, Hosted: plan.Profile == "hosted"}
}

// analyzeAsmStatement enforces the unsafe source boundary before operand checks.
// Rules: rules/platform/inline_assembly.md — unsafe boundary and §§22–27.
func (a *Analyzer) analyzeAsmStatement(stmt *ast.AsmStatement) {
	if !a.authorizeUnsafe(UnsafeInlineAssemblyBlock, "asm", stmt.Token, nil, nil) {
		a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.UnsafeOperationRequiresContext, missingUnsafeHelp(UnsafeInlineAssemblyBlock, nil), "asm is only allowed inside unsafe")
		return
	}
	a.recordAsmEffects(stmt)
	resolved, before := ResolvedInlineAsm{}, len(a.errors)
	template := stmt.Template
	if stmt.Block != nil {
		template = stmt.Block.Template
		resolved.UnknownMemory = slices.Contains(stmt.Block.Clobbers, "memory")
	} else if template == nil {
		a.addErrorAtToken(stmt.Token, "asm statement requires string template")
	}
	if a.planTargetArch != "" {
		target := a.asmTarget()
		resolved.Target, resolved.Dialect = target.String(), target.Dialect()
		if resolved.Dialect == "" {
			a.addPlatformErrorAtToken(stmt.Token, diagnostics.AsmUnavailableInstruction, diagnostics.MissingCompilerSupport, "Use a compiler-known operation, or select the source file with @target.", "target %s has no inline assembly", target)
		} else {
			if template != nil {
				resolved.Text = a.checkAsmTemplate(target, template)
			}
			if stmt.Block != nil {
				a.checkAsmRegisters(target, stmt.Block)
			}
		}
	}
	if stmt.Block != nil {
		a.analyzeAsmBlock(stmt)
	}
	if len(a.errors) == before {
		a.resolvedInlineAsm[stmt] = resolved
	}
}

// recordAsmEffects gives the callable the effects of code the compiler cannot
// read. An instruction name proves nothing, so asm may always block. Panic and
// Sec allocation happen in Sec code, which asm reaches only by a call; a call
// is visible unless the instructions are written as data.
// Rules:
//   - rules/platform/inline_assembly.md — §§ 16, 81, 90, 103, 105
//   - rules/analysis/effect_analysis.md — § 67
func (a *Analyzer) recordAsmEffects(stmt *ast.AsmStatement) {
	template := stmt.Template
	if stmt.Block != nil {
		template = stmt.Block.Template
	}
	if template == nil {
		return
	}
	facts, _ := a.asmTarget().Check(template.Value)
	opaque := facts.Calls || facts.RawEncoding
	a.invalidateAsmProofFacts(stmt, opaque)
	if a.summaryPass || a.callGraph == nil || !a.callGraphPathReachable {
		return
	}
	a.callGraph.addBlockEffect(a.currentCallable, BlockEffectSite{Kind: BlockEffectAssembly, Source: stmt.Token})
	if opaque {
		a.noteUnknownStaticWrites(a.currentCallable, stmt.Token, "this asm may call any code")
		a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicUnknownCallee, Source: stmt.Token})
		a.callGraph.addArenaEffect(a.currentCallable, ArenaEffectSite{Kind: ArenaEffectUnknownCallee, Source: stmt.Token, UnknownAllocation: true})
	}
}

// invalidateAsmProofFacts ends what was proven about memory that the asm may
// write: all of it after a memory clobber or a call, and else what an address
// operand points to. Borrow rules stay in force (§ 50).
// Rules: rules/platform/inline_assembly.md — §§ 47, 50, 113; rules/errors/panic.md — §15.8(1).
func (a *Analyzer) invalidateAsmProofFacts(stmt *ast.AsmStatement, opaque bool) {
	if stmt.Block != nil {
		opaque = opaque || slices.Contains(stmt.Block.Clobbers, "memory")
		for _, input := range stmt.Block.Inputs {
			if member, ok := input.Value.(*ast.MemberExpression); ok && member != nil {
				if root, named := expressionRootName(member.Object); named {
					a.advanceBindingProofVersion(root)
				}
			}
		}
	}
	if opaque {
		a.conditionProofBarrier++
		a.conditionCallBarrier++
		a.arenaHeadroomBarrier++
	}
}

var asmRuleDiagnostics = map[assembly.Rule]string{
	assembly.BadTemplate:        diagnostics.AsmForbiddenDirective,
	assembly.ForbiddenDirective: diagnostics.AsmForbiddenDirective,
	assembly.ControlFlow:        diagnostics.AsmControlFlow,
	assembly.StackEffect:        diagnostics.AsmStackEffect,
	assembly.UndeclaredSymbol:   diagnostics.AsmUndeclaredSymbol,
	assembly.Unavailable:        diagnostics.AsmUnavailableInstruction,
}

// checkAsmTemplate reports, at its place in the source, each form that
// ordinary asm may not have.
// Rules: rules/platform/inline_assembly.md — §§ 62–93, 124, 127.
func (a *Analyzer) checkAsmTemplate(target assembly.Target, template *ast.StringLiteral) assembly.Facts {
	facts, violations := target.Check(template.Value)
	for _, violation := range violations {
		place := asmTemplateToken(template.Token, violation.Offset, violation.Width)
		id := asmRuleDiagnostics[violation.Rule]
		if id == diagnostics.AsmUnavailableInstruction {
			a.addPlatformErrorAtToken(place, id, diagnostics.DisabledCapability, violation.Help, "%s", violation.Message)
			continue
		}
		a.addErrorAtTokenWithMetadata(place, id, violation.Help, "%s", violation.Message)
	}
	return facts
}

// asmTemplateToken is a part of the template as a source place.
// Rules: rules/platform/inline_assembly.md — § 127.
func asmTemplateToken(template lexer.Token, offset, width int) lexer.Token {
	place := template
	place.Column = lexer.StringLiteralColumn(template, offset)
	place.EndLine, place.EndColumn = template.Line, lexer.StringLiteralColumn(template, offset+width)
	return place
}

// checkAsmRegisters resolves every name of the block for the target. A value
// needs its own register among the inputs and among the outputs. An input
// register may also be an output or a clobber: the asm then changes it.
// Rules: rules/platform/inline_assembly.md — §§ 18–20, 35, 37–41, 73.
func (a *Analyzer) checkAsmRegisters(target assembly.Target, block *ast.AsmBlock) {
	invalid := func(token lexer.Token, help, format string, args ...any) {
		a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegister, help, format, args...)
	}
	check := func(role string, names []string, tokens []lexer.Token) {
		var seen []assembly.Register
		for index, name := range names {
			register, known := target.Register(name)
			switch {
			case !known:
				invalid(tokens[index], "Registers belong to the target, not to the computer that runs the compiler. Use a register of the target.", "asm %s %s is not a register of %s", role, name, target)
				continue
			case register.Class == assembly.Reserved:
				invalid(tokens[index], "Use another register. Naming it as a clobber does not permit a change.", "asm %s %s is %s", role, name, register.Reason)
				continue
			case role != "clobber" && (register.Class == assembly.MachineState || register.Class == assembly.Memory):
				invalid(tokens[index], "List it as a clobber if the asm changes it.", "asm %s %s cannot carry a value", role, name)
				continue
			case !target.Has(register.Feature):
				invalid(tokens[index], "Select a CPU that has the feature or enable it in the project.", "asm %s %s needs the CPU feature %s, which the build for %s does not have", role, name, register.Feature, target)
				continue
			}
			for _, other := range seen {
				if role != "clobber" && assembly.Overlap(register, other) {
					invalid(tokens[index], "Give each value its own register.", "asm %s %s is the same register as %s", role, name, other.Name)
				} else if name == other.Name {
					invalid(tokens[index], "Remove the second one.", "asm clobber %s is listed twice", name)
				}
			}
			seen = append(seen, register)
		}
	}
	var inputs, outputs []string
	var inputTokens, outputTokens []lexer.Token
	for _, input := range block.Inputs {
		inputs, inputTokens = append(inputs, input.Register), append(inputTokens, input.RegisterToken)
	}
	for _, output := range block.Outputs {
		outputs, outputTokens = append(outputs, output.Register), append(outputTokens, output.RegisterToken)
	}
	check("input", inputs, inputTokens)
	check("output", outputs, outputTokens)
	if len(block.ClobberTokens) == len(block.Clobbers) {
		check("clobber", block.Clobbers, block.ClobberTokens)
	}
}

// analyzeAsmBlock validates source operands before exposing named machine outputs.
// Outputs are optional: instruction-only, input-only and clobber-only blocks
// remain observable ordinary fallthrough statements without fabricated values.
// Width/constraint and physical target validation remain separate obligations.
// Rules: rules/platform/inline_assembly.md — §§11,22,26–27,30,42,64–66.
func (a *Analyzer) analyzeAsmBlock(stmt *ast.AsmStatement) {
	if stmt.Block.Template == nil {
		a.addErrorAtToken(stmt.Token, "asm block requires string template")
	}
	for _, input := range stmt.Block.Inputs {
		if input.Value == nil {
			a.addErrorAtToken(stmt.Token, "asm input %s missing value", input.Register)
			continue
		}
		typ, _ := a.inferExpression(input.Value)
		a.validateAsmRegisterType(typ, expressionToken(input.Value), "input", input.Register)
	}
	for _, output := range stmt.Block.Outputs {
		outputType := a.currentFunctionReturn
		if outputType.Kind == InvalidType || outputType.Kind == VoidType {
			outputType = Type{Name: "int64", Kind: IntType}
		}
		if output.Name == "" {
			continue // the program does not see the value
		}
		a.validateAsmRegisterType(outputType, output.Token, "output", output.Register)
		if a.defineSymbol(output.Name, outputType, false, output.Token) {
			a.assigned[output.Name] = true
		}
	}
}

// validateAsmRegisterType rejects semantic/high-level values at the direct
// machine operand boundary without guessing widths, ABI or native constraints.
// Rules: rules/platform/inline_assembly.md — §§22,26–27.
func (a *Analyzer) validateAsmRegisterType(typ Type, token lexer.Token, direction, register string) bool {
	if typ.Kind == InvalidType {
		return false
	}
	primitive := typ.Kind == IntType || typ.Kind == UintType || typ.Kind == FloatType || typ.Kind == RawPtrType
	if primitive && !typ.Named && !typ.Declared && len(typ.Contracts) == 0 && typ.Unit == "" {
		return a.validateAsmOperandWidth(typ, token, direction, register)
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegisterOperandType,
		"Explicitly extract or convert the required representation to an unconstrained primitive machine value or RawPtr before the asm boundary. unsafe does not waive operand type rules.",
		"asm %s %s cannot use %s as a direct register operand", direction, register, typeDisplayName(typ))
	return false
}

// validateAsmOperandWidth enforces the fixed-width asm boundary: target-sized
// int/uint are never direct register operands, and on a target whose
// general-purpose registers are known an integer or RawPtr operand has
// exactly the register's width. A float32 or float64 uses the target's scalar
// floating-point registers.
// Rules: rules/platform/inline_assembly.md — §§ 18-25, 29.
func (a *Analyzer) validateAsmOperandWidth(typ Type, token lexer.Token, direction, register string) bool {
	if (typ.Kind == IntType && typ.Name == "int") || (typ.Kind == UintType && typ.Name == "uint") || (typ.Kind == FloatType && typ.Name == "float") {
		a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegisterOperandType,
			"Convert explicitly to the fixed-width type the machine operand requires, such as int64, uint64 or float64, before the asm boundary; target-sized int, uint and float are not asm operands even where their width matches.",
			"asm %s %s cannot use target-sized %s as a direct register operand", direction, register, typ.Name)
		return false
	}
	carrier, known := a.asmTarget().Register(register)
	if !known || carrier.Class != assembly.General && carrier.Class != assembly.ScalarFloat {
		return true // checkAsmRegisters reports the name
	}
	float := typ.Kind == FloatType
	if float != (carrier.Class == assembly.ScalarFloat) {
		needs, help := "a fixed-width integer or RawPtr", "Use a scalar floating-point register of the target, such as xmm0 on amd64 or d0 on arm64."
		if !float {
			needs, help = "float32 or float64", "Use a general-purpose register for a fixed-width integer or RawPtr."
		}
		a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegisterOperandType, help, "asm %s %s requires %s, not %s", direction, register, needs, typeDisplayName(typ))
		return false
	}
	logical, width := asmOperandBits(typ), carrier.Bits
	switch {
	case typ.Kind == RawPtrType:
		logical = int64(a.scalarPlanWidthBits)
	case float:
		logical = int64(typ.FloatBits)
		// The amd64 container holds either scalar in its low bits (§ 24).
		if width == 128 {
			return true
		}
	}
	if logical == width {
		return true
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegisterOperandType,
		"Convert explicitly to a fixed-width type of the operand's width before the asm boundary; asm performs no implicit widening, narrowing or extension.",
		"asm %s %s is %d bits but %s is %d bits", direction, register, width, typeDisplayName(typ), logical)
	return false
}

// asmOperandBits is the logical bit width of a fixed-width integer type.
// Rules: rules/platform/inline_assembly.md — § 23.
func asmOperandBits(typ Type) int64 {
	if typ.BitWidth > 0 {
		return typ.BitWidth
	}
	if typ.Name == "byte" {
		return 8
	}
	digits := strings.TrimPrefix(strings.TrimPrefix(typ.Name, "u"), "int")
	width, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0
	}
	return width
}
