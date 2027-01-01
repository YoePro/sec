package layout

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// SystemHeapContract identifies the provider contract over the allocator of a
// target's C runtime. It names no C runtime and no heap instance.
// Rules: rules/platform/target_profiles.md — § 41A(1).
const SystemHeapContract = "sec.system-heap.v1"

// HeapLinkage says how a program reaches its allocator. Storage may only be
// released through the same linkage and instance that provided it.
// Rules: rules/platform/target_profiles.md — § 41A(4).
type HeapLinkage string

// HeapLinkageShared is the one allocator instance of a shared C library.
const HeapLinkageShared HeapLinkage = "shared-library"

// HeapProvider is one record of the provider catalog, and the facts a plan
// freezes when it uses that record. Every fact is a value, so two records are
// the same binding exactly when they are equal. The zero value is no provider.
// Rules: rules/platform/target_profiles.md — §§ 41(7), 41A(1)-(5), (8)-(9).
type HeapProvider struct {
	Contract string
	// Revision changes with every change of the record.
	Revision uint32

	// What the record was qualified for.
	Triple, ABI string
	// Runtime is the C runtime, RuntimeSince its first compatible version.
	Runtime, RuntimeSince string
	// Toolchain is the kind of toolchain that binds the calls.
	Toolchain string

	// What the allocator can do. A record without individual reclamation is
	// not a system heap, so nothing may replace it by a bulk release.
	OwnedBytes, IndividualReclamation, NonrelocatingArenaChunks bool
	// Alignments are the powers of two up to MaximumAlignment, in bytes. The
	// allocator itself gives BlockAlignment; for more, the adapter asks for a
	// larger block and uses an aligned part of it.
	MaximumAlignment, BlockAlignment uint64
	// ExtentBits limits a request, overhead included, to 2^ExtentBits - 1
	// bytes. The limit itself is larger than the numbers that JSON readers
	// keep exactly, so a saved plan could not carry it.
	ExtentBits uint16
	// GuaranteedCapacity is false for a heap whose free space is unknown.
	GuaranteedCapacity bool
	// ConcurrentCalls permits calls from several ordinary threads at once. It
	// permits no concurrent use of what was allocated, and no call from an
	// interrupt, a signal handler or another prohibited context.
	ConcurrentCalls bool

	// How the calls are made.
	Allocate, Release string
	Library           string
	Linkage           HeapLinkage
	SizeBits          uint16
	PointerBits       uint16
	AddressSpace      uint32
	AdapterRevision   uint32
	// Qualification names the maintained evidence behind the record.
	Qualification string
}

// Present reports whether the plan has a provider.
// Rules: rules/platform/target_profiles.md — § 41(7).
func (provider HeapProvider) Present() bool { return provider != HeapProvider{} }

// Digest identifies the exact record. The encoding is the record's fields in
// their declared order, so it does not depend on the registry or the host.
// Rules: rules/platform/target_profiles.md — § 41A(1)-(2), (9).
func (provider HeapProvider) Digest() string {
	if !provider.Present() {
		return ""
	}
	encoded, _ := json.Marshal(provider)
	sum := sha256.Sum256(append([]byte("sec.heap-provider/1\n"), encoded...))
	return hex.EncodeToString(sum[:])
}

// Identity names the record: the contract, what it is bound to and its digest.
// Two bindings with one contract have different identities, so neither may
// release the other's storage.
// Rules: rules/platform/target_profiles.md — § 41A(1).
func (provider HeapProvider) Identity() string {
	if !provider.Present() {
		return ""
	}
	return fmt.Sprintf("%s/%s/%s-%s/r%d@%s", provider.Contract, provider.Triple, provider.Runtime, provider.RuntimeSince, provider.Revision, provider.Digest())
}

// Validate checks that a record states every fact a binding needs. A missing
// fact is never filled in from the compiler host or the operating system.
// Rules: rules/platform/target_profiles.md — §§ 41(8), 41A(2), (4)-(5), (9).
func (provider HeapProvider) Validate() error {
	missing := func(fact string) error {
		return fmt.Errorf("provider %q for %q states no valid %s", provider.Contract, provider.Triple, fact)
	}
	for _, fact := range []struct {
		name, value string
	}{
		{"contract", provider.Contract}, {"target", provider.Triple}, {"ABI", provider.ABI},
		{"C runtime", provider.Runtime}, {"C runtime version", provider.RuntimeSince}, {"toolchain", provider.Toolchain},
		{"allocation symbol", provider.Allocate}, {"release symbol", provider.Release}, {"library", provider.Library},
		{"linkage", string(provider.Linkage)}, {"qualification", provider.Qualification},
	} {
		if fact.value == "" {
			return missing(fact.name)
		}
	}
	switch {
	case provider.Revision == 0 || provider.AdapterRevision == 0:
		return missing("revision")
	case !provider.OwnedBytes || !provider.IndividualReclamation:
		return missing("individual reclamation of owned bytes")
	case !provider.NonrelocatingArenaChunks:
		return missing("growth that leaves live storage in place")
	case provider.MaximumAlignment == 0 || provider.MaximumAlignment&(provider.MaximumAlignment-1) != 0:
		return missing("maximum alignment")
	case provider.BlockAlignment == 0 || provider.BlockAlignment&(provider.BlockAlignment-1) != 0 || provider.BlockAlignment > provider.MaximumAlignment:
		return missing("block alignment")
	case provider.SizeBits == 0 || provider.SizeBits > 64 || provider.PointerBits == 0:
		return missing("size and pointer width")
	case provider.ExtentBits == 0 || provider.ExtentBits > provider.SizeBits:
		return missing("maximum extent")
	}
	return nil
}
