package parser

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Brackets that hold one possible index stay an index; a type list that
// cannot be one becomes the type arguments of a function value.
// Rules: rules/declarations/generics.md — § 28;
// rules/foundations/grammar.md — IndexExpression.
func TestFunctionValueTypeArguments(t *testing.T) {
	for source, arguments := range map[string]int{
		"Same[int]":              0,
		"values[index]":          0,
		"Same[Box[int]]":         0,
		"values[other[index]]":   0,
		"First[int, bool]":       2,
		"Same[string[]]":         1,
		"shapes.First[int, int]": 2,
		"Same[ref int]":          0,
	} {
		p := New(lexer.New("module main\nfn main() void {\n    let f := " + source + "\n}\n"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Errorf("%s: %v", source, p.Errors())
			continue
		}
		var index *ast.IndexExpression
		for _, statement := range program.Statements {
			if fn, ok := statement.(*ast.FunctionDeclaration); ok {
				index, _ = fn.Body.Statements[0].(*ast.LetStatement).Value.(*ast.IndexExpression)
			}
		}
		if index == nil {
			t.Errorf("%s is no index expression", source)
			continue
		}
		if len(index.TypeArguments) != arguments {
			t.Errorf("%s has %d type arguments, want %d", source, len(index.TypeArguments), arguments)
		}
		if index.String() != source {
			t.Errorf("%s prints as %s", source, index)
		}
	}
}
