package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

func TestResolvedLogicalFlowRecordsSelectedRHSEdge(t *testing.T) {
	const source = `module main

fn Evaluate(left: bool, right: bool) void {
	let conditional := left && right
	let skippedAnd := false && right
	let skippedOr := true || right
	let required := true && right
	let foldedSkippedAnd := 3 < 2 && right
	let foldedSkippedOr := 1 + 1 == 2 || right
	let foldedRequiredAnd := 4 > 3 && right
	let foldedRequiredOr := 5 == 6 || right
	discard conditional
	discard skippedAnd
	discard skippedOr
	discard required
	discard foldedSkippedAnd
	discard foldedSkippedOr
	discard foldedRequiredAnd
	discard foldedRequiredOr
}
`
	p := parser.New(lexer.NewWithFile(source, "logical-flow.sec"))
	result := p.Parse()
	if result.HasErrors {
		t.Fatalf("parse: %v", result.Diagnostics)
	}
	analyzer := NewAnalyzer()
	if errors := analyzer.Analyze(result.Program); len(errors) != 0 {
		t.Fatalf("sema: %v", errors)
	}

	function := result.Program.Statements[1].(*ast.FunctionDeclaration)
	expressions := make([]*ast.InfixExpression, 0, len(function.Body.Statements))
	for _, statement := range function.Body.Statements {
		if let, ok := statement.(*ast.LetStatement); ok {
			expressions = append(expressions, let.Value.(*ast.InfixExpression))
		}
	}
	want := []LogicalRHSExecution{
		LogicalRHSConditional,
		LogicalRHSNever,
		LogicalRHSNever,
		LogicalRHSAlways,
		LogicalRHSNever,
		LogicalRHSNever,
		LogicalRHSAlways,
		LogicalRHSAlways,
	}
	for index, expression := range expressions {
		fact, ok := analyzer.ResolvedLogicalFlowOf(expression)
		if !ok {
			t.Fatalf("expression %d has no resolved logical flow", index)
		}
		if fact.RHSExecution != want[index] {
			t.Fatalf("expression %d RHS execution = %q, want %q", index, fact.RHSExecution, want[index])
		}
		if fact.Operator != expression.Operator || fact.LeftType.Kind != BoolType || fact.RightType.Kind != BoolType || fact.ResultType.Kind != BoolType {
			t.Fatalf("expression %d fact = %#v", index, fact)
		}
		if fact.EvaluateRHSWhenLeft != (expression.Operator == "&&") || fact.ShortCircuitResult != (expression.Operator == "||") {
			t.Fatalf("expression %d selected edge = %#v", index, fact)
		}
	}

	before := len(analyzer.resolvedLogicalFlows)
	if _, ok := analyzer.ResolvedLogicalFlowOf(&ast.InfixExpression{}); ok || len(analyzer.resolvedLogicalFlows) != before {
		t.Fatal("unknown logical-flow query inferred or inserted a fact")
	}
}

// Compiler-proven left operands select the same short-circuit edge as literal
// booleans. The skipped RHS remains type-checked but cannot consume ownership,
// publish a call edge, or violate @noPanic.
//
// Rules:
//   - rules/foundations/operators.md — "Short-circuit evaluation" and "Path-sensitive effects"
//   - rules/corrections/applied/correction22-20260823.md — §§2 and 4
func TestFoldedLogicalShortCircuitDoesNotCommitRuntimeStateOrEffects(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `
module main

@noCopy
type Token struct { id: int, }

fn Consume(-> token: Token) bool { discard token return true }
fn Use(value: ref Token) void { discard value}
fn Dangerous() bool { panic "dead logical RHS" }

fn Ownership() void {
	let token := Token { id: 1 }
	let result := 3 < 2 && Consume(<-token)
	Use(ref token)
	discard result
}

@noPanic
fn Effects() bool {
	return 2 > 1 || Dangerous()
}
`)
	assertSemaErrors(t, errors, nil)

	graph := analyzer.CallGraph()
	effectsID := callGraphNodeIDByName(t, graph, "Effects")
	if outgoing := graph.Outgoing(effectsID); len(outgoing) != 0 {
		t.Fatalf("Effects outgoing calls = %+v, want no folded-short-circuit RHS edge", outgoing)
	}
	if summary := graph.EffectSummary(effectsID); summary.MayPanic || len(summary.DirectEffects) != 0 {
		t.Fatalf("Effects summary = %+v, want no skipped-RHS panic effect", summary)
	}
}

// The RHS of && executes only where the LHS is true. A dominating positive
// uint comparison therefore makes subtraction by one valid on that edge.
//
// Rules:
//   - rules/foundations/operators.md — "Short-circuit evaluation"
//   - rules/foundations/operators.md — "Integer arithmetic"
func TestLogicalAndPositiveUintGuardSuppressesFalseUnderflow(t *testing.T) {
	errors := analyzeSourceRaw(t, `
module main

fn HasPrevious() bool {
	let mut index: uint := 0
	while index < 4 {
		if index > 0 && index - 1 == 0 {
			return true
		}
		index += 1
	}
	return false
}
`)
	assertSemaErrors(t, errors, nil)
}

func TestLogicalIntegerRefinementRequiresASelectedSufficientGuard(t *testing.T) {
	tests := []struct {
		name  string
		guard string
	}{
		{name: "lower bound too small", guard: "index > 0 && index - 2 == 0"},
		{name: "or selects false edge", guard: "index > 0 || index - 1 == 0"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `
module main

fn Check() bool {
	let index: uint := 0
	return `+test.guard+`
}
`)
			assertSemaErrors(t, errors, nil)
			warnings := analyzer.Warnings()
			if len(warnings) != 1 || warnings[0].ID != diagnostics.OperatorIntegerOverflow || warnings[0].Severity != diagnostics.SeverityWarning {
				t.Fatalf("warnings = %+v, want one %s warning", warnings, diagnostics.OperatorIntegerOverflow)
			}
		})
	}
}

func TestLogicalAndReversedPositiveUintGuardSuppressesFalseUnderflow(t *testing.T) {
	errors := analyzeSourceRaw(t, `
module main

fn Check() bool {
	let index: uint := 0
	return 0 < index && index - 1 == 0
}
`)
	assertSemaErrors(t, errors, nil)
}

func TestLogicalSelectedFalseEdgeRefinesUintSubtraction(t *testing.T) {
	errors := analyzeSourceRaw(t, `
module main

fn CheckPrevious(index: uint) bool {
	return index < 1 || index - 1 == 0
}

fn CheckTwoPrevious(index: uint) bool {
	return index > 0 && (index == 1 || index - 2 == 0)
}
`)
	assertSemaErrors(t, errors, nil)
}
