package layout

import (
	"reflect"
	"strings"
	"testing"
	"unicode"
)

// Each capability has one field of the same name, and setting or asking for
// one capability never touches another. The zero value proves nothing.
// Rules: rules/platform/target_profiles.md — §§ 6, 22, 29, 30.
func TestProfileCapabilitiesNameTheirFields(t *testing.T) {
	typ := reflect.TypeFor[ProfileCapabilities]()
	if typ.NumField() != len(ProfileCapabilityList()) {
		t.Fatalf("%d fields for %d capabilities", typ.NumField(), len(ProfileCapabilityList()))
	}
	on := CapabilityState{Availability: CapabilitySupported, Activation: CapabilityEnabled}
	full := ProfileCapabilities{}
	for index, capability := range ProfileCapabilityList() {
		name := strings.Builder{}
		for position, letter := range typ.Field(index).Name {
			if unicode.IsUpper(letter) && position != 0 {
				name.WriteByte('-')
			}
			name.WriteRune(unicode.ToLower(letter))
		}
		if capability.String() != name.String() {
			t.Errorf("%s is stored in %s", capability, typ.Field(index).Name)
		}
		if full.Resolved() || full.State(capability).Requirement() != RequirementUnproven {
			t.Errorf("%s is answered before it is resolved", capability)
		}
		one := ProfileCapabilities{}.With(capability, on)
		if !reflect.ValueOf(one).Field(index).Equal(reflect.ValueOf(on)) || one.State(capability) != on {
			t.Errorf("%s: %+v", capability, one)
		}
		full = full.With(capability, on)
	}
	if !full.Resolved() || full.State(ProfileCapability(200)).Availability != CapabilityUnknown {
		t.Error("a complete profile is not resolved, or an unknown capability is known")
	}
}

// What the profile permits is a fact of the plan: it changes the runtime and
// execution identities, and no representation.
// Rules: rules/platform/target_profiles.md — §§ 33, 34; rules/platform/platform_model.md — § 23.
func TestProfileCapabilitiesChangeOnlyRuntimeFingerprints(t *testing.T) {
	plan := ResolvedScalarPlan{TargetOS: "linux", TargetArch: "amd64", PointerWidthBits: 64, Endianness: LittleEndian, Profile: "hosted"}
	before := plan.Fingerprints()
	plan.Capabilities = plan.Capabilities.With(CapabilityTasks, CapabilityState{Availability: CapabilitySupported, Activation: CapabilityDisabled})
	after := plan.Fingerprints()
	if before.Runtime == after.Runtime || before.Execution == after.Execution || before.Plan == after.Plan {
		t.Error("the capabilities are missing from the plan identity")
	}
	if before.Architecture != after.Architecture || before.Layout != after.Layout || before.Memory != after.Memory || before.ABI != after.ABI || before.Link != after.Link {
		t.Error("the capabilities changed an unrelated identity")
	}
}
