package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD-137 semantic CTE: a set literal executes as a typed transient evaluator
// set with ordinary uniqueness (duplicates form one member), source-order
// evaluation, bounded distinct-member capacity and the empty set; protected
// construction yields Ok or Err(CollectionError.CapacityExceeded), ordinary
// construction that exceeds its capacity is a reached evaluation failure, and
// a set is never statically materialized (MD137 T52, T57, T58 evaluator part).
//
// Rules:
//   - rules/compiler/compile_time_evaluation.md — §8(8), §§24–25, 34
//   - rules/collections/collections.md — §15.1A(2)–(5)
func TestSemanticCTESetLiterals(t *testing.T) {
	source := `module main

fn F() Result[void, CollectionError] {
    let a := { 3, 1, 3, 2 }
    let b := try set[int, 2] { 1, 1, 2 }
    let c := try set[int, 2] { 1, 2, 3 }
    let d := set[int, 1] { 1, 2 }
    let e: set[int] := {}
    discard a
    discard b
    discard c
    discard d
    discard e
    return Ok()
}

fn main() int {
    return 0
}
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	analyzer := NewAnalyzer()
	if errors := analyzer.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	var roots []ast.Expression
	ast.Visit(program, func(node any) bool {
		if let, ok := node.(*ast.LetStatement); ok && let.Value != nil {
			roots = append(roots, let.Value)
		}
		return true
	})
	if len(roots) != 5 {
		t.Fatalf("roots = %d", len(roots))
	}
	members := func(value DefaultConstant) string {
		if value.Aggregate == nil {
			return "<nil>"
		}
		parts := []string{}
		for _, member := range value.Aggregate.Elements {
			parts = append(parts, member.Integer.String())
		}
		return strings.Join(parts, ",")
	}

	executor := newCTEExecutor(analyzer, program)
	value, ok := executor.eval(roots[0])
	if !ok || members(value) != "3,1,2" || typeDisplayName(value.Aggregate.Type) != "set[int]" {
		t.Fatalf("set literal = %v %+v (failure %+v)", ok, value, executor.failure)
	}

	executor = newCTEExecutor(analyzer, program)
	value, ok = executor.tryOperand(roots[1].(*ast.TryExpression).Expression)
	if !ok || value.Aggregate == nil || value.Aggregate.Variant != "Ok" || members(*value.Aggregate.Payload) != "1,2" {
		t.Fatalf("protected bounded set = %v %+v (failure %+v)", ok, value, executor.failure)
	}

	executor = newCTEExecutor(analyzer, program)
	value, ok = executor.tryOperand(roots[2].(*ast.TryExpression).Expression)
	if !ok || value.Aggregate == nil || value.Aggregate.Variant != "Err" || value.Aggregate.Payload.Nominal.Member != "CapacityExceeded" {
		t.Fatalf("protected capacity failure = %v %+v (failure %+v)", ok, value, executor.failure)
	}

	executor = newCTEExecutor(analyzer, program)
	if _, ok := executor.eval(roots[3]); ok || executor.failure == nil || executor.failure.Kind != cteEvaluationFailed || !strings.Contains(executor.failure.Reason, "CollectionConstructionFailure") {
		t.Fatalf("ordinary capacity failure = %v %+v", ok, executor.failure)
	}

	executor = newCTEExecutor(analyzer, program)
	value, ok = executor.eval(roots[4])
	if !ok || value.Aggregate == nil || len(value.Aggregate.Elements) != 0 {
		t.Fatalf("empty set = %v %+v (failure %+v)", ok, value, executor.failure)
	}

	graph := &cteMaterializationGraph{}
	if _, failure := graph.value(value, value.Aggregate.Type, "S", 0); failure == nil || failure.Kind != cteResultNotMaterializable || !strings.Contains(failure.Reason, "transient evaluator data") {
		t.Fatalf("set materialization = %+v", failure)
	}
}
