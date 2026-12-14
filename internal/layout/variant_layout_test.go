package layout

import (
	"fmt"
	"strings"
	"testing"
)

// The tag widens to the smallest IntegerStorage holding the variant count;
// a by-value recursive payload is invalid; an unsupported payload keeps the
// union unsupported rather than guessing a size.
// Rules: rules/memory/layout.md — §§ 5(5), 15(7), 15(9).
func TestTaggedUnionTagWidthAndNegativeFacts(t *testing.T) {
	r, err := NewResolver(layoutTestPlan(64), testAlignments())
	if err != nil {
		t.Fatal(err)
	}
	scalar := func(width uint16) *LayoutRequirement {
		return &LayoutRequirement{TypeIdentity: fmt.Sprintf("uint%d", width), Kind: LayoutScalar, Scalar: ScalarUnsigned, WidthBits: width}
	}
	many := LayoutRequirement{TypeIdentity: "Many", Kind: LayoutVariant}
	for index := 0; index < 257; index++ {
		many.Variants = append(many.Variants, VariantRequirement{Name: fmt.Sprintf("V%d", index)})
	}
	many.Variants[0].Payload = scalar(8)
	got := r.Resolve(many)
	if !got.Complete() || got.SizeBytes.Int64() != 4 || got.AlignBytes.Int64() != 2 || got.Variants[256].Tag.Int64() != 256 || got.Variants[0].Offset.Int64() != 2 {
		t.Fatalf("257 variants: %+v", got)
	}
	exact := LayoutRequirement{TypeIdentity: "Exact", Kind: LayoutVariant, Variants: many.Variants[:256]}
	if got := r.Resolve(exact); !got.Complete() || got.SizeBytes.Int64() != 2 {
		t.Fatalf("256 variants keep a uint8 tag: %+v", got)
	}
	wide := LayoutRequirement{TypeIdentity: "Wide", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "A", Payload: scalar(64)}, {Name: "B"}}}
	if got := r.Resolve(wide); !got.Complete() || got.SizeBytes.Int64() != 16 || got.Variants[0].Offset.Int64() != 8 {
		t.Fatalf("wide payload: %+v", got)
	}
	recursive := LayoutRequirement{TypeIdentity: "List", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "Nil"}, {Name: "Cons", Payload: &LayoutRequirement{TypeIdentity: "List", Kind: LayoutVariant}}}}
	if got := r.Resolve(recursive); got.Completeness != LayoutInvalid || !strings.Contains(strings.Join(got.Missing, ";"), "by-value layout cycle") {
		t.Fatalf("recursive union: %+v", got)
	}
	opaque := LayoutRequirement{TypeIdentity: "Opaque", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "S", Payload: &LayoutRequirement{TypeIdentity: "str", Kind: LayoutDescriptor}}}}
	if got := r.Resolve(opaque); got.Completeness != LayoutUnsupported || got.SizeBytes != nil {
		t.Fatalf("unsupported payload: %+v", got)
	}
	for _, bad := range []LayoutRequirement{
		{TypeIdentity: "Empty", Kind: LayoutVariant},
		{TypeIdentity: "Dup", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "A"}, {Name: "A"}}},
	} {
		if got := r.Resolve(bad); got.Completeness != LayoutInvalid {
			t.Fatalf("%s: %+v", bad.TypeIdentity, got)
		}
	}
}
