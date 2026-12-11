package sema

import (
	"os"
	"reflect"
	"testing"
)

// TestDeferredEffectSummaries publishes completed transitive/unknown may facts
// per deferred invocation, not immediate continuation or nested lambda effects.
// Rules: rules/control-flow/defer.md — §§9,24,29–30;
// rules/analysis/effect_analysis.md — "Transitive effects", "Effect causes".
func TestDeferredEffectSummaries(t *testing.T) {
	data, err := os.ReadFile("../../testdata/control_flow/deferred_effects/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errors := analyzeSourceWithAnalyzerRaw(t, string(data))
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	total, transitive, unknown := 0, 0, 0
	for stmt := range a.resolvedDeferPlans {
		plan, _ := a.ResolvedDeferPlanOf(stmt)
		total++
		want := a.callGraph.DomainSummary(plan.Body)
		if !reflect.DeepEqual(plan.Effects, want) {
			t.Fatal("stale summary", plan.Effects, want)
		}
		for _, cause := range plan.Effects.Causes {
			if cause.Unknown {
				unknown++
			}
			if len(cause.Path) == 2 {
				transitive++
			}
		}
		name := a.callGraph.nodes[plan.Invocation].Name
		if name == "Nested" || name == "Empty" {
			if len(plan.Effects.Effects) != 0 || len(plan.Effects.UnknownEffects) != 0 {
				t.Fatal("another invocation leaked effects", name, plan.Effects)
			}
		}
		// Every nested slice returned to consumers belongs to the query snapshot.
		for i := range plan.Effects.Effects {
			plan.Effects.Effects[i] = "changed"
		}
		for i := range plan.Effects.UnknownEffects {
			plan.Effects.UnknownEffects[i] = "changed"
		}
		for i := range plan.Effects.Causes {
			plan.Effects.Causes[i].Fact = "changed"
			if len(plan.Effects.Causes[i].Path) > 0 {
				plan.Effects.Causes[i].Path[0].Caller = "changed"
			}
		}
		again, _ := a.ResolvedDeferPlanOf(stmt)
		if !reflect.DeepEqual(again.Effects, want) {
			t.Fatal("query mutated stored summary")
		}
	}
	if total != 4 || transitive == 0 || unknown == 0 {
		t.Fatal(total, transitive, unknown)
	}
	for invocation := range a.cleanupFlow.roots {
		cleanup, _ := a.resolvedCleanupPlanOfInvocation(invocation)
		for _, site := range cleanup.Registrations {
			if site.Defer != nil && !reflect.DeepEqual(site.Defer.Effects, a.callGraph.DomainSummary(site.Defer.Body)) {
				t.Fatal("cleanup query lost completed effects")
			}
		}
	}
}
