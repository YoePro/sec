package sema

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/layout"
)

// validateChannelTargetConfiguration consumes exact selected-plan contracts.
// Missing evidence keeps ordinary source typing available but cannot enable
// optional features; neither singleton support nor the host proves a combination.
// Rules: rules/concurrency/channels.md §§6(3–7),19(4),24,56.
func (a *Analyzer) validateChannelTargetConfiguration(configuration *ResolvedChannelConfiguration) bool {
	features := layout.ChannelFeatures(0)
	for _, name := range configuration.Capabilities {
		switch name {
		case "Revocation":
			features |= layout.ChannelRevocation
		case "Expiration":
			features |= layout.ChannelExpiration
		case "ISRSafeSend":
			features |= layout.ChannelISRSafeSend
		case "Statistics":
			features |= layout.ChannelStatistics
		default:
			a.reportCapabilityUnavailable(configuration.Token, "Use only canonical ChannelCapability members.", "unknown channel capability %s", name)
			return false
		}
	}
	plan := a.targetCapabilityPlan
	fact := layout.ChannelCapability{Features: features, Availability: layout.CapabilityUnknown}
	if len(plan.Channels.Facts()) > 0 {
		var err error
		fact, err = plan.ChannelCapability(features)
		if err != nil {
			a.reportCapabilityUnavailable(configuration.Token, "Resolve the selected CompilationPlan again; channel evidence cannot cross target/profile changes.", "invalid selected channel capability: %s", err)
			return false
		}
	}
	if fact.Availability == layout.CapabilityUnsupported || features != 0 && fact.Availability != layout.CapabilitySupported {
		label := joinCapabilities(configuration.Capabilities)
		if features == 0 {
			label = "ordinary channels (no optional features)"
		}
		detail := fact.Reason
		if detail == "" {
			detail = "no verified contract for this exact capability combination"
		}
		help := fmt.Sprintf("Select a target/profile with a verified contract for the complete capability set; features are never silently removed. Selected target: %s/%s, profile %s. %s. Evidence: %s.", plan.TargetOS, plan.TargetArch, plan.Profile, detail, fact.Provenance)
		if fact.Availability == layout.CapabilityUnknown {
			a.reportCapabilityUnavailable(configuration.Token, help,
				"selected target does not establish support for channel capability %s", joinCapabilities(configuration.Capabilities))
			return false
		}
		a.reportCapabilityUnavailable(configuration.Token,
			help,
			"selected target does not establish support for channel capability %s: %s", label, detail)
		return false
	}
	if fact.Availability == layout.CapabilitySupported && configuration.MaxSenders.Cmp(new(big.Int).SetUint64(fact.MaxSenders)) > 0 {
		a.reportCapabilityUnavailable(configuration.Token,
			fmt.Sprintf("Select MaxSenders at most %d, or a target/profile with a larger verified sender limit. Evidence: %s.", fact.MaxSenders, fact.Provenance),
			"channel MaxSenders %s exceeds selected target/profile maximum %d", configuration.MaxSenders.String(), fact.MaxSenders)
		return false
	}
	configuration.TargetContract = fact
	configuration.PlanFingerprint = a.planFingerprints.Plan
	return true
}

// recordDefaultChannelConfiguration retains the simple constructor's selected
// sender limit only when established by a contract for the empty feature set.
// Unknown target support never becomes a guessed profile default.
// Rules: rules/concurrency/channels.md §§6(7),20,56.
func (a *Analyzer) recordDefaultChannelConfiguration(call *ast.CallExpression) {
	if a.summaryPass || len(a.targetCapabilityPlan.Channels.Facts()) == 0 {
		return
	}
	fact, err := a.targetCapabilityPlan.ChannelCapability(0)
	if err != nil {
		a.reportCapabilityUnavailable(call.Token, "Resolve the selected CompilationPlan again.", "invalid selected channel capability: %s", err)
		return
	}
	if fact.Availability == layout.CapabilityUnknown {
		return
	}
	configuration := ResolvedChannelConfiguration{Token: call.Token, MaxSenders: new(big.Int).SetUint64(fact.DefaultMaxSenders), Capabilities: []string{}}
	if a.validateChannelTargetConfiguration(&configuration) {
		a.resolvedChannelConfigurations[call] = configuration
	}
}
