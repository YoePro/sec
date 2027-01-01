package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Every section has its own entries, and the same words are ordinary names
// outside an asm.
// Rules: rules/platform/inline_assembly.md — §§ 158.1–158.7; rules/foundations/grammar.md — § 65.
func TestAsmSectionSyntax(t *testing.T) {
	const source = `module main
fn F(symbols: int, stack: int, memory: int, noreturn: int) void {
    unsafe {
        @noBlock
        @noAlloc asm {
            "nop"
            inputs: rax(1), reg(a: stack)
                imm(b: 2)
            outputs: rcx, rdx(c: int64) reg(d: RawPtr[byte])
            symbols: e(F), f(other.G), g(Same[int64])
            clobbers: flags
            clobbers: memory
            memory: read(p, 1 + 2) write(q, n), readwrite(r, 8)
            stack: 8 * 2
            noreturn
        }
    }
}
`
	p := New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	statement := program.Statements[1].(*ast.FunctionDeclaration).Body.Statements[0].(*ast.UnsafeStatement).Body.Statements[0].(*ast.AsmStatement)
	block := statement.Block
	if len(statement.Attributes) != 2 || len(block.Inputs) != 3 || len(block.Outputs) != 3 || len(block.Symbols) != 3 || len(block.Clobbers) != 2 || len(block.Memory) != 3 || block.Stack == nil || block.NoReturn == nil {
		t.Fatalf("%+v", block)
	}
	if block.Inputs[0].Name != "" || block.Inputs[1].Name != "a" || block.Inputs[2].Register != "imm" || block.Outputs[0].Name != "" || block.Outputs[1].Type == nil || block.Outputs[2].Type == nil || block.Memory[2].Access != "readwrite" {
		t.Fatalf("%+v", block)
	}
}

// An unfinished or wrong section is an error there, and the declaration after
// it is still known.
// Rules: rules/compiler/parser_recovery.md — "Diagnostic deduplication";
// rules/platform/inline_assembly.md — § 158.8.
func TestAsmSectionRecovery(t *testing.T) {
	for _, sections := range []string{
		"inputs: reg(a:", "inputs: reg(a: 1", "outputs: rax(a:", "outputs: rax(a: )", "symbols: f", "symbols: f()", "symbols f(F)",
		"memory: read(p)", "memory: fence(p, 1)", "memory: write(p, 1", "stack:", "stack 8", "stack: 1 stack: 2", "noreturn noreturn", "noreturn: 1", "effects: none",
	} {
		source := "module main\nfn F() void {\n    unsafe {\n        asm {\n            \"nop\"\n            " + sections + "\n        }\n    }\n}\nfn After() void {}\n"
		p := New(lexer.New(source))
		program := p.ParseProgram()
		if len(p.Errors()) == 0 {
			t.Errorf("%s is accepted", sections)
		}
		var names []string
		for _, statement := range program.Statements {
			if function, ok := statement.(*ast.FunctionDeclaration); ok && function.Name != nil {
				names = append(names, function.Name.Value)
			}
		}
		if strings.Join(names, " ") != "F After" {
			t.Errorf("%s: functions %v, errors %v", sections, names, p.Errors())
		}
	}
}
