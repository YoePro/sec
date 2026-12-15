package layout

import (
	"math/big"
	"strings"
	"testing"
)

// Explicit placement fails closed on contradictions, and pack(N) never
// lowers a verified atomic minimum, which byteOffset must also satisfy
// (MD-095 T41/T42).
// Rules: rules/memory/layout.md — §§ 28(2), 28(7), 29(2)-(5), 47.3(4), 47.6(3).
func TestExplicitStructPlacementFailsClosed(t *testing.T) {
	r, err := NewResolver(layoutTestPlan(64), testAlignments())
	if err != nil {
		t.Fatal(err)
	}
	n := big.NewInt
	u8 := scalar("uint8", ScalarUnsigned, 8, false)
	u32 := scalar("uint32", ScalarUnsigned, 32, false)
	invalid := map[string]LayoutRequirement{
		"misaligned offset": {TypeIdentity: "main::A", Kind: LayoutStruct, Fields: []FieldRequirement{{Name: "a", Requirement: u8}, {Name: "b", Requirement: u32, MinAlign: n(4), ByteOffset: n(6)}}},
		"overlap":           {TypeIdentity: "main::B", Kind: LayoutStruct, Fields: []FieldRequirement{{Name: "a", Requirement: u32, ByteOffset: n(4)}, {Name: "b", Requirement: u8, ByteOffset: n(6)}}},
		"reorder":           {TypeIdentity: "main::C", Kind: LayoutStruct, Fields: []FieldRequirement{{Name: "a", Requirement: u8, ByteOffset: n(8)}, {Name: "b", Requirement: u8, ByteOffset: n(0)}}},
		"pack(6)":           {TypeIdentity: "main::D", Kind: LayoutStruct, Pack: n(6), Fields: []FieldRequirement{{Name: "a", Requirement: u8}}},
		"minAlign(0)":       {TypeIdentity: "main::E", Kind: LayoutStruct, Fields: []FieldRequirement{{Name: "a", Requirement: u8, MinAlign: n(0)}}},
		"beyond 2^32":       {TypeIdentity: "main::F", Kind: LayoutStruct, MinAlign: new(big.Int).Lsh(n(1), 33), Fields: []FieldRequirement{{Name: "a", Requirement: u8}}},
	}
	for name, requirement := range invalid {
		if got := r.Resolve(requirement); got.Completeness != LayoutInvalid || got.SizeBytes != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	exact := LayoutRequirement{TypeIdentity: "main::G", Kind: LayoutStruct, Fields: []FieldRequirement{{Name: "a", Requirement: u8}, {Name: "b", Requirement: u32, ByteOffset: n(12)}, {Name: "c", Requirement: u8}}}
	if got := r.Resolve(exact); !got.Complete() || got.Fields[1].Offset.Int64() != 12 || got.Fields[2].Offset.Int64() != 16 || got.SizeBytes.Int64() != 20 {
		t.Fatalf("exact offset: %+v", got)
	}
	// On a 32-bit plan an alignment above the maximum extent is invalid.
	narrow, _ := NewResolver(layoutTestPlan(32), testAlignments())
	huge := LayoutRequirement{TypeIdentity: "main::H", Kind: LayoutStruct, MinAlign: new(big.Int).Lsh(n(1), 32), Fields: []FieldRequirement{{Name: "a", Requirement: u8}}}
	if got := narrow.Resolve(huge); got.Completeness != LayoutInvalid {
		t.Fatalf("2^32 on 32-bit: %+v", got)
	}
	// A plan without verified facts supports no explicit alignment above them.
	if unresolved, _ := NewResolver(layoutTestPlan(64), nil); unresolved.Resolve(LayoutRequirement{TypeIdentity: "main::I", Kind: LayoutStruct, MinAlign: n(32)}).Complete() {
		t.Fatal("explicit alignment accepted without verified facts")
	}

	plan, scalars := atomicLayoutPlan(ScalarAlignments{{Class: IntegerStorage, WidthBits: 64}: 8})
	atomics, err := NewResolver(plan, scalars)
	if err != nil {
		t.Fatal(err)
	}
	counter := atomicOf(scalar("core:uint:uint64", ScalarUnsigned, 64, false))
	packed := LayoutRequirement{TypeIdentity: "main::P", Kind: LayoutStruct, Pack: n(1), Fields: []FieldRequirement{{Name: "tag", Requirement: u8}, {Name: "count", Requirement: counter}}}
	if got := atomics.Resolve(packed); !got.Complete() || got.Fields[1].Offset.Int64() != 8 || got.AlignBytes.Int64() != 8 || got.ExplicitMinAlign.Int64() != 8 {
		t.Fatalf("pack(1) lowered the atomic minimum: %+v", got)
	}
	nested := LayoutRequirement{TypeIdentity: "main::Q", Kind: LayoutStruct, Pack: n(1), Fields: []FieldRequirement{{Name: "tag", Requirement: u8}, {Name: "inner", Requirement: LayoutRequirement{TypeIdentity: "main::Inner", Kind: LayoutStruct, Fields: []FieldRequirement{{Name: "count", Requirement: counter}}}}}}
	if got := atomics.Resolve(nested); !got.Complete() || got.Fields[1].Offset.Int64() != 8 {
		t.Fatalf("pack(1) lowered a nested atomic minimum: %+v", got)
	}
	offset := LayoutRequirement{TypeIdentity: "main::R", Kind: LayoutStruct, Pack: n(1), Fields: []FieldRequirement{{Name: "tag", Requirement: u8}, {Name: "count", Requirement: counter, ByteOffset: n(4)}}}
	if got := atomics.Resolve(offset); got.Completeness != LayoutInvalid || !strings.Contains(strings.Join(got.Missing, ";"), "required alignment 8") {
		t.Fatalf("byteOffset below the atomic minimum: %+v", got)
	}
}
