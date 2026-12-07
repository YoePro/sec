package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestTestingTerminationIsTerminalControlFlow checks that Pass, Fail and Skip
// end the reachable path, and that every terminating or fatal testing
// operation and bare return is a cleanup exit of the test invocation.
// Rules: rules/tooling/testing.md — §§ 9.3, 12.2, 13.2, 14.2, 17.1, 21.1.
func TestTestingTerminationIsTerminalControlFlow(t *testing.T) {
	const path = "termination_flow_test.sec"
	parse := func(source string) *ast.Program {
		result := parser.New(lexer.NewWithFile(source, path)).Parse()
		if result.HasErrors {
			t.Fatalf("parser diagnostics = %+v", result.Diagnostics)
		}
		return result.Program
	}
	unreachable := newTestCompilationAnalyzer()
	errs := unreachable.Analyze(parse("module flow\n\ntest \"after fail\" {\n    testing.Fail(\"stop\")\n    let value := 1\n}\n"))
	if len(errs) != 1 || errs[0].ID != diagnostics.UnreachableStatement || errs[0].Line != 5 {
		t.Fatalf("statement after testing.Fail: %v", errs)
	}

	program := parse(`module flow

fn Flag() bool {
    return true
}

test "exits" {
    if Flag() {
        testing.Pass()
    }
    if Flag() {
        testing.Skip("later")
    }
    testing.Require(Flag())
    testing.Expect(Flag())
    if Flag() {
        return
    }
    testing.Fail("end")
}
`)
	analyzer := newTestCompilationAnalyzer()
	assertSemaErrors(t, analyzer.Analyze(program), nil)
	var declaration *ast.TestDeclaration
	for _, statement := range program.Statements {
		if test, ok := statement.(*ast.TestDeclaration); ok {
			declaration = test
		}
	}
	plan, ok := analyzer.ResolvedTestCleanupPlanOf(declaration)
	if !ok {
		t.Fatal("no cleanup plan for the test invocation")
	}
	returns := map[int]bool{}
	for _, exit := range plan.Exits {
		if exit.Kind == CleanupExitReturn {
			if !exit.FunctionExit || !exit.RunsCleanup {
				t.Fatalf("test termination exit %+v must be a cleanup-running function exit", exit)
			}
			returns[exit.Source.Line] = true
		}
		if exit.Kind == CleanupExitFallthrough && exit.FunctionExit {
			t.Fatalf("a body ending in testing.Fail has no fallthrough exit: %+v", exit)
		}
	}
	// Pass (9), Skip (12), Require (14), bare return (17), Fail (19); never Expect (15).
	for _, line := range []int{9, 12, 14, 17, 19} {
		if !returns[line] {
			t.Fatalf("missing invocation exit at line %d: %v", line, returns)
		}
	}
	if returns[15] || len(returns) != 5 {
		t.Fatalf("unexpected invocation exits: %v", returns)
	}
	if _, ok := analyzer.ResolvedTestCleanupPlanOf(nil); ok {
		t.Fatal("nil declaration has a cleanup plan")
	}
}
