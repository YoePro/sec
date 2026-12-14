package layout

import (
	"strings"
	"testing"
)

// The string descriptor is {data, byte_len} at the plan's pointer width on
// hosted, freestanding and rtos plans; a missing address fact keeps it
// incomplete, another profile and other descriptor families unsupported.
// Rules: rules/memory/layout.md — §§ 20(6)–(8), 47.2(2).
func TestStringDescriptorLayout(t *testing.T) {
	str := LayoutRequirement{TypeIdentity: "string", Kind: LayoutDescriptor, Descriptor: "string"}
	for _, width := range []uint16{32, 64} {
		for _, profile := range []string{"hosted", "freestanding", "rtos"} {
			plan := layoutTestPlan(width)
			plan.Profile = profile
			alignments := testAlignments()
			alignments[StorageRepresentation{AddressStorage, width}] = uint64(width / 8)
			r, err := NewResolver(plan, alignments)
			if err != nil {
				t.Fatal(err)
			}
			got := r.Resolve(str)
			bytes := int64(width / 8)
			if !got.Complete() || got.Descriptor != "string" || got.SizeBytes.Int64() != 2*bytes || got.AlignBytes.Int64() != bytes ||
				len(got.Fields) != 2 || got.Fields[0].Name != "data" || got.Fields[1].Name != "byte_len" || got.Fields[1].Offset.Int64() != bytes {
				t.Fatalf("%s/%d: %+v", profile, width, got)
			}
			data, _ := r.Layout(got.Fields[0].Layout)
			length, _ := r.Layout(got.Fields[1].Layout)
			if data.Scalar != ScalarAddress || length.Scalar != ScalarUnsigned || length.SizeBytes.Int64() != bytes {
				t.Fatalf("%s/%d fields: %+v %+v", profile, width, data, length)
			}
		}
	}
	missing, _ := NewResolver(layoutTestPlan(64), testAlignments())
	if got := missing.Resolve(str); got.Completeness != LayoutIncomplete || !strings.Contains(strings.Join(got.Missing, ";"), "ptr64") {
		t.Fatalf("missing address fact: %+v", got)
	}
	other := layoutTestPlan(64)
	other.Profile = "kernel"
	alignments := testAlignments()
	alignments[StorageRepresentation{AddressStorage, 64}] = 8
	r, err := NewResolver(other, alignments)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Resolve(str); got.Completeness != LayoutUnsupported || got.SizeBytes != nil {
		t.Fatalf("unrecorded profile: %+v", got)
	}
	if got := r.Resolve(LayoutRequirement{TypeIdentity: "slice:byte", Kind: LayoutDescriptor}); got.Completeness != LayoutUnsupported {
		t.Fatalf("slice descriptor guessed: %+v", got)
	}
}

// LLVM data layouts give the address-space-0 pointer fact, defaulting to
// p:64:64; other address spaces are ignored.
func TestAddressStorageFromDataLayout(t *testing.T) {
	for layout, want := range map[string]StorageRepresentation{
		"e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64": {AddressStorage, 64},
		"e-m:e-p:32:32-Fi8-i64:64":                      {AddressStorage, 32},
		"e-p0:16:16-i64:64":                             {AddressStorage, 16},
	} {
		facts, err := ScalarAlignmentsFromLLVMDataLayout(layout)
		if err != nil || facts[want] != uint64(want.WidthBits/8) {
			t.Fatalf("%s: %v %v", layout, facts, err)
		}
	}
	if _, err := ScalarAlignmentsFromLLVMDataLayout("e-p:48:64"); err == nil {
		t.Fatal("unsupported pointer size accepted")
	}
}
