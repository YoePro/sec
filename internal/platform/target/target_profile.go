package target

import (
	"fmt"
	"sort"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// AllocationProvider is one entry of a target's verified allocation-provider
// catalog: a canonical identity, the allocation modes it can serve, whether
// it is the target's declared default, and its provenance. A manifest can
// only select an entry; it cannot add one.
// Rules: rules/platform/target_profiles.md — § 41(4)-(5), (7).
type AllocationProvider struct {
	ID         string
	Modes      []string
	Default    bool
	Provenance string
	// Heap is the record of a system-heap provider, zero for any other.
	Heap layout.HeapProvider
}

// allocationProviderCatalogs holds the verified providers per LLVM triple. A
// target without an entry has no provider, and an explicit hosted or
// embedded-arena mode is rejected there.
// Rules: rules/platform/target_profiles.md — §§ 41(4), 41A(2); MD-139 correction § 3(4).
var allocationProviderCatalogs = systemHeapCatalogs(systemHeapRecords)

// ProfileFamily maps the definition's transitional registry profile label to
// its canonical family: hosted → hosted, rtos → rtos, freestanding →
// baremetal. Any other label fails closed.
// Rules: rules/platform/target_profiles.md — § 41(1).
func (definition Definition) ProfileFamily() (ProfileFamily, error) {
	switch definition.Profile {
	case "hosted":
		return FamilyHosted, nil
	case "rtos":
		return FamilyRTOS, nil
	case "freestanding":
		return FamilyBareMetal, nil
	}
	return "", diagnostics.PlatformErrorf(diagnostics.RegistryDefinitionError, "target %s/%s has registry profile %q without a target-profile family mapping", definition.OS, definition.Arch, definition.Profile)
}

// AllocationProviders returns the target's verified provider catalog.
// Rules: rules/platform/target_profiles.md — § 41(4).
func (definition Definition) AllocationProviders() []AllocationProvider {
	return append([]AllocationProvider(nil), allocationProviderCatalogs[definition.LLVMTriple]...)
}

// ResolvedTargetProfile is the frozen target-profile and allocation result of
// one Target–Variant plan (target_profiles.md § 41(7)). ProviderIdentity is
// empty when Absent. Capability facts beyond availability, activation and
// context kind are owned by the provider entry once providers exist.
// ResourceLimits keeps quantitative facts separate from activation. Until a
// producer supplies a bound or explicit policy, every field is UnknownLimit.
// ResourcePolicies keeps stack models and enforcement independent per resource;
// an omitted enforcement mode never implies permission or a runtime fallback.
// Rules: rules/platform/target_profiles.md §§14-15,22,41(7).
type ResolvedTargetProfile struct {
	TargetProfileIdentity  string
	BaseProfileFamily      ProfileFamily
	AllocationPolicy       string
	PolicyFromBaseline     bool
	AllocationAvailability layout.AllocationAvailability
	AllocationActivation   layout.AllocationActivation
	AllocationContextKind  layout.AllocationContextProvider
	ProviderIdentity       string
	ProviderProvenance     string
	// Heap is the frozen record behind a system-heap provider: what it is bound
	// to, what it can do and its limits. It is zero for any other provider.
	Heap layout.HeapProvider
	// Capabilities is the resolved baseline matrix (§ 6). Its heap row equals
	// AllocationAvailability and AllocationActivation.
	Capabilities         layout.ProfileCapabilities
	BoundedMemory        layout.BoundedMemoryFacts
	OwnershipBookkeeping layout.OwnershipBookkeepingFacts
	ResourceLimits       ProfileResourceLimits
	ResourcePolicies     ProfileResourcePolicies
}

// ResolveTargetProfile freezes the target profile and allocation policy of a
// definition under a manifest selection (empty strings mean "not selected").
//
// The selected profile must be the target's own family: reclassifying a
// target is a configuration error. Without a mode the family baseline
// applies (Hosted enables only a supported provider, RTOS/BareMetal start
// disabled) and nothing unknown becomes supported. noalloc is complete with
// provider Absent and rejects a provider. hosted and embedded-arena need a
// provider from the target's verified catalog that serves the mode: the
// named one, or else a unique declared default; none or several defaults is
// an error. A provider without a mode is checked but enables nothing.
// Rules: rules/platform/target_profiles.md — §§ 41(1)-(7); rules/memory/allocation.md — § 28A;
// MD-139 correction §§ 2-5.
// The complete modeled result passes ValidateTargetProfile before publication
// (rules/platform/target_profiles.md §§23,28).
func ResolveTargetProfile(definition Definition, profile, mode, provider string) (ResolvedTargetProfile, error) {
	return ResolveTargetProfileWithPolicies(definition, profile, mode, provider, layout.BoundedMemoryFacts{}, layout.OwnershipBookkeepingFacts{})
}

// ResolveTargetProfileWithPolicies freezes the selected allocation and the
// independent bounded-memory and ownership-bookkeeping policies.
// Rules: rules/platform/target_profiles.md §§41,41B,41C.
func ResolveTargetProfileWithPolicies(definition Definition, profile, mode, provider string, selection layout.BoundedMemoryFacts, ownership layout.OwnershipBookkeepingFacts) (ResolvedTargetProfile, error) {
	resolved, err := resolveTargetProfile(definition, profile, mode, provider)
	if err != nil {
		return ResolvedTargetProfile{}, err
	}
	resolved.BoundedMemory, err = resolveBoundedMemory(definition, selection)
	if err != nil {
		return ResolvedTargetProfile{}, err
	}
	resolved.OwnershipBookkeeping, err = resolveOwnershipBookkeeping(definition, ownership)
	if err != nil {
		return ResolvedTargetProfile{}, err
	}
	if err := ValidateTargetProfile(definition, resolved); err != nil {
		return ResolvedTargetProfile{}, err
	}
	return resolved, nil
}

// resolveTargetProfile computes canonical family/allocation facts for the
// explicit resolution and validation phases. Callers publish only after
// ValidateTargetProfile succeeds; no source feature use is consulted here.
// Rules: rules/platform/target_profiles.md §§23,28,41(1)-(9).
func resolveTargetProfile(definition Definition, profile, mode, provider string) (ResolvedTargetProfile, error) {
	resolved, err := resolveAllocationProfile(definition, profile, mode, provider)
	if err != nil {
		return ResolvedTargetProfile{}, err
	}
	heap := layout.CapabilityState{Availability: resolved.AllocationAvailability, Activation: resolved.AllocationActivation}
	if resolved.Capabilities, err = resolveCapabilities(resolved.BaseProfileFamily, definition.platformFacilities(), heap); err != nil {
		return ResolvedTargetProfile{}, err
	}
	return resolved, nil
}

// resolveAllocationProfile selects the family and resolves its allocation.
// Rules: rules/platform/target_profiles.md §§5-7,41(1)-(9).
func resolveAllocationProfile(definition Definition, profile, mode, provider string) (ResolvedTargetProfile, error) {
	family, err := definition.ProfileFamily()
	if err != nil {
		return ResolvedTargetProfile{}, err
	}
	if profile != "" {
		selected, err := ParseProfileFamily(profile)
		if err != nil {
			return ResolvedTargetProfile{}, err
		}
		if selected != family {
			return ResolvedTargetProfile{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "target %s/%s is a %s target; profile %q would reclassify it", definition.OS, definition.Arch, family, profile)
		}
	}
	resolved := ResolvedTargetProfile{
		TargetProfileIdentity: string(family), BaseProfileFamily: family,
		AllocationAvailability: layout.AllocationAvailabilityUnknown,
		AllocationContextKind:  layout.AllocationNoContext,
	}
	if incompatibleSystemHeaps[definition.LLVMTriple] != "" {
		resolved.AllocationAvailability = layout.AllocationUnsupported
	}
	if mode == "" {
		resolved.PolicyFromBaseline = true
		resolved.AllocationPolicy = "noalloc"
		if family == FamilyHosted {
			resolved.AllocationPolicy = "hosted"
		}
		if provider != "" {
			if _, err := lookupProvider(definition, provider, ""); err != nil {
				return ResolvedTargetProfile{}, err
			}
		}
		disposition := DispositionDisabled
		if family == FamilyHosted {
			disposition = DispositionEnabledIfSupported
			if selected, err := lookupProvider(definition, "", "hosted"); err == nil {
				resolved.bindAllocationProvider(selected, layout.AllocationCompilerContext)
			}
		}
		return resolved.withAllocationDisposition(disposition)
	}
	resolved.AllocationPolicy = mode
	switch mode {
	case "noalloc":
		if provider != "" {
			return ResolvedTargetProfile{}, diagnostics.PlatformErrorf(diagnostics.InvalidConfiguration, "provider %q contradicts allocation mode noalloc", provider)
		}
		return resolved.withAllocationDisposition(DispositionDisabled)
	case "hosted", "embedded-arena":
		selected, err := lookupProvider(definition, provider, mode)
		if err != nil {
			return ResolvedTargetProfile{}, fmt.Errorf("allocation mode %s on %s: %w", mode, definition.LLVMTriple, err)
		}
		context := layout.AllocationCompilerContext
		if mode == "embedded-arena" {
			context = layout.AllocationSuppliedContext
		}
		resolved.bindAllocationProvider(selected, context)
		return resolved.withAllocationDisposition(DispositionRequired)
	}
	return ResolvedTargetProfile{}, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "allocation mode %q is not hosted, embedded-arena or noalloc", mode)
}

// bindAllocationProvider records qualified availability and context independently
// of permission. withAllocationDisposition resolves activation before publication.
// Rules: rules/platform/target_profiles.md §§3,5,23,41(7).
func (resolved *ResolvedTargetProfile) bindAllocationProvider(provider AllocationProvider, context layout.AllocationContextProvider) {
	resolved.AllocationAvailability = layout.AllocationSupported
	resolved.AllocationContextKind = context
	resolved.ProviderIdentity, resolved.ProviderProvenance, resolved.Heap = provider.ID, provider.Provenance, provider.Heap
}

// lookupProvider finds the named provider, or the unique declared default
// serving mode when name is empty, in the target's verified catalog. An
// empty mode skips the mode check.
// Rules: rules/platform/target_profiles.md — § 41(4)-(5).
func lookupProvider(definition Definition, name, mode string) (AllocationProvider, error) {
	catalog := definition.AllocationProviders()
	if name != "" {
		for _, provider := range catalog {
			if provider.ID == name {
				if mode != "" && !providerServes(provider, mode) {
					return AllocationProvider{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "provider %q does not serve allocation mode %s", name, mode)
				}
				return provider, definition.verifyHeapBinding(provider.Heap)
			}
		}
		if reason := incompatibleSystemHeaps[definition.LLVMTriple]; reason != "" && name == layout.SystemHeapContract {
			return AllocationProvider{}, diagnostics.PlatformErrorf(diagnostics.UnsupportedCombination, "provider %q does not work on %s: %s", name, definition.LLVMTriple, reason)
		}
		return AllocationProvider{}, diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "provider %q is not in the verified provider catalog of %s (%d providers)", name, definition.LLVMTriple, len(catalog))
	}
	var defaults []string
	var selected AllocationProvider
	for _, provider := range catalog {
		if provider.Default && providerServes(provider, mode) {
			defaults = append(defaults, provider.ID)
			selected = provider
		}
	}
	sort.Strings(defaults)
	switch len(defaults) {
	case 1:
		return selected, definition.verifyHeapBinding(selected.Heap)
	case 0:
		return AllocationProvider{}, diagnostics.PlatformErrorf(diagnostics.MissingRequiredCapability, "no provider is named and the target declares no verified default provider")
	}
	return AllocationProvider{}, diagnostics.PlatformErrorf(diagnostics.InvalidConfiguration, "several default providers %v serve the mode; name one", defaults)
}

// providerServes reports whether provider lists mode.
// Rules: rules/platform/target_profiles.md — § 41(8).
func providerServes(provider AllocationProvider, mode string) bool {
	for _, served := range provider.Modes {
		if served == mode {
			return true
		}
	}
	return false
}
