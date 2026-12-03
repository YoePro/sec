package layout

import "testing"

// TestContextCapabilityRestrictions covers the full category/evidence/permission
// product. A local policy may retain or reduce permission but never create it;
// availability, including absent proof, stays independent and immutable.
// Rules: rules/platform/target_profiles.md §§3,19; rules/platform/platform_model.md §14.
func TestContextCapabilityRestrictions(t *testing.T) {
	for _, context := range ExecutionContexts() {
		for _, availability := range []CapabilityAvailability{CapabilitySupported, CapabilityUnsupported, CapabilityUnknown} {
			for _, activation := range []CapabilityActivation{CapabilityEnabled, CapabilityDisabled, CapabilityNotApplicable, CapabilityUnresolved, CapabilityActivationUnknown} {
				global := CapabilityState{Availability: availability, Activation: activation}
				before := global
				for _, policy := range []ContextCapabilityPolicy{ContextInheritCapability, ContextDisableCapability} {
					local, err := global.ForContext(context, policy)
					if err != nil {
						t.Fatal(err)
					}
					want := activation
					if policy == ContextDisableCapability {
						want = CapabilityDisabled
					}
					if local.Availability != availability || local.Activation != want || global != before {
						t.Fatalf("%s %s changed evidence or global state: %+v -> %+v", context, policy, global, local)
					}
					if local.AllowsUse() && !global.AllowsUse() {
						t.Fatalf("%s %s broadened permission: %+v -> %+v", context, policy, global, local)
					}
					inherited, err := local.ForContext(context, ContextInheritCapability)
					if err != nil || inherited != local {
						t.Fatal("inheritance restored a restricted permission", inherited, err)
					}
				}
			}
		}
	}
}

// TestContextCapabilityRejectsOverrides prevents invented categories, malformed
// global facts and context-local enable requests from granting permission.
// Rules: rules/platform/target_profiles.md §19; rules/concurrency/atomics.md §37A(8),(11).
func TestContextCapabilityRejectsOverrides(t *testing.T) {
	global := CapabilityState{Availability: CapabilitySupported, Activation: CapabilityEnabled}
	for _, context := range []ContextID{"", "ordinary", "worker", "Task#1", "timer-vector"} {
		if got, err := global.ForContext(context, ContextInheritCapability); err == nil || got != (CapabilityState{}) || got.AllowsUse() {
			t.Fatalf("invented context %q supplied permission: %+v, %v", context, got, err)
		}
	}
	for _, policy := range []ContextCapabilityPolicy{"", "enabled", "supported", "unknown", "inherit-or-enable"} {
		if got, err := global.ForContext(ContextTask, policy); err == nil || got != (CapabilityState{}) || got.AllowsUse() {
			t.Fatalf("invalid context policy %q supplied permission: %+v, %v", policy, got, err)
		}
	}
	for _, malformed := range []CapabilityState{
		{Availability: "", Activation: CapabilityEnabled},
		{Availability: "invented", Activation: CapabilityEnabled},
		{Availability: CapabilitySupported, Activation: "invented"},
	} {
		if got, err := malformed.ForContext(ContextOrdinary, ContextDisableCapability); err == nil || got != (CapabilityState{}) {
			t.Fatalf("invalid global facts were repaired: %+v -> %+v, %v", malformed, got, err)
		}
	}
}

// TestAtomicContextCannotEnableProfile integrates the restriction rule with all
// canonical atomic contexts and global permission states, including optional
// missing operation proof. Synthetic facts qualify no actual target or runtime.
// Rules: rules/platform/target_profiles.md §19; rules/concurrency/atomics.md §37A(8),(11)-(12).
func TestAtomicContextCannotEnableProfile(t *testing.T) {
	for _, context := range ExecutionContexts() {
		request := atomicTestRequirement()
		request.Key.Context = context
		request.Key.NoBlocking = context == ContextInterrupt
		request.Key.InterruptSafe = context == ContextInterrupt
		for _, activation := range []AtomicActivation{AtomicEnabled, AtomicDisabled, AtomicNotApplicable, AtomicActivationUnknown} {
			policy := AtomicProfilePolicy{Activation: activation}
			if activation != AtomicActivationUnknown {
				policy.Provenance, policy.Reason = "synthetic profile proof", "synthetic permission restriction"
			}
			for _, availability := range []AtomicAvailability{AtomicSupported, AtomicUnsupported, AtomicUnknown} {
				fact := AtomicCapability{Key: request.Key, Availability: availability}
				if availability == AtomicSupported {
					fact.Provenance = "synthetic implementation proof"
					fact.Implementation = AtomicImplementation{Kind: AtomicPlatformPrimitive, Identity: "synthetic-operation", Blocking: AtomicPropertyNo, InterruptSafe: AtomicPropertyYes}
				} else if availability == AtomicUnsupported {
					fact.Provenance, fact.Reason = "synthetic target denial", "operation unavailable"
				}
				plan, err := atomicTestPlan().WithAtomicCapabilityRules(policy, []AtomicCapabilityRule{{Fact: fact}})
				if err != nil {
					t.Fatal(err)
				}
				copy := plan.Atomics.ProfilePolicy()
				if copy != policy {
					t.Fatal("global policy query changed supplied facts", copy)
				}
				copy.Activation = AtomicEnabled
				if plan.Atomics.ProfilePolicy() != policy {
					t.Fatal("policy query aliases the frozen snapshot")
				}
				got, err := plan.AtomicCapability(request)
				if err != nil || got.Activation != activation || got.Availability != availability || got.ActivationProvenance != policy.Provenance || got.ActivationReason != policy.Reason || got.Implementation != fact.Implementation {
					t.Fatalf("context %s replaced global policy or operation evidence: %+v, %v", context, got, err)
				}
				state := CapabilityState{Availability: got.Availability, Activation: got.Activation}
				if state.AllowsUse() != (availability == AtomicSupported && activation == AtomicEnabled) {
					t.Fatal("unknown, disabled or unsupported context gained use permission", state)
				}
				// No producer can smuggle an operation-specific activation override.
				fact.Activation = AtomicEnabled
				if _, err := atomicTestPlan().WithAtomicCapabilityRules(policy, []AtomicCapabilityRule{{Fact: fact}}); err == nil {
					t.Fatalf("context %s bypassed global policy through fact activation", context)
				}
			}
		}
	}
	request := atomicTestRequirement()
	missing, err := atomicTestPlan().AtomicCapability(request)
	if err != nil || missing.Availability != AtomicUnknown || missing.Activation != AtomicActivationUnknown {
		t.Fatal("absent optional snapshot became supported/enabled or a hard failure", missing, err)
	}
}
