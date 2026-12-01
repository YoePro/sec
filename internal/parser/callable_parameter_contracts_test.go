package parser

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Argument consuming mode and callable consuming capability occupy separate
// grammar positions. Native packs are final, unique and cannot consume/ref.
// Rules: rules/foundations/grammar.md — §101; lambda-functions.md — §§4,7,30.
func TestCallableParameterContracts(t *testing.T) {
	p := New(lexer.New("module main\nfn Use(a: -> fn(-> int, ...bool) void, b: fn((-> fn() void)) void) void {}\n"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	fn := program.Statements[1].(*ast.FunctionDeclaration)
	a, b := fn.Parameters[0].Type, fn.Parameters[1].Type
	if a.FunctionCapability != ast.CallableConsuming || !a.FunctionParameterConsuming[0] || !a.FunctionVariadic {
		t.Fatal(a)
	}
	if b.FunctionParameterConsuming[0] || b.FunctionParameterTypes[0].FunctionCapability != ast.CallableConsuming {
		t.Fatal(b)
	}
	for _, typ := range []string{"fn(-> ref int) void", "fn(...ref int) void", "fn(...int, bool) void", "fn(...int, ...bool) void", "fn(-> ...int) void", "fn(->) void"} {
		p := New(lexer.New("module main\nfn Bad(cb: " + typ + ") void {}\nfn Next() void {}\n"))
		program := p.ParseProgram()
		if len(p.Errors()) == 0 {
			t.Fatal("invalid callable accepted", typ)
		}
		found := false
		for _, statement := range program.Statements {
			if fn, ok := statement.(*ast.FunctionDeclaration); ok && fn.Name.Value == "Next" {
				found = true
			}
		}
		if !found {
			t.Fatal("recovery lost following declaration", typ, p.Errors())
		}
	}
}
