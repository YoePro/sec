package layout

import (
	"math/big"
	"testing"
)

// A bit-backed enum outside a register layout takes the smallest unsigned
// storage of 8..256 bits holding N bits, with its size and alignment, and is
// valid over its complete open domain 0 ..= 2^N - 1 in the low N bits; a
// member outside bit[N] is invalid, and so is a set carrier bit above N.
// Rules: rules/memory/layout.md — § 14(3a); rules/declarations/enums.md — § 10.
func TestBitEnumLayout(t *testing.T) {
	r, err := NewResolver(layoutTestPlan(64), testAlignments())
	if err != nil {
		t.Fatal(err)
	}
	member := func(name string, value int64) EnumMemberRequirement {
		return EnumMemberRequirement{Name: name, Value: big.NewInt(value)}
	}
	cases := []struct {
		n     uint16
		size  int64
		valid string
	}{
		{2, 1, "open bit[2] values 0..3 in the low 2 bits; carrier bits above 2 are zero"},
		{8, 1, "open bit[8] values 0..255 in the low 8 bits; carrier bits above 8 are zero"},
		{9, 2, "open bit[9] values 0..511 in the low 9 bits; carrier bits above 9 are zero"},
		{33, 8, "open bit[33] values 0..8589934591 in the low 33 bits; carrier bits above 33 are zero"},
	}
	for _, c := range cases {
		mode := LayoutRequirement{TypeIdentity: "main:enum:Mode" + big.NewInt(int64(c.n)).String(), Kind: LayoutEnum, EnumBitWidth: c.n,
			EnumMembers: []EnumMemberRequirement{member("Off", 0), member("On", 1)}}
		got := r.Resolve(mode)
		if !got.Complete() || got.SizeBytes.Int64() != c.size || got.AlignBytes.Int64() != c.size || got.ValidBitPattern != c.valid || got.OpenBitWidth != c.n || len(got.Variants) != 2 {
			t.Fatalf("bit[%d]: %+v", c.n, got)
		}
	}
	two := r.Resolve(LayoutRequirement{TypeIdentity: "main:enum:Mode2", Kind: LayoutEnum, EnumBitWidth: 2,
		EnumMembers: []EnumMemberRequirement{member("Off", 0), member("On", 1)}})
	// Undeclared 3 is inside the open domain; 4 sets a bit above N.
	if check := r.CheckRepresentation(two.ID, []byte{3}); check.Verdict != RepresentationValid {
		t.Fatalf("open value 3: %+v", check)
	}
	if check := r.CheckRepresentation(two.ID, []byte{4}); check.Verdict != RepresentationInvalid {
		t.Fatalf("carrier bit above N: %+v", check)
	}
	wide := r.Resolve(LayoutRequirement{TypeIdentity: "main:enum:Wide", Kind: LayoutEnum, EnumBitWidth: 2,
		EnumMembers: []EnumMemberRequirement{member("Big", 4)}})
	if wide.Completeness != LayoutInvalid {
		t.Fatalf("member outside bit[2]: %+v", wide)
	}
	huge := r.Resolve(LayoutRequirement{TypeIdentity: "main:enum:Huge", Kind: LayoutEnum, EnumBitWidth: 257})
	if huge.Completeness != LayoutInvalid {
		t.Fatalf("bit[257]: %+v", huge)
	}
}

// A named integer carrier is its base storage, with or without a contract:
// Sema proves the declared values against the contract, so the closed
// declared values remain the exact validity.
// Rules: rules/memory/layout.md — §§ 14(1), 18.
func TestNamedCarrierEnumLayout(t *testing.T) {
	r, err := NewResolver(layoutTestPlan(64), testAlignments())
	if err != nil {
		t.Fatal(err)
	}
	u8 := LayoutRequirement{TypeIdentity: "uint8", Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: 8}
	code := LayoutRequirement{TypeIdentity: "main::Code", Kind: LayoutNamed, Carrier: &u8}
	ranged := LayoutRequirement{TypeIdentity: "main::Ranged", Kind: LayoutNamed, Carrier: &u8, Validity: "main::Ranged contracts: RangeContract"}
	members := []EnumMemberRequirement{{Name: "A", Value: big.NewInt(1)}, {Name: "B", Value: big.NewInt(9)}}
	for _, carrier := range []*LayoutRequirement{&code, &ranged} {
		got := r.Resolve(LayoutRequirement{TypeIdentity: "main:enum:Over" + carrier.TypeIdentity, Kind: LayoutEnum, Carrier: carrier, EnumMembers: members})
		if !got.Complete() || got.SizeBytes.Int64() != 1 || got.ValidBitPattern != "closed enum values {1,9}" {
			t.Fatalf("%s: %+v", carrier.TypeIdentity, got)
		}
		if check := r.CheckRepresentation(got.ID, []byte{5}); check.Verdict != RepresentationInvalid {
			t.Fatalf("%s undeclared 5: %+v", carrier.TypeIdentity, check)
		}
	}
}
