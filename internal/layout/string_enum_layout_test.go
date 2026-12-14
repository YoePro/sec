package layout

import "testing"

// String-backed enums reuse the string descriptor; aliases share one value,
// and a member without a string value is invalid rather than guessed.
// Rules: rules/memory/layout.md — §§ 14(4)–(5); rules/declarations/enums.md — § 19.
func TestStringEnumLayout(t *testing.T) {
	alignments := testAlignments()
	alignments[StorageRepresentation{AddressStorage, 64}] = 8
	r, err := NewResolver(layoutTestPlan(64), alignments)
	if err != nil {
		t.Fatal(err)
	}
	text := func(value string) *string { return &value }
	str := &LayoutRequirement{TypeIdentity: "string", Kind: LayoutDescriptor, Descriptor: "string"}
	mode := LayoutRequirement{TypeIdentity: "main:enum:Mode", Kind: LayoutEnum, Carrier: str, EnumMembers: []EnumMemberRequirement{
		{Name: "Read", Text: text("r")}, {Name: "Write", Text: text("w")}, {Name: "R", Text: text("r")},
	}}
	got := r.Resolve(mode)
	if !got.Complete() || got.SizeBytes.Int64() != 16 || len(got.Variants) != 3 || got.ValidBitPattern != `string descriptor holding one of {"r","w"}` || len(got.Fields) != 2 {
		t.Fatalf("Mode: %+v", got)
	}
	bad := LayoutRequirement{TypeIdentity: "main:enum:Bad", Kind: LayoutEnum, Carrier: str, EnumMembers: []EnumMemberRequirement{{Name: "A"}}}
	if got := r.Resolve(bad); got.Completeness != LayoutInvalid {
		t.Fatalf("Bad: %+v", got)
	}
}
