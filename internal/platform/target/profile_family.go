package target

import (
	"encoding/json"
	"fmt"

	"sec/internal/diagnostics"
)

// ProfileFamily is a compiler-known capability/policy baseline, independent of
// OS, CPU, ABI, runtime, device, build options and allocation mode. Its zero
// value is unresolved and cannot select a family for a frozen profile.
// Rules: rules/platform/target_profiles.md §§2,4,41(1)-(3).
type ProfileFamily string

const (
	FamilyHosted    ProfileFamily = "hosted"
	FamilyRTOS      ProfileFamily = "rtos"
	FamilyBareMetal ProfileFamily = "baremetal"
)

// ProfileFamilies returns a detached inventory of the three canonical Sec 0.1
// families. A family name alone supplies no evidence of any runtime capability.
// Rules: rules/platform/target_profiles.md §4.
func ProfileFamilies() [3]ProfileFamily {
	return [3]ProfileFamily{FamilyHosted, FamilyRTOS, FamilyBareMetal}
}

// ParseProfileFamily accepts only canonical family selections. Transitional
// registry labels are mapped by Definition.ProfileFamily, not accepted as
// project policy; build profiles and allocation modes are separate identities.
// Rules: rules/platform/target_profiles.md §§2,4,41(1)-(3).
func ParseProfileFamily(value string) (ProfileFamily, error) {
	for _, family := range ProfileFamilies() {
		if string(family) == value {
			return family, nil
		}
	}
	return "", diagnostics.PlatformErrorf(diagnostics.UnknownDefinition, "unknown target-profile family %q; expected hosted, rtos or baremetal", value)
}

// MarshalJSON retains established wire identities and rejects invented families.
// Empty is retained only as an explicit unresolved inspection value; profile
// resolution itself must supply one of the canonical nonempty families.
// Rules: rules/platform/target_profiles.md §§4,22-23,41(1).
func (family ProfileFamily) MarshalJSON() ([]byte, error) {
	if family != "" {
		if _, err := ParseProfileFamily(string(family)); err != nil {
			return nil, err
		}
	}
	return json.Marshal(string(family))
}

// UnmarshalJSON validates a detached family value before replacing the receiver.
// Transport never normalizes a registry alias into project policy or turns null
// into a successful family selection. Empty stays explicitly unresolved.
// Rules: rules/platform/target_profiles.md §§4,22-23,41(1)-(2).
func (family *ProfileFamily) UnmarshalJSON(data []byte) error {
	var value *string
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("target-profile family must be a string: %w", err)
	}
	if value == nil {
		return fmt.Errorf("target-profile family cannot be null")
	}
	var parsed ProfileFamily
	if *value != "" {
		var err error
		parsed, err = ParseProfileFamily(*value)
		if err != nil {
			return err
		}
	}
	*family = parsed
	return nil
}
