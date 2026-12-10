package sema

import "sec/internal/ast"

// CanContinue is the single arm-continuation interpretation shared by cleanup,
// match coverage consumers and Semantic IR. Unknown flow cannot prove an exit.
// Rules: rules/control-flow/flowcontrol_match.md — §§18–24,34.
func (flow ResolvedMatchArmFlow) CanContinue() bool {
	switch flow {
	case MatchArmReturns, MatchArmTerminates, MatchArmLoopControl:
		return false
	}
	return true
}

// Valid distinguishes recorded flow from absent/future metadata at executable
// boundaries. It does not infer a body or reconstruct exhaustiveness.
// Rules: rules/compiler/semantic_ir.md — §§69–70;
// rules/control-flow/flowcontrol_match.md — §23.
func (flow ResolvedMatchArmFlow) Valid() bool {
	switch flow {
	case MatchArmProducesValue, MatchArmContinues, MatchArmReturns, MatchArmTerminates, MatchArmLoopControl:
		return true
	}
	return false
}

// recordMatchArmFlow freezes an arm's completed body result before its owned
// binding cleanup runs. Cleanup, branch joins and the published match plan then
// consume this same fact, including a direct terminal expression operation.
// Rules: rules/control-flow/flowcontrol_match.md — §§18–24;
// rules/memory/destruction.md — §§6.1–6.2; rules/tooling/testing.md — §12.2.
func (a *Analyzer) recordMatchArmFlow(arm *ast.MatchArm, valueContext bool) {
	flow := MatchArmContinues
	switch {
	case arm.ReturnBody != nil:
		flow = MatchArmReturns
	case arm.BlockBody != nil && !a.blockCanFallThrough(arm.BlockBody):
		if a.blockDefinitelyReturns(arm.BlockBody) {
			flow = MatchArmReturns
		} else {
			flow = MatchArmTerminates
		}
	case arm.Body != nil && a.isTerminalTestingStatement(&ast.ExpressionStatement{Expression: arm.Body}):
		flow = MatchArmReturns
	case arm.Body != nil:
		if typ, ok := a.ResolvedTypeOf(arm.Body); ok && typ.Kind == NeverType {
			flow = MatchArmTerminates
		} else if valueContext {
			flow = MatchArmProducesValue
		}
	case arm.BlockBody != nil && valueContext:
		flow = MatchArmProducesValue
	}
	if a.matchArmFlows == nil {
		a.matchArmFlows = map[*ast.MatchArm]ResolvedMatchArmFlow{}
	}
	a.matchArmFlows[arm] = flow
}
