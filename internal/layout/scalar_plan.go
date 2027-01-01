// Package layout contains target-resolved representation facts shared by
// frontend-neutral IR emission and later compiler stages.
package layout

import "fmt"

type Endianness string

const (
	LittleEndian Endianness = "little"
	BigEndian    Endianness = "big"
)

// ResolvedScalarPlan is the authoritative scalar subset of a CompilationPlan.
// Consumers must not derive these facts again from architecture spellings.
type ResolvedScalarPlan struct {
	BoundedMemory    BoundedMemoryFacts        // target_profiles.md §41B
	Ownership        OwnershipBookkeepingFacts // target_profiles.md §41C
	TargetOS         string
	TargetArch       string
	LLVMTriple       string
	ABI              string
	Profile          string
	PointerWidthBits uint16
	Endianness       Endianness
	// CPU is the processor whose instructions generated code may require.
	// Rules: rules/platform/platform_model.md §§ 6, 9.
	CPU CPUModel
	// CABI is the target's resolved C ABI data model. It is empty for targets
	// that supply no C ABI, in which case c:: types cannot be resolved.
	CABI CABIModel
	// References is the reference policy; its zero value is the canonical
	// 64-bit logical epoch on every target (reference_policy.go).
	References ResolvedReferencePolicy
	// Atomics carries the immutable concrete-operation capability subset of the
	// selected plan. Zero means unresolved, never host-derived support.
	// Rules: rules/concurrency/atomics.md — §37; atomic_capabilities.go.
	Atomics AtomicCapabilities
	// IPC holds granular complete-family facts; zero means Unknown.
	// Rules: rules/concurrency/ipc.md §§118–124.
	IPC IPCCapabilities
	// Mutex carries independent ordinary lock contracts, never IPC support.
	// Rules: rules/concurrency/mutex.md §§27,60.
	Mutex MutexCapabilities
	// PhysicalThreads carries the selected physical execution identity contract.
	// Rules: rules/concurrency/cancellation.md §24.
	PhysicalThreads PhysicalThreadCapabilities
	// Channels carries exact optional-feature combinations and sender bounds.
	// Rules: rules/concurrency/channels.md §§6,56.
	Channels ChannelCapabilities
	// Scheduling declares independent runtime features and resource bounds.
	// Rules: rules/concurrency/scheduling.md §§46–48.
	Scheduling SchedulingCapabilities
	// Capabilities is the profile's baseline matrix resolved for this target;
	// zero means that no profile was resolved. JSON plan identities omit it and
	// the runtime and execution fingerprints carry it.
	// Rules: rules/platform/target_profiles.md §§ 6, 30, 31.
	Capabilities ProfileCapabilities `json:"-"`
	// Heap is the provider that serves heap allocation, zero when the plan has
	// none. JSON plan identities omit it, and the memory, runtime and link
	// fingerprints carry its record.
	// Rules: rules/platform/target_profiles.md §§ 41(7), 41A(4), (9).
	Heap HeapProvider `json:"-"`
	// Allocation is what the resolved profile says about allocation; zero means
	// that no profile was resolved. JSON plan identities omit it, and the memory
	// fingerprint carries it.
	// Rules: rules/platform/target_profiles.md §§ 31, 41(7), 41A(10).
	Allocation AllocationCapabilities `json:"-"`
	// Float is the binary floating-point contract (P20 § 83); zero is Unknown.
	Float FloatCapabilities
	// Alignments are the target's typed scalar alignment facts (MD-141),
	// normalized from its verified data layout; nil means unresolved, so
	// every dependent layout stays incomplete instead of guessed. They are
	// derived from LLVMTriple, so JSON plan identities omit them; the layout
	// fingerprint carries their canonical form (plan_fingerprints.go).
	Alignments ScalarAlignments `json:"-"`
	// AtomicAlignments are the target's verified minimum alignments of atomic
	// storage per IntegerStorage representation (MD-095; layout.md § 47.6).
	// A fact only raises the natural alignment; nil or a missing entry leaves
	// every Atomic[T] layout over that representation incomplete. They join
	// the layout key and the layout fingerprint.
	AtomicAlignments ScalarAlignments `json:"-"`
	// DataLayout is the maintained LLVM data-layout string the Alignments
	// were normalized from, so native lowering applies the same verified
	// facts (layout.md § 47.5); empty when the target has none. Derived from
	// LLVMTriple, so JSON plan identities omit it.
	DataLayout string `json:"-"`
	// AddressDomains are the target-supplied hardware address domains, in
	// canonical order (MD-111 §§ 1(6)-1(7); address_domains.go).
	AddressDomains []AddressDomain
}

// Validate rejects incomplete scalar facts, inconsistent C ABI/reference
// policies and atomic/IPC capability snapshots bound to a different plan.
// Rules: rules/memory/layout.md — §5; rules/platform/abi.md — §19;
// rules/memory/reference_model.md — §§33–34;
// rules/memory/arena.md — §39(4),(7),(9) (MD-140 Arena policy).
// rules/concurrency/atomics.md — §37(1–5); rules/concurrency/ipc.md — §§118–124.
// rules/concurrency/mutex.md — §§27,60 (target/profile lock contracts).
// rules/concurrency/cancellation.md — §24 (physical-thread identity contract).
// rules/concurrency/scheduling.md — §47 (scheduler declaration binding).
func (p ResolvedScalarPlan) Validate() error {
	if p.TargetOS == "" || p.TargetArch == "" {
		return fmt.Errorf("scalar plan requires target OS and architecture")
	}
	if p.PointerWidthBits != 32 && p.PointerWidthBits != 64 {
		return fmt.Errorf("scalar plan pointer width must be 32 or 64, got %d", p.PointerWidthBits)
	}
	if p.Endianness != LittleEndian && p.Endianness != BigEndian {
		return fmt.Errorf("scalar plan endianness must be little or big, got %q", p.Endianness)
	}
	if err := p.CABI.Validate(); err != nil {
		return err
	}
	if _, err := p.References.ResolveArenaEpochPolicy(); err != nil {
		return err
	}
	if p.CABI.Defined() && p.CABI.PointerWidthBits != p.PointerWidthBits {
		return fmt.Errorf("C ABI model %s pointer width %d does not match target pointer width %d", p.CABI.Name, p.CABI.PointerWidthBits, p.PointerWidthBits)
	}
	if err := p.Atomics.validateFor(p); err != nil {
		return err
	}
	if err := validateAtomicAlignments(p.AtomicAlignments); err != nil {
		return err
	}
	if err := p.IPC.validateFor(p); err != nil {
		return err
	}
	if err := p.Mutex.validateFor(p); err != nil {
		return err
	}
	if err := p.PhysicalThreads.validateFor(p); err != nil {
		return err
	}
	if err := p.Channels.validateFor(p); err != nil {
		return err
	}
	if err := p.Scheduling.validateFor(p); err != nil {
		return err
	}
	return validateAddressDomains(p.AddressDomains)
}
