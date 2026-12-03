package target

import (
	"strings"
	"testing"

	"sec/internal/layout"
)

// TestProfileDispositionResolution covers every disposition against independent
// support evidence, including TargetDefined's explicit permission requirement.
// Rules: rules/platform/target_profiles.md §§3,5,23.
func TestProfileDispositionResolution(t *testing.T) {
	for _, availability := range []layout.CapabilityAvailability{
		layout.CapabilitySupported, layout.CapabilityUnsupported, layout.CapabilityUnknown,
	} {
		for _, disposition := range []ProfileDisposition{
			DispositionRequired, DispositionEnabledIfSupported, DispositionDisabled,
		} {
			t.Run(string(disposition)+"/"+string(availability), func(t *testing.T) {
				state, err := disposition.Resolve(availability, layout.CapabilityUnresolved)
				if disposition == DispositionRequired && availability != layout.CapabilitySupported {
					if err == nil || state != (layout.CapabilityState{}) || !strings.Contains(err.Error(), string(availability)) {
						t.Fatalf("required %s returned %+v, %v", availability, state, err)
					}
					return
				}
				want := layout.CapabilityDisabled
				if disposition != DispositionDisabled && availability == layout.CapabilitySupported {
					want = layout.CapabilityEnabled
				}
				if err != nil || state.Availability != availability || state.Activation != want || !state.Activation.Resolved() {
					t.Fatalf("got %+v, %v; want %s/%s", state, err, availability, want)
				}
			})
		}
		for _, activation := range []layout.CapabilityActivation{
			layout.CapabilityEnabled, layout.CapabilityDisabled, layout.CapabilityNotApplicable,
		} {
			t.Run("target-defined/"+string(availability)+"/"+string(activation), func(t *testing.T) {
				state, err := DispositionTargetDefined.Resolve(availability, activation)
				if activation == layout.CapabilityEnabled && availability != layout.CapabilitySupported {
					if err == nil || state != (layout.CapabilityState{}) {
						t.Fatalf("target-defined enabled %s returned %+v, %v", availability, state, err)
					}
					return
				}
				if err != nil || state != (layout.CapabilityState{Availability: availability, Activation: activation}) {
					t.Fatalf("target fact changed or failed: %+v, %v", state, err)
				}
			})
		}
	}
}

// TestProfileDispositionRejectsUnresolvedInputs prevents construction states,
// missing target defaults and invented dispositions from crossing the boundary.
// Rules: rules/platform/target_profiles.md §§5,23; rules/platform/platform_model.md §14.
func TestProfileDispositionRejectsUnresolvedInputs(t *testing.T) {
	for _, test := range []struct {
		disposition  ProfileDisposition
		availability layout.CapabilityAvailability
		activation   layout.CapabilityActivation
	}{
		{"", layout.CapabilitySupported, ""},
		{"invented", layout.CapabilitySupported, ""},
		{DispositionRequired, "", ""},
		{DispositionDisabled, "invented", ""},
		{DispositionTargetDefined, layout.CapabilitySupported, ""},
		{DispositionTargetDefined, layout.CapabilitySupported, layout.CapabilityActivationUnknown},
		{DispositionTargetDefined, layout.CapabilitySupported, "required"},
		{DispositionTargetDefined, layout.CapabilitySupported, "target-defined"},
		{DispositionRequired, layout.CapabilitySupported, layout.CapabilityDisabled},
		{DispositionEnabledIfSupported, layout.CapabilityUnknown, layout.CapabilityEnabled},
		{DispositionDisabled, layout.CapabilitySupported, layout.CapabilityEnabled},
	} {
		state, err := test.disposition.Resolve(test.availability, test.activation)
		if err == nil || state != (layout.CapabilityState{}) {
			t.Fatalf("%+v returned a publishable state %+v, %v", test, state, err)
		}
	}
}

// TestAllocationDispositionsBeforePublication exercises the real profile resolver
// and validator with synthetic qualified providers. Availability cannot enable a
// disabled family, and a provider selection without a mode cannot change that.
// These fixtures qualify no actual target or runtime implementation.
// Rules: rules/platform/target_profiles.md §§5-7,23,41(3)-(7);
// rules/corrections/applied/MD-139-allocation-profile-provider-selection-proposed-correction-2026-11-20-20261121.md §3(3)-(7).
func TestAllocationDispositionsBeforePublication(t *testing.T) {
	for _, identity := range [][2]string{{"linux", "amd64"}, {"freertos", "cortex-m4"}, {"baremetal", "cortex-m4"}} {
		t.Run(identity[0], func(t *testing.T) {
			definition := targetByOSArch(t, identity[0], identity[1])
			family, err := definition.ProfileFamily()
			if err != nil {
				t.Fatal(err)
			}
			withProviders(t, definition.LLVMTriple, []AllocationProvider{{
				ID: "test-provider", Modes: []string{"hosted", "embedded-arena"}, Default: true, Provenance: "synthetic-test-proof",
			}})
			for _, provider := range []string{"", "test-provider"} {
				baseline, err := ResolveTargetProfile(definition, "", "", provider)
				if err != nil {
					t.Fatal(err)
				}
				want := layout.CapabilityDisabled
				if family == FamilyHosted {
					want = layout.CapabilityEnabled
				}
				if !baseline.PolicyFromBaseline || baseline.AllocationActivation != want || !baseline.AllocationActivation.Resolved() {
					t.Fatalf("provider selection replaced family disposition: %+v", baseline)
				}
				if err := ValidateTargetProfile(definition, baseline); err != nil {
					t.Fatal(err)
				}
				for _, raw := range []layout.CapabilityActivation{"required", "enabled-if-supported", "disabled-by-family", "target-defined", "", "unknown"} {
					draft := baseline
					draft.AllocationActivation = raw
					if err := ValidateTargetProfile(definition, draft); err == nil {
						t.Fatalf("unresolved disposition %q passed profile validation", raw)
					}
				}
			}
			for _, mode := range []string{"hosted", "embedded-arena", "noalloc"} {
				profile, err := ResolveTargetProfile(definition, "", mode, "")
				if err != nil {
					t.Fatal(err)
				}
				want := layout.CapabilityEnabled
				if mode == "noalloc" {
					want = layout.CapabilityDisabled
				}
				if profile.PolicyFromBaseline || profile.AllocationActivation != want || !profile.AllocationActivation.Resolved() {
					t.Fatalf("explicit policy failed to resolve: %+v", profile)
				}
			}
		})
	}
}
