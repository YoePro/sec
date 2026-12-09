package abi

import (
	"math"
	"reflect"
	"testing"
)

// directArgument supplies synthetic model facts, not a platform classification.
// Rules: rules/platform/abi.md — §§9–10; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
func directArgument() ABIArgSpec {
	return ABIArgSpec{Kind: Direct, Position: SourcePosition{CallableIdentity: "test-callable", Kind: ParameterPosition, Index: 2}, AlignmentBytes: 8,
		Parts: []ABIValuePartSpec{
			{Class: IntegerClass, WidthBits: 64, AlignmentBytes: 8, Extension: SignExtension, SemanticFieldPath: []uint32{0}, Attributes: []TransportAttribute{{Name: "test-part", Value: "x"}}},
			{Class: FloatingClass, OffsetBits: 64, WidthBits: 64, AlignmentBytes: 8, Extension: NoExtension, CoercionIdentity: "test-coercion", SemanticFieldPath: []uint32{1}},
		}, Attributes: []TransportAttribute{{Name: "test-transport", Value: "yes"}}, Provenance: "synthetic classifier rule"}
}

// TestABIArgumentTransportForms distinguishes direct split values, indirect
// parameters/returns and explicitly justified no-transport classification.
// Rules: rules/platform/abi.md — §§8–14; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
func TestABIArgumentTransportForms(t *testing.T) {
	direct := directArgument()
	indirect := ABIArgSpec{Kind: Indirect, Position: direct.Position, AlignmentBytes: 16, Indirect: &IndirectTransport{Role: ArgumentTemporary, CopyIn: true}, Provenance: "synthetic indirect rule"}
	returned := indirect
	returned.Position.Kind = ReturnPosition
	returned.Position.Index = 0
	returned.Indirect = &IndirectTransport{Role: ReturnStorage, CopyOut: true}
	ignored := ABIArgSpec{Kind: Ignore, Position: direct.Position, Provenance: "synthetic zero transport rule"}
	vararg := directArgument()
	vararg.Position.Kind = VarArgPosition
	vararg.Parts[0].Extension = ZeroExtension
	for _, spec := range []ABIArgSpec{direct, indirect, returned, ignored, vararg} {
		info, err := NewABIArgInfo(spec)
		if err != nil {
			t.Fatal(err)
		}
		got, err := info.Snapshot()
		if err != nil || !reflect.DeepEqual(got, spec) {
			t.Fatalf("classification changed: %#v / %#v: %v", got, spec, err)
		}
	}
	for _, class := range []MachineClass{VectorClass, MemoryClass, OtherMachineClass} {
		part := direct.Parts[0]
		part.Class = class
		part.Extension = NoExtension
		if class == OtherMachineClass {
			part.ModelClass = "test-resource-class"
		}
		if _, err := NewABIValuePart(part); err != nil {
			t.Fatal(err)
		}
	}
}

// TestABIArgumentSnapshotsAreDetached freezes every nested input and snapshot,
// including indirect storage, parts, field paths and both attribute levels.
// Rules: rules/mlir/packages/sec-mlir-dialect_package25.md — §33 immutable records.
func TestABIArgumentSnapshotsAreDetached(t *testing.T) {
	input := directArgument()
	want := cloneABIArgSpec(input)
	info, err := NewABIArgInfo(input)
	if err != nil {
		t.Fatal(err)
	}
	part, err := NewABIValuePart(input.Parts[0])
	if err != nil {
		t.Fatal(err)
	}
	input.Parts[0].SemanticFieldPath[0] = 99
	input.Parts[0].Attributes[0].Value = "changed"
	input.Attributes[0].Value = "changed"
	input.Parts[1].WidthBits = 1
	snapshot, _ := info.Snapshot()
	snapshot.Parts[0].SemanticFieldPath[0] = 100
	snapshot.Parts[0].Attributes[0].Name = "changed"
	snapshot.Attributes[0].Name = "changed"
	got, _ := info.Snapshot()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("frozen argument mutated: %#v", got)
	}
	partSnapshot, _ := part.Snapshot()
	partSnapshot.SemanticFieldPath[0] = 100
	partSnapshot.Attributes[0].Value = "changed"
	again, _ := part.Snapshot()
	if !reflect.DeepEqual(again, want.Parts[0]) {
		t.Fatal("frozen part mutated")
	}
	indirect := ABIArgSpec{Kind: Indirect, Position: want.Position, AlignmentBytes: 8, Indirect: &IndirectTransport{Role: ArgumentTemporary, CopyIn: true}, Provenance: "test-rule"}
	frozen, _ := NewABIArgInfo(indirect)
	indirect.Indirect.CopyIn = false
	snapshot, _ = frozen.Snapshot()
	snapshot.Indirect.Role = ReturnStorage
	retained, _ := frozen.Snapshot()
	if !retained.Indirect.CopyIn || retained.Indirect.Role != ArgumentTemporary {
		t.Fatal("indirect storage mutated")
	}
}

// TestABIArgumentRejectsMalformedRecords rejects unresolved/mixed transport
// without publishing a usable classification or assuming a target default.
// Rules: rules/platform/abi.md — §§8–14; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
func TestABIArgumentRejectsMalformedRecords(t *testing.T) {
	changes := []func(*ABIArgSpec){
		func(s *ABIArgSpec) { s.Kind = "unknown" }, func(s *ABIArgSpec) { s.Position.CallableIdentity = "" },
		func(s *ABIArgSpec) { s.Position.Kind = "unknown" }, func(s *ABIArgSpec) { s.Position.Kind = ReturnPosition; s.Position.Index = 1 },
		func(s *ABIArgSpec) { s.Provenance = "" }, func(s *ABIArgSpec) { s.AlignmentBytes = 0 }, func(s *ABIArgSpec) { s.AlignmentBytes = 3 },
		func(s *ABIArgSpec) { s.Parts = nil }, func(s *ABIArgSpec) { s.Indirect = &IndirectTransport{Role: ArgumentTemporary} },
		func(s *ABIArgSpec) { s.Attributes = append(s.Attributes, s.Attributes[0]) }, func(s *ABIArgSpec) { s.Attributes[0].Name = "" },
		func(s *ABIArgSpec) { s.Kind = Ignore },
		func(s *ABIArgSpec) { s.Kind = Indirect },
	}
	for i, change := range changes {
		spec := directArgument()
		change(&spec)
		info, err := NewABIArgInfo(spec)
		if err == nil {
			t.Fatalf("malformed record %d accepted", i)
		}
		if _, err := info.Snapshot(); err == nil {
			t.Fatal("failed constructor published classification")
		}
	}
	for _, spec := range []ABIArgSpec{
		{Kind: Indirect, Position: SourcePosition{CallableIdentity: "f", Kind: ParameterPosition}, AlignmentBytes: 8, Indirect: &IndirectTransport{Role: ReturnStorage}, Provenance: "test"},
		{Kind: Indirect, Position: SourcePosition{CallableIdentity: "f", Kind: ReturnPosition}, AlignmentBytes: 8, Indirect: &IndirectTransport{Role: ArgumentTemporary}, Provenance: "test"},
		{Kind: Indirect, Position: SourcePosition{CallableIdentity: "f", Kind: ReturnPosition}, AlignmentBytes: 8, Indirect: &IndirectTransport{}, Provenance: "test"},
	} {
		if _, err := NewABIArgInfo(spec); err == nil {
			t.Fatal("wrong indirect position/role accepted")
		}
	}
	if _, err := (ABIArgInfo{}).Snapshot(); err == nil {
		t.Fatal("zero argument accepted")
	}
	if _, err := (ABIValuePart{}).Snapshot(); err == nil {
		t.Fatal("zero part accepted")
	}
}

// TestABIValuePartValidation checks exact bit ranges and model transport facts,
// permitting bit offsets and overlapping pieces instead of guessing layout.
// Rules: rules/platform/abi.md — §§10,14–15; rules/mlir/packages/sec-mlir-dialect_package25.md — §12.
func TestABIValuePartValidation(t *testing.T) {
	changes := []func(*ABIValuePartSpec){
		func(p *ABIValuePartSpec) { p.WidthBits = 0 }, func(p *ABIValuePartSpec) { p.OffsetBits = math.MaxUint64 },
		func(p *ABIValuePartSpec) { p.AlignmentBytes = 3 }, func(p *ABIValuePartSpec) { p.Class = "register-r0" },
		func(p *ABIValuePartSpec) { p.Extension = "unknown" }, func(p *ABIValuePartSpec) { p.Class = FloatingClass },
		func(p *ABIValuePartSpec) { p.ModelClass = "unexpected" }, func(p *ABIValuePartSpec) { p.Class = OtherMachineClass; p.Extension = NoExtension },
		func(p *ABIValuePartSpec) { p.CoercionIdentity = " invalid" }, func(p *ABIValuePartSpec) { p.Attributes = append(p.Attributes, p.Attributes[0]) },
	}
	for i, change := range changes {
		spec := directArgument().Parts[0]
		change(&spec)
		part, err := NewABIValuePart(spec)
		if err == nil {
			t.Fatalf("bad part %d accepted", i)
		}
		if _, err := part.Snapshot(); err == nil {
			t.Fatal("bad part published")
		}
	}
	spec := directArgument()
	spec.Parts[1].OffsetBits = 1
	if _, err := NewABIArgInfo(spec); err != nil {
		t.Fatalf("generic record validator imposed field disjointness/alignment: %v", err)
	}
}
