package layout

import "testing"

// TestCallableLayout checks the two words of a function value on 32- and
// 64-bit plans.
// Rules: rules/memory/layout.md — § 23A(1).
func TestCallableLayout(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		alignments := testAlignments()
		alignments[StorageRepresentation{AddressStorage, width}] = uint64(width / 8)
		r, err := NewResolver(layoutTestPlan(width), alignments)
		if err != nil {
			t.Fatal(err)
		}
		word := int64(width / 8)
		got := r.Resolve(LayoutRequirement{TypeIdentity: "fn(int) int", Kind: LayoutDescriptor, Descriptor: "callable"})
		if !got.Complete() || len(got.Fields) != 2 || got.SizeBytes.Int64() != 2*word || got.AlignBytes.Int64() != word {
			t.Fatalf("%d: %+v", width, got)
		}
		if got.Fields[0].Name != "code" || got.Fields[0].Offset.Sign() != 0 || got.Fields[1].Name != "environment" || got.Fields[1].Offset.Int64() != word {
			t.Fatalf("%d: fields %+v", width, got.Fields)
		}
	}
}
