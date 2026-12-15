package layout

import (
	"math/big"
	"strings"
	"testing"
)

func validityResolver(t *testing.T, endian Endianness) *Resolver {
	t.Helper()
	plan := layoutTestPlan(64)
	plan.Endianness = endian
	alignments := testAlignments()
	alignments[StorageRepresentation{AddressStorage, 64}] = 8
	resolver, err := NewResolver(plan, alignments)
	if err != nil {
		t.Fatal(err)
	}
	return resolver
}

func expectVerdict(t *testing.T, label string, got RepresentationCheck, want RepresentationVerdict, reason string) {
	t.Helper()
	if got.Verdict != want || !strings.Contains(got.Reason, reason) {
		t.Errorf("%s = %+v; want %s containing %q", label, got, want, reason)
	}
}

// TestScalarRepresentationValidity covers P24-52: invalid bool, rune and enum
// bit patterns, named contracts and the all-zero pattern, which is valid only
// where the type's own domain contains it.
func TestScalarRepresentationValidity(t *testing.T) {
	r := validityResolver(t, LittleEndian)
	boolean := r.Resolve(scalar("bool", ScalarBool, 0, false))
	expectVerdict(t, "bool 0x01", r.CheckRepresentation(boolean.ID, []byte{1}), RepresentationValid, "")
	expectVerdict(t, "bool 0x02", r.CheckRepresentation(boolean.ID, []byte{2}), RepresentationInvalid, "0x02")
	expectVerdict(t, "bool 0xff", r.CheckRepresentation(boolean.ID, []byte{0xff}), RepresentationInvalid, "neither")
	rune := r.Resolve(scalar("rune", ScalarRune, 0, false))
	expectVerdict(t, "rune U+10FFFF", r.CheckRepresentation(rune.ID, []byte{0xff, 0xff, 0x10, 0}), RepresentationValid, "")
	expectVerdict(t, "rune surrogate", r.CheckRepresentation(rune.ID, []byte{0x00, 0xd8, 0, 0}), RepresentationInvalid, "0xD800")
	expectVerdict(t, "rune beyond", r.CheckRepresentation(rune.ID, []byte{0, 0, 0x11, 0}), RepresentationInvalid, "0x110000")
	for _, check := range []struct {
		requirement LayoutRequirement
		bytes       []byte
	}{
		{scalar("byte", ScalarByte, 8, false), []byte{0xff}}, {scalar("char", ScalarChar, 8, false), []byte{0x80}},
		{scalar("int16", ScalarSigned, 16, false), []byte{0xff, 0xff}}, {scalar("float32", ScalarFloat, 32, false), []byte{0xff, 0xff, 0xff, 0xff}},
		{scalar("decimal64", ScalarDecimal, 64, false), make([]byte, 16)},
	} {
		layout := r.Resolve(check.requirement)
		expectVerdict(t, check.requirement.TypeIdentity, r.CheckRepresentation(layout.ID, check.bytes), RepresentationValid, "")
	}

	int8Carrier := scalar("int8", ScalarSigned, 8, false)
	color := r.Resolve(LayoutRequirement{TypeIdentity: "main::Color", Kind: LayoutEnum, Carrier: &int8Carrier, EnumMembers: []EnumMemberRequirement{
		{Name: "Red", Value: big.NewInt(1)}, {Name: "Green", Value: big.NewInt(2)}, {Name: "Back", Value: big.NewInt(-1)},
	}})
	expectVerdict(t, "Color 2", r.CheckRepresentation(color.ID, []byte{2}), RepresentationValid, "")
	expectVerdict(t, "Color -1", r.CheckRepresentation(color.ID, []byte{0xff}), RepresentationValid, "")
	expectVerdict(t, "Color 3", r.CheckRepresentation(color.ID, []byte{3}), RepresentationInvalid, "discriminant 3")
	expectVerdict(t, "Color zero", r.CheckZeroRepresentation(color.ID), RepresentationInvalid, "discriminant 0")

	uint32Carrier := scalar("uint32", ScalarUnsigned, 32, false)
	wide32 := r.Resolve(LayoutRequirement{TypeIdentity: "main::Big", Kind: LayoutEnum, Carrier: &uint32Carrier, EnumMembers: []EnumMemberRequirement{{Name: "A", Value: big.NewInt(0x01020304)}}})
	expectVerdict(t, "little-endian enum", r.CheckRepresentation(wide32.ID, []byte{4, 3, 2, 1}), RepresentationValid, "")
	expectVerdict(t, "byte-swapped enum", r.CheckRepresentation(wide32.ID, []byte{1, 2, 3, 4}), RepresentationInvalid, "")
	be := validityResolver(t, BigEndian)
	bigBE := be.Resolve(LayoutRequirement{TypeIdentity: "main::Big", Kind: LayoutEnum, Carrier: &uint32Carrier, EnumMembers: []EnumMemberRequirement{{Name: "A", Value: big.NewInt(0x01020304)}}})
	expectVerdict(t, "big-endian enum", be.CheckRepresentation(bigBE.ID, []byte{1, 2, 3, 4}), RepresentationValid, "")

	int32Carrier := scalar("int32", ScalarSigned, 32, false)
	percent := r.Resolve(LayoutRequirement{TypeIdentity: "main::Percent", Kind: LayoutNamed, Carrier: &int32Carrier, Validity: "Range(0, 100)"})
	expectVerdict(t, "named contract", r.CheckZeroRepresentation(percent.ID), RepresentationUnproven, "P22")
	plain := r.Resolve(LayoutRequirement{TypeIdentity: "main::Flag", Kind: LayoutNamed, Carrier: &LayoutRequirement{TypeIdentity: "bool", Kind: LayoutScalar, Scalar: ScalarBool}})
	expectVerdict(t, "named bool 0x02", r.CheckRepresentation(plain.ID, []byte{2}), RepresentationInvalid, "0x02")

	expectVerdict(t, "wrong size", r.CheckRepresentation(rune.ID, []byte{0}), RepresentationUnproven, "exactly its size")
	expectVerdict(t, "zero bool", r.CheckZeroRepresentation(boolean.ID), RepresentationValid, "")
}

// TestAggregateAndDescriptorValidity: struct and array padding is ignored,
// every field and element is checked, and a string descriptor rejects a null
// data address with a nonzero length (the reference-metadata pattern
// available before the P24-24/P26 reference descriptors).
func TestAggregateAndDescriptorValidity(t *testing.T) {
	r := validityResolver(t, LittleEndian)
	pair := r.Resolve(LayoutRequirement{TypeIdentity: "main::Pair", Kind: LayoutStruct, Fields: []FieldRequirement{
		{Name: "flag", Requirement: scalar("bool", ScalarBool, 0, false)},
		{Name: "n", Requirement: scalar("int32", ScalarSigned, 32, false)},
	}})
	bytes := []byte{1, 0xaa, 0xbb, 0xcc, 7, 0, 0, 0}
	expectVerdict(t, "padding ignored", r.CheckRepresentation(pair.ID, bytes), RepresentationValid, "")
	bytes[0] = 9
	if got := r.CheckRepresentation(pair.ID, bytes); got.Verdict != RepresentationInvalid || got.Path != "main::Pair.flag" {
		t.Errorf("invalid field = %+v", got)
	}
	element := scalar("bool", ScalarBool, 0, false)
	flags := r.Resolve(LayoutRequirement{TypeIdentity: "array:fixed:3:bool", Kind: LayoutArray, Element: &element, Count: big.NewInt(3)})
	if got := r.CheckRepresentation(flags.ID, []byte{1, 0, 5}); got.Verdict != RepresentationInvalid || got.Path != "array:fixed:3:bool[2]" {
		t.Errorf("invalid element = %+v", got)
	}
	empty := r.Resolve(LayoutRequirement{TypeIdentity: "array:fixed:0:bool", Kind: LayoutArray, Element: &element, Count: big.NewInt(0)})
	expectVerdict(t, "N=0", r.CheckRepresentation(empty.ID, nil), RepresentationValid, "")

	text := r.Resolve(LayoutRequirement{TypeIdentity: "string", Kind: LayoutDescriptor, Descriptor: "string"})
	descriptor := func(data, length uint64) []byte {
		out := make([]byte, 16)
		for i := 0; i < 8; i++ {
			out[i], out[8+i] = byte(data>>(8*i)), byte(length>>(8*i))
		}
		return out
	}
	expectVerdict(t, "empty string", r.CheckZeroRepresentation(text.ID), RepresentationValid, "")
	expectVerdict(t, "null data", r.CheckRepresentation(text.ID, descriptor(0, 3)), RepresentationInvalid, "null data address")
	expectVerdict(t, "huge length", r.CheckRepresentation(text.ID, descriptor(0x1000, 1<<63)), RepresentationInvalid, "maximum extent")
	expectVerdict(t, "payload", r.CheckRepresentation(text.ID, descriptor(0x1000, 3)), RepresentationUnproven, "UTF-8")
	value := "on"
	mode := r.Resolve(LayoutRequirement{TypeIdentity: "main::Mode", Kind: LayoutEnum, Carrier: &LayoutRequirement{TypeIdentity: "string", Kind: LayoutDescriptor, Descriptor: "string"},
		EnumMembers: []EnumMemberRequirement{{Name: "On", Text: &value}}})
	expectVerdict(t, "string enum", r.CheckZeroRepresentation(mode.ID), RepresentationUnproven, "declared strings")
	expectVerdict(t, "string enum null data", r.CheckRepresentation(mode.ID, descriptor(0, 2)), RepresentationInvalid, "null data")

	unsupported := r.Resolve(LayoutRequirement{TypeIdentity: "ref:int32", Kind: LayoutDescriptor, Descriptor: "reference"})
	expectVerdict(t, "unresolved reference", r.CheckZeroRepresentation(unsupported.ID), RepresentationUnproven, "complete layout")
}

// TestTaggedUnionPayloadValidity covers P24-55: unit and mismatched payload
// alignment, tag checks, inactive-payload protection and the absence of an
// unproven niche optimization.
func TestTaggedUnionPayloadValidity(t *testing.T) {
	r := validityResolver(t, LittleEndian)
	boolean := scalar("bool", ScalarBool, 0, false)
	wide := scalar("int64", ScalarSigned, 64, false)
	shape := r.Resolve(LayoutRequirement{TypeIdentity: "main::Shape", Kind: LayoutVariant, Variants: []VariantRequirement{
		{Name: "Flag", Payload: &boolean}, {Name: "Count", Payload: &wide}, {Name: "Empty"},
	}})
	if !shape.Complete() || shape.SizeBytes.Int64() != 16 || shape.AlignBytes.Int64() != 8 || shape.Variants[0].Offset.Int64() != 8 || shape.Variants[2].Payload != 0 {
		t.Fatalf("Shape = %+v", shape)
	}
	value := make([]byte, 16)
	value[0], value[8] = 0, 1
	for i := 9; i < 16; i++ {
		value[i] = 0xee // bytes beyond the active bool payload are never interpreted
	}
	expectVerdict(t, "Flag(true)", r.CheckRepresentation(shape.ID, value), RepresentationValid, "")
	value[8] = 2
	if got := r.CheckRepresentation(shape.ID, value); got.Verdict != RepresentationInvalid || got.Path != "main::Shape.Flag" {
		t.Errorf("invalid active payload = %+v", got)
	}
	value[0] = 1 // the same bytes as an int64 payload are valid: inactive Flag bytes are not read as bool
	expectVerdict(t, "Count", r.CheckRepresentation(shape.ID, value), RepresentationValid, "")
	value[0] = 2
	expectVerdict(t, "Empty with garbage payload", r.CheckRepresentation(shape.ID, value), RepresentationValid, "")
	value[0] = 3
	expectVerdict(t, "undeclared tag", r.CheckRepresentation(shape.ID, value), RepresentationInvalid, "tag 3")
	value[1] = 0xff
	expectVerdict(t, "tag padding ignored", r.CheckRepresentation(shape.ID, append([]byte{2, 0xff}, value[2:]...)), RepresentationValid, "")

	// No niche: Option[bool] keeps an explicit tag although bool has 254
	// unused patterns; its zero pattern is tag 0 (Some) with payload false.
	option := r.Resolve(LayoutRequirement{TypeIdentity: "Option[bool]", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "Some", Payload: &boolean}, {Name: "None"}}})
	if !option.Complete() || option.SizeBytes.Int64() != 2 || option.Variants[0].Offset.Int64() != 1 || strings.Contains(option.Provenance, "niche") {
		t.Fatalf("Option[bool] = %+v", option)
	}
	expectVerdict(t, "Option zero", r.CheckZeroRepresentation(option.ID), RepresentationValid, "")
	expectVerdict(t, "Some(0x02)", r.CheckRepresentation(option.ID, []byte{0, 2}), RepresentationInvalid, "0x02")
	expectVerdict(t, "None(0x02)", r.CheckRepresentation(option.ID, []byte{1, 2}), RepresentationValid, "")
	expectVerdict(t, "bool-niche tag", r.CheckRepresentation(option.ID, []byte{2, 0}), RepresentationInvalid, "tag 2")
	unit := LayoutRequirement{TypeIdentity: "main::Unit", Kind: LayoutStruct}
	units := r.Resolve(LayoutRequirement{TypeIdentity: "Result[Unit,Unit]", Kind: LayoutVariant, Variants: []VariantRequirement{{Name: "Ok", Payload: &unit}, {Name: "Err", Payload: &unit}}})
	if !units.Complete() || units.SizeBytes.Int64() != 1 || units.AlignBytes.Int64() != 1 {
		t.Fatalf("unit payloads = %+v", units)
	}
	expectVerdict(t, "Err(unit)", r.CheckRepresentation(units.ID, []byte{1}), RepresentationValid, "")
}
