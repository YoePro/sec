package target

import (
	"fmt"

	"sec/internal/layout"
)

// ProfileDisposition is a capability's family-baseline resolution input. It is
// never a resolved activation fact and is not retained in a frozen profile.
// Rules: rules/platform/target_profiles.md §§5,23.
type ProfileDisposition string

const (
	DispositionRequired           ProfileDisposition = "required"
	DispositionEnabledIfSupported ProfileDisposition = "enabled-if-supported"
	DispositionDisabled           ProfileDisposition = "disabled"
	DispositionTargetDefined      ProfileDisposition = "target-defined"
)

// Resolve turns one baseline disposition and independently supplied availability
// into concrete state. TargetDefined requires an explicit resolved target
// activation; other dispositions take no target activation input. Enabled always
// requires positive support, while Disabled preserves even optional Unknown
// availability. Neither host facts nor source requirements participate here.
// Implementation/provenance qualification and legal override composition belong
// to the supplying domain, not this disposition evaluator.
// Rules: rules/platform/target_profiles.md §§3,5,23; rules/platform/platform_model.md §14.
func (d ProfileDisposition) Resolve(availability layout.CapabilityAvailability, targetActivation layout.CapabilityActivation) (layout.CapabilityState, error) {
	if !availability.Valid() {
		return layout.CapabilityState{}, fmt.Errorf("profile disposition %q requires explicit capability availability, got %q", d, availability)
	}
	if d != DispositionTargetDefined && targetActivation != layout.CapabilityUnresolved {
		return layout.CapabilityState{}, fmt.Errorf("profile disposition %q does not take a target-defined activation", d)
	}
	state := layout.CapabilityState{Availability: availability}
	switch d {
	case DispositionRequired:
		state.Activation = layout.CapabilityEnabled
	case DispositionEnabledIfSupported:
		state.Activation = layout.CapabilityDisabled
		if availability == layout.CapabilitySupported {
			state.Activation = layout.CapabilityEnabled
		}
	case DispositionDisabled:
		state.Activation = layout.CapabilityDisabled
	case DispositionTargetDefined:
		if !targetActivation.Resolved() {
			return layout.CapabilityState{}, fmt.Errorf("target-defined capability activation %q is unresolved or invalid before profile freeze", targetActivation)
		}
		state.Activation = targetActivation
	default:
		return layout.CapabilityState{}, fmt.Errorf("unknown profile disposition %q", d)
	}
	if state.Activation == layout.CapabilityEnabled && availability != layout.CapabilitySupported {
		return layout.CapabilityState{}, fmt.Errorf("profile disposition %q cannot enable capability with availability %q", d, availability)
	}
	return state, nil
}

// withAllocationDisposition resolves the allocation policy before publication.
// No baseline disposition or unresolved permission is stored in the result.
// Rules: rules/platform/target_profiles.md §§5-7,23,41(3)-(7).
func (profile ResolvedTargetProfile) withAllocationDisposition(disposition ProfileDisposition) (ResolvedTargetProfile, error) {
	state, err := disposition.Resolve(profile.AllocationAvailability, layout.CapabilityUnresolved)
	if err != nil {
		return ResolvedTargetProfile{}, err
	}
	profile.AllocationActivation = state.Activation
	return profile, nil
}
