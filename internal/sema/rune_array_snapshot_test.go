package sema

import (
	"encoding/json"
	"os"
	"testing"
)

// TestRuneArrayMaterializationSnapshot keeps every consumer detached from the
// retained view, result and allocation facts used for later lowering.
// Rules: rules/compiler/semantic_ir.md — immutable resolved semantic facts;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§72–73.
func TestRuneArrayMaterializationSnapshot(t *testing.T) {
	data, err := os.ReadFile("../../testdata/semantic_ir/package18_core_materialization.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []struct {
		name  string
		apply func(*ResolvedRuneArrayMaterializationPlan)
	}{
		{"view storage", func(p *ResolvedRuneArrayMaterializationPlan) { p.View.StorageIdentities[0] = 0 }},
		{"view origin", func(p *ResolvedRuneArrayMaterializationPlan) { p.View.OriginPlaces[0].Root = "changed" }},
		{"result payload", func(p *ResolvedRuneArrayMaterializationPlan) { p.ResultType.TypeArgs[0].Element.Name = "changed" }},
		{"allocation element", func(p *ResolvedRuneArrayMaterializationPlan) { p.Allocation.ArrayType.Element.Name = "changed" }},
		{"owner element", func(p *ResolvedRuneArrayMaterializationPlan) { p.Owner.Place.Type.Element.Name = "changed" }},
		{"receiver element", func(p *ResolvedRuneArrayMaterializationPlan) {
			p.Allocation.Receiver.Place.Type.Element.Name = "changed"
		}},
		{"allocation error", func(p *ResolvedRuneArrayMaterializationPlan) { p.Allocation.FailureType.EnumValues[0] = "changed" }},
		{"allocation error value", func(p *ResolvedRuneArrayMaterializationPlan) {
			p.Allocation.FailureType.EnumConsts["AllocationFailed"].Value.SetInt64(99)
		}},
	} {
		t.Run(mutate.name, func(t *testing.T) {
			a, errors := analyzeSourceWithAnalyzerRaw(t, string(data))
			if len(errors) != 0 {
				t.Fatal(errors)
			}
			if len(a.runeArrayMaterializations) != 1 {
				t.Fatal("missing materialization")
			}
			for call := range a.runeArrayMaterializations {
				plan, _ := a.ResolvedRuneArrayMaterializationOf(call)
				before, err := json.Marshal(plan)
				if err != nil {
					t.Fatal(err)
				}
				mutate.apply(&plan)
				again, _ := a.ResolvedRuneArrayMaterializationOf(call)
				after, err := json.Marshal(again)
				if err != nil {
					t.Fatal(err)
				}
				if string(before) != string(after) {
					t.Fatal("consumer mutation changed retained materialization facts")
				}
			}
		})
	}
}
