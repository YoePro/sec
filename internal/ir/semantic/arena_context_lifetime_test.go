package semantic

import (
	"strings"
	"testing"
)

// TestExplicitArenaContextLifetime covers every represented context consumer,
// terminal owner paths, Reset, independent authorities and CFG fixed points.
// This isolates lifetime dataflow; public source-built transport/native checks
// live in package19_array_arena_lifetime_test.go.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_arena_v19.md — §§11–18.
func TestExplicitArenaContextLifetime(t *testing.T) {
	m := &Module{Types: NewTypeTable()}
	place := m.Types.Intern(Type{Kind: TypePlace})
	facts := &AllocationContextFacts{Value: 90, Origin: ContextExplicitArena, OriginPlan: "resolved", Domain: 7}
	producer := Operation{Kind: OpAllocationContextFromArena, Operands: []ValueID{50}, Results: []Value{{ID: 90}}, AllocationContext: facts}
	release := Operation{Kind: OpArenaRelease, Backing: &BackingMetadata{Domain: 7}}
	reset := Operation{Kind: OpArenaReset, Backing: &BackingMetadata{Domain: 7}}
	makeFn := func(ops ...Operation) *Function {
		return &Function{Entry: 0, Parameters: []Parameter{{Value: Value{ID: 50, Type: place}}}, Blocks: []*Block{{ID: 0, Operations: ops}}}
	}
	check := func(t *testing.T, fn *Function, valid bool) {
		t.Helper()
		err := verifyArrayArenaDependencies(m, fn)
		if valid && err != nil || !valid && (err == nil || !strings.Contains(err.Error(), "ended Arena domain")) {
			t.Fatalf("valid=%t: %v", valid, err)
		}
	}
	for _, kind := range []OpKind{OpDirectCall, OpDynamicArrayGrowBacking, OpDynamicArrayAllocate, OpStringMaterialize, OpArenaCreateOwnedFixed, OpArenaCreateGrowable, OpAllocationContextFromArena} {
		t.Run(string(kind), func(t *testing.T) {
			consumer := Operation{Kind: kind, AllocationContext: facts}
			if kind == OpAllocationContextFromArena {
				consumer = producer
			}
			if kind == OpDynamicArrayGrowBacking || kind == OpDynamicArrayAllocate {
				consumer.Operands = []ValueID{10}
				consumer.Results = []Value{{ID: 11}}
				consumer.Backing = &BackingMetadata{Domain: 8, Origin: "Arena", Authority: "Arena"}
			}
			check(t, makeFn(producer, release, consumer), false)
			check(t, makeFn(producer, reset, consumer), true)
		})
	}
	consumer := Operation{Kind: OpDirectCall, AllocationContext: facts}
	// Creation identity is known before first selection: destruction cannot be
	// bypassed by delaying the context producer until after the owner dies.
	create := Operation{Kind: OpArenaCreateBorrowed, Results: []Value{{ID: 60}}, Backing: &BackingMetadata{Domain: 7}}
	initialize := Operation{Kind: OpOwnInitializePlace, Operands: []ValueID{50, 60}}
	check(t, makeFn(create, initialize, Operation{Kind: OpOwnDestroyPlace, Operands: []ValueID{50}}, producer), false)
	for _, terminal := range []Operation{
		release, {Kind: OpArenaDestroy, Backing: &BackingMetadata{Domain: 7}},
		{Kind: OpStorageEndDomain, Backing: &BackingMetadata{Domain: 7}},
		{Kind: OpStorageReclaim, Backing: &BackingMetadata{Domain: 7}},
		{Kind: OpOwnDestroyPlace, Operands: []ValueID{50}},
		{Kind: OpOwnReplacePlace, Operands: []ValueID{50, 99}},
	} {
		check(t, makeFn(producer, terminal, consumer), false)
	}
	move := Operation{Kind: OpOwnMoveFromPlace, Operands: []ValueID{50}, Results: []Value{{ID: 51}}}
	check(t, makeFn(producer, move, Operation{Kind: OpOwnDestroyValue, Operands: []ValueID{51}}, consumer), false)
	track := Operation{Kind: OpCleanupTrackOwned, Operands: []ValueID{50}, Cleanup: &CleanupFacts{Action: 1, Scope: 2, Ordinal: 1}}
	cleanup := Operation{Kind: OpCleanupRunScope, Cleanup: &CleanupFacts{Scopes: []uint32{2}}}
	check(t, makeFn(producer, track, cleanup, consumer), false)
	check(t, makeFn(producer, track, Operation{Kind: OpCleanupCancel, Cleanup: &CleanupFacts{Action: 1}}, cleanup, consumer), true)
	check(t, makeFn(producer, Operation{Kind: OpArenaRelease, Backing: &BackingMetadata{Domain: 9}}, consumer), true)
	for _, returns := range []bool{false, true} {
		fn := makeFn(producer, Operation{Kind: OpCondBranch, Successors: []BranchTarget{{Block: 1}, {Block: 2}}})
		after := Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: 2}}}
		if returns {
			after = Operation{Kind: OpReturn}
		}
		fn.Blocks = append(fn.Blocks, &Block{ID: 1, Operations: []Operation{release, after}}, &Block{ID: 2, Operations: []Operation{consumer, {Kind: OpReturn}}})
		check(t, fn, returns)
	}
	// A backedge makes the next iteration's context use stale.
	fn := makeFn(producer, Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: 1}}})
	fn.Blocks = append(fn.Blocks, &Block{ID: 1, Operations: []Operation{consumer, release, {Kind: OpBranch, Successors: []BranchTarget{{Block: 1}}}}})
	check(t, fn, false)
	// Reexecuting a creation site establishes a fresh authority, not a forever-
	// ended static domain ID. Fallible creation revives only the success edge.
	for _, kind := range []OpKind{OpArenaCreateBorrowed, OpArenaCreateDefault, OpArenaCreateOwnedFixed, OpArenaCreateGrowable} {
		create := Operation{Kind: kind, Results: []Value{{ID: 60}}, Backing: &BackingMetadata{Domain: 7}}
		fallible := kind == OpArenaCreateOwnedFixed || kind == OpArenaCreateGrowable
		fn := makeFn(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: 1}}})
		head := []Operation{create}
		if fallible {
			head = append(head, Operation{Kind: OpCondBranch, Successors: []BranchTarget{{Block: 3}, {Block: 2}}})
		} else {
			head = append(head, Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: 2}}})
		}
		fn.Blocks = append(fn.Blocks, &Block{ID: 1, Operations: head}, &Block{ID: 2, Operations: []Operation{producer, consumer, release, {Kind: OpBranch, Successors: []BranchTarget{{Block: 1}}}}}, &Block{ID: 3, Operations: []Operation{{Kind: OpReturn}}})
		check(t, fn, true)
		if fallible {
			fn.Blocks[3].Operations = []Operation{producer, consumer, {Kind: OpReturn}}
			check(t, fn, false)
		}
	}
}
