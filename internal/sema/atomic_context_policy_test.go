package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// TestAtomicGlobalPolicySourceGate reproduces the source-level gap: a concrete
// implementation previously let a reachable use pass even under Disabled. The
// global restriction now dominates all operation/layout evidence, and unknown
// physical facts never weaken that restriction. Unrooted code stays unproven.
// Rules: rules/platform/target_profiles.md §§3,19; rules/concurrency/atomics.md §37A(11)-(12).
func TestAtomicGlobalPolicySourceGate(t *testing.T) {
	base := atomicCapabilityPlan(t)
	requests, errors := analyzeAtomicCapabilities(t, base)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, activation := range []layout.AtomicActivation{layout.AtomicDisabled, layout.AtomicNotApplicable} {
		for _, evidence := range []string{"supported", "unsupported", "unknown", "layout-missing"} {
			t.Run(string(activation)+"/"+evidence, func(t *testing.T) {
				plan := base
				var rules []layout.AtomicCapabilityRule
				if evidence == "layout-missing" {
					plan.AtomicAlignments = nil
				}
				for _, request := range requests.AtomicCapabilities() {
					if request.Requirement.Key.Context == "" || evidence == "unknown" || evidence == "layout-missing" {
						continue
					}
					fact := layout.AtomicCapability{Key: request.Requirement.Key, Availability: layout.AtomicAvailability(evidence), Provenance: "synthetic operation proof"}
					if evidence == "supported" {
						fact.Implementation = layout.AtomicImplementation{Kind: layout.AtomicPlatformPrimitive, Identity: "synthetic-atomic", Blocking: layout.AtomicPropertyNo, InterruptSafe: layout.AtomicPropertyYes}
					} else {
						fact.Reason = "synthetic operation denial"
					}
					rules = append(rules, layout.AtomicCapabilityRule{Fact: fact})
				}
				policy := layout.AtomicProfilePolicy{Activation: activation, Provenance: "synthetic global policy", Reason: "profile forbids atomics"}
				plan, err := plan.WithAtomicCapabilityRules(policy, rules)
				if err != nil {
					t.Fatal(err)
				}
				analyzer, errors := analyzeAtomicCapabilities(t, plan)
				if len(errors) != 4 {
					t.Fatalf("want one policy error for each reachable atomic operation, got %v", errors)
				}
				for _, diagnostic := range errors {
					if diagnostic.ID != diagnostics.AtomicTargetCapability || !strings.Contains(diagnostic.Message, "global atomic activation is "+string(activation)) || !strings.Contains(diagnostic.Message, "Ordinary context") || !strings.Contains(diagnostic.Help, policy.Reason) || !strings.Contains(diagnostic.Help, policy.Provenance) {
						t.Fatalf("incomplete policy diagnostic: %+v", diagnostic)
					}
				}
				for _, result := range analyzer.AtomicCapabilities() {
					if result.Requirement.Key.Context == "" {
						if result.Availability != layout.AtomicUnknown {
							t.Fatal("unrooted context acquired a definitive fact")
						}
						continue
					}
					if result.Capability.Activation != activation {
						t.Fatalf("physical evidence replaced global policy: %+v", result)
					}
					if result.Availability != layout.AtomicUnsupported {
						t.Fatal("known profile prohibition did not reject the requirement")
					}
					if evidence == "supported" && result.Capability.Availability != layout.AtomicSupported {
						t.Fatal("profile denial erased physical support")
					}
				}
			})
		}
	}
}

// TestAtomicUnresolvedPolicyStaysUnproven keeps physical proof separate from
// permission: analysis can continue, but the result cannot certify execution.
// Rules: rules/platform/target_profiles.md §19; rules/concurrency/atomics.md §37A(11)-(12);
// rules/compiler/semantic_ir.md §123B(3).
func TestAtomicUnresolvedPolicyStaysUnproven(t *testing.T) {
	base := atomicCapabilityPlan(t)
	requests, errors := analyzeAtomicCapabilities(t, base)
	if len(errors) != 0 {
		t.Fatal(errors)
	}
	var facts []layout.AtomicCapability
	for _, request := range requests.AtomicCapabilities() {
		if request.Requirement.Key.Context == "" {
			continue
		}
		facts = append(facts, layout.AtomicCapability{Key: request.Requirement.Key, Availability: layout.AtomicSupported, Provenance: "synthetic implementation proof",
			Implementation: layout.AtomicImplementation{Kind: layout.AtomicPlatformPrimitive, Identity: "synthetic-atomic", Blocking: layout.AtomicPropertyNo, InterruptSafe: layout.AtomicPropertyYes}})
	}
	plan, err := base.WithAtomicCapabilities(facts)
	if err != nil {
		t.Fatal(err)
	}
	analyzer, errors := analyzeAtomicCapabilities(t, plan)
	if len(errors) != 0 {
		t.Fatalf("unproven optional permission became a source error: %v", errors)
	}
	for _, result := range analyzer.AtomicCapabilities() {
		if result.Requirement.Key.Context == "" {
			continue
		}
		if result.Availability != layout.AtomicUnknown || result.Capability.Availability != layout.AtomicSupported || !strings.Contains(result.Missing, "global atomic profile activation") {
			t.Fatalf("physical implementation alone certified the operation: %+v", result)
		}
	}
}
