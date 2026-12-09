package sema

import (
	"sort"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

func parseTestingRunProgram(t *testing.T, source string) *ast.Program {
	t.Helper()
	result := parser.New(lexer.NewWithFile(source, "run_test.sec")).Parse()
	if result.HasErrors {
		t.Fatalf("parser diagnostics = %+v", result.Diagnostics)
	}
	return result.Program
}

// TestTestingRunCreatesNestedInvocations checks testing.Run and
// testing.TestResult: a runtime string name, a lambda body analyzed as a
// nested invocation of the same test (testing operations, try propagation
// and terminations act on the subtest), the TestResult result that may be
// ignored or compared, nested subtests, and the subtest's own cleanup exits.
// Rules: rules/tooling/testing.md — §§ 10.1, 11.4, 21.1, 22.2–22.6, 22.11.
func TestTestingRunCreatesNestedInvocations(t *testing.T) {
	program := parseTestingRunProgram(t, `module run

type ParseError enum error {
    Broken,
}

fn Parse(flag: bool) Result[int, ParseError] {
    if flag {
        return Err(ParseError.Broken)
    }
    return Ok(1)
}

fn Flag() bool {
    return true
}

test "table" {
    let name := "first"
    let result := testing.Run(name, fn() void {
        testing.Expect(Flag())
        let value := try Parse(false)
        testing.Expect(value == 1)
        if Flag() {
            testing.Skip("later")
        }
        testing.Require(Flag())
    })
    testing.Expect(result != testing.TestResult.Failed)
    let kept: testing.TestResult := testing.Run("nested", fn() void {
        testing.Run("inner", fn() void {
            testing.Fail("inner fails")
        })
        return
    })
    discard kept
    testing.Log("after")
}
`)
	analyzer := newTestCompilationAnalyzer()
	assertSemaErrors(t, analyzer.Analyze(program), nil)
	var lambdas []*ast.LambdaExpression
	for lambda := range analyzer.subtestBodies {
		lambdas = append(lambdas, lambda)
	}
	sort.Slice(lambdas, func(i, j int) bool { return lambdas[i].Token.Line < lambdas[j].Token.Line })
	if len(lambdas) != 3 {
		t.Fatalf("lambdas = %d", len(lambdas))
	}
	runs := 0
	for _, lambda := range lambdas {
		if !analyzer.IsSubtestBody(lambda) {
			t.Fatalf("subtest body at %d not recorded", lambda.Token.Line)
		}
		if _, ok := analyzer.ResolvedSubtestCleanupPlanOf(lambda); !ok {
			t.Fatalf("no subtest cleanup plan at line %d", lambda.Token.Line)
		}
	}
	first, _ := analyzer.ResolvedSubtestCleanupPlanOf(lambdas[0])
	exits := map[int]CleanupExitKind{}
	for _, exit := range first.Exits {
		if exit.FunctionExit {
			exits[exit.Source.Line] = exit.Kind
		}
	}
	// Skip (25) and Require (27) end the subtest; the try (22) propagates to it.
	for _, line := range []int{22, 25, 27} {
		if _, ok := exits[line]; !ok {
			t.Fatalf("missing subtest exit at line %d: %v", line, exits)
		}
	}
	for call, operation := range analyzer.resolvedTestingOperations {
		if operation.Kind == TestingOperationRun {
			runs++
			if operation.Body == nil || operation.Name == nil || operation.Test == nil || call == nil {
				t.Fatalf("run facts = %+v", operation)
			}
		}
	}
	if runs != 3 {
		t.Fatalf("testing.Run operations = %d", runs)
	}
	found := false
	for _, member := range TestingNamespaceMembers() {
		found = found || member.Kind == TestingOperationRun
	}
	if !found {
		t.Fatal("testing.Run missing from the namespace surface")
	}
}

// TestTestingRunRejectsInvalidSubtests checks the argument contract, the
// test-only TestResult type and that an ordinary lambda is not a test context.
// Rules: rules/tooling/testing.md — §§ 3.1, 11, 22.2–22.3.
func TestTestingRunRejectsInvalidSubtests(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		id         string
	}{
		{"missing body", `testing.Run("x")`, diagnostics.InvalidTestingRunArguments},
		{"name type", `testing.Run(1, fn() void {})`, diagnostics.InvalidTestingRunArguments},
		{"body parameter", `testing.Run("x", fn(value: int) void {})`, diagnostics.InvalidTestingRunArguments},
		{"body result", `testing.Run("x", fn() int { return 1 })`, diagnostics.InvalidTestingRunArguments},
		{"function value", "let body := fn() void {}\n    testing.Run(\"x\", body)", diagnostics.CompilerCapabilityUnavailable},
		{"ordinary lambda", "let body := fn() void {\n        testing.Log(\"no context\")\n    }", diagnostics.TestingOutsideTestContext},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := parseTestingRunProgram(t, "module run\n\ntest \"t\" {\n    "+tc.body+"\n}\n")
			errs := newTestCompilationAnalyzer().Analyze(program)
			if len(errs) == 0 || errs[0].ID != tc.id {
				t.Fatalf("errors = %v, want %s", errs, tc.id)
			}
		})
	}
	production := parseTestingRunProgram(t, "module run\n\nfn Result() testing.TestResult {\n    return testing.TestResult.Passed\n}\n")
	if errs := NewAnalyzer().Analyze(production); len(errs) == 0 {
		t.Fatal("testing.TestResult resolved in a production plan")
	}
	test := newTestCompilationAnalyzer()
	test.SetCompilationMode(CompilationProduction)
	if _, ok := test.types[TestResultTypeName]; ok {
		t.Fatal("testing.TestResult survives a switch to production")
	}
}
