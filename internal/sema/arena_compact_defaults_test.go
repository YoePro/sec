package sema

import (
	"os"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"testing"
)

// TestCompactArenaDefaults exercises canonical defaults, detached read-only
// plans and reanalysis of an already synthesized AST across allocation policies.
// A nested 65x65 default crosses the total constructor threshold even though
// neither dimension exceeds the old per-dimension syntax-preview limit.
// Rules: rules/memory/arena.md §131(3)-(4),(8)-(15); P19 §§76,166.
func TestCompactArenaDefaults(t *testing.T) {
	data, err := os.ReadFile("../../testdata/lowering/package19_defaults/large.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"hosted", "noalloc", "freestanding"} {
		t.Run(profile, func(t *testing.T) {
			p := parser.New(lexer.NewWithFile(string(data), "compact.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			for run := 0; run < 2; run++ {
				a := NewAnalyzer()
				a.AssumeAllocationPolicy(profile)
				if errs := a.Analyze(program); len(errs) != 0 {
					t.Fatal(errs)
				}
				count := 0
				domains := map[InvalidationDomainID]bool{}
				var savedExpr ast.Expression
				var saved CompactArenaDefaultPlan
				for expr := range a.compactArenaDefaults {
					plan, ok := a.CompactArenaDefaultPlanOf(expr)
					if !ok {
						continue
					}
					count++
					for _, creation := range plan.Arenas {
						if domains[creation.InvalidationDomain] {
							t.Fatal("independent default sites share a domain")
						}
						domains[creation.InvalidationDomain] = true
						if creation.BackingKind != "none" || creation.Capacity.BackingBytes.Sign() != 0 || creation.StateAfter != 1 {
							t.Fatalf("bad creation: %+v", creation)
						}
						if profile != "hosted" && creation.ProviderPlan != "absent" {
							t.Fatal("provider invented")
						}
						creation.Capacity.BackingBytes.SetInt64(999)
					}
					savedExpr, saved = expr, plan
				}
				if count < 5 {
					t.Fatalf("only %d compact defaults", count)
				}
				for key := range saved.Arenas {
					delete(saved.Arenas, key)
				}
				again, ok := a.CompactArenaDefaultPlanOf(savedExpr)
				if !ok || len(again.Arenas) == 0 {
					t.Fatal("query shared plan map")
				}
				for _, creation := range again.Arenas {
					if creation.Capacity.BackingBytes.Sign() != 0 {
						t.Fatal("query shared capacity integer")
					}
				}
			}
		})
	}
}
