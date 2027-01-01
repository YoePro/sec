package sema

import "sec/internal/layout"

// NewAnalyzerWithScalarPlan derives target-sized source integer bounds from the
// authoritative plan defined by rules/types/types.md and rules/memory/layout.md.
// correction5.md forbids Sema from guessing widths from architecture strings.
func NewAnalyzerWithScalarPlan(plan layout.ResolvedScalarPlan) *Analyzer {
	return NewAnalyzerWithScalarPlanAndDepth(plan, AnalysisStandard)
}

// NewAnalyzerWithScalarPlanAndDepth combines the authoritative target scalar
// plan with an analysis budget. Depth selects resources only; the language and
// every mandatory proof stay identical at each depth.
//
// Rules:
//   - rules/compiler/compiler_pipeline.md — § 65(2) analysis-only mode uses the same plan/Sema facts
//   - rules/compiler/compiler_analysis.md — § 62 analysis modes
//   - rules/memory/allocation.md — §22; rules/platform/target_profiles.md — §31
//   - rules/concurrency/mutex.md — §§27,60 selected target/profile lock contracts
//   - rules/concurrency/cancellation.md — §24 selected physical-thread contract
func NewAnalyzerWithScalarPlanAndDepth(plan layout.ResolvedScalarPlan, depth AnalysisDepth) *Analyzer {
	plan.AddressDomains = append([]layout.AddressDomain(nil), plan.AddressDomains...)
	analyzer := NewAnalyzerWithDepth(depth)
	analyzer.targetCapabilityPlan = plan
	analyzer.rebuildBase = func() *Analyzer { return NewAnalyzerWithScalarPlanAndDepth(plan, depth) }
	analyzer.targetProfile = plan.Profile
	analyzer.SetAllocationCapabilities(plan.AllocationCapabilities())
	analyzer.planTargetOS, analyzer.planTargetArch = plan.TargetOS, plan.TargetArch
	analyzer.planFingerprints = plan.Fingerprints()
	analyzer.referencePolicy = plan.References
	if plan.PointerWidthBits != 32 && plan.PointerWidthBits != 64 {
		return analyzer
	}
	analyzer.types["int"] = targetSignedIntegerType("int", plan.PointerWidthBits)
	analyzer.types["uint"] = targetUnsignedIntegerType("uint", plan.PointerWidthBits)
	// rules/concurrency/threads.md §10: configuration payload bounds follow the selected plan.
	analyzer.types["ThreadConfig"] = builtinThreadConfigType(analyzer.types)
	// MD-014: plain float follows the platform width exactly like int and
	// uint; there is no separate float-width policy.
	// Rules: rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md — §§ 6.3–6.9
	platformFloat := analyzer.types["float"]
	platformFloat.FloatBits = int(plan.PointerWidthBits)
	analyzer.types["float"] = platformFloat
	analyzer.types["ProcessID"] = processIDType(plan.PointerWidthBits)
	analyzer.targetUintWidthBits = plan.PointerWidthBits
	analyzer.scalarPlanWidthBits = plan.PointerWidthBits
	analyzer.registerCFundamentalTypes(plan.CABI)
	analyzer.addressDomains = append([]layout.AddressDomain(nil), plan.AddressDomains...)
	return analyzer
}

// AddressDomain returns the selected plan's hardware address domain with that
// identity; an analyzer built without a plan has none (MD-111 § 1(6)).
func (a *Analyzer) AddressDomain(identity string) (layout.AddressDomain, bool) {
	if a == nil {
		return layout.AddressDomain{}, false
	}
	for _, domain := range a.addressDomains {
		if domain.Identity == identity {
			return domain, true
		}
	}
	return layout.AddressDomain{}, false
}

// UTCWallClock is the selected plan's wall-clock capability; unknown without a
// plan.
// Rules: rules/platform/platform_model.md — § 14.1.
func (a *Analyzer) UTCWallClock() layout.CapabilityState {
	return a.targetCapabilityPlan.UTCWallClock()
}

// ScalarPlanWidthBits is the selected CompilationPlan's pointer width, or
// zero when the analyzer was built without a plan. Plan-specific exactness
// proofs record it (MD-104).
func (a *Analyzer) ScalarPlanWidthBits() uint16 {
	if a == nil {
		return 0
	}
	return a.scalarPlanWidthBits
}

// PlanCPU is the selected CompilationPlan's processor.
// Rules: rules/platform/platform_model.md — §§ 6, 9.
func (a *Analyzer) PlanCPU() layout.CPUModel {
	if a == nil {
		return layout.CPUModel{}
	}
	return a.targetCapabilityPlan.CPU
}

// PlanHeap is the allocation provider of the selected CompilationPlan, zero
// when the plan has none.
// Rules: rules/platform/target_profiles.md — §§ 31, 41(7), 41A(4).
func (a *Analyzer) PlanHeap() layout.HeapProvider {
	if a == nil {
		return layout.HeapProvider{}
	}
	return a.targetCapabilityPlan.Heap
}

// PlanTarget is the selected CompilationPlan's os and arch identity, empty
// when the analyzer was built without a plan; source selection matches
// `@target` selectors against it.
func (a *Analyzer) PlanTarget() (string, string) {
	if a == nil {
		return "", ""
	}
	return a.planTargetOS, a.planTargetArch
}

// PlanFingerprints are the selected CompilationPlan's semantic fingerprints
// (platform_model.md § 23); empty without a plan.
func (a *Analyzer) PlanFingerprints() layout.PlanFingerprints {
	if a == nil {
		return layout.PlanFingerprints{}
	}
	return a.planFingerprints
}

// SetPlanVariant records the project Target and Variant whose plan the
// analyzer was built from, so plan-dependent diagnostics can name them.
// Empty values mean no project selection (a standalone build or an editor).
// Rules: rules/memory/arena.md — § 131(15); rules/platform/target_profiles.md — § 23.
func (a *Analyzer) SetPlanVariant(target, variant string) {
	if a == nil {
		return
	}
	a.planTargetName, a.planVariant = target, variant
}

// planSelectionDisplay names the selected target platform and, when a project
// selected one, its Target and Variant.
// Rules: rules/memory/arena.md — § 131(15).
func (a *Analyzer) planSelectionDisplay() string {
	platform := a.planTargetOS + "/" + a.planTargetArch
	if a.planTargetOS == "" {
		platform = "the selected target"
	}
	switch {
	case a.planVariant != "" && a.planTargetName != "":
		return platform + " (Target " + a.planTargetName + ", Variant " + a.planVariant + ")"
	case a.planVariant != "":
		return platform + " (Variant " + a.planVariant + ")"
	}
	return platform + " (no project Variant selected)"
}

// BoundedMemoryFacts returns the resolved policy of the selected plan.
// Rules: rules/platform/target_profiles.md §41B(4).
func (a *Analyzer) BoundedMemoryFacts() layout.BoundedMemoryFacts {
	return a.targetCapabilityPlan.BoundedMemory
}

// OwnershipBookkeepingFacts returns the resolved policy of the selected plan.
// Rules: rules/platform/target_profiles.md §41C(3).
func (a *Analyzer) OwnershipBookkeepingFacts() layout.OwnershipBookkeepingFacts {
	return a.targetCapabilityPlan.Ownership
}
