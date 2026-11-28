package sema

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Multiple children choose one deterministic source witness. Joined parent
// alternatives retain both obligations through child moves; rejected invalidation
// neither advances the epoch nor prevents legal cleanup and a subsequent Reset.
// Rules: rules/memory/arena.md — §§36,44,51(2–7),119–120;
// rules/memory/lifetime_analysis.md — §11.2; rules/tooling/diagnostics.md — §§9,28.
func TestNestedArenaSourceConformance(t *testing.T) {
	path := "../../testdata/sema/arena_nested_sources/dependencies_invalid.sec"
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var baseline []Error
	for _, width := range []uint16{0, 32, 64} {
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(fmt.Sprintf("%d/%s", width, depth), func(t *testing.T) {
				p := parser.New(lexer.NewWithFile(string(source), path))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				a := NewAnalyzerWithScalarPlanAndDepth(layout.ResolvedScalarPlan{PointerWidthBits: width}, depth)
				for run := 0; run < 3; run++ {
					errs := a.Analyze(program)
					if len(errs) != 3 {
						t.Fatalf("expected one diagnostic per rejected operation, no cleanup cascade: %v", errs)
					}
					for i, e := range errs {
						want := diagnostics.ArenaResetLiveDependency
						if i == 2 {
							want = diagnostics.ArenaReleaseLiveDependency
						}
						if e.ID != want || e.ProofState != diagnostics.ProofInvalid || e.Severity != diagnostics.SeverityError || e.PreviousFile != path || e.File != path || e.Help == "" || len(e.RelatedLocations()) != 2 {
							t.Fatalf("missing source diagnostic facts: %+v", e)
						}
						owner, child := "parent", "first"
						if i > 0 {
							owner, child = "left", "moved"
						}
						if i == 2 {
							owner = "right"
						}
						if !strings.Contains(e.Message, owner) || !strings.Contains(e.Message, child) {
							t.Fatalf("lost source owner/child: %v", e)
						}
						if strings.Contains(e.Message+e.Help, "$arena") || strings.Contains(e.Message+e.Help, "$borrow") {
							t.Fatal("internal identity in source diagnostic", e)
						}
						width := 5
						if i == 2 {
							width = 7
						}
						if e.EndColumn-e.Column != width {
							t.Fatal("diagnostic does not cover lifecycle member", e)
						}
					}
					if baseline == nil {
						baseline = errs
					} else if !reflect.DeepEqual(errs, baseline) {
						t.Fatal("depth/target/reanalysis changed diagnostic evidence", errs)
					}
					for _, plan := range a.arenaOperationPlans {
						for _, e := range errs {
							if plan.Source.Line == e.Line && (plan.Operation == ArenaOperationReset || plan.Operation == ArenaOperationRelease) {
								t.Fatal("rejected operation acquired successful lifecycle facts", plan)
							}
						}
					}
				}
			})
		}
	}
}
