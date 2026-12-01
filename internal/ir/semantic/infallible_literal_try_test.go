package semantic

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

// MD-137: try over an infallible fixed-array literal is resolved by Sema as a
// success-only infallible literal and builds exactly the literal, with no
// failure edge, error channel or Result return in a void function; the
// contextual element type survives the try (MD137 T38, T39).
//
// Rules:
//   - rules/errors/errorhandling.md — §9 Amendment MD-137
//   - rules/collections/collections.md — §5.6b
func TestInfallibleLiteralTryBuildsLiteralOnly(t *testing.T) {
	source := `module main

fn Sum() void {
    let values := try [1, 2, 3]
    let bytes: byte[3] := try [4, 5, 6]
    discard values
    discard bytes
}

fn main() int {
    Sum()
    return 0
}
`
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(source, "literal_try.sec")).Parse()
	a := sema.NewAnalyzerWithScalarPlan(plan)
	if errs := a.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	tries := 0
	ast.Visit(parsed.Program, func(node any) bool {
		expr, ok := node.(*ast.TryExpression)
		if !ok {
			return true
		}
		tries++
		resolved, found := a.ResolvedTryOf(expr)
		if !found || resolved.Kind != sema.ResolvedTryInfallibleLiteral || resolved.SuccessType.Kind != sema.ArrayType {
			t.Fatalf("%s resolved as %+v", expr.String(), resolved)
		}
		return true
	})
	if tries != 2 {
		t.Fatalf("resolved tries = %d, want 2", tries)
	}
	module, err := Build(parsed.Program, a, BuildOptions{RequestedModule: "main", SourceFiles: []string{"literal_try.sec"}, MaxPackage: 19})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	printed := Format(module)
	if strings.Contains(printed, "ArithmeticError") || strings.Contains(printed, "Err") {
		t.Fatalf("infallible literal try produced a failure path:\n%s", printed)
	}
}
