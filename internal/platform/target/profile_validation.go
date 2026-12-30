package target

import (
	"fmt"
	"strings"

	"sec/internal/layout"
)

// ValidateTargetProfile checks a resolved profile against the selected target's
// canonical family and verified provider catalog before plan freeze. It uses
// the same resolution rules as ResolveTargetProfile, not a second capability
// matrix, and validates every modeled resource policy against its limit/model.
// It also checks the mandatory safety policy of the canonical base lineage.
// This phase validates supplied facts; it neither proves program requirements
// nor invents missing capability, resource or runtime evidence.
//
// The definition is supplied by the owning target resolver. This validates the
// profile's relationship to that definition, not the entire CompilationPlan.
// Rules: rules/platform/target_profiles.md §§12,23,28-29,41(1)-(9).
func ValidateTargetProfile(definition Definition, profile ResolvedTargetProfile) error {
	mode := profile.AllocationPolicy
	if profile.PolicyFromBaseline {
		mode = ""
	}
	canonical, err := resolveTargetProfile(definition, string(profile.BaseProfileFamily), mode, profile.ProviderIdentity)
	if err != nil {
		return fmt.Errorf("invalid target profile for %s/%s: %w", definition.OS, definition.Arch, err)
	}
	// Resource facts have independent producers and never activate allocation.
	// Compare only family/allocation resolution, then validate resources through
	// their canonical query path; do not erase them or invent numeric defaults.
	selected := profile
	if err := validateBoundedMemory(definition, selected.BoundedMemory); err != nil {
		return fmt.Errorf("invalid target profile for %s/%s: %w", definition.OS, definition.Arch, err)
	}
	selected.BoundedMemory = layout.BoundedMemoryFacts{}
	if err := validateOwnershipBookkeeping(definition, selected.OwnershipBookkeeping); err != nil {
		return fmt.Errorf("invalid target profile for %s/%s: %w", definition.OS, definition.Arch, err)
	}
	selected.OwnershipBookkeeping = layout.OwnershipBookkeepingFacts{}
	selected.ResourceLimits = ProfileResourceLimits{}
	selected.ResourcePolicies = ProfileResourcePolicies{}
	if selected != canonical {
		return fmt.Errorf("invalid target profile for %s/%s: family or allocation facts disagree with canonical resolution", definition.OS, definition.Arch)
	}
	if _, err := profile.SafetyPolicy(); err != nil {
		return fmt.Errorf("invalid target profile for %s/%s: %w", definition.OS, definition.Arch, err)
	}
	if profile.AllocationActivation == layout.AllocationEnabled && (strings.TrimSpace(profile.ProviderIdentity) == "" || strings.TrimSpace(profile.ProviderProvenance) == "") {
		return fmt.Errorf("invalid target profile for %s/%s: enabled allocation needs a verified provider identity and provenance", definition.OS, definition.Arch)
	}
	if _, err := profile.WithResourcePolicies(profile.ResourcePolicies); err != nil {
		return fmt.Errorf("invalid target profile resources for %s/%s: %w", definition.OS, definition.Arch, err)
	}
	return nil
}
