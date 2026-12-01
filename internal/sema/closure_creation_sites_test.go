package sema

import (
	"os"
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Repeated evaluation in loops, direct/mutual recursion and factory calls
// yields finite source abstractions, never one purported runtime environment.
// Rules: rules/analysis/closure_analysis.md §§22,41;
// rules/declarations/lambda-functions.md — Closure creation.
func TestClosureCreationSitesRemainFinite(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/closure_creation_sites.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "creation-sites.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	var baseline []ClosureCreationSummary
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		a := NewAnalyzerWithDepth(depth)
		for pass := 0; pass < 2; pass++ {
			if errors := a.Analyze(program); len(errors) != 0 {
				t.Fatal(depth, errors)
			}
			creations := a.ClosureCreations()
			if len(creations) != 7 {
				t.Fatal("runtime evaluations expanded source sites", len(creations))
			}
			bodies := map[CallableBodyID]bool{}
			sites := map[ClosureCreationSiteID]bool{}
			environments := map[AbstractClosureEnvironmentID]bool{}
			capturing := 0
			for _, creation := range creations {
				if creation.Body == "" || creation.CreationSite == "" || bodies[creation.Body] || sites[creation.CreationSite] {
					t.Fatal("distinct source sites conflated", creation)
				}
				bodies[creation.Body], sites[creation.CreationSite] = true, true
				if creation.HasEnvironment {
					capturing++
					if !creation.AbstractsRuntimeInstances || creation.Environment == "" || environments[creation.Environment] || len(creation.Captures) != 1 || string(creation.Environment) == string(creation.Body) || string(creation.Environment) == string(creation.CreationSite) {
						t.Fatal("abstract environment misrepresented as runtime/body/site identity", creation)
					}
					environments[creation.Environment] = true
				} else if creation.Environment != "" || creation.AbstractsRuntimeInstances || len(creation.Captures) != 0 {
					t.Fatal("plain repeated lambda gained a captured environment", creation)
				}
			}
			if capturing != 6 {
				t.Fatal("lost repeated captured sites", capturing)
			}
			if baseline == nil {
				baseline = creations
			} else if !reflect.DeepEqual(baseline, creations) {
				t.Fatal("source abstraction depends on depth or previous analyzer run")
			}
			factoryCalls := 0
			ast.Visit(program, func(node any) bool {
				call, ok := node.(*ast.CallExpression)
				if !ok || call.Function == nil || call.Function.Value != "Factory" {
					return true
				}
				factoryCalls++
				return true
			})
			if factoryCalls != 2 {
				t.Fatal("missing separate runtime factory evaluations", factoryCalls)
			}
		}
	}
	// Coordinates refresh after editing, but lexical source identities do not
	// acquire line-based or runtime-evaluation-based environment keys.
	p = parser.New(lexer.NewWithFile("\n\n"+string(data), "creation-sites.sec"))
	edited := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	if errors := a.Analyze(edited); len(errors) != 0 {
		t.Fatal(errors)
	}
	for i, creation := range a.ClosureCreations() {
		previous := baseline[i]
		if creation.Body != previous.Body || creation.CreationSite != previous.CreationSite || creation.Environment != previous.Environment || creation.Source.Line != previous.Source.Line+2 {
			t.Fatal("coordinate edit changed semantic site identity or retained stale location", creation)
		}
	}
}
