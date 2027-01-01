package target

import (
	"testing"

	"sec/internal/layout"
)

// Plan resolution is deterministic, and each domain fingerprint changes with
// the facts of its domain only. What selected a value explains it, but never
// reaches a fingerprint: see project.PlanSelection.Provenance.
// Rules: rules/platform/platform_model.md — §§ 20, 23, 27.
func TestPlanResolutionFingerprintsAndProvenance(t *testing.T) {
	resolve := func(target Target) layout.PlanFingerprints {
		t.Helper()
		definition, err := ResolveIdentity(target)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		return plan.Fingerprints()
	}
	linux := resolve(Target{OS: "linux", Arch: "amd64"})
	for range 5 {
		if again := resolve(Target{OS: "linux", Arch: "amd64"}); again != linux {
			t.Fatalf("fingerprints depend on the attempt: %+v vs %+v", again, linux)
		}
	}
	// The runtime differs because only amd64 has a qualified system heap
	// (rules/platform/target_profiles.md — § 41A(2)).
	arm := resolve(Target{OS: "linux", Arch: "arm64"})
	if arm.Architecture == linux.Architecture || arm.Link == linux.Link || arm.Plan == linux.Plan || arm.Runtime == linux.Runtime {
		t.Errorf("arm64 vs amd64 fingerprints: %+v vs %+v", arm, linux)
	}
	if _, err := ResolveIdentity(Target{OS: "plan9", Arch: "mips"}); err == nil {
		t.Error("an unknown target resolved")
	}
}
