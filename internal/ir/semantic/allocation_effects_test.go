package semantic

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestNoAllocEffectContracts rejects forged direct and transitive contracts,
// including deferred effects, missing evidence and recursive call graphs.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§51–62,130.
func TestNoAllocEffectContracts(t *testing.T) {
	kinds := []OpKind{OpArenaNew, OpArenaAlloc, OpArenaCreateOwnedFixed, OpArenaCreateGrowable,
		OpDynamicArrayAllocate, OpDynamicArrayGrowBacking, OpStringMaterialize}
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			for _, deferred := range []bool{false, true} {
				leaf := &Function{ID: "leaf", MayAllocate: "allocation-free", Blocks: []*Block{{Operations: []Operation{{Kind: kind}}}}}
				root := &Function{ID: "root", NoAlloc: true, MayAllocate: "allocation-free", Blocks: []*Block{{Operations: []Operation{{Kind: OpDirectCall, Callee: leaf.ID}}}}}
				if deferred {
					leaf.Blocks = []*Block{{Operations: []Operation{{Kind: OpCleanupDeferRegister, Region: &Region{Blocks: leaf.Blocks}}}}}
				}
				err := verifyAllocationEffectContract(root, map[FunctionID]*Function{root.ID: root, leaf.ID: leaf}, nil, map[FunctionID]bool{})
				if err == nil || !strings.Contains(err.Error(), "allocation effect "+string(kind)) {
					t.Fatalf("deferred=%v: %v", deferred, err)
				}
			}
		})
	}
	for _, knowledge := range []string{"", "unknown", "may-allocate", "invented"} {
		fn := &Function{ID: "bad", NoAlloc: true, MayAllocate: knowledge}
		if err := verifyAllocationEffectContract(fn, nil, nil, map[FunctionID]bool{}); err == nil {
			t.Fatalf("accepted %q", knowledge)
		}
	}
	for _, hidden := range []bool{false, true} {
		fn := &Function{ID: "recursive", NoAlloc: true, MayAllocate: "allocation-free", RequiresAllocationContext: hidden,
			Blocks: []*Block{{Operations: []Operation{{Kind: OpDirectCall, Callee: "recursive"}}}}}
		err := verifyAllocationEffectContract(fn, map[FunctionID]*Function{fn.ID: fn}, nil, map[FunctionID]bool{})
		if (err != nil) != hidden {
			t.Fatalf("hidden=%v: %v", hidden, err)
		}
	}
}

// TestNoAllocTransportAdmission ensures no publication at the transport boundary
// when a guarantee is forged over an existing valid allocating module.
// Rules: rules/compiler/semantic_ir.md — §§106–107; P19 §62.
func TestNoAllocTransportAdmission(t *testing.T) {
	for _, kind := range []OpKind{OpArenaNew, OpArenaAlloc, OpArenaCreateOwnedFixed, OpArenaCreateGrowable} {
		m, _ := arenaOperationFixture(kind, 64)
		if err := Verify(m); err != nil {
			t.Fatal(err)
		}
		original, err := Serialize(m)
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]any
		if err := json.Unmarshal(original, &wire); err != nil {
			t.Fatal(err)
		}
		function := wire["module"].(map[string]any)["Functions"].([]any)[0].(map[string]any)
		function["NoAlloc"], function["MayAllocate"] = true, "allocation-free"
		forged, err := json.Marshal(wire)
		if err != nil {
			t.Fatal(err)
		}
		if decoded, err := Deserialize(forged); err == nil || decoded != nil || !strings.Contains(err.Error(), "@noAlloc") {
			t.Fatalf("forged %s transport accepted: %v", kind, err)
		}
		m.Functions[0].NoAlloc = true
		m.Functions[0].MayAllocate = "allocation-free"
		if data, err := Serialize(m); err == nil || len(data) != 0 || !strings.Contains(err.Error(), "@noAlloc") {
			t.Fatalf("%s: %v", kind, err)
		}
	}
}

// TestNoAllocDestructionAndReachability covers implicit field/element/variant
// cleanup contracts, empty arrays and unreachable blocks without a second plan.
// Rules: rules/foundations/attributes.md — §58; P19 §62.
func TestNoAllocDestructionAndReachability(t *testing.T) {
	free := &Function{ID: "free", MayAllocate: "unknown"}
	functions := map[FunctionID]*Function{free.ID: free}
	plans := map[string]DestructionPlanRecord{
		"custom":  {ID: "custom", CustomFree: true, FreeFunction: free.ID},
		"field":   {ID: "field", Fields: []DestructionFieldRecord{{Plan: "custom"}}},
		"variant": {ID: "variant", Variants: []DestructionVariantRecord{{Plan: "field"}}},
		"array":   {ID: "array", Element: "variant", ElementCount: "2"},
		"empty":   {ID: "empty", Element: "array", ElementCount: "0"},
	}
	for _, id := range []string{"custom", "field", "variant", "array", "empty"} {
		err := verifyAllocationDestruction(id, plans, functions, map[FunctionID]bool{}, map[string]bool{})
		if (err == nil) != (id == "empty") {
			t.Fatalf("%s: %v", id, err)
		}
	}
	free.MayAllocate = "allocation-free"
	if err := verifyAllocationDestruction("array", plans, functions, map[FunctionID]bool{}, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	fn := &Function{ID: "reachable", NoAlloc: true, MayAllocate: "allocation-free", Entry: 4,
		Blocks: []*Block{{ID: 4, Operations: []Operation{{Kind: OpReturn}}}, {ID: 8, Operations: []Operation{{Kind: OpArenaAlloc}}}}}
	if err := verifyAllocationEffectContract(fn, functions, plans, map[FunctionID]bool{}); err != nil {
		t.Fatal(err)
	}
	fn.Blocks[0].Operations = []Operation{{Kind: OpBranch, Successors: []BranchTarget{{Block: 8}}}}
	if err := verifyAllocationEffectContract(fn, functions, plans, map[FunctionID]bool{}); err == nil {
		t.Fatal("reachable allocation accepted")
	}
}
