package sema

import (
	"fmt"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

func TestZZProbe(t *testing.T) {
	for _, stmt := range []string{
		"let a := float64(0.1)", "let a := float64(0.1m)", "let a := int(1.5)", "let a := int(2.0)", "let a := float32(0.1)", "let a := int(3)", "let a := uint8(300)", "let a := int(2e0)",
	} {
		source := roundingPrelude + "fn F() void {\n\t" + stmt + "\n\tdiscard a\n}\n"
		p := parser.New(lexer.New(source))
		program := p.ParseProgram()
		analyzer := NewAnalyzer()
		errs := analyzer.Analyze(program)
		args := ""
		for expr, typ := range analyzer.expressionTypes {
			if call, ok := expr.(*ast.CallExpression); ok && len(call.Arguments) == 1 {
				_, checked := analyzer.checkedConversions[call]
				args += fmt.Sprintf(" call=%s:%s arg=%s checked=%v", call.String(), typ.Name, analyzer.expressionTypes[call.Arguments[0]].Name, checked)
			}
		}
		fmt.Printf("%-40q errors=%v%s\n", stmt, errs, args)
	}
}
