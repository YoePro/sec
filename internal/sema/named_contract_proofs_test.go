package sema

import (
	"math/big"
	"os"
	"reflect"
	"testing"

	"sec/internal/diagnostics"
)

// Contracts retain source-order proof classes, including omitted static extent
// checks, and read-only queries return detached records without re-evaluating CTE.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9–12, 17.
func TestNamedContractProofPublication(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/named_contract_proofs_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errs := analyzeSourceWithAnalyzerRaw(t, string(source))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	seen := map[string]bool{}
	for call := range a.resolvedNamedContractConversions {
		plan, ok := a.ResolvedNamedContractConversionOf(call)
		if !ok {
			t.Fatal("missing recorded plan")
		}
		var want []ContractProofClass
		key := callExpressionName(call)
		switch key {
		case "Child":
			if len(call.Arguments) > 0 && call.Arguments[0].String() == "3" {
				key = "constant"
				want = []ContractProofClass{ContractProvenTrue, ContractProvenTrue, ContractProvenTrue, ContractProvenTrue}
			} else {
				want = []ContractProofClass{ContractRuntimeCheck, ContractProvenTrue, ContractRuntimeCheck, ContractRuntimeCheck}
			}
		case "Pick":
			want = []ContractProofClass{ContractProvenTrue}
		case "Some3":
			want = []ContractProofClass{ContractProvenTrue, ContractProvenTrue}
		case "Distinct":
			want = []ContractProofClass{ContractProvenTrue, ContractRuntimeCheck}
		case "Single":
			want = []ContractProofClass{ContractProvenTrue}
		case "Text":
			// P22-26 now publishes the shared string length predicate.
			want = []ContractProofClass{ContractRuntimeCheck}
		default:
			continue
		}
		seen[key] = true
		var got []ContractProofClass
		for index, proof := range plan.ContractProofs {
			got = append(got, proof.Class)
			if proof.EffectiveIndex != index || proof.Source != contractSource(plan.TargetType.Contracts[index]) || proof.Kind == "" {
				t.Fatalf("lost order/provenance: %+v", proof)
			}
			if proof.Class == ContractUnavailableDependency && proof.Unavailable == "" {
				t.Fatalf("missing dependency: %+v", proof)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v, want %v", key, got, want)
		}
		originalProofs := append([]ResolvedContractProof(nil), plan.ContractProofs...)
		arguments := call.Arguments
		call.Arguments = nil
		cached, _ := a.ResolvedNamedContractConversionOf(call)
		call.Arguments = arguments
		if !reflect.DeepEqual(cached.ContractProofs, originalProofs) {
			t.Fatal("query reread source instead of cached proof facts")
		}
		before := len(a.errors)
		plan.ContractProofs[0].Kind = "changed"
		plan.ContractProofs[0].Source.Line = 999
		fresh, _ := a.ResolvedNamedContractConversionOf(call)
		if fresh.ContractProofs[0].Kind == "changed" || fresh.ContractProofs[0].Source.Line == 999 || len(a.errors) != before {
			t.Fatal("proof query shares or changes state")
		}
		if key == "Child" && len(plan.Predicates) != 4 {
			t.Fatal("classification erased or reordered runtime predicates")
		}
	}
	for _, key := range []string{"Child", "constant", "Pick", "Some3", "Distinct", "Single", "Text"} {
		if !seen[key] {
			t.Fatalf("missing %s", key)
		}
	}
}

// Proven invalid constants remain source errors, with the established contract
// diagnostic identity; they are not deferred to an unconditional runtime Err.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 17;
// rules/types/contracts.md — §§ 12(1), 13.1.
func TestNamedContractProofInvalidConstants(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/named_contract_proofs_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	_, errs := analyzeSourceWithAnalyzerRaw(t, string(source))
	count := 0
	for _, err := range errs {
		if err.ID == diagnostics.ValueViolatesContract {
			count++
			if err.Help == "" {
				t.Fatal("missing help")
			}
		} else {
			t.Fatalf("unexpected diagnostic %+v", err)
		}
	}
	if count != 2 {
		t.Fatalf("want one violation per invalid source: %+v", errs)
	}
}

// Unresolved operand data is a dependency, never evidence of success; the same
// canonical satisfaction relation distinguishes true/false integer values.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9, 14, 17.
func TestNamedContractProofClasses(t *testing.T) {
	carrier := Type{Name: "int", Kind: IntType}
	for _, tt := range []struct {
		contract Contract
		value    int64
		want     ContractProofClass
	}{
		{RangeContract{Min: big.NewInt(2), Max: big.NewInt(8)}, 4, ContractProvenTrue},
		{RangeContract{Min: big.NewInt(2), Max: big.NewInt(8), Exclusive: true}, 8, ContractProvenFalse},
		{MembershipContract{Values: []DefaultConstant{{Kind: IntType, Integer: big.NewInt(4)}}}, 3, ContractProvenFalse},
		{MultipleOfContract{Value: big.NewInt(-3)}, -6, ContractProvenTrue},
		{MarkerContract{Name: "odd"}, -2, ContractProvenFalse},
		{RangeContract{MinLexeme: "unknown"}, 2, ContractUnavailableDependency},
		{MultipleOfContract{}, 2, ContractUnavailableDependency},
		{RegexContract{}, 2, ContractUnavailableDependency},
	} {
		plan := ResolvedNamedContractConversion{CarrierType: carrier, TargetType: Type{Contracts: []Contract{tt.contract}}}
		proof := namedContractProofs(plan, big.NewInt(tt.value))[0]
		if proof.Class != tt.want {
			t.Fatalf("%+v: %+v", tt, proof)
		}
		if proof.Class == ContractUnavailableDependency && proof.Unavailable == "" {
			t.Fatal("missing explanation")
		}
	}
}
