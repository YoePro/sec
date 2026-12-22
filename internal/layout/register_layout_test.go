package layout

import (
	"math/big"
	"testing"
)

// A register[N] value takes exactly ceil(N/8) bytes at alignment 1, is stored
// in its declared byte order, and keeps the unused high bits zero; a struct
// around it gains no padding from it.
// Rules: rules/memory/layout.md — §§ 17(6)–(8), 47.3(2).
func TestRegisterLayout(t *testing.T) {
	r, err := NewResolver(layoutTestPlan(64), testAlignments())
	if err != nil {
		t.Fatal(err)
	}
	register := func(name string, width uint16, order string) LayoutRequirement {
		return LayoutRequirement{TypeIdentity: "main:register:" + name, Kind: LayoutRegister, RegisterBitWidth: width, RegisterByteOrder: order}
	}
	for width, size := range map[uint16]int64{1: 1, 8: 1, 12: 2, 24: 3, 48: 6, 160: 20, 65535: 8192} {
		got := r.Resolve(register("W"+big.NewInt(int64(width)).String(), width, ""))
		if !got.Complete() || got.SizeBytes.Int64() != size || got.AlignBytes.Int64() != 1 || got.OpenBitWidth != width || got.ByteOrder != r.plan.Endianness || got.Stability != LayoutTargetStable {
			t.Errorf("register[%d]: %+v", width, got)
		}
	}
	for order, bytes := range map[string][2][]byte{
		"big-endian":    {{0x0F, 0xFF}, {0x10, 0x00}},
		"little-endian": {{0xFF, 0x0F}, {0x00, 0x10}},
	} {
		got := r.Resolve(register("O"+order, 12, order))
		if check := r.CheckRepresentation(got.ID, bytes[0]); check.Verdict != RepresentationValid {
			t.Errorf("%s 0xFFF: %+v", order, check)
		}
		if check := r.CheckRepresentation(got.ID, bytes[1]); check.Verdict != RepresentationInvalid {
			t.Errorf("%s bit 12: %+v", order, check)
		}
		validity, err := r.ValidityOf(got.ID)
		if err != nil || validity.Admission != LoadValidate || len(validity.Obligations) != 1 || validity.Obligations[0] != ObligationRegisterUnusedBits {
			t.Errorf("%s validity: %+v %v", order, validity, err)
		}
	}
	u8 := LayoutRequirement{TypeIdentity: "uint8", Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: 8}
	word := register("Word", 24, "big-endian")
	packet := r.Resolve(LayoutRequirement{TypeIdentity: "main:struct:Packet", Kind: LayoutStruct, Fields: []FieldRequirement{
		{Name: "Kind", Requirement: u8}, {Name: "Word", Requirement: word}, {Name: "After", Requirement: u8}}})
	if !packet.Complete() || packet.SizeBytes.Int64() != 5 || packet.Fields[1].Offset.Int64() != 1 || packet.Fields[2].Offset.Int64() != 4 {
		t.Errorf("Packet: %+v", packet)
	}
	if padding, err := r.PaddingOf(packet.ID); err != nil || !padding.PaddingFree {
		t.Errorf("Packet padding: %+v %v", padding, err)
	}
	words := r.Resolve(LayoutRequirement{TypeIdentity: "main:Word[4]", Kind: LayoutArray, Element: &word, Count: big.NewInt(4)})
	if !words.Complete() || words.SizeBytes.Int64() != 12 {
		t.Errorf("Word[4]: %+v", words)
	}
	for _, bad := range []LayoutRequirement{register("Zero", 0, ""), register("Order", 16, "middle-endian")} {
		if got := r.Resolve(bad); got.Completeness != LayoutInvalid {
			t.Errorf("%s: %+v", bad.TypeIdentity, got)
		}
	}
}
