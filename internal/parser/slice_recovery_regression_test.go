package parser

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"testing"
)

// TestSliceRangeSurvivesExpressionRecovery guards valid ranges against the
// expression recovery boundary logic; both bounds stay ordinary expressions.
// Rules: rules/foundations/grammar.md — SliceExpression; rules/compiler/parser_recovery.md §§7.3,65.
func TestSliceRangeSurvivesExpressionRecovery(t *testing.T) {
	for _, text := range []string{"source[start..<end]", "source[start..end]", "source[1..<3]", "source[..<end]"} {
		result := New(lexer.New("fn F() void { let piece := " + text + " }")).Parse()
		if result.HasErrors {
			t.Fatalf("%s: %+v", text, result.Diagnostics)
		}
		fn := functionNamed(result.Program, "F")
		binding := fn.Body.Statements[0].(*ast.LetStatement)
		if _, ok := binding.Value.(*ast.SliceExpression); !ok {
			t.Fatalf("%s: %T", text, binding.Value)
		}
	}
}
