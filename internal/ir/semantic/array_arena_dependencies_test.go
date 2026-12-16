package semantic

import (
	"strings"
	"testing"
)

// arrayArenaDependencyFixture isolates the P19 dataflow transfer functions;
// source-built, public IR and native verifier integration is tested separately.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§104,160.
func arrayArenaDependencyFixture(tail ...Operation) *Function {
	facts := &AllocationContextFacts{Value: 90, Origin: ContextExplicitArena, OriginPlan: "selected", Domain: 7}
	return &Function{Parameters: []Parameter{{Value: Value{ID: 10, Type: 1}}, {Value: Value{ID: 50, Type: 1}}}, Entry: 0, Blocks: []*Block{
		{ID: 0, Operations: []Operation{
			{Kind: OpAllocationContextFromArena, Operands: []ValueID{50}, Results: []Value{{ID: 90}}, AllocationContext: facts},
			{Kind: OpDynamicArrayGrowBacking, Operands: []ValueID{10}, Backing: &BackingMetadata{Domain: 8, Origin: "Arena", Authority: "Arena"}, AllocationContext: facts},
			{Kind: OpCondBranch, Successors: []BranchTarget{{Block: 1}, {Block: 2}}},
		}},
		{ID: 1, Operations: []Operation{{Kind: OpArenaReset, Backing: &BackingMetadata{Domain: 7}}, {Kind: OpReturn}}},
		{ID: 2, Operations: append(tail, Operation{Kind: OpReturn})},
	}}
}

// TestArrayArenaDependencyFlow exercises may-live joins, failure atomicity,
// terminal invalidation, retained backing after Clear, moves, cancellation and
// reverse registered cleanup without treating Arena as an element registry.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§104,160;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§32,37,54.
func TestArrayArenaDependencyFlow(t *testing.T) {
	module := &Module{Types: NewTypeTable()}
	module.Types.Intern(Type{Kind: TypePlace})
	destroy := Operation{Kind: OpOwnDestroyPlace, Operands: []ValueID{10}}
	reset := Operation{Kind: OpArenaReset, Backing: &BackingMetadata{Domain: 7}}
	for _, kind := range []OpKind{OpArenaReset, OpArenaRelease, OpArenaDestroy, OpStorageEndDomain, OpStorageAdvanceEpoch, OpStorageReclaim} {
		t.Run(string(kind), func(t *testing.T) {
			invalidate := Operation{Kind: kind, Backing: &BackingMetadata{Domain: 7}}
			if err := verifyArrayArenaDependencies(module, arrayArenaDependencyFixture(invalidate)); err == nil || !strings.Contains(err.Error(), "while owning array domain") {
				t.Fatalf("live backing accepted: %v", err)
			}
			if err := verifyArrayArenaDependencies(module, arrayArenaDependencyFixture(destroy, invalidate)); err != nil {
				t.Fatalf("destroyed backing rejected: %v", err)
			}
		})
	}
	tests := []struct {
		name  string
		tail  []Operation
		valid bool
	}{
		{"raw domain end does not destroy elements", []Operation{{Kind: OpStorageEndDomain, Backing: &BackingMetadata{Domain: 8}}, reset}, false},
		{"Arena replacement destroys its previous backing", []Operation{{Kind: OpOwnReplacePlace, Operands: []ValueID{50, 99}}}, false},
		{"moved Arena destruction still invalidates", []Operation{{Kind: OpOwnMoveFromPlace, Operands: []ValueID{50}, Results: []Value{{ID: 51}}}, {Kind: OpOwnDestroyValue, Operands: []ValueID{51}}}, false},
		{"moved Arena after array destruction", []Operation{destroy, {Kind: OpOwnMoveFromPlace, Operands: []ValueID{50}, Results: []Value{{ID: 51}}}, {Kind: OpOwnDestroyValue, Operands: []ValueID{51}}}, true},
		{"Clear retains backing", []Operation{{Kind: OpDynamicArrayClear, Operands: []ValueID{10}}, reset}, false},
		{"other Arena independent", []Operation{{Kind: OpArenaReset, Backing: &BackingMetadata{Domain: 9}}}, true},
		{"whole move and destroy destination", []Operation{{Kind: OpOwnMoveFromPlace, Operands: []ValueID{10}, Results: []Value{{ID: 20}}}, {Kind: OpOwnInitializePlace, Operands: []ValueID{30, 20}}, {Kind: OpOwnDestroyPlace, Operands: []ValueID{30}}, reset}, true},
		{"destroy moved source insufficient", []Operation{{Kind: OpOwnMoveFromPlace, Operands: []ValueID{10}, Results: []Value{{ID: 20}}}, destroy, reset}, false},
		{"moved value destruction", []Operation{{Kind: OpOwnMoveFromPlace, Operands: []ValueID{10}, Results: []Value{{ID: 20}}}, {Kind: OpOwnMove, Operands: []ValueID{20}, Results: []Value{{ID: 21}}}, {Kind: OpOwnDestroyValue, Operands: []ValueID{21}}, reset}, true},
		{"scope cleanup", []Operation{{Kind: OpCleanupTrackOwned, Operands: []ValueID{10}, Cleanup: &CleanupFacts{Action: 1, Scope: 2, Ordinal: 1}}, {Kind: OpCleanupRunScope, Cleanup: &CleanupFacts{Scopes: []uint32{2}}}, reset}, true},
		{"other scope retains owner", []Operation{{Kind: OpCleanupTrackOwned, Operands: []ValueID{10}, Cleanup: &CleanupFacts{Action: 1, Scope: 2, Ordinal: 1}}, {Kind: OpCleanupRunScope, Cleanup: &CleanupFacts{Scopes: []uint32{3}}}, reset}, false},
		{"cancelled cleanup retains owner", []Operation{{Kind: OpCleanupTrackOwned, Operands: []ValueID{10}, Cleanup: &CleanupFacts{Action: 1, Scope: 2, Ordinal: 1}}, {Kind: OpCleanupCancel, Cleanup: &CleanupFacts{Action: 1}}, {Kind: OpCleanupRunFunction, Cleanup: &CleanupFacts{}}, reset}, false},
		{"reverse cleanup array then Arena", []Operation{{Kind: OpCleanupTrackOwned, Operands: []ValueID{50}, Cleanup: &CleanupFacts{Action: 1, Scope: 1, Ordinal: 1}}, {Kind: OpCleanupTrackOwned, Operands: []ValueID{10}, Cleanup: &CleanupFacts{Action: 2, Scope: 1, Ordinal: 2}}, {Kind: OpCleanupRunFunction, Cleanup: &CleanupFacts{}}}, true},
		{"reverse cleanup Arena too early", []Operation{{Kind: OpCleanupTrackOwned, Operands: []ValueID{10}, Cleanup: &CleanupFacts{Action: 1, Scope: 1, Ordinal: 1}}, {Kind: OpCleanupTrackOwned, Operands: []ValueID{50}, Cleanup: &CleanupFacts{Action: 2, Scope: 1, Ordinal: 2}}, {Kind: OpCleanupRunFunction, Cleanup: &CleanupFacts{}}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyArrayArenaDependencies(module, arrayArenaDependencyFixture(tc.tail...))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%t: %v", tc.valid, err)
			}
		})
	}
	for _, destroyBoth := range []bool{false, true} {
		fn := arrayArenaDependencyFixture()
		fn.Blocks[2].Operations = []Operation{{Kind: OpCondBranch, Successors: []BranchTarget{{Block: 3}, {Block: 4}}}}
		right := []Operation{{Kind: OpBranch, Successors: []BranchTarget{{Block: 5}}}}
		if destroyBoth {
			right = append([]Operation{destroy}, right...)
		}
		fn.Blocks = append(fn.Blocks, &Block{ID: 3, Operations: []Operation{destroy, {Kind: OpBranch, Successors: []BranchTarget{{Block: 5}}}}}, &Block{ID: 4, Operations: right}, &Block{ID: 5, Operations: []Operation{reset, {Kind: OpReturn}}})
		if err := verifyArrayArenaDependencies(module, fn); (err == nil) != destroyBoth {
			t.Fatalf("join destroyBoth=%t: %v", destroyBoth, err)
		}
	}
	for _, destroyEach := range []bool{false, true} {
		fn := arrayArenaDependencyFixture()
		entry := fn.Blocks[0]
		body := &Block{ID: 10, Operations: append([]Operation(nil), entry.Operations[1:]...)}
		entry.Operations = []Operation{entry.Operations[0], {Kind: OpBranch, Successors: []BranchTarget{{Block: 3}}}}
		fn.Blocks[2].Operations = []Operation{{Kind: OpBranch, Successors: []BranchTarget{{Block: 3}}}}
		if destroyEach {
			fn.Blocks[2].Operations = append([]Operation{destroy}, fn.Blocks[2].Operations...)
		}
		fn.Blocks = append(fn.Blocks, body, &Block{ID: 3, Operations: []Operation{reset, {Kind: OpCondBranch, Successors: []BranchTarget{{Block: 10}, {Block: 4}}}}}, &Block{ID: 4, Operations: []Operation{{Kind: OpReturn}}})
		if err := verifyArrayArenaDependencies(module, fn); (err == nil) != destroyEach {
			t.Fatalf("loop destroyEach=%t: %v", destroyEach, err)
		}
	}
	for _, destroyCandidate := range []bool{false, true} {
		fn := arrayArenaDependencyFixture()
		allocate := &fn.Blocks[0].Operations[1]
		allocate.Kind = OpDynamicArrayAllocate
		allocate.Operands = nil
		allocate.Results = []Value{{ID: 60, Ownership: OwnershipOwned}}
		fn.Blocks[0].Operations[2].Successors[1].Arguments = []ValueID{60}
		fn.Blocks[2].Parameters = []Value{{ID: 61, Ownership: OwnershipOwned}}
		fn.Blocks[2].Operations = []Operation{reset, {Kind: OpReturn}}
		if destroyCandidate {
			fn.Blocks[2].Operations = append([]Operation{{Kind: OpOwnDestroyValue, Operands: []ValueID{61}}}, fn.Blocks[2].Operations...)
		}
		if err := verifyArrayArenaDependencies(module, fn); (err == nil) != destroyCandidate {
			t.Fatalf("allocated branch argument destroy=%t: %v", destroyCandidate, err)
		}
	}

}
