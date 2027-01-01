package sema

import (
	"strings"
	"testing"

	"sec/internal/layout"
)

// ipcAtomicValueTestPlan supplies synthetic complete-family evidence and
// alignment facts; these fixtures never qualify any registered real target.
// Rules: rules/concurrency/ipc.md — §§118,121-124,139.
func ipcAtomicValueTestPlan(t *testing.T, width uint16) layout.ResolvedScalarPlan {
	t.Helper()
	p := layout.ResolvedScalarPlan{TargetOS: "test", TargetArch: "fixture", LLVMTriple: "test-fixture", ABI: "test", Profile: "hosted", Allocation: layout.AssumedAllocation("hosted"), PointerWidthBits: width, Endianness: layout.LittleEndian,
		Alignments: layout.ScalarAlignments{}, AtomicAlignments: layout.ScalarAlignments{}}
	var capabilities []layout.IPCCapability
	for _, bits := range []uint16{8, 16, 32, 64, 128, 256} {
		representation := layout.StorageRepresentation{Class: layout.IntegerStorage, WidthBits: bits}
		p.Alignments[representation] = uint64(bits / 8)
		p.AtomicAlignments[representation] = uint64(bits / 8)
		capabilities = append(capabilities, layout.IPCCapability{Requirement: layout.IPCRequirement{Family: layout.IPCAtomicRepresentation, WidthBits: bits}, Availability: layout.IPCSupported, Provenance: "synthetic complete lock-free process-shared family"})
	}
	p, err := p.WithIPCCapabilities(capabilities)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestIPCAtomicValueDerivation retains nominal identities and contracts while
// sharing the ordinary atomic scalar classification and exact storage query.
// Rules: rules/concurrency/ipc.md — §§7.3,83-85,121; atomics.md — §37A.
func TestIPCAtomicValueDerivation(t *testing.T) {
	a, errors := analyzeSourceWithAnalyzer(t, `module main
type Count uint64
type Nested Count
type Bounded uint64 range 0..100
enum State uint16 { Idle, Running }
type NamedState State
type Tagged[T] uint64
type Concrete Tagged[int]
enum GenericState[T] uint16 { Idle, Running }
type ConcreteState GenericState[int]
type Pointer RawPtr[byte]
type NestedPointer Pointer
type Borrow ref uint64
type Payload struct { value: uint64, }
enum Text string { Value = "value" }
`)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, width := range []uint16{32, 64} {
		plan := ipcAtomicValueTestPlan(t, width)
		for _, name := range []string{"bool", "byte", "int8", "uint8", "int16", "uint16", "int32", "uint32", "int64", "uint64", "int128", "uint128", "int", "uint", "Count", "Nested", "Bounded", "State", "NamedState", "Concrete", "ConcreteState"} {
			fact := ResolveIPCAtomicValue(a.Types()[name], &plan)
			if !fact.SemanticEligible || fact.Availability != layout.IPCSupported || fact.Identity.SemanticTypeID == "" || fact.Identity.CarrierTypeID == "" || fact.Reason != "" {
				t.Fatalf("%s / %d: %+v", name, width, fact)
			}
			if (name == "int" || name == "uint") && fact.Requirement.WidthBits != width {
				t.Fatal(name, fact)
			}
			if fact.Access.SizeBytes*8 != uint64(fact.Requirement.WidthBits) || fact.Capability.Provenance == "" {
				t.Fatal(fact)
			}
		}
		base := ResolveIPCAtomicValue(a.Types()["uint64"], &plan)
		named := ResolveIPCAtomicValue(a.Types()["Count"], &plan)
		if base.Identity.SemanticTypeID == named.Identity.SemanticTypeID || base.Identity.CarrierTypeID != named.Identity.CarrierTypeID {
			t.Fatal("nominal identity collapsed", base, named)
		}
		for _, name := range []string{"Pointer", "NestedPointer", "Borrow", "Payload", "Text", "string", "float64", "decimal", "rune", "char"} {
			fact := ResolveIPCAtomicValue(a.Types()[name], &plan)
			if fact.SemanticEligible || fact.Availability != layout.IPCUnsupported || fact.Reason == "" {
				t.Fatal(name, fact)
			}
		}
		if !atomicElementTypeSupported(a.Types()["NestedPointer"]) {
			t.Fatal("ordinary pointer atomic eligibility was changed")
		}
		if generic := ResolveIPCAtomicValue(a.Types()["Tagged"], &plan); generic.Availability != layout.IPCUnknown || !generic.Identity.Symbolic {
			t.Fatal("generic template gained concrete support", generic)
		}
	}
}

// TestIPCAtomicValueRequiresEvidence keeps unknown proofs and explicit denials
// distinct, without inheriting support from another width or ordinary atomics.
// Rules: rules/concurrency/ipc.md — §§7.3,121-124,139; layout.md — §47.6.
func TestIPCAtomicValueRequiresEvidence(t *testing.T) {
	typ := builtinType("uint64")
	for _, missing := range []string{"plan", "alignment", "atomic-alignment", "IPC", "ordinary-only", "other-width", "invalid-plan"} {
		plan := ipcAtomicValueTestPlan(t, 64)
		pointer := &plan
		switch missing {
		case "plan":
			pointer = nil
		case "alignment":
			plan.Alignments = nil
		case "atomic-alignment":
			plan.AtomicAlignments = nil
		case "IPC":
			plan.IPC = layout.IPCCapabilities{}
		case "ordinary-only":
			plan.IPC = layout.IPCCapabilities{}
			var err error
			plan, err = plan.WithAtomicCapabilities([]layout.AtomicCapability{{
				Key: layout.AtomicCapabilityKey{CarrierTypeID: AtomicValueTypeIdentity(typ).CarrierTypeID,
					Representation: layout.StorageRepresentation{Class: layout.IntegerStorage, WidthBits: 64}, SizeBytes: 8, AlignmentBytes: 8,
					Operation: "Load", Order: "SeqCst", Context: layout.AtomicContextThread},
				Availability: layout.AtomicSupported, Provenance: "ordinary atomic fixture only",
				Implementation: layout.AtomicImplementation{Kind: layout.AtomicCompilerIntrinsic, Identity: "fixture-load"},
			}})
			if err != nil {
				t.Fatal(err)
			}
		case "other-width":
			plan.IPC = layout.IPCCapabilities{}
			var err error
			plan, err = plan.WithIPCCapabilities([]layout.IPCCapability{{Requirement: layout.IPCRequirement{Family: layout.IPCAtomicRepresentation, WidthBits: 32}, Availability: layout.IPCSupported, Provenance: "32-bit fixture only"}})
			if err != nil {
				t.Fatal(err)
			}
		case "invalid-plan":
			plan.PointerWidthBits = 0
		}
		fact := ResolveIPCAtomicValue(typ, pointer)
		if !fact.SemanticEligible || fact.Availability != layout.IPCUnknown || fact.Reason == "" {
			t.Fatal(missing, fact)
		}
	}
	plan := ipcAtomicValueTestPlan(t, 64)
	plan.IPC = layout.IPCCapabilities{}
	var err error
	plan, err = plan.WithIPCCapabilities([]layout.IPCCapability{{Requirement: layout.IPCRequirement{Family: layout.IPCAtomicRepresentation, WidthBits: 64}, Availability: layout.IPCUnsupported, Provenance: "fixture profile", Reason: "no process-shared lock-free implementation"}})
	if err != nil {
		t.Fatal(err)
	}
	fact := ResolveIPCAtomicValue(typ, &plan)
	if !fact.SemanticEligible || fact.Availability != layout.IPCUnsupported || fact.Reason != "no process-shared lock-free implementation" {
		t.Fatal(fact)
	}
	fact.Capability.Provenance = "corrupt"
	if ResolveIPCAtomicValue(typ, &plan).Capability.Provenance != "fixture profile" {
		t.Fatal("fact aliases selected plan")
	}
	if generic := ResolveIPCAtomicValue(Type{Name: "T", Kind: GenericType}, &plan); generic.Availability != layout.IPCUnknown || !generic.Identity.Symbolic {
		t.Fatal(generic)
	}
	if raw := ResolveIPCAtomicValue(Type{Name: "RawPtr", Kind: RawPtrType, TypeArgs: []Type{{Name: "T", Kind: GenericType}}}, &plan); raw.Availability != layout.IPCUnsupported || !strings.Contains(raw.Reason, "process-local") {
		t.Fatal(raw)
	}
}
