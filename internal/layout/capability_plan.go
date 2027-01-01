package layout

import "maps"

// capabilityPlanBase binds independent capability tables to the same complete
// scalar/profile contract without nesting tables into one another. Each table
// has its own semantic facts; neither ordinary atomic support nor IPC support
// establishes the other. Address-domain slices and scalar alignment maps are
// detached so mutating a caller's plan cannot rewrite frozen proof bindings.
// Rules: rules/concurrency/ipc.md §118; rules/concurrency/atomics.md §37;
// rules/platform/target_profiles.md §§29–31.
// rules/concurrency/mutex.md §60 (independent ordinary lock contracts).
// rules/concurrency/cancellation.md §24 (independent physical-thread identity).
// rules/concurrency/channels.md §56 (independent channel combinations).
// rules/concurrency/scheduling.md §47 (independent scheduler declarations).
func capabilityPlanBase(p ResolvedScalarPlan) ResolvedScalarPlan {
	// MD-152 §41B: proof policy does not change target operation capability.
	p.BoundedMemory = BoundedMemoryFacts{}
	// MD-154 §41C: neither does the ownership bookkeeping policy.
	p.Ownership = OwnershipBookkeepingFacts{}
	// Neither does what the profile permits beside them.
	p.Capabilities = ProfileCapabilities{}
	// The allocator establishes none of the operations below.
	p.Heap, p.Allocation = HeapProvider{}, AllocationCapabilities{}
	p.Atomics = AtomicCapabilities{}
	p.IPC = IPCCapabilities{}
	p.Mutex = MutexCapabilities{}
	p.PhysicalThreads = PhysicalThreadCapabilities{}
	p.Channels = ChannelCapabilities{}
	p.Scheduling = SchedulingCapabilities{}
	p.AddressDomains = append([]AddressDomain(nil), p.AddressDomains...)
	p.Alignments = maps.Clone(p.Alignments)
	p.AtomicAlignments = maps.Clone(p.AtomicAlignments)
	return p
}
