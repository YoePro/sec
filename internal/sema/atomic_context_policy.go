package sema

import (
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
)

// reportAtomicProfileRestriction rejects reachable use independently of physical
// implementation evidence. Missing layout or an operation-specific context proof
// cannot enable a globally forbidden facility. The physical result remains intact
// for diagnostics/analysis, and the same occurrence does not also report a physical
// Unsupported error. Unresolved policy remains a separate proof obligation.
// Rules: rules/platform/target_profiles.md §§3,19,29; rules/concurrency/atomics.md §37A(11)-(12).
func (a *Analyzer) reportAtomicProfileRestriction(source lexer.Token, requirement layout.AtomicRequirement, policy layout.AtomicProfilePolicy) bool {
	if policy.Activation != layout.AtomicDisabled && policy.Activation != layout.AtomicNotApplicable {
		return false
	}
	subject := "atomic.Fence"
	if requirement.SemanticTypeID != "" {
		subject = "Atomic[" + requirement.SemanticTypeID + "]." + requirement.Key.Operation
	}
	orders := requirement.Key.Order
	if requirement.Key.FailureOrder != "" {
		orders += "/" + requirement.Key.FailureOrder
	}
	a.addPlatformErrorAtToken(source, diagnostics.AtomicTargetCapability, diagnostics.DisabledCapability,
		"Remove the reachable atomic use or select a target/profile that permits it. A context-specific implementation cannot enable a globally forbidden capability. "+policy.Reason+" Profile policy: "+policy.Provenance,
		"selected target %s/%s profile %s does not permit %s with order %s in %s context: global atomic activation is %s",
		a.targetCapabilityPlan.TargetOS, a.targetCapabilityPlan.TargetArch, a.targetCapabilityPlan.Profile, subject, orders, requirement.Key.Context, policy.Activation)
	return true
}
