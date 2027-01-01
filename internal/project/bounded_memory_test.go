package project

import (
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/platform/target"
)

// MD-152 §2: policy is independent of family, obeys scope precedence,
// cannot weaken mandatory strictness and contributes to plan identity.
func TestBoundedMemorySelection(t *testing.T) {
	manifest := `[variant.board.allocation]
bounded_memory = "strict"
[target.app.allocation]
bounded_memory = "permissive"
[target.app.variant.board.allocation]
bounded_memory = "strict"
`
	for _, family := range []string{"hosted", "rtos", "freestanding"} {
		t.Run(family, func(t *testing.T) {
			definition := target.Definition{OS: map[string]string{"hosted": "linux", "rtos": "freertos", "freestanding": "baremetal"}[family], Profile: family}
			base, err := (PlanSelection{}).ResolveTargetProfile(definition)
			if err != nil || base.BoundedMemory != (layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryPermissive, Provenance: "default"}) {
				t.Fatalf("default = %+v, %v", base, err)
			}
			selection, problems := ResolvePlanSelection(manifest, "app", "board")
			if len(problems) != 0 {
				t.Fatal(problems)
			}
			profile, err := selection.ResolveTargetProfile(definition)
			if err != nil || profile.BoundedMemory != (layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryStrict, Provenance: "target.app.variant.board.allocation"}) {
				t.Fatalf("selection = %+v, %v", profile, err)
			}
			if profile.AllocationActivation != base.AllocationActivation || profile.ProviderIdentity != base.ProviderIdentity {
				t.Fatal("strict policy changed allocation activation or provider")
			}
			before, err := definition.ProfileFingerprints(base)
			if err != nil {
				t.Fatal(err)
			}
			after, err := definition.ProfileFingerprints(profile)
			if err != nil || before.Identity == after.Identity || before.Allocation == after.Allocation || before.Profile == after.Profile {
				t.Fatalf("policy did not affect fingerprint: %v", err)
			}
			targetScope, problems := ResolvePlanSelection(strings.Split(manifest, "[target.app.variant.board.allocation]")[0], "app", "board")
			if len(problems) != 0 || targetScope.BoundedMemory != (layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryPermissive, Provenance: "target.app.allocation"}) {
				t.Fatalf("target override = %+v, %v", targetScope, problems)
			}
			otherScope, _ := ResolvePlanSelection(manifest, "", "board")
			otherProfile, err := otherScope.ResolveTargetProfile(definition)
			if err != nil {
				t.Fatal(err)
			}
			other, err := definition.ProfileFingerprints(otherProfile)
			if err != nil || other.Profile == after.Profile {
				t.Fatalf("provenance did not affect fingerprint: %v", err)
			}
			definition.MandatoryBoundedMemoryStrict = "platform constraint"
			if _, err := selection.ResolveTargetProfile(definition); err == nil || !strings.Contains(err.Error(), "[target.app.allocation]") {
				t.Fatalf("overridden weakening should still fail: %v", err)
			}
			mandatory, err := otherScope.ResolveTargetProfile(definition)
			if err != nil || mandatory.BoundedMemory != (layout.BoundedMemoryFacts{Policy: layout.BoundedMemoryStrict, Provenance: "platform constraint"}) {
				t.Fatalf("mandatory = %+v, %v", mandatory, err)
			}
		})
	}
	for _, value := range []string{`"Strict"`, `""`, "true"} {
		_, problems := ResolvePlanSelection("[variant.board.allocation]\nbounded_memory = "+value, "", "board")
		if len(problems) != 1 || !strings.Contains(problems[0].Error(), "[variant.board.allocation].bounded_memory") {
			t.Fatalf("invalid value %s: %v", value, problems)
		}
	}
}
