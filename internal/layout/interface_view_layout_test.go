package layout

import "testing"

// TestInterfaceViewLayout checks the descriptor of a borrowed interface view
// on 32- and 64-bit plans: the reference in its own form, then the table.
// Rules: rules/declarations/interfaces.md — § 7.2(1), (8); rules/compiler/layout.md — § 22(6).
func TestInterfaceViewLayout(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		plan := layoutTestPlan(width)
		alignments := testAlignments()
		alignments[StorageRepresentation{AddressStorage, width}] = uint64(width / 8)
		r, err := NewResolver(plan, alignments)
		if err != nil {
			t.Fatal(err)
		}
		word := int64(width / 8)
		for policy, want := range map[string][]string{
			ReferencePolicyProven:       {"address", "table"},
			ReferencePolicyDynamicEpoch: {"address", "domain", "epoch", "table"},
		} {
			got := r.Resolve(LayoutRequirement{TypeIdentity: "ref main::I", Kind: LayoutDescriptor, Descriptor: "interface-view", ReferencePolicy: policy})
			if !got.Complete() || got.AlignBytes.Int64() < word || len(got.Fields) != len(want) {
				t.Fatalf("%d %s: %+v", width, policy, got)
			}
			for index, name := range want {
				if got.Fields[index].Name != name {
					t.Fatalf("%d %s: field %d is %s, want %s", width, policy, index, got.Fields[index].Name, name)
				}
			}
			if policy == ReferencePolicyProven && (got.SizeBytes.Int64() != 2*word || got.Fields[1].Offset.Int64() != word) {
				t.Fatalf("%d: size %v, table at %v", width, got.SizeBytes, got.Fields[1].Offset)
			}
		}
		if got := r.Resolve(LayoutRequirement{TypeIdentity: "ref main::I", Kind: LayoutDescriptor, Descriptor: "interface-view", ReferencePolicy: "owned"}); got.Complete() {
			t.Fatalf("%d: an unknown policy was accepted: %+v", width, got)
		}
	}
}
