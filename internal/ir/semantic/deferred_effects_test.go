package semantic

import (
	"os"
	"reflect"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"strings"
	"testing"
)

// TestDeferredEffectFacts carries future may/unknown effects through explicit
// defer regions under each registration's canonical identity and ordinal.
// Rules: rules/compiler/semantic_ir.md — §44; rules/control-flow/defer.md — §§24,30.
func TestDeferredEffectFacts(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/control_flow/deferred_effects/ir.sec")
	if err != nil {
		t.Fatal(err)
	}
	m, err := analyzedModule(t, string(source), 17)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(m); err != nil {
		t.Fatal(err)
	}
	total, transitive := 0, 0
	for _, fn := range m.Functions {
		for _, block := range fn.Blocks {
			lastOrdinal := uint32(0)
			for _, op := range block.Operations {
				if op.Kind != OpCleanupDeferRegister {
					continue
				}
				total++
				facts := op.Cleanup.DeferredEffects
				if facts == nil || op.Cleanup.Action == 0 || op.Cleanup.Ordinal <= lastOrdinal {
					t.Fatal("lost registration/effects", op)
				}
				lastOrdinal = op.Cleanup.Ordinal
				for _, cause := range facts.Causes {
					if len(cause.Path) == 2 {
						transitive++
					}
				}
				body := facts.Body
				facts.Body = facts.Invocation
				if err := Verify(m); err == nil || !strings.Contains(err.Error(), "distinct invocation") {
					t.Fatal("accepted invalid future-effect identity", err)
				}
				facts.Body = body
			}
		}
	}
	if total != 3 || transitive == 0 {
		t.Fatal(total, transitive)
	}
	if !strings.Contains(Format(m), "future-effects=") {
		t.Fatal("effects absent from IR dump")
	}
}

// TestDeferredUnknownEffectFacts retains unknown effects at the Sema/IR facts
// boundary even when callable-value execution itself is outside this IR slice.
// Unknown is neither a proven effect nor proof of effect freedom.
// Rules: rules/compiler/semantic_ir.md — §44(2);
// rules/analysis/effect_analysis.md — "Conservative unknown facts".
func TestDeferredUnknownEffectFacts(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/control_flow/deferred_effects/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := sema.NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	unknown := 0
	ast.Visit(program, func(node any) bool {
		statement, ok := node.(*ast.DeferStatement)
		if !ok {
			return true
		}
		plan, ok := a.ResolvedDeferPlanOf(statement)
		if !ok {
			t.Fatal("missing defer plan")
		}
		facts := deferredEffectFacts(plan)
		if err := verifyDeferredEffectFacts(facts); err != nil {
			t.Fatal(err)
		}
		unknown += len(facts.Unknown)
		for i := range plan.Effects.UnknownEffects {
			plan.Effects.UnknownEffects[i] = "changed"
		}
		for i := range plan.Effects.Causes {
			plan.Effects.Causes[i].Fact = "changed"
		}
		again, _ := a.ResolvedDeferPlanOf(statement)
		if !reflect.DeepEqual(facts, deferredEffectFacts(again)) {
			t.Fatal("IR facts alias Sema snapshot")
		}
		if len(facts.Unknown) > 0 {
			facts.Unknown = append(facts.Unknown, facts.Unknown[0])
			if err := verifyDeferredEffectFacts(facts); err == nil {
				t.Fatal("accepted duplicate unknown domain")
			}
		}
		return true
	})
	if unknown == 0 {
		t.Fatal("lost unknown callable effects")
	}
}
