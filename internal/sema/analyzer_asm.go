package sema

import (
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// analyzeAsmStatement enforces the unsafe source boundary before operand checks.
// Rules: rules/platform/inline_assembly.md — unsafe boundary and §§22–27.
func (a *Analyzer) analyzeAsmStatement(stmt *ast.AsmStatement) {
	if !a.authorizeUnsafe(UnsafeInlineAssemblyBlock, "asm", stmt.Token, nil, nil) {
		a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.UnsafeOperationRequiresContext, missingUnsafeHelp(UnsafeInlineAssemblyBlock, nil), "asm is only allowed inside unsafe")
		return
	}
	if stmt.Block != nil {
		a.analyzeAsmBlock(stmt)
		return
	}
	if stmt.Template == nil {
		a.addErrorAtToken(stmt.Token, "asm statement requires string template")
	}
}

// unsafeAsmReturns recognizes the existing single-block output return form.
// Rules: rules/platform/inline_assembly.md — outputs and control-flow boundary.
func unsafeAsmReturns(stmt *ast.UnsafeStatement) bool {
	if stmt == nil || stmt.Body == nil || len(stmt.Body.Statements) != 1 {
		return false
	}
	asmStmt, ok := stmt.Body.Statements[0].(*ast.AsmStatement)
	return ok && asmStmt.Block != nil && len(asmStmt.Block.Outputs) > 0
}

// analyzeAsmBlock validates source operands before exposing named machine outputs.
// Width/constraint and physical target validation remain separate obligations.
// Rules: rules/platform/inline_assembly.md — §§22,26–27, outputs.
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
	if len(stmt.Block.Outputs) == 0 {
		a.addErrorAtToken(stmt.Token, "asm block requires at least one output")
	}
	for _, output := range stmt.Block.Outputs {
		outputType := a.currentFunctionReturn
		if outputType.Kind == InvalidType || outputType.Kind == VoidType {
			outputType = Type{Name: "int64", Kind: IntType}
		}
		a.validateAsmRegisterType(outputType, output.Token, "output", output.Register)
		if output.Name == "" {
			continue
		}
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
// exactly the register's width. Other register classes and targets keep
// their separate target validation.
// Rules: rules/platform/inline_assembly.md — §§ 18, 23-25, 29.
func (a *Analyzer) validateAsmOperandWidth(typ Type, token lexer.Token, direction, register string) bool {
	if (typ.Kind == IntType && typ.Name == "int") || (typ.Kind == UintType && typ.Name == "uint") {
		a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegisterOperandType,
			"Convert explicitly to the fixed-width integer the machine operand requires, such as int64 or uint64, before the asm boundary; target-sized int and uint are not asm operands even where their width matches.",
			"asm %s %s cannot use target-sized %s as a direct register operand", direction, register, typ.Name)
		return false
	}
	width := asmGeneralRegisterWidth(a.planTargetArch, register)
	if width == 0 {
		return true
	}
	logical := asmOperandBits(typ)
	if typ.Kind == RawPtrType {
		logical = 64
	}
	if typ.Kind == FloatType || logical == width {
		return true
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.AsmInvalidRegisterOperandType,
		"Convert explicitly to an integer of the register's width before the asm boundary; asm performs no implicit widening, narrowing or extension.",
		"asm %s %s is %d bits but %s is %d bits", direction, register, width, typeDisplayName(typ), logical)
	return false
}

// asmGeneralRegisterWidth is the width of a general-purpose register of the
// selected target architecture, or 0 when it is not one (amd64 only so far).
// Rules: rules/platform/inline_assembly.md — §§ 18-19, 73.
func asmGeneralRegisterWidth(arch, register string) int64 {
	if arch != "amd64" {
		return 0
	}
	switch register {
	case "rax", "rbx", "rcx", "rdx", "rsi", "rdi", "rbp", "r8", "r9", "r10", "r11", "r12", "r13", "r14", "r15":
		return 64
	case "eax", "ebx", "ecx", "edx", "esi", "edi", "ebp", "r8d", "r9d", "r10d", "r11d", "r12d", "r13d", "r14d", "r15d":
		return 32
	}
	return 0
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
