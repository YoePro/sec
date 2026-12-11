package sema

import (
	"os"
	"reflect"
	"testing"
)

// TestDeferredOwnershipEnds publishes only canonical ends of the deferred body,
// preserving branch/subobject facts and excluding immediate or nested callables.
// Rules: rules/control-flow/defer.md — §§9–11,24,29–30;
// rules/memory/destruction.md — §6.1(3), §§9–12.
func TestDeferredOwnershipEnds(t *testing.T) {
	data, err := os.ReadFile("../../testdata/control_flow/deferred_ownership/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(data))
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	total := 0
	for stmt := range a.resolvedDeferPlans {
		plan, _ := a.ResolvedDeferPlanOf(stmt)
		name := a.callGraph.nodes[plan.Invocation].Name
		want := map[string]int{"Run": 2, "ImmediateOnly": 0, "Nested": 0, "BodyLocal": 1, "Fields": 1}[name]
		if len(plan.OwnershipEnds) != want {
			t.Fatal(name, plan.OwnershipEnds, want)
		}
		total++
		for i, end := range plan.OwnershipEnds {
			if end.Invocation != plan.Body || end.Binding == 0 || end.Place.RootID == 0 || end.Source.Line == 0 {
				t.Fatal(end)
			}
			if i > 0 && !tokenBefore(plan.OwnershipEnds[i-1].Source, end.Source) {
				t.Fatal("unstable end order", plan.OwnershipEnds)
			}
			if name == "Fields" && (len(end.Place.Projections) != 1 || end.Place.Projections[0].Name != "left") {
				t.Fatal("field became whole-owner cancellation", end)
			}
		}
		before := cloneResolvedDeferPlan(plan)
		if want > 0 {
			plan.OwnershipEnds[0].Place.Root = "changed"
			plan.OwnershipEnds[0].Place.Type.Name = "changed"
			if name == "Fields" {
				plan.OwnershipEnds[0].Place.Projections[0].Name = "right"
			}
			again, _ := a.ResolvedDeferPlanOf(stmt)
			if !reflect.DeepEqual(before, again) {
				t.Fatal("query aliases stored future ends")
			}
		}
	}
	if total != 5 {
		t.Fatal(total)
	}
}
