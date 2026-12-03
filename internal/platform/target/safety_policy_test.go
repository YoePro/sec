package target

import "testing"

// TestProfileSafetyPolicyEveryFamily exercises all registered canonical families
// with baseline and noalloc policies. Unknown resource/runtime/provider facts and
// runtime-free BareMetal never weaken the mandatory safety policy.
// Rules: rules/platform/target_profiles.md §§6-7,12,23.
func TestProfileSafetyPolicyEveryFamily(t *testing.T) {
	seen := map[ProfileFamily]bool{}
	for _, definition := range Definitions() {
		family, err := definition.ProfileFamily()
		if err != nil {
			continue // Unmapped registry entries cannot publish resolved profiles.
		}
		seen[family] = true
		for _, mode := range []string{"", "noalloc"} {
			profile, err := ResolveTargetProfile(definition, "", mode, "")
			if err != nil {
				t.Fatal(err)
			}
			before := profile
			policy, err := profile.SafetyPolicy()
			if err != nil || policy != StaticProofOrDynamicCheck || before != profile {
				t.Fatalf("%s/%s %q safety policy = %q, %v", definition.OS, definition.Arch, mode, policy, err)
			}
			for _, proven := range []bool{false, true} {
				canElide, err := policy.CanElideMandatoryCheck(proven)
				if err != nil || canElide != proven {
					t.Fatalf("%s must retain an unproven mandatory check: proven=%v, elide=%v, err=%v", family, proven, canElide, err)
				}
			}
		}
	}
	for _, family := range ProfileFamilies() {
		if !seen[family] {
			t.Fatalf("canonical family %s received no real registry coverage", family)
		}
	}
}

// TestProfileSafetyPolicyRejectsWeakening rejects invented policies even with an
// asserted proof. An invalid policy never returns positive elision permission.
// Rules: rules/platform/target_profiles.md §12.
func TestProfileSafetyPolicyRejectsWeakening(t *testing.T) {
	for _, policy := range []SafetyCheckPolicy{"", "none", "disabled", "unchecked", "unsafe", "release", "runtime-free"} {
		for _, proven := range []bool{false, true} {
			if canElide, err := policy.CanElideMandatoryCheck(proven); err == nil || canElide {
				t.Fatalf("invalid policy %q granted check omission: %v, %v", policy, canElide, err)
			}
		}
	}
}

// TestProfileSafetyPolicyNeedsResolvedIdentity rejects guessed families and
// incomplete profile identities. A derived identity inherits the mandatory policy
// of its canonical lineage; this query alone does not validate a derived profile.
// Rules: rules/platform/target_profiles.md §§4,12,23-24.
func TestProfileSafetyPolicyNeedsResolvedIdentity(t *testing.T) {
	for _, profile := range []ResolvedTargetProfile{
		{}, {BaseProfileFamily: FamilyHosted},
		{TargetProfileIdentity: "test", BaseProfileFamily: ""},
		{TargetProfileIdentity: "test", BaseProfileFamily: "freestanding"},
		{TargetProfileIdentity: "test", BaseProfileFamily: "release"},
		{TargetProfileIdentity: " ", BaseProfileFamily: FamilyBareMetal},
	} {
		if policy, err := profile.SafetyPolicy(); err == nil || policy != "" {
			t.Fatalf("unresolved profile acquired policy %q, %v", policy, err)
		}
	}
	lineage := ResolvedTargetProfile{TargetProfileIdentity: "test-derived", BaseProfileFamily: FamilyBareMetal}
	if policy, err := lineage.SafetyPolicy(); err != nil || policy != StaticProofOrDynamicCheck {
		t.Fatalf("derived lineage weakened mandatory safety: %q, %v", policy, err)
	}
}

// TestProfileSafetyFingerprint records mandatory safety as an explicit dependency
// and invalidates composite keys that predate that dependency. Narrow resource
// and allocation keys retain their independent meanings.
// Rules: rules/platform/target_profiles.md §§12,33-34.
func TestProfileSafetyFingerprint(t *testing.T) {
	var shared string
	for _, identity := range [][2]string{{"linux", "amd64"}, {"freertos", "cortex-m4"}, {"baremetal", "cortex-m4"}} {
		definition := targetByOSArch(t, identity[0], identity[1])
		profile, err := ResolveTargetProfile(definition, "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		fingerprints := requireProfileFingerprints(t, definition, profile)
		if len(fingerprints.Safety) != 64 || (shared != "" && shared != fingerprints.Safety) {
			t.Fatal("equivalent mandatory safety policies have different or missing keys")
		}
		shared = fingerprints.Safety
		oldComposite := profileFactDigest("profile", fingerprints.Identity, fingerprints.Allocation, fingerprints.Resources)
		if fingerprints.Profile == oldComposite {
			t.Fatal("composite profile key omitted its new safety dependency")
		}
	}
}
