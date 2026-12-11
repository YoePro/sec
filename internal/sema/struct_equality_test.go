package sema

import (
	"testing"

	"sec/internal/ast"
)

// struct.md § 13 / operators.md § 51(5): Sema publishes the derived struct
// equality plan (stored fields in declaration order, each with its own
// resolved equality, nested structs as nested plans) and resolves
// comparisons of constrained named integers and floats over their carrier,
// since a bool comparison result cannot violate a contract.
// Rules: rules/declarations/struct.md — § 13; rules/foundations/operators.md — §§ 51, "Contracts".
func TestStructEqualityPlan(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `module main

type Level int range 1..10
type Ratio float64 range 0..1

type Inner struct {
    level: Level,
    ratio: Ratio,
}

type Outer struct {
    id: int,
    inner: Inner,
    name: string,
}

fn Same(a: Outer, b: Outer) bool {
    return a == b
}

fn Ordered(a: Level, b: Level, c: Ratio, d: Ratio) bool {
    return a < b && c != d
}
`)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	var plan ResolvedStructEquality
	found := false
	comparisons := map[ResolvedOperatorKind]int{}
	for expr, resolved := range analyzer.resolvedOperators {
		comparisons[resolved.Kind]++
		if infix, ok := expr.(*ast.InfixExpression); ok && resolved.Kind == ResolvedStructCompareEQ {
			plan, found = analyzer.ResolvedStructEqualityOf(infix)
		}
	}
	if !found || plan.Type.Name != "Outer" || len(plan.Fields) != 3 {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Fields[0].Leaf == nil || plan.Fields[0].Leaf.Kind != ResolvedIntegerCompareEQ {
		t.Fatalf("id field = %+v", plan.Fields[0])
	}
	nested := plan.Fields[1].Nested
	if nested == nil || len(nested.Fields) != 2 || nested.Fields[0].Leaf == nil || nested.Fields[0].Leaf.Kind != ResolvedIntegerCompareEQ ||
		nested.Fields[1].Leaf == nil || nested.Fields[1].Leaf.Kind != ResolvedFloatCompareEQ {
		t.Fatalf("inner field = %+v", plan.Fields[1])
	}
	// P23 § 12: a builtin string field compares by content.
	if plan.Fields[2].Leaf == nil || plan.Fields[2].Leaf.Kind != ResolvedStringCompareEQ || plan.Unavailable != "" {
		t.Fatalf("string field = %+v, unavailable %q", plan.Fields[2], plan.Unavailable)
	}
	if comparisons[ResolvedIntegerCompareLT] != 1 || comparisons[ResolvedFloatCompareNE] != 1 {
		t.Fatalf("constrained comparisons = %v", comparisons)
	}
}
