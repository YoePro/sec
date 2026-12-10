package sema

import (
	"os"
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestResolvedStatementFlow checks one canonical local flow across select,
// match, unsafe and loop wrappers, including numeric enum alias coverage.
// Queries detach results and neither infer nor rebuild from a changed AST.
// Rules: rules/control-flow/flowcontrol_match.md — §§5,23–24,34;
// rules/concurrency/select.md — §§4,35; rules/compiler/compiler_analysis.md — immutable results.
func TestResolvedStatementFlow(t *testing.T) {
	source, err := os.ReadFile("../../testdata/control_flow/statement_flow/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(source), "statement_flow_valid.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	before := map[ast.Statement]ResolvedStatementFlow{}
	for statement, flow := range a.resolvedStatementFlows {
		before[statement] = flow
	}
	count := 0
	for _, statement := range program.Statements {
		function, ok := statement.(*ast.FunctionDeclaration)
		if !ok {
			continue
		}
		first := function.Body.Statements[0]
		flow, found := a.ResolvedStatementFlowOf(first)
		if !found {
			t.Fatalf("%s has no flow", function.Name.Value)
		}
		continues := function.Name.Value == "Continuing" || function.Name.Value == "BreakLoop"
		if flow.CanFallThrough != continues || flow.DefinitelyReturns == continues || flow.TerminatesBlock == continues {
			t.Fatalf("%s: flow = %+v, want continues=%v", function.Name.Value, flow, continues)
		}
		flow.Source.Line = 999
		again, _ := a.ResolvedStatementFlowOf(first)
		if again.Source.Line == 999 {
			t.Fatal("query aliases source fact")
		}
		if selectStatement, ok := first.(*ast.SelectStatement); ok {
			branches := selectStatement.Branches
			selectStatement.Branches = nil
			frozen, _ := a.ResolvedStatementFlowOf(first)
			if frozen != again || a.statementFlow(first) != again {
				t.Fatal("query reconstructed mutated AST")
			}
			selectStatement.Branches = branches
		}
		count++
	}
	if count != 5 {
		t.Fatalf("functions=%d", count)
	}
	unseen := &ast.ReturnStatement{}
	n := len(a.resolvedStatementFlows)
	if !a.statementFlow(unseen).DefinitelyReturns {
		t.Fatal("pre-analysis transfer preview missing")
	}
	if _, found := a.ResolvedStatementFlowOf(unseen); found || len(a.resolvedStatementFlows) != n {
		t.Fatal("preview published a validated fact")
	}
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	if !reflect.DeepEqual(before, a.resolvedStatementFlows) {
		t.Fatal("reanalysis changed facts")
	}
	if errors := a.Analyze(&ast.Program{}); len(errors) == 0 {
		t.Fatal("empty program accepted")
	}
	if _, found := a.ResolvedStatementFlowOf(program.Statements[len(program.Statements)-1]); found || len(a.resolvedStatementFlows) != 0 {
		t.Fatal("stale statement flow after reset")
	}
}

// TestResolvedStatementFlowUnreachable verifies that nested match termination
// reaches the ordinary unreachable-code diagnostic through the select wrapper.
// Rules: rules/control-flow/flowcontrol_match.md — §§23–24;
// rules/tooling/diagnostics.md — §21(3–5).
func TestResolvedStatementFlowUnreachable(t *testing.T) {
	source, err := os.ReadFile("../../testdata/control_flow/statement_flow/unreachable_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	_, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errors) != 1 || errors[0].ID != diagnostics.UnreachableStatement {
		t.Fatalf("errors=%v", errors)
	}
}

// TestRejectedStatementHasNoFlow keeps invalid or summary-only results out of
// the immutable public fact surface while permitting private recovery previews.
// Rules: rules/compiler/compiler_analysis.md — immutable analysis results;
// rules/control-flow/flowcontrol_match.md — §23.
func TestRejectedStatementHasNoFlow(t *testing.T) {
	source, err := os.ReadFile("../../testdata/control_flow/statement_flow/invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errors) != 1 {
		t.Fatalf("errors=%v", errors)
	}
	for statement := range a.resolvedStatementFlows {
		if _, bad := statement.(*ast.ReturnStatement); bad {
			t.Fatal("invalid return published validated flow")
		}
	}
	statement := &ast.ReturnStatement{}
	a.summaryPass = true
	a.recordStatementFlow(statement, len(a.errors))
	if _, found := a.ResolvedStatementFlowOf(statement); found {
		t.Fatal("summary preview published validated flow")
	}
	if _, found := (*Analyzer)(nil).ResolvedStatementFlowOf(statement); found {
		t.Fatal("nil query found flow")
	}
}
