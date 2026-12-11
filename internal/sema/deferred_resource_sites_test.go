package sema

import (
	"os"
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestDeferredResourceSites preserves precise future direct operations without
// executing cleanup now or merging roots by name. Conditional sites remain
// separate; immediate calls and nested callable bodies belong elsewhere.
// Rules: rules/control-flow/defer.md — §§9,13,24,29–30;
// rules/concurrency/tasks.md — §17; rules/concurrency/threads.md — §34.
func TestDeferredResourceSites(t *testing.T) {
	for _, fixture := range []string{"close", "join"} {
		t.Run(fixture, func(t *testing.T) {
			source, err := os.ReadFile("../../testdata/control_flow/deferred_resources/" + fixture + ".sec")
			if err != nil {
				t.Fatal(err)
			}
			a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
			if len(errors) != 0 {
				t.Fatal(errors)
			}
			roots := map[string]PlaceRootID{}
			saved := map[DeferID]ResolvedDeferPlan{}
			for stmt := range a.resolvedDeferPlans {
				plan, _ := a.ResolvedDeferPlanOf(stmt)
				name := a.callGraph.nodes[plan.Invocation].Name
				want := map[string]int{"Loop": 2, "First": 2, "Second": 1, "BodyLocal": 1, "ImmediateOnly": 0, "Nested": 0, "TaskOwner": 1, "ThreadOwner": 1, "Branches": 2}[name]
				if len(plan.ResourceSites) != want {
					t.Fatal(name, plan.ResourceSites, want)
				}
				for i, site := range plan.ResourceSites {
					if site.Body != plan.Body || site.Binding == 0 || site.Place.RootID == 0 || site.Source.Line == 0 {
						t.Fatal(site)
					}
					if fixture == "close" && (site.Kind != "close" || site.Resource != "file") {
						t.Fatal(site)
					}
					if fixture == "join" && site.Kind != "join" {
						t.Fatal(site)
					}
					if name == "ThreadOwner" && site.Resource != "thread" {
						t.Fatal(site)
					}
					if name == "TaskOwner" && site.Resource != "task" {
						t.Fatal(site)
					}
					if i > 0 && !tokenBefore(plan.ResourceSites[i-1].Source, site.Source) {
						t.Fatal("unstable or duplicate sites", plan.ResourceSites)
					}
					if old := roots[name]; old != 0 && old != site.Place.RootID {
						t.Fatal("branch sites lost binding identity")
					}
					roots[name] = site.Place.RootID
				}
				saved[plan.Identity.Defer] = cloneResolvedDeferPlan(plan)
				if want > 0 {
					plan.ResourceSites[0].Place.Root = "changed"
					plan.ResourceSites[0].Place.Type.Name = "changed"
					again, _ := a.ResolvedDeferPlanOf(stmt)
					if !reflect.DeepEqual(again, saved[plan.Identity.Defer]) {
						t.Fatal("query aliases stored future resources")
					}
				}
			}
			if fixture == "close" && roots["First"] == roots["Second"] {
				t.Fatal("same-named roots merged across invocations")
			}
			p := len(saved)
			if fixture == "close" && p != 6 || fixture == "join" && p != 3 {
				t.Fatal("missing plans", p)
			}
		})
	}
}

// TestDeferredResourceSitesRejectAndRefresh prevents a rejected body or a stale
// analysis snapshot from exporting apparently valid cleanup obligations.
// Rules: rules/control-flow/defer.md — §§29–31;
// rules/concurrency/tasks.md — §17(4); rules/tooling/lsp.md — "Snapshots".
func TestDeferredResourceSitesRejectAndRefresh(t *testing.T) {
	parse := func(fixture string) *ast.Program {
		data, err := os.ReadFile("../../testdata/control_flow/deferred_resources/" + fixture + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.New(string(data)))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		return program
	}
	valid, invalid := parse("join"), parse("body_invalid")
	a := NewAnalyzer()
	if errors := a.Analyze(valid); len(errors) != 0 {
		t.Fatal(errors)
	}
	saved := map[*ast.DeferStatement]ResolvedDeferPlan{}
	for stmt := range a.resolvedDeferPlans {
		plan, _ := a.ResolvedDeferPlanOf(stmt)
		saved[stmt] = plan
	}
	if errors := a.Analyze(invalid); len(errors) == 0 {
		t.Fatal("invalid double join accepted")
	}
	if len(a.resolvedDeferPlans) != 0 {
		t.Fatal("rejected deferred body published facts")
	}
	for stmt := range saved {
		if _, ok := a.ResolvedDeferPlanOf(stmt); ok {
			t.Fatal("stale valid plan after replacement")
		}
	}
	if errors := a.Analyze(valid); len(errors) != 0 {
		t.Fatal(errors)
	}
	for stmt, before := range saved {
		after, ok := a.ResolvedDeferPlanOf(stmt)
		if !ok || !reflect.DeepEqual(before, after) {
			t.Fatal("reanalysis changed future resource identities", before, after)
		}
	}
}
