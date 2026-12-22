package sema

import (
	"sec/internal/abi"
	"sec/internal/layout"
)

// CallABIModel resolves the one ABI authority of the analyzer's selected
// plan over the same resolver ResolvedLayoutFactOf publishes, so a layout ID
// means the same layout in both. It reports false without a selected plan and
// an error for a plan whose target has no callable ABI model.
// Rules: rules/platform/abi.md — §§3,6; package25 §§6,32.
func (a *Analyzer) CallABIModel() (*abi.Model, bool, error) {
	if a == nil {
		return nil, false, nil
	}
	model := a.parameterCostModel()
	if model.resolver == nil {
		return nil, false, nil
	}
	if model.callABI == nil && model.callABIError == nil {
		model.callABI, model.callABIError = abi.ResolveModel(a.targetCapabilityPlan, model.resolver)
		if model.callABI != nil {
			model.callABI = model.callABI.WithCache(abi.NewClassificationCache())
		}
	}
	return model.callABI, true, model.callABIError
}

// LayoutPlanKey is the identity of the active layout plan, which an ABI table
// needs even for a program whose storage has no layout record of its own.
// Rules: rules/memory/layout.md — § 5; rules/platform/abi.md — § 6.
func (a *Analyzer) LayoutPlanKey() (layout.CompilationPlanLayoutKey, bool) {
	if a == nil {
		return layout.CompilationPlanLayoutKey{}, false
	}
	model := a.parameterCostModel()
	if model.resolver == nil {
		return layout.CompilationPlanLayoutKey{}, false
	}
	return model.resolver.Key(), true
}
