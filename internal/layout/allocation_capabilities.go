package layout

// AllocationAvailability separates a facility's availability from whether an
// allocation profile enables its use. Unknown never supplies positive proof.
// Rules: rules/platform/target_profiles.md — §3; rules/memory/allocation.md — §22.
type AllocationAvailability = CapabilityAvailability

const (
	AllocationSupported           AllocationAvailability = CapabilitySupported
	AllocationUnsupported         AllocationAvailability = CapabilityUnsupported
	AllocationAvailabilityUnknown AllocationAvailability = CapabilityUnknown
)

// AllocationActivation aliases canonical profile permission. Its legacy Unknown
// spelling is permitted only in unresolved facts, not a frozen ResolvedTargetProfile.
// Rules: rules/platform/target_profiles.md — §§3,23.
type AllocationActivation = CapabilityActivation

const (
	AllocationEnabled           AllocationActivation = CapabilityEnabled
	AllocationDisabled          AllocationActivation = CapabilityDisabled
	AllocationActivationUnknown AllocationActivation = CapabilityActivationUnknown
)

// AllocationCapability retains the shared independent platform state pair.
// Rules: rules/platform/platform_model.md §14; rules/platform/target_profiles.md §3.
type AllocationCapability = CapabilityState

// AllocationContextProvider describes the allocation profile's context source,
// never a concrete allocator, domain identity, capacity or ISR permission.
// Rules: rules/memory/allocation.md — §§5(2),(8),21,22(2),(5).
type AllocationContextProvider string

const (
	AllocationCompilerContext AllocationContextProvider = "compiler-managed"
	AllocationSuppliedContext AllocationContextProvider = "fixed-or-program/platform-supplied"
	AllocationNoContext       AllocationContextProvider = "none"
	AllocationUnknownContext  AllocationContextProvider = "unknown"
)

// AllocationCapabilities is the canonical allocation subset shared by target
// plans and frontend/tooling consumers. It is not the complete target-profile
// model: allocator growth, finite capacity, ISR restrictions and physical
// layout guarantees require their own resolved facts. In particular disabling
// allocation does not imply an allocator is physically unsupported.
// Rules: rules/memory/allocation.md — §§22,24(4),29(1);
// rules/platform/target_profiles.md — §§3,7,23,29.
type AllocationCapabilities struct {
	// Profile is the resolved allocation policy: hosted, embedded-arena or
	// noalloc, and empty when it is unresolved.
	Profile                     string
	ProfileKnown                bool
	DynamicAllocation           AllocationCapability
	FixedOrSuppliedArenaContext AllocationCapability
	ContextProvider             AllocationContextProvider
	// FromBaseline is set when the target's family chose the policy, not the
	// project. A family without allocation provides no allocator, but storage
	// that the program supplies to an Arena stays usable. A project that
	// selects noalloc forbids every allocation.
	FromBaseline bool
	// Provider is the contract that serves heap allocation, empty without one.
	Provider string
	// Missing says why nothing serves heap allocation, when the project did not
	// forbid it itself.
	Missing string
}

// UnresolvedAllocation is the answer when no profile was resolved. It permits
// nothing and proves nothing.
// Rules: rules/platform/target_profiles.md — §§3,29,31.
func UnresolvedAllocation(policy string) AllocationCapabilities {
	unknown := AllocationCapability{AllocationAvailabilityUnknown, AllocationActivationUnknown}
	return AllocationCapabilities{Profile: policy, DynamicAllocation: unknown, FixedOrSuppliedArenaContext: unknown, ContextProvider: AllocationUnknownContext}
}

// AssumedAllocation is the allocation that a policy would have on a target
// with a qualified provider. It serves source analysis that has no target plan,
// and so never produces a program. A plan never uses it: a target's allocation
// comes from its resolved profile. An unknown policy stays unresolved.
// Rules: rules/memory/allocation.md — §22(1)-(6);
// rules/platform/target_profiles.md — §§ 31, 41A(10).
func AssumedAllocation(policy string) AllocationCapabilities {
	facts := UnresolvedAllocation(policy)
	switch policy {
	case "hosted":
		facts.ProfileKnown = true
		facts.DynamicAllocation = AllocationCapability{AllocationSupported, AllocationEnabled}
		facts.ContextProvider, facts.Provider = AllocationCompilerContext, SystemHeapContract
	case "embedded-arena":
		facts.ProfileKnown = true
		facts.DynamicAllocation = AllocationCapability{AllocationSupported, AllocationEnabled}
		facts.FixedOrSuppliedArenaContext = AllocationCapability{AllocationSupported, AllocationEnabled}
		facts.ContextProvider = AllocationSuppliedContext
	case "noalloc":
		facts.ProfileKnown = true
		facts.DynamicAllocation.Activation = AllocationDisabled
		facts.ContextProvider = AllocationNoContext
	}
	return facts
}

// AllocationCapabilities is what the plan's resolved profile says about
// allocation. A plan without a resolved profile is unresolved, whatever the
// name of its profile.
// Rules: rules/memory/allocation.md — §§22,26(2)-(3);
// rules/platform/target_profiles.md — §§2,31,41(7),41A(10).
func (p ResolvedScalarPlan) AllocationCapabilities() AllocationCapabilities {
	if p.Allocation == (AllocationCapabilities{}) {
		return UnresolvedAllocation(p.Profile)
	}
	return p.Allocation
}

// ForbidsAllocation reports a project policy under which no reachable operation
// may allocate, from no storage at all.
// Rules: rules/memory/allocation.md — §§22(3)-(4),24(2); rules/platform/target_profiles.md — § 41(3).
func (f AllocationCapabilities) ForbidsAllocation() bool {
	return f.ProfileKnown && f.DynamicAllocation.Activation == AllocationDisabled && !f.FromBaseline
}

// semanticFacts leaves out the explanation, which is only text.
// Rules: rules/platform/platform_model.md — § 23.
func (f AllocationCapabilities) semanticFacts() AllocationCapabilities {
	f.Missing = ""
	return f
}

// HasActiveArenaContext requires positive availability and activation. A
// denied or unresolved capability cannot become a materialization context.
// Rules: rules/memory/allocation.md — §§5(2),17(9),22(4);
// rules/platform/target_profiles.md — §§3,29.
func (f AllocationCapabilities) HasActiveArenaContext() bool {
	return f.ProfileKnown && f.DynamicAllocation.AllowsUse() &&
		(f.ContextProvider == AllocationCompilerContext || f.ContextProvider == AllocationSuppliedContext)
}
