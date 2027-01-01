package sema

import (
	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// validateWallClockCapability rejects each reachable call from the program
// into core that reads the UTC wall clock when the selected plan does not
// provide UTCWallClock. A current-time read no root reaches, and the core
// declarations themselves, require nothing. Analysis without a selected target
// stays silent; Semantic IR repeats the check for the code it builds.
// Rules: rules/platform/platform_model.md — § 14.1; rules/types/temporal.md — § 3.
func (a *Analyzer) validateWallClockCapability() {
	plan := a.targetCapabilityPlan
	if plan.PointerWidthBits == 0 || plan.Profile == "" || plan.UTCWallClock().Requirement() == layout.RequirementValid {
		return
	}
	reads := map[CallableID]bool{}
	modules := map[CallableID]string{}
	for _, node := range a.callGraph.Nodes() {
		modules[node.ID] = node.Module
		for _, effect := range a.callGraph.EffectSummary(node.ID).DirectEffects {
			if effect.Kind == EffectMayUseNondeterministicInput {
				reads[node.ID] = true
			}
		}
	}
	if len(reads) == 0 {
		return
	}
	reachable := map[CallableID]bool{}
	for _, root := range a.callGraph.Roots() {
		for id := range a.callGraph.reachableIDsFrom(root.Node) {
			reachable[id] = true
		}
	}
	state := plan.UTCWallClock()
	for _, site := range a.callGraph.sites {
		if !reachable[site.Caller] || modules[site.Caller] == "core" {
			continue
		}
		for _, target := range site.Targets {
			if modules[target] != "core" || !a.readsWallClock(target, reads) {
				continue
			}
			a.addPlatformErrorAtToken(site.Source, diagnostics.WallClockCapability, capabilityCause(state),
				"Build for a hosted target, or get the time from a device or a parameter on this one; date, time, datetime and duration values need no clock.",
				"target %s/%s profile %s does not provide the UTC wall clock that this current time read requires (UTCWallClock is %s)",
				plan.TargetOS, plan.TargetArch, plan.Profile, state.Availability)
			break
		}
	}
}

// capabilityCause tells a capability that the profile turns off from one that
// the platform does not have or that nothing shows it has. An unsupported
// capability is missing whatever the profile says.
// Rules: rules/platform/platform_model.md — §§ 14, 24.
func capabilityCause(state layout.CapabilityState) diagnostics.PlatformCause {
	if state.Availability != layout.CapabilityUnsupported && state.Activation == layout.CapabilityDisabled {
		return diagnostics.DisabledCapability
	}
	return diagnostics.MissingRequiredCapability
}

// readsWallClock reports whether a core callable reaches a wall-clock read.
// Rules: rules/platform/platform_model.md — § 14.1.
func (a *Analyzer) readsWallClock(callable CallableID, reads map[CallableID]bool) bool {
	for id := range a.callGraph.reachableIDsFrom(callable) {
		if reads[id] {
			return true
		}
	}
	return false
}
