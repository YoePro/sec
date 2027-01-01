package sema

import (
	"testing"

	"sec/internal/layout"
)

// TestRuntimeAllocationCapabilityState keeps initialization requirements from
// enabling unavailable, disabled or unresolved allocation facilities.
// Rules: rules/platform/target_profiles.md §§3,23,29; rules/platform/platform_model.md §14;
// rules/declarations/static.md (initialization runtime requirements).
func TestRuntimeAllocationCapabilityState(t *testing.T) {
	for _, availability := range []layout.CapabilityAvailability{
		layout.CapabilitySupported, layout.CapabilityUnsupported, layout.CapabilityUnknown, "",
	} {
		for _, activation := range []layout.CapabilityActivation{
			layout.CapabilityEnabled, layout.CapabilityDisabled, layout.CapabilityNotApplicable,
			layout.CapabilityUnresolved, layout.CapabilityActivationUnknown,
		} {
			facts := layout.AllocationCapabilities{
				ProfileKnown:      true,
				DynamicAllocation: layout.CapabilityState{Availability: availability, Activation: activation},
			}
			want := "unresolved"
			switch {
			case availability == layout.CapabilityUnsupported:
				want = "unsupported"
			case activation == layout.CapabilityDisabled:
				want = "disabled"
			case activation == layout.CapabilityNotApplicable:
				want = "not applicable"
			case availability == layout.CapabilitySupported && activation == layout.CapabilityEnabled:
				want = "supported"
			}
			if got := facilityCapabilityText(runtimeCapability(RuntimeAllocator, facts, layout.ProfileCapabilities{})); got != want {
				t.Fatalf("%q/%q: got %q, want %q", availability, activation, got, want)
			}
			facts.ProfileKnown = false
			if got := facilityCapabilityText(runtimeCapability(RuntimeAllocator, facts, layout.ProfileCapabilities{})); got != "unresolved" {
				t.Fatalf("unknown profile established %q", got)
			}
		}
	}
}
