package sema

import (
	"math/big"
	"os"
	"testing"
)

// The conversion snapshot derives ordered scalar/byte predicates from the
// shared string plan, with independent arbitrary-precision bounds and proofs.
// Rules: rules/types/contracts.md — §§ 9(4)–(7),13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 10,14–15,17.
func TestResolvedNamedStringLengthContracts(t *testing.T) {
	source, err := os.ReadFile("../../testdata/semantic_ir/named_string_length_contracts.sec")
	if err != nil {
		t.Fatal(err)
	}
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	found := map[string]bool{}
	for call := range analyzer.resolvedNamedContractConversions {
		plan, ok := analyzer.ResolvedNamedContractConversionOf(call)
		if !ok || plan.Unavailable != "" {
			t.Fatalf("plan: %+v", plan)
		}
		found[plan.TargetType.Name] = true
		shared, supported := StringLengthContractPlan(plan.TargetType)
		if !supported {
			t.Fatal("lost shared plan")
		}
		requirements := shared.Requirements()
		if len(plan.Predicates) != len(requirements) || len(plan.ContractProofs) != len(requirements) {
			t.Fatalf("lost predicates/proofs: %+v", plan)
		}
		for i, predicate := range plan.Predicates {
			if predicate.DeclarationIndex != int(requirements[i].DeclarationIndex) || predicate.EffectiveIndex != i || plan.ContractProofs[i].Class != ContractRuntimeCheck {
				t.Fatalf("order/proof %d: %+v", i, plan)
			}
			if predicate.Kind == "NotEmpty" {
				continue
			}
			if predicate.Length == nil || predicate.Length.String() != requirements[i].Bound {
				t.Fatalf("bound: %+v", predicate)
			}
			predicate.Length.SetInt64(999)
			fresh, _ := analyzer.ResolvedNamedContractConversionOf(call)
			if fresh.Predicates[i].Length.String() != requirements[i].Bound {
				t.Fatal("query mutates analyzer plan")
			}
		}
		if plan.TargetType.Name == "Child" || plan.TargetType.Name == "Alias" {
			for i, want := range []int{0, 1, 0, 1} {
				if plan.Predicates[i].DeclarationIndex != want {
					t.Fatalf("inherited payload ordinal %d: %+v", i, plan.Predicates)
				}
			}
		}
		if plan.TargetType.Name == "HugeMax" {
			want := new(big.Int).Lsh(big.NewInt(1), 64)
			fresh, _ := analyzer.ResolvedNamedContractConversionOf(call)
			if fresh.Predicates[0].Length.Cmp(want) != 0 {
				t.Fatal("bound truncated")
			}
		}
	}
	for _, name := range []string{"Label", "Exact", "Present", "HugeMax", "Child", "Alias"} {
		if !found[name] {
			t.Fatalf("missing %s", name)
		}
	}
}

// Membership members reach the plan decoded and in source order with the
// other string contracts, detached from the analyzer; a literal that Sema has
// already checked is proven and one that is not a member is a source error.
// Rules: rules/types/contracts.md — §§ 5, 12(1), 13.1.
func TestResolvedNamedStringMembership(t *testing.T) {
	const types = "module main\ntype Unit string in [\"m\", \"a\\\"q\"] minLen 1\n"
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, types+"fn Read(text: string) Result[Unit, ConversionError] {\n    discard Unit(\"m\")\n    return Ok(try Unit(text))\n}\n")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	runtime, proven := 0, 0
	for call := range analyzer.resolvedNamedContractConversions {
		plan, _ := analyzer.ResolvedNamedContractConversionOf(call)
		if plan.Unavailable != "" || len(plan.Predicates) != 2 || len(plan.Predicates[0].Texts) != 2 || plan.Predicates[0].Texts[1] != "a\"q" || plan.Predicates[1].Kind != "MinLen" {
			t.Fatalf("plan: %+v", plan)
		}
		switch plan.ContractProofs[0].Class {
		case ContractRuntimeCheck:
			runtime++
		case ContractProvenTrue:
			proven++
		}
		plan.Predicates[0].Texts[0] = "changed"
		if fresh, _ := analyzer.ResolvedNamedContractConversionOf(call); fresh.Predicates[0].Texts[0] != "m" {
			t.Fatal("query mutates analyzer plan")
		}
	}
	if runtime != 1 || proven != 1 {
		t.Fatalf("runtime %d proven %d", runtime, proven)
	}
	if _, errs := analyzeSourceWithAnalyzerRaw(t, types+"fn Read() void {\n    discard Unit(\"x\")\n}\n"); len(errs) == 0 {
		t.Fatal("accepted a literal outside the membership")
	}
}
