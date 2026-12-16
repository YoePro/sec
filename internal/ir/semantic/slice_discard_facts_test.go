package semantic

import "testing"

// TestDiscardedSliceReferenceFacts requires the original unwrap's metadata;
// only sole incoming edges can forward it. Recovery alternatives and cycles
// must not gain invented facts, even if they reuse the same SSA source.
// Rules: rules/control-flow/discard.md — §36; P15 §§101–102; P19 §35.
func TestDiscardedSliceReferenceFacts(t *testing.T) {
	metadata := &ReferenceMetadata{Borrow: 7, InvalidationDomain: 2, EpochDependency: 9, OriginStorages: []uint32{1}}
	unwrap := Operation{Kind: OpResultUnwrapOk, Results: []Value{{ID: 10}}, Reference: metadata}
	branch := Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: 1, Arguments: []ValueID{10}}}}
	fn := &Function{Blocks: []*Block{{ID: 0, Operations: []Operation{unwrap, branch}}, {ID: 1, Parameters: []Value{{ID: 11}}}}}
	fb := &functionBuilder{fn: fn}
	for _, id := range []ValueID{10, 11} {
		got := fb.discardedSliceReference(id, map[ValueID]bool{})
		if got == nil || got.Borrow != 7 || got.InvalidationDomain != 2 || got.EpochDependency != 9 {
			t.Fatalf("lost original facts: %+v", got)
		}
		got.EpochDependency = 100
		got.OriginStorages[0] = 100
		if metadata.EpochDependency != 9 || metadata.OriginStorages[0] != 1 {
			t.Fatal("discard facts alias original unwrap")
		}
	}
	fn.Blocks = append(fn.Blocks, &Block{ID: 2, Operations: []Operation{branch}})
	if got := fb.discardedSliceReference(11, map[ValueID]bool{}); got != nil {
		t.Fatal("multiple incoming edges inferred facts", got)
	}
	fn.Blocks = fn.Blocks[:2]
	fn.Blocks[0].Operations[1].Successors[0].Arguments = []ValueID{11}
	if got := fb.discardedSliceReference(11, map[ValueID]bool{}); got != nil {
		t.Fatal("cyclic holder inferred facts", got)
	}
	fn.Blocks[0].Operations[0].Reference = nil
	if got := fb.discardedSliceReference(10, map[ValueID]bool{}); got != nil {
		t.Fatal("unannotated unwrap inferred facts", got)
	}
}
