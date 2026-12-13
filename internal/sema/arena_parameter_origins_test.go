package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestArenaParameterHolderPlans preserves parameter-domain backing across
// holder moves and shared copies without granting that policy to local owners.
// Mutation legality, source unavailability and exclusive-reference copying stay
// governed by the ordinary ownership checker.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§10,106,113–115;
// rules/memory/copy_move.md — §§2,4.4; rules/memory/arena.md — §132.
func TestArenaParameterHolderPlans(t *testing.T) {
	for _, arch := range []string{"armv7", "amd64"} {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, _ := definition.ScalarPlan()
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(arch+"/"+string(depth), func(t *testing.T) {
				for _, test := range []struct{ path, want string }{
					{"../semantic_ir/arena_parameter_holders.sec", ""},
					{"arena_parameter_local_owner.sec", ""},
					{"arena_parameter_moved_invalid.sec", "moved"},
					{"arena_parameter_copy_invalid.sec", "cannot copy move-only"},
				} {
					data, err := os.ReadFile("../../testdata/sema/" + test.path)
					if err != nil {
						t.Fatal(err)
					}
					parsed := parser.New(lexer.NewWithFile(string(data), test.path)).Parse()
					if parsed.HasErrors {
						t.Fatal(parsed.Diagnostics)
					}
					a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
					errors := a.Analyze(parsed.Program)
					if test.want != "" {
						var messages []string
						for _, err := range errors {
							messages = append(messages, err.Message)
						}
						if !strings.Contains(strings.Join(messages, "\n"), test.want) {
							t.Fatal(test.path, messages)
						}
						continue
					}
					if len(errors) != 0 {
						t.Fatal(errors)
					}
					if test.path == "arena_parameter_local_owner.sec" {
						for _, p := range a.arenaOperationPlans {
							if p.BackingKind == ArenaBackingCallerSupplied {
								t.Fatal("local owner became a caller-supplied domain", p)
							}
						}
						continue
					}
					counts := map[ArenaOperationKind]int{}
					for call, p := range a.arenaOperationPlans {
						if p.BackingKind != ArenaBackingCallerSupplied || p.GrowthKind != ArenaBackingCallerSupplied || p.BackingRelation != BackingRelationBorrowed || len(p.Unresolved) != 0 || p.ConsumesOwner {
							t.Fatal(p)
						}
						counts[p.Operation]++
						receiver := call.Callee.(*ast.MemberExpression).Object.(*ast.Identifier)
						binding, ok := a.ResolvedBindingOf(receiver)
						if !ok || binding.Kind != BindingLocal || binding.Type.ArenaDomainID != p.Domain {
							t.Fatal("holder move lost domain", binding, p)
						}
						if p.Operation == ArenaOperationNew || p.Operation == ArenaOperationAlloc {
							if !a.IsLowerableArenaAllocation(AllocationContextFact{Kind: ArenaEffectAllocate, Source: p.Source}) {
								t.Fatal("readiness still rejects", p)
							}
						}
					}
					if counts[ArenaOperationNew] != 1 || counts[ArenaOperationAlloc] != 1 || counts[ArenaOperationReset] != 4 {
						t.Fatal(counts)
					}
					if len(a.arenaHeadroomPlans) != 4 {
						t.Fatal("missing headroom plans", len(a.arenaHeadroomPlans))
					}
					for _, p := range a.arenaHeadroomPlans {
						if !p.CallerSupplied {
							t.Fatal("headroom lost parameter origin", p)
						}
					}
				}
			})
		}
	}
}
