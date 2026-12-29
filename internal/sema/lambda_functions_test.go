package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestLambdaFunctionFacts checks what lowering reads about function values: a
// lambda body as a function, the target of a named value, the callable type a
// call goes through, and whether a call changes a captured value.
// Rules: rules/declarations/lambda-functions.md — §§ 3–5, 7–8, 12, 18, 27, 44.
func TestLambdaFunctionFacts(t *testing.T) {
	parsed := parser.New(lexer.NewWithFile(`module main
fn Double(v: int) int { return v * 2 }
fn main() int {
    let mut n := 1
    let named := Double
    let reads := capture(n) fn(-> v: int) int { return v + n }
    let mut writes := capture(n) fn(v: int) int {
        n += v
        return n
    }
    return named(1) + reads(2) + writes(3) + Double(4)
}
`, "facts.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	analyzer := NewAnalyzer()
	if errors := analyzer.Analyze(parsed.Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	var lambdas []*ast.LambdaExpression
	through, declared, values := 0, 0, 0
	if err := walk.Inspect(parsed.Program, func(node any) error {
		switch node := node.(type) {
		case *ast.LambdaExpression:
			lambdas = append(lambdas, node)
		case *ast.CallExpression:
			if typ, ok := analyzer.FunctionValueCallOf(node); ok {
				through++
				if signature := CallableSignatureOf(typ); len(signature.Parameters) != 1 || signature.ReturnType.Kind != IntType {
					t.Errorf("signature of %s: %+v", node.String(), signature)
				}
			} else {
				declared++
			}
		case *ast.Identifier:
			if function, ok := analyzer.NamedFunctionValueOf(node); ok {
				values++
				if function.Name != "Double" {
					t.Errorf("%s names %s", node.Value, function.Name)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if through != 3 || declared != 1 || values != 1 || len(lambdas) != 2 {
		t.Fatalf("%d calls through values, %d declared calls, %d named values, %d lambdas", through, declared, values, len(lambdas))
	}
	for index, changes := range []bool{false, true} {
		function, ok := analyzer.ResolvedLambdaFunctionOf(lambdas[index])
		if !ok || function.Lambda == "" || len(function.Parameters) != 1 || function.Parameters[0].Consuming == changes || function.ReturnType.Kind != IntType {
			t.Errorf("lambda %d: %+v", index, function)
		}
		if got := analyzer.LambdaChangesCapture(lambdas[index], "n"); got != changes {
			t.Errorf("lambda %d changes its capture: %t", index, got)
		}
	}
	if _, ok := analyzer.ResolvedLambdaFunctionOf(&ast.LambdaExpression{}); ok {
		t.Error("an unknown lambda has a function")
	}
}
