package layout

import (
	"fmt"
	"strings"
	"testing"
)

func descriptorResolver(t *testing.T, width uint16, mutate func(*ResolvedScalarPlan)) *Resolver {
	t.Helper()
	plan := layoutTestPlan(width)
	plan.AddressDomains = []AddressDomain{
		{Identity: "io", AddressBits: 16, UnitBits: 8, Linear: true},
		{Identity: "wide", AddressBits: 24, UnitBits: 8, Linear: true},
	}
	if mutate != nil {
		mutate(&plan)
	}
	alignments := testAlignments()
	alignments[StorageRepresentation{AddressStorage, width}] = uint64(width / 8)
	resolver, err := NewResolver(plan, alignments)
	if err != nil {
		t.Fatal(err)
	}
	return resolver
}

func descriptor(family, policy, domain string) LayoutRequirement {
	identity := family
	if policy != "" || domain != "" {
		identity += ":" + policy + domain
	}
	return LayoutRequirement{TypeIdentity: identity, Kind: LayoutDescriptor, Descriptor: family, ReferencePolicy: policy, AddressDomain: domain}
}

// TestDescriptorPolicies covers P24-56: each enabled descriptor policy on
// 32- and 64-bit plans (layout.md §§ 20(6), 21(6)-(8), 22(6), 23(5)).
func TestDescriptorPolicies(t *testing.T) {
	for _, check := range []struct {
		width                  uint16
		family, policy, domain string
		fields                 string
		size, align            int64
	}{
		{64, "string", "", "", "data@0 byte_len@8", 16, 8},
		{32, "string", "", "", "data@0 byte_len@4", 8, 4},
		{64, "string-view", "", "", "data@0 byte_len@8", 16, 8},
		{32, "string-view", "", "", "data@0 byte_len@4", 8, 4},
		{64, "owner", "", "", "address@0 domain@8", 16, 8},
		{32, "owner", "", "", "address@0 domain@4", 8, 4},
		{64, "slice", "", "", "data@0 len@8", 16, 8},
		{32, "slice", "", "", "data@0 len@4", 8, 4},
		{64, "dynamic-array", "", "", "data@0 len@8 capacity@16 allocator@24", 32, 8},
		{32, "dynamic-array", "", "", "data@0 len@4 capacity@8 allocator@12", 16, 4},
		{64, "reference", "proven", "", "address@0", 8, 8},
		{32, "reference", "proven", "", "address@0", 4, 4},
		{64, "reference", "dynamic-epoch", "", "address@0 domain@8 epoch@16", 24, 8},
		// The 64-bit logical epoch is kept on 32-bit targets (P15 § 24).
		{32, "reference", "dynamic-epoch", "", "address@0 domain@4 epoch@8", 16, 8},
		{64, "arena", "", "", "base@0 cursor@8 capacity@16 allocator@24", 32, 8},
		{32, "arena", "", "", "base@0 cursor@4 capacity@8 allocator@12", 16, 4},
		// The ArenaDomain record keeps the 64-bit logical epoch (§ 21(8)).
		{64, "arena-domain", "", "", "epoch@0", 8, 8},
		{32, "arena-domain", "", "", "epoch@0", 8, 8},
		{64, "rawptr", "", "", "address@0", 8, 8},
		{32, "rawptr", "", "io", "address@0", 2, 2},
	} {
		r := descriptorResolver(t, check.width, nil)
		layout := r.Resolve(descriptor(check.family, check.policy, check.domain))
		var fields []string
		for _, field := range layout.Fields {
			fields = append(fields, fmt.Sprintf("%s@%s", field.Name, field.Offset))
		}
		if !layout.Complete() || strings.Join(fields, " ") != check.fields || layout.SizeBytes.Int64() != check.size || layout.AlignBytes.Int64() != check.align {
			t.Errorf("%d-bit %s/%s%s = %s %v size=%v align=%v %v", check.width, check.family, check.policy, check.domain, layout.Completeness, fields, layout.SizeBytes, layout.AlignBytes, layout.Missing)
		}
	}

	short := descriptorResolver(t, 32, func(plan *ResolvedScalarPlan) {
		plan.References = ResolvedReferencePolicy{LogicalEpochBits: 32, ShortWidthProof: "slot retirement proof", ArenaShortWidthSafety: ArenaEpochCheckedAdvance}
	})
	if layout := short.Resolve(descriptor("reference", "dynamic-epoch", "")); !layout.Complete() || layout.SizeBytes.Int64() != 12 {
		t.Errorf("proven short epoch = %+v", layout)
	}

	r := descriptorResolver(t, 64, nil)
	for _, check := range []struct {
		requirement LayoutRequirement
		missing     string
	}{
		{descriptor("reference", "", ""), "policy \"\" is not selected"},
		{descriptor("rawptr", "", "wide"), "24-bit addresses with no integer storage representation; never truncated"},
		{descriptor("rawptr", "", "flash"), "\"flash\" is not supplied"},
		{descriptor("pool", "", ""), "pool descriptor representation"},
		{descriptor("slice", "dynamic-epoch", ""), "MD-167"},
	} {
		layout := r.Resolve(check.requirement)
		if layout.Completeness != LayoutUnsupported || layout.SizeBytes != nil || !strings.Contains(strings.Join(layout.Missing, " "), check.missing) {
			t.Errorf("%s = %s %v", check.requirement.TypeIdentity, layout.Completeness, layout.Missing)
		}
	}
	baremetal := descriptorResolver(t, 32, func(plan *ResolvedScalarPlan) { plan.Profile = "baremetal-unknown" })
	if layout := baremetal.Resolve(descriptor("slice", "", "")); layout.Completeness != LayoutUnsupported {
		t.Errorf("slice on an unrecorded profile = %+v", layout)
	}
	// A different policy for the same identity never reuses the memoized layout.
	proven := r.Resolve(LayoutRequirement{TypeIdentity: "ref:int", Kind: LayoutDescriptor, Descriptor: "reference", ReferencePolicy: "proven"})
	dynamic := r.Resolve(LayoutRequirement{TypeIdentity: "ref:int", Kind: LayoutDescriptor, Descriptor: "reference", ReferencePolicy: "dynamic-epoch"})
	if proven.ID == dynamic.ID || proven.SizeBytes.Int64() != 8 || dynamic.SizeBytes.Int64() != 24 {
		t.Errorf("policy memoization: proven %v dynamic %v", proven.SizeBytes, dynamic.SizeBytes)
	}
}

// TestDescriptorRepresentationValidity: zero-length slices and empty arrays
// are valid; null data with a count, len beyond capacity, backing without an
// allocator and a null reference or domain are invalid; referenced bytes and
// epoch liveness stay unproven.
func TestDescriptorRepresentationValidity(t *testing.T) {
	r := descriptorResolver(t, 64, nil)
	words := func(values ...uint64) []byte {
		out := make([]byte, 8*len(values))
		for index, value := range values {
			for b := 0; b < 8; b++ {
				out[8*index+b] = byte(value >> (8 * b))
			}
		}
		return out
	}
	slice := r.Resolve(descriptor("slice", "", ""))
	array := r.Resolve(descriptor("dynamic-array", "", ""))
	proven := r.Resolve(descriptor("reference", "proven", ""))
	dynamic := r.Resolve(descriptor("reference", "dynamic-epoch", ""))
	raw := r.Resolve(descriptor("rawptr", "", ""))
	view := r.Resolve(descriptor("string-view", "", ""))
	owner := r.Resolve(descriptor("owner", "", ""))
	arena := r.Resolve(descriptor("arena", "", ""))
	domain := r.Resolve(descriptor("arena-domain", "", ""))
	for _, check := range []struct {
		label  string
		id     LayoutID
		bytes  []byte
		want   RepresentationVerdict
		reason string
	}{
		{"empty slice", slice.ID, words(0, 0), RepresentationValid, ""},
		{"slice null data", slice.ID, words(0, 2), RepresentationInvalid, "null data address with len 2"},
		{"slice beyond extent", slice.ID, words(0x1000, 1<<63), RepresentationInvalid, "maximum extent"},
		{"slice elements", slice.ID, words(0x1000, 2), RepresentationUnproven, "element bytes"},
		{"empty dynamic array", array.ID, words(0, 0, 0, 0), RepresentationValid, ""},
		{"len beyond capacity", array.ID, words(0x1000, 5, 4, 0x2000), RepresentationInvalid, "len 5 exceeds capacity 4"},
		{"backing without data", array.ID, words(0, 0, 4, 0x2000), RepresentationInvalid, "null data address with capacity 4"},
		{"backing without allocator", array.ID, words(0x1000, 1, 4, 0), RepresentationInvalid, "allocation context"},
		{"owned backing", array.ID, words(0x1000, 1, 4, 0x2000), RepresentationUnproven, "backing"},
		{"null proven reference", proven.ID, words(0), RepresentationInvalid, "null reference address"},
		{"proven reference", proven.ID, words(0x1000), RepresentationUnproven, "proof facts"},
		{"null domain", dynamic.ID, words(0x1000, 0, 7), RepresentationInvalid, "null invalidation-domain"},
		{"epoch reference", dynamic.ID, words(0x1000, 0x3000, 7), RepresentationUnproven, "current epoch"},
		{"null RawPtr", raw.ID, words(0), RepresentationValid, ""},
		{"empty StringView", view.ID, words(0, 0), RepresentationValid, ""},
		{"StringView null data", view.ID, words(0, 4), RepresentationInvalid, "null data address with byte_len 4"},
		{"StringView bytes", view.ID, words(0x1000, 4), RepresentationUnproven, "UTF-8"},
		{"null Owner", owner.ID, words(0, 0x3000), RepresentationInvalid, "null Owner payload address"},
		{"Owner without domain", owner.ID, words(0x1000, 0), RepresentationInvalid, "null ArenaDomain"},
		{"Owner", owner.ID, words(0x1000, 0x3000), RepresentationUnproven, "ownership authority"},
		{"default Arena", arena.ID, words(0, 0, 0, 0), RepresentationValid, ""},
		{"Arena cursor beyond capacity", arena.ID, words(0x1000, 9, 8, 0x2000), RepresentationInvalid, "cursor 9 exceeds capacity 8"},
		{"Arena backing without base", arena.ID, words(0, 0, 8, 0x2000), RepresentationInvalid, "null base address with capacity 8"},
		{"Arena backing without allocator", arena.ID, words(0x1000, 0, 8, 0), RepresentationInvalid, "allocation context"},
		{"Arena", arena.ID, words(0x1000, 4, 8, 0x2000), RepresentationUnproven, "ArenaDomain record"},
		{"ArenaDomain epoch", domain.ID, words(1 << 63), RepresentationValid, ""},
	} {
		expectVerdict(t, check.label, r.CheckRepresentation(check.id, check.bytes), check.want, check.reason)
	}
}
