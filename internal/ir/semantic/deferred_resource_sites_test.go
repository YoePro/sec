package semantic

import (
	"os"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// TestDeferredResourceFacts preserves the exact resource kind, binding/root,
// body identity and source from Sema without inferring completion from a may-site.
// This also exercises Task/Thread facts whose executable lowering stays separate.
// Rules: rules/control-flow/defer.md — §§9,13,24,29–30;
// rules/compiler/semantic_ir.md — §44(2).
func TestDeferredResourceFacts(t *testing.T) {
	for _, fixture := range []string{"close", "join", "ir"} {
		source, err := os.ReadFile("../../../testdata/control_flow/deferred_resources/" + fixture + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(string(source), "resources.sec"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := sema.NewAnalyzer()
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
		sites := 0
		ast.Visit(program, func(node any) bool {
			statement, ok := node.(*ast.DeferStatement)
			if !ok {
				return true
			}
			plan, ok := a.ResolvedDeferPlanOf(statement)
			if !ok {
				t.Fatal("missing defer")
			}
			facts := deferredEffectFacts(plan)
			if err := verifyDeferredEffectFacts(facts); err != nil {
				t.Fatal(err)
			}
			if len(facts.ResourceSites) != len(plan.ResourceSites) {
				t.Fatal("lost resource sites")
			}
			sites += len(facts.ResourceSites)
			if len(facts.ResourceSites) > 0 {
				duplicate := *facts
				duplicate.ResourceSites = append(append([]DeferredResourceSite(nil), facts.ResourceSites...), facts.ResourceSites[0])
				if err := verifyDeferredEffectFacts(&duplicate); err == nil {
					t.Fatal("accepted duplicate resource site")
				}
			}
			for i, site := range plan.ResourceSites {
				got := facts.ResourceSites[i]
				if got.Kind != site.Kind || got.Resource != site.Resource || got.Body != string(site.Body) || got.Binding != uint32(site.Binding) || got.Root != uint32(site.Place.RootID) || got.Source != location(site.Source) {
					t.Fatal("changed future resource", got, site)
				}
				plan.ResourceSites[i].Place.Root = "changed"
				if facts.ResourceSites[i].Name == "changed" {
					t.Fatal("facts alias source snapshot")
				}
				old := facts.ResourceSites[i]
				facts.ResourceSites[i].Body = "another-body"
				if err := verifyDeferredEffectFacts(facts); err == nil {
					t.Fatal("accepted foreign-body resource site")
				}
				facts.ResourceSites[i] = old
				facts.ResourceSites[i].Binding = 0
				if err := verifyDeferredEffectFacts(facts); err == nil {
					t.Fatal("accepted missing binding")
				}
				facts.ResourceSites[i] = old
				facts.ResourceSites[i].Kind = "arbitrary-effect"
				if err := verifyDeferredEffectFacts(facts); err == nil {
					t.Fatal("accepted unknown lifecycle operation")
				}
				facts.ResourceSites[i] = old
			}
			return true
		})
		want := map[string]int{"close": 6, "join": 4, "ir": 1}[fixture]
		if sites != want {
			t.Fatal(fixture, sites, want)
		}
		if fixture == "ir" {
			m, err := Build(program, a, BuildOptions{RequestedModule: "io", SourceFiles: []string{"resources.sec"}, MaxPackage: 17})
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(m); err != nil {
				t.Fatal(err)
			}
			found := 0
			for _, fn := range m.Functions {
				for _, block := range fn.Blocks {
					for _, op := range block.Operations {
						if op.Kind == OpCleanupDeferRegister {
							if op.Cleanup.DeferredEffects == nil || len(op.Cleanup.DeferredEffects.ResourceSites) != 1 {
								t.Fatal("producer lost exact future resource site", op)
							}
							found++
						}
					}
				}
			}
			if found != 1 {
				t.Fatal("missing emitted defer", found)
			}
		}
	}
}
