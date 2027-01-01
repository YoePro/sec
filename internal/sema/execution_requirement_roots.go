package sema

import (
	"fmt"

	"sec/internal/layout"
)

// physicalThreadRootDenial checks selected target evidence for a callable
// contract, independently of whether its body spells Thread.Current. Unknown
// remains unknown in language-only analysis, as for the direct operation; a
// denied or foreign-plan proof cannot authorize an indirect invocation.
// Rules: rules/concurrency/cancellation.md — §§24,24A(6),(9); MD-138 T45;
// rules/platform/platform_model.md — §§9,23.
func (a *Analyzer) physicalThreadRootDenial() string {
	plan := a.targetCapabilityPlan
	if !plan.PhysicalThreads.Defined() {
		return ""
	}
	fact, err := plan.PhysicalThreadCapability()
	if err != nil {
		return "invalid selected physical-thread capability: " + err.Error()
	}
	if fact.Availability.Requirement() == layout.RequirementInvalid {
		return fmt.Sprintf("target %s/%s profile %s does not provide physical-thread identity: %s (evidence: %s)", plan.TargetOS, plan.TargetArch, plan.Profile, fact.Reason, fact.Provenance)
	}
	return ""
}
