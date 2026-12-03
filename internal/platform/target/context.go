package target

import "sec/internal/layout"

// ContextID exposes the canonical compiler invocation category to target-profile
// producers. This is the same type consumed by capability analysis and IR,
// not a profile-specific category namespace. Policies may restrict a category;
// neither the category nor target refinements can enable a forbidden capability.
// Rules: rules/platform/target_profiles.md §19.
type ContextID = layout.ContextID

// ContextCapabilityPolicy shares the canonical restriction-only vocabulary with
// capability consumers, without a profile-specific enable or evidence override.
// Rules: rules/platform/target_profiles.md §19.
type ContextCapabilityPolicy = layout.ContextCapabilityPolicy

const (
	ContextOrdinary          = layout.ContextOrdinary
	ContextTask              = layout.ContextTask
	ContextThread            = layout.ContextThread
	ContextInterrupt         = layout.ContextInterrupt
	ContextStartup           = layout.ContextStartup
	ContextShutdown          = layout.ContextShutdown
	ContextInheritCapability = layout.ContextInheritCapability
	ContextDisableCapability = layout.ContextDisableCapability
)
