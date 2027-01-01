package layout

import (
	"encoding/json"
	"testing"
)

// TestCapabilityStateMatrix keeps support and permission independent, including
// optional missing evidence and construction-only unresolved activation.
// Rules: rules/platform/platform_model.md §14; rules/platform/target_profiles.md §3.
func TestCapabilityStateMatrix(t *testing.T) {
	for _, availability := range []CapabilityAvailability{
		CapabilitySupported, CapabilityUnsupported, CapabilityUnknown, "", "invented",
	} {
		for _, activation := range []CapabilityActivation{
			CapabilityEnabled, CapabilityDisabled, CapabilityNotApplicable,
			CapabilityUnresolved, CapabilityActivationUnknown, "invented",
		} {
			t.Run(string(availability)+"/"+string(activation), func(t *testing.T) {
				state := CapabilityState{availability, activation}
				before := state
				want := availability == CapabilitySupported && activation == CapabilityEnabled
				if state.AllowsUse() != want {
					t.Fatalf("AllowsUse(%+v) != %v", state, want)
				}
				outcome := RequirementUnproven
				switch {
				case want:
					outcome = RequirementValid
				case availability == CapabilityUnsupported || activation == CapabilityDisabled || activation == CapabilityNotApplicable:
					outcome = RequirementInvalid
				}
				if got := state.Requirement(); got != outcome {
					t.Fatalf("requirement of %+v is %s, want %s", state, got, outcome)
				}
				if state != before {
					t.Fatal("a capability query changed the plan facts")
				}
				wantValid := availability == CapabilitySupported || availability == CapabilityUnsupported || availability == CapabilityUnknown
				if availability.Valid() != wantValid {
					t.Fatalf("availability %q validity != %v", availability, wantValid)
				}
				wantResolved := activation == CapabilityEnabled || activation == CapabilityDisabled || activation == CapabilityNotApplicable
				if activation.Resolved() != wantResolved {
					t.Fatalf("activation %q resolution != %v", activation, wantResolved)
				}
			})
		}
	}
}

// TestCapabilityDomainAliases proves that represented domains use the same
// semantic vocabulary while preserving their established wire encodings.
// Rules: rules/platform/platform_model.md §14; rules/platform/target_profiles.md §3;
// rules/concurrency/atomics.md §37A(11); rules/concurrency/ipc.md §118;
// rules/concurrency/mutex.md §60; rules/concurrency/cancellation.md §24.
func TestCapabilityDomainAliases(t *testing.T) {
	// Assignment without casts is intentional: separate domain enums would fail
	// to compile here and reintroduce independent platform vocabularies.
	var allocation AllocationAvailability = CapabilitySupported
	var atomic AtomicAvailability = allocation
	var ipc IPCAvailability = atomic
	var mutex MutexAvailability = ipc
	var thread PhysicalThreadAvailability = mutex
	if thread != CapabilitySupported {
		t.Fatal("domain aliases lost canonical identity")
	}
	var activation AllocationActivation = CapabilityEnabled
	var atomicActivation AtomicActivation = activation
	if atomicActivation != CapabilityEnabled {
		t.Fatal("activation aliases lost canonical identity")
	}
	for _, domain := range [][3]CapabilityAvailability{
		{AllocationSupported, AllocationUnsupported, AllocationAvailabilityUnknown},
		{AtomicSupported, AtomicUnsupported, AtomicUnknown},
		{IPCSupported, IPCUnsupported, IPCUnknown},
		{MutexSupported, MutexUnsupported, MutexUnknown},
		{PhysicalThreadSupported, PhysicalThreadUnsupported, PhysicalThreadUnknown},
	} {
		encoded, err := json.Marshal(domain)
		if err != nil || string(encoded) != `["supported","unsupported","unknown"]` {
			t.Fatalf("domain wire contract changed: %s (%v)", encoded, err)
		}
	}
	encoded, err := json.Marshal([]CapabilityActivation{
		AllocationEnabled, AllocationDisabled, AllocationActivationUnknown,
		AtomicEnabled, AtomicDisabled, AtomicNotApplicable, AtomicActivationUnknown,
	})
	if err != nil || string(encoded) != `["enabled","disabled","unknown","enabled","disabled","not-applicable",""]` {
		t.Fatalf("activation wire contract changed: %s (%v)", encoded, err)
	}
	var pair AllocationCapability = CapabilityState{CapabilitySupported, CapabilityDisabled}
	encoded, err = json.Marshal(pair)
	if err != nil || string(encoded) != `{"Availability":"supported","Activation":"disabled"}` {
		t.Fatalf("allocation fact shape changed: %s (%v)", encoded, err)
	}
	var decoded CapabilityState
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != pair || decoded.AllowsUse() {
		t.Fatalf("roundtrip enabled a disabled capability: %+v (%v)", decoded, err)
	}
}
