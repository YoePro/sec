package layout

import (
	"math/big"
	"testing"
)

// TestPaddingRecords covers P24-29: padding ranges for interior and tail
// padding, decimal tails, the tag/payload gap, strided per-element padding of
// arrays (never expanded), and padding-free layouts. For unrepeated layouts
// the semantic bytes, variant payload areas and padding partition the value.
func TestPaddingRecords(t *testing.T) {
	r := descriptorResolver(t, 64, nil)
	int32Carrier := scalar("int32", ScalarSigned, 32, false)
	boolean := scalar("bool", ScalarBool, 0, false)
	wide := scalar("int64", ScalarSigned, 64, false)
	padded := LayoutRequirement{TypeIdentity: "main::Padded", Kind: LayoutStruct, Fields: []FieldRequirement{
		{Name: "flag", Requirement: boolean}, {Name: "n", Requirement: int32Carrier},
	}}
	tail := LayoutRequirement{TypeIdentity: "main::Tail", Kind: LayoutStruct, Fields: []FieldRequirement{
		{Name: "n", Requirement: wide}, {Name: "flag", Requirement: boolean},
	}}
	nested := LayoutRequirement{TypeIdentity: "main::Nested", Kind: LayoutStruct, Fields: []FieldRequirement{
		{Name: "inner", Requirement: padded}, {Name: "last", Requirement: boolean},
	}}
	for _, check := range []struct {
		name        string
		requirement LayoutRequirement
		padding     string
	}{
		{"int32", int32Carrier, ""},
		{"interior", padded, "1+3"},
		{"tail", tail, "9+7"},
		{"nested", nested, "1+3 9+3"},
		{"decimal tail", scalar("decimal64", ScalarDecimal, 64, false), "12+4"},
		{"tag gap", LayoutRequirement{TypeIdentity: "main::Shape", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "Flag", Payload: &boolean}, {Name: "Count", Payload: &wide}}}, "1+7"},
		{"tag only", LayoutRequirement{TypeIdentity: "main::Flagless", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "A"}, {Name: "B"}}}, ""},
		{"array of padded", LayoutRequirement{TypeIdentity: "array:fixed:1000000:Padded", Kind: LayoutArray, Element: &padded, Count: big.NewInt(1000000)}, "1+3x1000000/8"},
		{"dense array", LayoutRequirement{TypeIdentity: "array:fixed:4:int32", Kind: LayoutArray, Element: &int32Carrier, Count: big.NewInt(4)}, ""},
		{"string", descriptor("string", "", ""), ""},
		{"epoch reference", descriptor("reference", "dynamic-epoch", ""), ""},
	} {
		layout := r.Resolve(check.requirement)
		padding, err := r.PaddingOf(layout.ID)
		if err != nil {
			t.Fatalf("%s: %v", check.name, err)
		}
		if rangesText(padding.Ranges) != check.padding || padding.PaddingFree != (check.padding == "") {
			t.Errorf("%s padding = %q free=%v", check.name, rangesText(padding.Ranges), padding.PaddingFree)
			continue
		}
		validity, err := r.ValidityOf(layout.ID)
		if err != nil {
			t.Fatal(err)
		}
		all := append(append(append([]ByteRange{}, validity.Initialized...), validity.VariantDependent...), padding.Ranges...)
		repeated := false
		for _, item := range all {
			repeated = repeated || item.Count != nil
		}
		if repeated {
			continue
		}
		covered := make([]int, layout.SizeBytes.Int64())
		for _, item := range all {
			for b := item.Offset; b < item.Offset+item.Length; b++ {
				covered[b]++
			}
		}
		for b, count := range covered {
			if count != 1 {
				t.Errorf("%s byte %d is covered %d times", check.name, b, count)
				break
			}
		}
	}
	if _, err := r.PaddingOf(r.Resolve(descriptor("reference", "", "")).ID); err == nil {
		t.Error("an unsupported layout produced a padding record")
	}
}
