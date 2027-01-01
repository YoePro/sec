package sema

import "testing"

// TestAggregateMembership covers membership lists of structs, fixed arrays and
// unions with payloads: known values are decided at compile time for every way
// to build one, other values are checked with ContractError or, in a checked
// conversion, ConversionError, and a part of an init is not a value yet.
// Rules: rules/types/contracts.md — §§ 5(3)-(5), 7, 12, 13.1, 17.4.
func TestAggregateMembership(t *testing.T) {
	checkSourceMatrix(t, "sema/aggregate_membership")
}

// TestConstrainedConstructionPlans reads the plan of each construction: only a
// value with an unknown part has a run-time predicate.
// Rules: rules/types/contracts.md — §§ 5(4), 12(1).
func TestConstrainedConstructionPlans(t *testing.T) {
	a, failures := analyzeSourceWithAnalyzer(t, `module main
type Point struct {
    X: int,
}
type Corner Point in [Point { X: 3 }, Point { X: 4 }]
type Ids int[2] notEmpty unique in [[1, 2], [3, 4]]
fn Use(x: int) int {
    let a := Corner { X: 4 }
    let b := Corner { X: x }
    let c: Ids := [1, 2]
    let d: Ids := [x, 2]
    return a.X + b.X + c[0] + d[0]
}
`)
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	got := map[string]int{}
	for expr := range a.constrainedConstructions {
		plan, _ := a.ResolvedConstrainedConstructionOf(expr)
		if plan.Unavailable != "" || len(plan.ContractProofs) != len(plan.TargetType.Contracts) {
			t.Errorf("%s: %+v", expr.String(), plan)
		}
		for _, predicate := range plan.Predicates {
			got[plan.TargetType.Name+" "+predicate.Kind] += 1 + len(predicate.Members)
		}
	}
	if len(a.constrainedConstructions) != 4 || len(got) != 3 || got["Corner In"] != 3 || got["Ids In"] != 3 || got["Ids Unique"] != 1 {
		t.Errorf("%d constructions with predicates %v", len(a.constrainedConstructions), got)
	}
}
