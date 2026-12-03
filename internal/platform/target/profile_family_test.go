package target

import (
	"encoding/json"
	"reflect"
	"testing"

	"sec/internal/layout"
)

// TestCanonicalProfileFamilies preserves the complete Sec 0.1 family vocabulary
// without accepting OS/build-profile/allocation identities as families.
// Rules: rules/platform/target_profiles.md §§2,4,41(1)-(3).
func TestCanonicalProfileFamilies(t *testing.T) {
	want := [3]ProfileFamily{"hosted", "rtos", "baremetal"}
	if got := ProfileFamilies(); got != want {
		t.Fatalf("families = %v, want %v", got, want)
	}
	for _, family := range want {
		if parsed, err := ParseProfileFamily(string(family)); err != nil || parsed != family {
			t.Fatal(family, parsed, err)
		}
	}
	for _, value := range []string{"", "Hosted", "RTOS", "BareMetal", "freestanding", "release", "debug", "noalloc", "embedded-arena", "linux", "gnu", " hosted", "hosted ", "custom"} {
		if family, err := ParseProfileFamily(value); err == nil || family != "" {
			t.Fatalf("invalid selection %q = %q, %v", value, family, err)
		}
	}
	copy := ProfileFamilies()
	copy[0] = "custom"
	if ProfileFamilies() != want {
		t.Fatal("caller changed compiler family vocabulary")
	}
}

// TestProfileFamilyResolution verifies the family is canonical at resolution,
// no target can be reclassified, and family selection grants no provider facts.
// Rules: rules/platform/target_profiles.md §§4,41(1)-(7).
func TestProfileFamilyResolution(t *testing.T) {
	for _, test := range []struct {
		os, arch string
		family   ProfileFamily
	}{
		{"linux", "amd64", FamilyHosted},
		{"freertos", "cortex-m4", FamilyRTOS},
		{"baremetal", "cortex-m4", FamilyBareMetal},
	} {
		definition := targetByOSArch(t, test.os, test.arch)
		for _, selected := range []string{"", string(test.family)} {
			profile, err := ResolveTargetProfile(definition, selected, "noalloc", "")
			if err != nil || profile.BaseProfileFamily != test.family || profile.TargetProfileIdentity != string(test.family) ||
				profile.AllocationActivation != layout.AllocationDisabled || profile.ProviderIdentity != "" {
				t.Fatal(test, profile, err)
			}
			data, err := json.Marshal(profile)
			var restored ResolvedTargetProfile
			if err != nil || json.Unmarshal(data, &restored) != nil || !reflect.DeepEqual(restored, profile) {
				t.Fatal("profile family transport changed frozen facts", profile, restored, err)
			}
		}
		for _, selected := range []string{"release", "freestanding", "embedded-arena", "unknown", "hosted", "rtos", "baremetal"} {
			if selected == string(test.family) {
				continue
			}
			profile, err := ResolveTargetProfile(definition, selected, "noalloc", "")
			if err == nil || !reflect.DeepEqual(profile, ResolvedTargetProfile{}) {
				t.Fatal("invalid/reclassifying family published a profile", test, selected, profile, err)
			}
		}
	}
	for _, label := range []string{"", "Hosted", "baremetal", "release", "unknown"} {
		if family, err := (Definition{OS: "linux", Arch: "amd64", Profile: label}).ProfileFamily(); err == nil || family != "" {
			t.Fatal("invented registry label classified target", label, family, err)
		}
	}
}

// TestProfileFamilyJSON distinguishes unresolved inspection from canonical
// selection; malformed input cannot erase a previously valid family.
// Rules: rules/platform/target_profiles.md §§4,22-23,41(1)-(2).
func TestProfileFamilyJSON(t *testing.T) {
	for _, family := range []ProfileFamily{"", FamilyHosted, FamilyRTOS, FamilyBareMetal} {
		data, err := json.Marshal(family)
		if err != nil || string(data) != `"`+string(family)+`"` {
			t.Fatal("family wire identity changed", family, string(data), err)
		}
		var restored ProfileFamily
		if err := json.Unmarshal(data, &restored); err != nil || restored != family {
			t.Fatal("family failed roundtrip", restored, err)
		}
	}
	for _, input := range []string{`null`, `false`, `1`, `{}`, `[]`, `"Hosted"`, `"freestanding"`, `"release"`, `"unknown"`, `"hosted" "rtos"`} {
		family := FamilyHosted
		if err := json.Unmarshal([]byte(input), &family); err == nil || family != FamilyHosted {
			t.Fatal("invalid transport changed prior family", input, family, err)
		}
	}
	if _, err := json.Marshal(ProfileFamily("unknown")); err == nil {
		t.Fatal("invented family escaped as canonical transport")
	}
}
