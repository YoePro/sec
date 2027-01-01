package layout

// RequirementOutcome is the answer to one program requirement against the
// frozen facts of a plan. The facts are values: asking never changes them.
// Rules: rules/platform/target_profiles.md — § 29.
type RequirementOutcome string

const (
	// RequirementValid has positive support and permission.
	RequirementValid RequirementOutcome = "valid"
	// RequirementInvalid is proven unsupported or turned off by the profile.
	RequirementInvalid RequirementOutcome = "invalid"
	// RequirementUnproven is open: analysis may carry it, but executable
	// emission has to prove or reject it.
	RequirementUnproven RequirementOutcome = "unproven"
)

// Requirement answers a requirement that depends on availability alone.
// Rules: rules/platform/target_profiles.md — § 29.
func (a CapabilityAvailability) Requirement() RequirementOutcome {
	switch a {
	case CapabilitySupported:
		return RequirementValid
	case CapabilityUnsupported:
		return RequirementInvalid
	}
	return RequirementUnproven
}

// Requirement answers a requirement of the capability. A profile that turns a
// capability off refuses it even when nothing shows that the platform has it.
// Rules: rules/platform/target_profiles.md — §§ 3, 29.
func (s CapabilityState) Requirement() RequirementOutcome {
	switch {
	case s.AllowsUse():
		return RequirementValid
	case s.Availability == CapabilityUnsupported, s.Activation == CapabilityDisabled, s.Activation == CapabilityNotApplicable:
		return RequirementInvalid
	}
	return RequirementUnproven
}
