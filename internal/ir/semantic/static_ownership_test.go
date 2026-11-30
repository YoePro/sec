package semantic

import (
	"strings"
	"testing"
)

// TestStaticOwnershipRejectsExtraction checks forged destructive facts after
// valid source analysis; neither copyability nor conditional cleanup permits
// ending static storage. Rules: rules/compiler/semantic_ir.md § 28(7);
// rules/corrections/applied/MD-130-static-storage-ownership-correction-2026-11-30-20261130.md §§ 2, 6(4), 7 (MD130-43).
func TestStaticOwnershipRejectsExtraction(t *testing.T) {
	for _, name := range []string{"Scalar", "Field", "Element"} {
		for _, kind := range []OpKind{OpOwnMoveFromPlace, OpOwnDestroyPlace} {
			t.Run(name+"/"+string(kind), func(t *testing.T) {
				program, a := sliceBoundaryInput(t, "semantic_ir/static_ownership.sec")
				module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 17})
				if err != nil {
					t.Fatal(err)
				}
				if err := Verify(module); err != nil {
					t.Fatal(err)
				}
				fn := functionNamed(t, module, name)
				var place Value
				found := false
				var next ValueID = 1
				for _, b := range fn.Blocks {
					for _, op := range b.Operations {
						for _, result := range op.Results {
							if result.ID >= next {
								next = result.ID + 1
							}
						}
						if op.Kind == OpPlaceStaticRoot || op.Kind == OpPlaceField || op.Kind == OpPlaceArrayElement {
							place = op.Results[0]
							found = true
						}
					}
				}
				if !found {
					t.Fatalf("missing static Place: %s", Format(module))
				}
				typ, _ := module.Types.Lookup(place.Type)
				forged := Operation{Kind: kind, Operands: []ValueID{place.ID}, Ownership: &OwnershipFacts{}}
				switch kind {
				case OpOwnMoveFromPlace:
					forged.Results = []Value{{ID: next, Type: typ.Element, Ownership: OwnershipCompilerTemporary}}
				case OpOwnDestroyPlace:
					module.DestructionPlans = append(module.DestructionPlans, DestructionPlanRecord{ID: "static-test", Type: typ.Element, Kind: "trivial"})
					forged.Ownership = &OwnershipFacts{DestructionPlan: "static-test", Cause: "cleanup", IfOwned: true}
				}
				b := fn.Blocks[len(fn.Blocks)-1]
				n := len(b.Operations)
				b.Operations = append(b.Operations[:n-1], forged, b.Operations[n-1])
				if err := Verify(module); err == nil || !strings.Contains(err.Error(), "static storage") {
					t.Fatalf("%s: expected static storage rejection, got %v", kind, err)
				}
			})
		}
	}
}
