package layout

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
)

func rangesText(ranges []ByteRange) string {
	var out []string
	for _, item := range ranges {
		text := fmt.Sprintf("%d+%d", item.Offset, item.Length)
		if item.Count != nil {
			text += fmt.Sprintf("x%s/%d", item.Count, item.Stride)
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

// TestValidityRecords covers P24-28: validity is a record separate from the
// physical shape, with semantic byte masks (padding excluded), variant
// payload areas, obligations and the load admission a raw-byte load needs.
func TestValidityRecords(t *testing.T) {
	r := descriptorResolver(t, 64, nil)
	int32Carrier := scalar("int32", ScalarSigned, 32, false)
	int8Carrier := scalar("int8", ScalarSigned, 8, false)
	boolean := scalar("bool", ScalarBool, 0, false)
	wide := scalar("int64", ScalarSigned, 64, false)
	padded := LayoutRequirement{TypeIdentity: "main::Padded", Kind: LayoutStruct, Fields: []FieldRequirement{
		{Name: "flag", Requirement: boolean}, {Name: "n", Requirement: int32Carrier},
	}}
	for _, check := range []struct {
		name        string
		requirement LayoutRequirement
		admission   LoadAdmission
		obligations string
		initialized string
		variant     string
	}{
		{"int32", int32Carrier, LoadTrivial, "", "0+4", ""},
		{"float64", scalar("float64", ScalarFloat, 64, false), LoadTrivial, "", "0+8", ""},
		{"char", scalar("char", ScalarChar, 8, false), LoadTrivial, "", "0+1", ""},
		{"decimal", scalar("decimal64", ScalarDecimal, 64, false), LoadTrivial, "", "0+12", ""},
		{"bool", boolean, LoadValidate, "bool-domain", "0+1", ""},
		{"rune", scalar("rune", ScalarRune, 0, false), LoadValidate, "rune-domain", "0+4", ""},
		// Padding (bytes 1-3) is not semantic.
		{"padded struct", padded, LoadValidate, "bool-domain", "0+1 4+4", ""},
		{"enum", LayoutRequirement{TypeIdentity: "main::Color", Kind: LayoutEnum, Carrier: &int8Carrier, EnumMembers: []EnumMemberRequirement{{Name: "Red", Value: big.NewInt(1)}}},
			LoadValidate, "enum-discriminant", "0+1", ""},
		{"named contract", LayoutRequirement{TypeIdentity: "main::Percent", Kind: LayoutNamed, Carrier: &int32Carrier, Validity: "Range(0, 100)"},
			LoadProof, "named-contract:Range(0, 100)", "0+4", ""},
		{"union", LayoutRequirement{TypeIdentity: "main::Shape", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "Flag", Payload: &boolean}, {Name: "Count", Payload: &wide}, {Name: "Empty"}}},
			LoadValidate, "active-variant bool-domain", "0+1", "8+8"},
		{"padded array", LayoutRequirement{TypeIdentity: "array:fixed:1000:Padded", Kind: LayoutArray, Element: &padded, Count: big.NewInt(1000)},
			LoadValidate, "bool-domain", "0+1x1000/8 4+4x1000/8", ""},
		{"dense array", LayoutRequirement{TypeIdentity: "array:fixed:3:int32", Kind: LayoutArray, Element: &int32Carrier, Count: big.NewInt(3)},
			LoadTrivial, "", "0+12", ""},
		{"string", descriptor("string", "", ""), LoadProof, "descriptor-invariant utf8-payload-proof", "0+16", ""},
		{"slice", descriptor("slice", "", ""), LoadProof, "descriptor-invariant element-backing-proof", "0+16", ""},
		{"proven reference", descriptor("reference", "proven", ""), LoadProof,
			"descriptor-invariant reference-alignment-proof reference-liveness-proof reference-provenance-proof", "0+8", ""},
		{"epoch reference", descriptor("reference", "dynamic-epoch", ""), LoadProof,
			"descriptor-invariant reference-alignment-proof reference-epoch-proof reference-liveness-proof reference-provenance-proof", "0+24", ""},
		{"owner", descriptor("owner", "", ""), LoadProof, "descriptor-invariant owner-authority-proof", "0+16", ""},
		{"rawptr", descriptor("rawptr", "", ""), LoadTrivial, "", "0+8", ""},
	} {
		layout := r.Resolve(check.requirement)
		validity, err := r.ValidityOf(layout.ID)
		if err != nil {
			t.Fatalf("%s: %v", check.name, err)
		}
		if validity.Admission != check.admission || strings.Join(validity.Obligations, " ") != check.obligations ||
			rangesText(validity.Initialized) != check.initialized || rangesText(validity.VariantDependent) != check.variant || validity.Alignment.Cmp(layout.AlignBytes) != 0 {
			t.Errorf("%s = %s [%s] init=%q variant=%q", check.name, validity.Admission, strings.Join(validity.Obligations, " "), rangesText(validity.Initialized), rangesText(validity.VariantDependent))
		}
		// A trivially admitted load can never be invalid, whatever its bytes.
		if check.admission == LoadTrivial {
			if got := r.CheckZeroRepresentation(layout.ID); got.Verdict != RepresentationValid {
				t.Errorf("%s trivial but zero pattern = %+v", check.name, got)
			}
		}
	}
	if _, err := r.ValidityOf(r.Resolve(descriptor("reference", "", "")).ID); err == nil {
		t.Error("an unsupported layout produced a validity record")
	}
}
