package layout

// CapabilityAvailability is canonical platform evidence, independent of profile
// permission, source eligibility, runtime failure and compiler/toolchain support.
// Missing evidence is Unknown, never an inferred Supported or Unsupported fact.
// Rules: rules/platform/platform_model.md §14; rules/platform/target_profiles.md §3.
type CapabilityAvailability string

const (
	CapabilitySupported   CapabilityAvailability = "supported"
	CapabilityUnsupported CapabilityAvailability = "unsupported"
	CapabilityUnknown     CapabilityAvailability = "unknown"
)

// Valid recognizes the three availability facts. The empty value has not yet
// been resolved to an explicit Unknown fact and cannot supply positive proof.
// Rules: rules/platform/platform_model.md §§14,21.
func (a CapabilityAvailability) Valid() bool {
	switch a {
	case CapabilitySupported, CapabilityUnsupported, CapabilityUnknown:
		return true
	}
	return false
}

// CapabilityActivation is profile permission, separate from availability.
// Unresolved and the legacy allocation Unknown spelling represent construction
// states, not additional resolved permissions. Keeping their wire values avoids
// reinterpreting previously serialized allocation or atomic evidence.
// Rules: rules/platform/platform_model.md §14; rules/platform/target_profiles.md §§3,23.
type CapabilityActivation string

const (
	CapabilityEnabled           CapabilityActivation = "enabled"
	CapabilityDisabled          CapabilityActivation = "disabled"
	CapabilityNotApplicable     CapabilityActivation = "not-applicable"
	CapabilityUnresolved        CapabilityActivation = ""
	CapabilityActivationUnknown CapabilityActivation = "unknown"
)

// Resolved recognizes only the three canonical activation states. It does not
// prove availability or validate a domain's provenance and implementation facts.
// Rules: rules/platform/platform_model.md §14; rules/platform/target_profiles.md §23.
func (a CapabilityActivation) Resolved() bool {
	switch a {
	case CapabilityEnabled, CapabilityDisabled, CapabilityNotApplicable:
		return true
	}
	return false
}

// CapabilityState preserves availability and activation as independent facts.
// Optional Unknown evidence may survive in an analysis plan; consumers requiring
// the capability must discharge that obligation before executable emission.
// Rules: rules/platform/platform_model.md §14 (MD-095); rules/platform/target_profiles.md §3.
type CapabilityState struct {
	Availability CapabilityAvailability
	Activation   CapabilityActivation
}

// AllowsUse requires positive support and explicit permission. It never enables
// a feature, repairs unresolved evidence or grants context-specific permission.
// Domain-specific implementation, provenance and safety checks remain required.
// Rules: rules/platform/platform_model.md §14; rules/platform/target_profiles.md §§3,19.
func (s CapabilityState) AllowsUse() bool {
	return s.Availability == CapabilitySupported && s.Activation == CapabilityEnabled
}
