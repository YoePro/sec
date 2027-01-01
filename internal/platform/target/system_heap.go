package target

import (
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// systemHeapRecords is the catalog of qualified bindings of the system-heap
// provider. A target gets a record only after its binding was qualified on the
// target itself (TestSystemHeapQualification); being a hosted system, or using
// a C library that is known elsewhere, is no qualification. A target without a
// record has an unknown heap, so allocation there is never assumed to work.
//
// x86_64-pc-linux-gnu: size_t and pointers have 64 bits (System V psABI,
// AMD64 supplement § 3.1.2). glibc returns blocks that are aligned to 16 bytes,
// refuses requests above PTRDIFF_MAX since version 2.30, returns null when it
// fails, and may be called from several threads (glibc manual, "Malloc
// Examples" and "Aligned Memory Blocks"). The adapter gives every stronger
// alignment that the layout admits, up to 2^32 bytes (layout.md § 28(2)).
//
// Rules: rules/platform/target_profiles.md — § 41A(1)-(5), (8)-(9).
var systemHeapRecords = []layout.HeapProvider{{
	Contract: layout.SystemHeapContract, Revision: 2,
	Triple: "x86_64-pc-linux-gnu", ABI: "gnu", Runtime: "glibc", RuntimeSince: "2.30", Toolchain: "clang-gnu-elf",
	OwnedBytes: true, IndividualReclamation: true, NonrelocatingArenaChunks: true,
	MaximumAlignment: 1 << 32, BlockAlignment: 16, ExtentBits: 63, ConcurrentCalls: true,
	Allocate: "malloc", Release: "free", Library: "libc.so.6", Linkage: layout.HeapLinkageShared,
	SizeBits: 64, PointerBits: 64, AdapterRevision: 2,
	Qualification: "TestSystemHeapQualification/2 linux-amd64 native",
}}

// incompatibleSystemHeaps names the targets whose allocator is known not to
// keep the contract, and why. Their heap is unsupported, not unknown.
// Rules: rules/platform/target_profiles.md — § 41A(2).
var incompatibleSystemHeaps = map[string]string{}

// maximumLayoutAlignment is the strongest alignment a stored type can have on a
// target with pointers of this width.
// Rules: rules/memory/layout.md — § 28(2); rules/platform/target_profiles.md — § 41A(5).
func maximumLayoutAlignment(pointerWidth uint16) uint64 { return 1 << min(32, pointerWidth-2) }

// systemHeapCatalogs makes each record the default hosted provider of exactly
// its own target.
// Rules: rules/platform/target_profiles.md — §§ 41(4)-(5), 41A(2)-(3).
func systemHeapCatalogs(records []layout.HeapProvider) map[string][]AllocationProvider {
	catalogs := map[string][]AllocationProvider{}
	for _, record := range records {
		catalogs[record.Triple] = append(catalogs[record.Triple], AllocationProvider{
			ID: record.Contract, Modes: []string{"hosted"}, Default: true,
			Provenance: "provider catalog " + record.Identity() + ", qualified by " + record.Qualification, Heap: record,
		})
	}
	return catalogs
}

// verifyHeapBinding checks that a record belongs to the target that uses it.
// The entry of another target, ABI or data model is refused. The adapter passes
// a target-sized unsigned integer, so the C size_t has to have that width.
// Rules: rules/platform/target_profiles.md — § 41A(1), (4).
func (definition Definition) verifyHeapBinding(heap layout.HeapProvider) error {
	if !heap.Present() {
		return nil
	}
	if err := heap.Validate(); err != nil {
		return diagnostics.PlatformErrorf(diagnostics.RegistryDefinitionError, "%w", err)
	}
	if heap.Triple != definition.LLVMTriple || heap.ABI != definition.ABI || heap.PointerBits != definition.PointerWidthBits ||
		heap.SizeBits != definition.PointerWidthBits {
		return diagnostics.PlatformErrorf(diagnostics.RegistryDefinitionError, "provider %s is bound to %s with ABI %s, %d-bit pointers and %d-bit sizes, not to target %s with ABI %s",
			heap.Contract, heap.Triple, heap.ABI, heap.PointerBits, heap.SizeBits, definition.LLVMTriple, definition.ABI)
	}
	if admitted := maximumLayoutAlignment(definition.PointerWidthBits); heap.MaximumAlignment < admitted {
		return diagnostics.PlatformErrorf(diagnostics.RegistryDefinitionError, "provider %q aligns to %d bytes, but a type for %s may ask for %d", heap.Contract, heap.MaximumAlignment, definition.LLVMTriple, admitted)
	}
	return nil
}

// ActiveHeap is the system heap that the program may allocate from, zero when
// the profile does not enable allocation. A provider that is only named
// enables nothing.
// Rules: rules/platform/target_profiles.md — §§ 41(3), 41A(3).
func (resolved ResolvedTargetProfile) ActiveHeap() layout.HeapProvider {
	if resolved.AllocationActivation != layout.AllocationEnabled {
		return layout.HeapProvider{}
	}
	return resolved.Heap
}

// WithProfile gives a plan what its resolved profile permits: the capabilities,
// the heap and the allocation facts that every later stage reads.
// Rules: rules/platform/target_profiles.md — §§ 23, 31, 41(7), 41A(10).
func (definition Definition) WithProfile(plan layout.ResolvedScalarPlan, profile ResolvedTargetProfile) layout.ResolvedScalarPlan {
	plan.Capabilities, plan.Heap = profile.Capabilities, profile.ActiveHeap()
	plan.Allocation = definition.allocationFacts(profile)
	return plan
}

// allocationFacts projects the allocation of a resolved profile. A profile that
// would allocate on a target without a qualified provider is unresolved, with
// the reason, and is not the same as a profile that forbids allocation.
// Rules: rules/platform/target_profiles.md — §§ 3, 31, 41(3), 41A(2), (10).
func (definition Definition) allocationFacts(profile ResolvedTargetProfile) layout.AllocationCapabilities {
	facts := layout.UnresolvedAllocation(profile.AllocationPolicy)
	facts.DynamicAllocation.Availability, facts.FromBaseline = profile.AllocationAvailability, profile.PolicyFromBaseline
	if profile.PolicyFromBaseline && profile.AllocationActivation != layout.AllocationEnabled {
		facts.Missing = "has no qualified heap provider"
		if reason := incompatibleSystemHeaps[definition.LLVMTriple]; reason != "" {
			facts.Missing = "has a heap that cannot be used: " + reason
		}
		if profile.AllocationPolicy != "noalloc" {
			return facts
		}
	}
	facts.ProfileKnown = true
	facts.DynamicAllocation.Activation = profile.AllocationActivation
	facts.ContextProvider = profile.AllocationContextKind
	if profile.AllocationActivation == layout.AllocationEnabled {
		facts.Provider = profile.ProviderIdentity
		if facts.ContextProvider == layout.AllocationSuppliedContext {
			facts.FixedOrSuppliedArenaContext = facts.DynamicAllocation
		}
	}
	return facts
}

// BindTestHeap gives a target a heap that a Go test links into its program, and
// returns the function that takes it away. The binding has the adapter of a
// qualified record but its own identity, which says that nobody qualified it. It
// works only inside a Go test, so no manifest, option or environment of the
// compiler can reach it. The caller makes sure that no plan is resolved while
// the binding changes.
// Rules: rules/platform/target_profiles.md — § 41A(10).
func BindTestHeap(platform Target) (release func(), err error) {
	if !testing.Testing() {
		return nil, diagnostics.PlatformErrorf(diagnostics.InvalidConfiguration, "a test heap exists only in a Go test")
	}
	definition, found := Find(platform)
	if !found {
		return nil, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "%s/%s is not a registered target", platform.OS, platform.Arch)
	}
	previous, present := allocationProviderCatalogs[definition.LLVMTriple]
	width := definition.PointerWidthBits
	record := layout.HeapProvider{
		Contract: layout.SystemHeapContract, Revision: 1,
		Triple: definition.LLVMTriple, ABI: definition.ABI, Runtime: "test-heap", RuntimeSince: "1", Toolchain: "test",
		OwnedBytes: true, IndividualReclamation: true, NonrelocatingArenaChunks: true,
		MaximumAlignment: maximumLayoutAlignment(width), BlockAlignment: uint64(width) / 4, ExtentBits: width - 1,
		Allocate: "malloc", Release: "free", Library: "libc.so.6", Linkage: layout.HeapLinkageShared,
		SizeBits: width, PointerBits: width, AdapterRevision: 2,
		Qualification: "none: bound by a test",
	}
	if err := definition.verifyHeapBinding(record); err != nil {
		return nil, err
	}
	allocationProviderCatalogs[definition.LLVMTriple] = systemHeapCatalogs([]layout.HeapProvider{record})[definition.LLVMTriple]
	return func() {
		delete(allocationProviderCatalogs, definition.LLVMTriple)
		if present {
			allocationProviderCatalogs[definition.LLVMTriple] = previous
		}
	}, nil
}
