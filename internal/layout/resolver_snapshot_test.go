package layout

import (
	"fmt"
	"math/big"
	"reflect"
	"testing"
)

// P24-51: a warm cache hit publishes exactly the cold result, and identical
// resolution runs give identical layout IDs and printer order on 32- and
// 64-bit plans, for structs, bit-backed enums, unions and fixed arrays.
// Rules: rules/memory/layout.md §§ 14(3a), 26(2-5), 39, 43(5);
// rules/mlir/packages/sec-mlir-dialect_package24.md § 51.
func TestResolverWarmHitsAndSnapshotIDsAreStable(t *testing.T) {
	unit16 := scalar("uint16", ScalarUnsigned, 16, false)
	requirements := []LayoutRequirement{
		{TypeIdentity: "main::Pair", Kind: LayoutStruct, Fields: []FieldRequirement{
			{Name: "a", Requirement: scalar("uint8", ScalarUnsigned, 8, false)},
			{Name: "b", Requirement: scalar("int", ScalarSigned, 0, true)},
		}},
		{TypeIdentity: "main::Mode", Kind: LayoutEnum, EnumBitWidth: 9, EnumMembers: []EnumMemberRequirement{{Name: "A", Value: big.NewInt(1)}}},
		{TypeIdentity: "uint16[4]", Kind: LayoutArray, Count: big.NewInt(4), Element: &unit16},
		{TypeIdentity: "main::Shape", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "None"}, {Name: "Some", Payload: &unit16}}},
	}
	print := func(r *Resolver) string {
		out := ""
		for _, l := range r.Layouts() {
			out += fmt.Sprintf("%d %s %s size=%v align=%v %s\n", l.ID, l.TypeIdentity, l.Kind, l.SizeBytes, l.AlignBytes, l.ValidBitPattern)
		}
		return out
	}
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			run := func(cache *LayoutCache) ([]ResolvedLayout, string) {
				r, err := NewResolverWithCache(layoutTestPlan(width), testAlignments(), cache)
				if err != nil {
					t.Fatal(err)
				}
				var results []ResolvedLayout
				for _, req := range requirements {
					got := r.Resolve(req)
					if !got.Complete() {
						t.Fatalf("%s incomplete: %+v", req.TypeIdentity, got)
					}
					results = append(results, got)
				}
				return results, print(r)
			}
			cold, coldPrint := run(nil)
			again, againPrint := run(nil)
			if !reflect.DeepEqual(cold, again) || coldPrint != againPrint {
				t.Fatalf("cold runs differ:\n%s\n%s", coldPrint, againPrint)
			}
			cache := NewLayoutCache()
			run(cache)
			before := cache.Hits()
			warm, warmPrint := run(cache)
			if cache.Hits() <= before {
				t.Fatal("identical plan did not hit the warm cache")
			}
			if !reflect.DeepEqual(warm, cold) || warmPrint != coldPrint {
				t.Fatalf("warm hit differs from cold:\n%s\n%s", warmPrint, coldPrint)
			}
		})
	}
}
