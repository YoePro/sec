package sema

import (
	"os"
	"testing"
)

// CTE operands are frozen before publication; effective proof order and local
// failure ordinals remain distinct through inherited/repeated contract families.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9–14,28.
func TestNamedContractOrigins(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/named_contract_origins.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errs := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	seen := map[string]bool{}
	for call := range a.resolvedNamedContractConversions {
		plan, _ := a.ResolvedNamedContractConversionOf(call)
		name := plan.TargetType.Name
		var owners []string
		var ordinals []int
		switch name {
		case "Alias", "Other":
			owners = []string{"Base", "Base", "Child", "Child"}
			ordinals = []int{0, 1, 0, 1}
		case "ChildFloat":
			owners = []string{"BaseFloat", "BaseFloat", "ChildFloat"}
			ordinals = []int{0, 1, 0}
		case "ChildArray":
			owners = []string{"BaseArray", "BaseArray", "ChildArray"}
			ordinals = []int{0, 1, 0}
		default:
			continue
		}
		seen[name] = true
		if len(plan.ContractProofs) != len(owners) {
			t.Fatalf("%s: %+v", name, plan)
		}
		for i, proof := range plan.ContractProofs {
			origin := proof.Origin
			if proof.EffectiveIndex != i || origin.TypeIdentity != canonicalTypeIdentity(a.types[owners[i]]) || origin.DeclarationIndex != ordinals[i] || origin.Source.Line == 0 {
				t.Fatalf("%s proof %d: %+v", name, i, proof)
			}
		}
		for _, predicate := range plan.Predicates {
			i := predicate.EffectiveIndex
			if predicate.Origin == nil || *predicate.Origin != plan.ContractProofs[i].Origin || predicate.DeclarationIndex != ordinals[i] {
				t.Fatalf("%s predicate: %+v", name, predicate)
			}
		}
		if name == "Alias" && len(plan.Predicates) > 0 {
			if plan.Predicates[0].Min.Int64() != 1 || plan.Predicates[0].Max.Int64() != 10 || plan.Predicates[1].Divisor.Int64() != 1 || plan.Predicates[3].Min.Int64() != 3 || plan.Predicates[3].Max.Int64() != 7 {
				t.Fatalf("unresolved CTE: %+v", plan)
			}
			if plan.ContractProofs[1].Class != ContractProvenTrue {
				t.Fatal("multipleOf 1 lost proof")
			}
		}
		if len(plan.Predicates) > 0 {
			plan.Predicates[0].Origin.Source.Line = 999
			plan.ContractProofs[0].Origin.TypeIdentity = "changed"
			fresh, _ := a.ResolvedNamedContractConversionOf(call)
			if fresh.Predicates[0].Origin.Source.Line == 999 || fresh.ContractProofs[0].Origin.TypeIdentity == "changed" {
				t.Fatal("shared provenance snapshot")
			}
		}
	}
	for _, name := range []string{"Alias", "Other", "ChildFloat", "ChildArray"} {
		if !seen[name] {
			t.Fatal("missing " + name)
		}
	}
}

// Getter plans expose the same declaration-local identities and detached exact
// operands as explicit float conversions.
// Rules: rules/library/core-library.md — §9.4(4);
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§9,12.
func TestFloatGetterContractOriginsDetached(t *testing.T) {
	a, errs := analyzeSourceWithAnalyzerRaw(t, `module main
 type Base float64 range -100..50
 type Child Base range -10..5
 fn Read(v: Child) void { discard v.Abs }
 `)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	count := 0
	for expr := range a.floatCheckedGetters {
		plan, _ := a.FloatCheckedGetterPlanOf(expr)
		if len(plan.Predicates) != 2 {
			t.Fatalf("%+v", plan)
		}
		for i, p := range plan.Predicates {
			if p.EffectiveIndex != i || p.DeclarationIndex != 0 || p.Origin == nil {
				t.Fatalf("%+v", p)
			}
		}
		*plan.Predicates[0].MinBits = 0
		plan.Predicates[0].Origin.TypeIdentity = "changed"
		fresh, _ := a.FloatCheckedGetterPlanOf(expr)
		if *fresh.Predicates[0].MinBits == 0 || fresh.Predicates[0].Origin.TypeIdentity == "changed" {
			t.Fatal("shared getter predicates")
		}
		count++
	}
	if count == 0 {
		t.Fatal("missing getter plan")
	}
}
