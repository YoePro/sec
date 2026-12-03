package layout

import "fmt"

// ContextCapabilityPolicy can inherit global permission or restrict it. There
// is deliberately no context-local enable or availability override: physical
// evidence and global profile policy retain their independent authorities.
// Rules: rules/platform/target_profiles.md §19; rules/concurrency/atomics.md §37A(8),(11).
type ContextCapabilityPolicy string

const (
	ContextInheritCapability ContextCapabilityPolicy = "inherit"
	ContextDisableCapability ContextCapabilityPolicy = "disabled"
)

// ForContext applies an explicit restriction for a canonical invocation category.
// Inheritance preserves optional Unknown evidence and unresolved permission;
// neither becomes positive proof. Disabling a context changes permission only,
// never erases physical support or invents unsupported hardware. Domain-specific
// blocking/ISR/provenance/implementation checks remain required after this query.
// Missing or invented categories/policies fail closed, without choosing Ordinary.
// Rules: rules/platform/target_profiles.md §§3,19; rules/platform/platform_model.md §14;
// rules/concurrency/atomics.md §37A(8),(11)-(12).
func (global CapabilityState) ForContext(context ContextID, policy ContextCapabilityPolicy) (CapabilityState, error) {
	if err := context.Validate(); err != nil {
		return CapabilityState{}, err
	}
	if !global.Availability.Valid() {
		return CapabilityState{}, fmt.Errorf("context %s requires explicit global capability availability, got %q", context, global.Availability)
	}
	switch global.Activation {
	case CapabilityEnabled, CapabilityDisabled, CapabilityNotApplicable, CapabilityUnresolved, CapabilityActivationUnknown:
	default:
		return CapabilityState{}, fmt.Errorf("context %s has invalid global activation %q", context, global.Activation)
	}
	switch policy {
	case ContextInheritCapability:
		return global, nil
	case ContextDisableCapability:
		global.Activation = CapabilityDisabled
		return global, nil
	}
	return CapabilityState{}, fmt.Errorf("context %s policy %q must inherit or restrict global permission; it cannot enable a capability", context, policy)
}
