package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// The six duration comparisons are published as duration-compare-* resolved
// operators over two core durations, so Semantic IR and tooling read the
// decision instead of recognizing the type. Duration has no arithmetic.
// Rules: rules/types/temporal.md — § 5.5.
func TestDurationComparisonsAreResolvedOperators(t *testing.T) {
	want := map[string]ResolvedOperatorKind{
		"==": ResolvedDurationCompareEQ, "!=": ResolvedDurationCompareNE, "<": ResolvedDurationCompareLT,
		"<=": ResolvedDurationCompareLE, ">": ResolvedDurationCompareGT, ">=": ResolvedDurationCompareGE,
	}
	for operator, kind := range want {
		parsed := parser.New(lexer.NewWithFile("module main\n\nfn F(a: duration, b: duration) bool {\n    return a "+operator+" b\n}\n", "sample.sec")).Parse()
		analyzer := NewAnalyzer()
		if errs := analyzer.Analyze(parsed.Program); parsed.HasErrors || len(errs) != 0 {
			t.Fatalf("%s: %v", operator, errs)
		}
		var compare ast.Expression
		for _, statement := range parsed.Program.Statements {
			if fn, ok := statement.(*ast.FunctionDeclaration); ok && fn.Name.Value == "F" {
				compare = fn.Body.Statements[0].(*ast.ReturnStatement).Value
			}
		}
		resolved, ok := analyzer.ResolvedOperatorOf(compare)
		if !ok || resolved.Kind != kind || !isCoreDurationType(resolved.LeftType) || resolved.RightType == nil || !isCoreDurationType(*resolved.RightType) {
			t.Errorf("%s: got %+v %v, want %s", operator, resolved, ok, kind)
		}
	}
}
