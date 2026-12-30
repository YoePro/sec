package main

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// asmHover shows what the selected plan makes of the asm statement whose
// keyword is under the cursor. The instructions themselves are checked by the
// target's assembler in a build, so they are never shown as valid here.
// Rules: rules/platform/inline_assembly.md — §§ 129–131.
func asmHover(program *ast.Program, analyzer *sema.Analyzer, token lexer.Token) string {
	if program == nil || analyzer == nil || token.Type != lexer.ASM {
		return ""
	}
	for _, node := range astNodesInProgram(program) {
		stmt, ok := node.(*ast.AsmStatement)
		if !ok || stmt.Token.Line != token.Line || stmt.Token.Column != token.Column {
			continue
		}
		resolved, valid := analyzer.ResolvedInlineAsmOf(stmt)
		if !valid {
			return "\n\nContract: has errors"
		}
		lines := []string{"Contract: valid", "Instructions: checked by the target's assembler when the program is built"}
		if resolved.Target != "" {
			lines = append([]string{"Target: " + resolved.Target, "Dialect: " + resolved.Dialect}, lines...)
		}
		var inputs, outputs, clobbers []string
		if stmt.Block != nil {
			for _, input := range stmt.Block.Inputs {
				typ, _ := analyzer.ResolvedTypeOf(input.Value)
				inputs = append(inputs, input.Register+": "+sema.TypeDisplayName(typ))
			}
			for _, output := range stmt.Block.Outputs {
				text := output.Register + " (not used)"
				if fact, found := analyzer.ResolvedBindingDeclaredAt(output.Token.File, output.Token.Line, output.Token.Column); output.Name != "" && found {
					text = fmt.Sprintf("%s: %s as %s", output.Register, sema.TypeDisplayName(fact.Type), output.Name)
				}
				outputs = append(outputs, text)
			}
			clobbers = stmt.Block.Clobbers
		}
		list := func(name string, values []string) {
			if len(values) == 0 {
				values = []string{"none"}
			}
			lines = append(lines, name+": "+strings.Join(values, ", "))
		}
		list("Inputs", inputs)
		list("Outputs", outputs)
		list("Clobbers", clobbers)
		memory := "none declared"
		if resolved.UnknownMemory {
			memory = "may read and write any memory; this is not a hardware fence"
		}
		calls := "continues with the next statement"
		if resolved.Text.Calls {
			calls = "calls code the compiler does not know, then continues with the next statement"
		}
		lines = append(lines, "Memory: "+memory, "Control flow: "+calls, "Always kept when it is reached. It may wait, and the compiler assumes no other fact about it.")
		return "\n\n- " + strings.Join(lines, "\n- ")
	}
	return ""
}
