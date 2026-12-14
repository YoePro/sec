package semantic

import (
	"os"
	"strings"
	"testing"
)

// destruction.md § 14.2(1), § 31(1); ownership.md § 18: when a later field,
// payload field or argument fails through try, the error exit destroys
// exactly the owned temporaries already evaluated for that construction,
// once each, and never builds the aggregate: a struct field, a nested
// struct, a fixed-array field, a moved owning dynamic array, a named union
// payload and consumed call arguments. Fixed-array elements and owning
// dynamic arrays have their own tests (TestOwnedArrayPartialConstructionCleanup,
// TestPackage18PartialConstruction).
func TestAggregatePartialConstructionCleanup(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/aggregate_partial_construction.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := hostedModule(t, string(data), 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for name, plan := range map[string]string{
		"StructField":       "destroy:main:struct:Handle",
		"NestedStruct":      "destroy:main:struct:Pair",
		"ArrayField":        "destroy:array:",
		"DynamicArrayField": "destroy:array:dynamic::",
		"UnionPayload":      "destroy:main:struct:Handle",
		"CallArguments":     "destroy:main:struct:Handle",
	} {
		fn := loopFunction(t, module, name)
		exits := 0
		for _, block := range fn.Blocks {
			// An error exit wraps the propagated error and returns it.
			errorExit := false
			last := block.Operations[len(block.Operations)-1]
			for _, op := range block.Operations {
				errorExit = errorExit || op.Kind == OpResultErr && last.Kind == OpReturn && len(last.Operands) == 1 && last.Operands[0] == op.Results[0].ID
			}
			if !errorExit {
				continue
			}
			exits++
			destroyed := 0
			for _, op := range block.Operations {
				switch op.Kind {
				case OpStructConstruct, OpUnionConstruct, OpDirectCall:
					if op.Kind != OpDirectCall || len(op.Callee) > 0 && strings.Contains(string(op.Callee), "Take") {
						t.Fatalf("%s: the error exit builds the aggregate:\n%s", name, Format(module))
					}
				case OpOwnDestroyValue:
					if op.Ownership == nil || op.Ownership.Cause != "temporary-end" || !strings.HasPrefix(op.Ownership.DestructionPlan, plan) {
						t.Fatalf("%s: unexpected destruction %+v", name, op.Ownership)
					}
					destroyed++
				}
			}
			if destroyed != 1 {
				t.Fatalf("%s: error exit destroys %d evaluated temporaries, want exactly 1:\n%s", name, destroyed, Format(module))
			}
		}
		if exits != 1 {
			t.Fatalf("%s: %d error exits, want 1:\n%s", name, exits, Format(module))
		}
	}
}
