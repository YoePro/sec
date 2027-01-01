package main

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/platform/assembly"
	"sec/internal/sema"
)

// asmHover shows what the selected plan makes of the asm statement whose
// keyword is under the cursor. The instructions themselves are checked by the
// target's assembler in a build, so they are never shown as valid here.
// Rules: rules/platform/inline_assembly.md — §§ 129–131, 158.8.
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
		var inputs, outputs, clobbers, symbols, ranges []string
		if stmt.Block != nil {
			immediates := resolved.Immediates
			for _, input := range stmt.Block.Inputs {
				text := input.Register
				if input.Register == assembly.ImmediateOperand && len(immediates) != 0 {
					text += " " + immediates[0].Value.String()
					immediates = immediates[1:]
				} else {
					typ, _ := analyzer.ResolvedTypeOf(input.Value)
					text += ": " + sema.TypeDisplayName(typ)
				}
				if input.Name != "" {
					text += " as " + input.Name
				}
				inputs = append(inputs, text)
			}
			for _, symbol := range resolved.Symbols {
				if symbol.Function != nil {
					symbols = append(symbols, symbol.Name+" is fn "+symbol.Function.Name)
				} else if symbol.Static != nil {
					symbols = append(symbols, symbol.Name+" is static "+symbol.Static.Name)
				}
			}
			for _, footprint := range stmt.Block.Memory {
				verb := map[string]string{"read": "reads", "write": "writes", "readwrite": "reads and writes"}[footprint.Access]
				ranges = append(ranges, fmt.Sprintf("%s %s bytes at %s", verb, footprint.Size, footprint.Address))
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
		if len(symbols) != 0 {
			list("Symbols", symbols)
		}
		memory := "none declared"
		if len(ranges) != 0 {
			memory = strings.Join(ranges, ", ")
		}
		if resolved.UnknownMemory {
			memory = "may read and write any memory; this is not a hardware fence"
		}
		end := "continues with the next statement"
		if resolved.NoReturn {
			end = "never continues with the next statement"
		}
		calls := end
		if resolved.Text.Calls {
			calls = "calls code the compiler does not know, then " + end
		} else if len(resolved.Text.CalledSymbols) != 0 {
			calls = "calls " + strings.Join(resolved.Text.CalledSymbols, ", ") + ", then " + end
		}
		lines = append(lines, "Memory: "+memory)
		if resolved.Stack != nil {
			lines = append(lines, "Extra stack: at most "+resolved.Stack.String()+" bytes")
		}
		if len(resolved.Claims) != 0 {
			lines = append(lines, "Trusted, not checked: @"+strings.Join(resolved.Claims, ", @"))
		}
		lines = append(lines, "Control flow: "+calls)
		assumption := "Always kept when it is reached. It may wait, and the compiler assumes no other fact about it."
		if slices.Contains(resolved.Claims, "noBlock") {
			assumption = "Always kept when it is reached. The compiler assumes no other fact about it."
		}
		lines = append(lines, assumption)
		return "\n\n- " + strings.Join(lines, "\n- ")
	}
	return ""
}
