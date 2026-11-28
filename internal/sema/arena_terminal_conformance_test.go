package sema

import (
	"fmt"
	"os"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Terminal Release consumes only a compiler-known owned Arena, ends its domain
// and cancels its cleanup exactly once; a same-named ordinary method stays ordinary.
// Rules: rules/memory/arena.md — §§43(2–8),44; rules/memory/destruction.md — §13.
func TestArenaTerminalReleaseConformance(t *testing.T) {
	for _, file := range []string{"valid.sec", "terminal_invalid.sec"} {
		source, err := os.ReadFile("../../testdata/sema/arena_terminal/" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, width := range []uint16{0, 32, 64} {
			for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
				t.Run(fmt.Sprintf("%s/%d/%s", file, width, depth), func(t *testing.T) {
					p := parser.New(lexer.NewWithFile(string(source), file))
					program := p.ParseProgram()
					if len(p.Errors()) != 0 {
						t.Fatal(p.Errors())
					}
					a := NewAnalyzerWithScalarPlanAndDepth(layout.ResolvedScalarPlan{PointerWidthBits: width}, depth)
					errs := a.Analyze(program)
					if file != "valid.sec" {
						if len(errs) != 4 {
							t.Fatalf("want four terminal/authority errors: %v", errs)
						}
						for index, e := range errs {
							expected := diagnostics.UseAfterMove
							if index == 3 {
								expected = diagnostics.BorrowOwnershipEndConflict
							}
							if e.ID != expected {
								t.Fatalf("wrong terminal/authority identity: %+v", e)
							}
							if e.PreviousLine == 0 && e.ID != diagnostics.BorrowOwnershipEndConflict {
								t.Fatalf("missing terminal provenance: %+v", e)
							}
						}
						for _, plan := range a.arenaOperationPlans {
							for _, e := range errs {
								if plan.Source.Line == e.Line && (plan.Operation == ArenaOperationRelease || plan.Operation == ArenaOperationReset) {
									t.Fatal("rejected terminal call published a successful plan", plan)
								}
							}
						}
						return
					}
					if len(errs) != 0 {
						t.Fatal(errs)
					}
					released, resets := 0, 0
					for call, plan := range a.arenaOperationPlans {
						switch plan.Operation {
						case ArenaOperationRelease:
							released++
							if !plan.EndsDomain || !plan.ConsumesOwner || plan.Fallible || plan.ResultType.Kind != VoidType || plan.EpochAfter != 0 || plan.Receiver == nil {
								t.Fatalf("incomplete terminal plan: %+v", plan)
							}
							cancellations := a.ResolvedOwnedCleanupCancellationsAt(call.Token.File, call.Token.Line, call.Token.Column)
							if len(cancellations) != 1 || cancellations[0].Reason != "released" || !samePlaceIdentity(cancellations[0].Place, *plan.Receiver) {
								t.Fatalf("Release cleanup cancellations: %+v", cancellations)
							}
						case ArenaOperationReset:
							resets++
							if plan.EndsDomain || plan.ConsumesOwner {
								t.Fatal("Reset became terminal")
							}
						}
					}
					if released != 2 || resets != 3 {
						t.Fatal("ordinary Release acquired Arena semantics", released, resets)
					}
				})
			}
		}
	}
}
