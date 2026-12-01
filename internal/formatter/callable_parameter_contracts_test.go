package formatter

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Formatting preserves the two independent arrow positions and native pack
// shape; reparsing must retain the exact contracts and formatting is idempotent.
// Rules: rules/foundations/grammar.md — §101; rules/tooling/formatter.md — Type references.
func TestCallableParameterContracts(t *testing.T) {
	source := "module main\nfn Use(cb:-> fn(-> int,...bool) void) void {}\n"
	formatted := Format(Source{Text: source}, Options{}).Text
	if again := Format(Source{Text: formatted}, Options{}).Text; again != formatted {
		t.Fatal(formatted, again)
	}
	p := parser.New(lexer.New(formatted))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(formatted, p.Errors())
	}
	ref := program.Statements[1].(*ast.FunctionDeclaration).Parameters[0].Type
	if ref.FunctionCapability != ast.CallableConsuming || !ref.FunctionParameterConsuming[0] || !ref.FunctionVariadic {
		t.Fatal(formatted)
	}
}
