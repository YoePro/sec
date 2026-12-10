package semantic

import (
	"fmt"

	"sec/internal/sema"
)

// verifyFunctionMatchFlow validates existing arm-flow records and the matching
// body-exit branches. Terminal exits may belong to nested matches and do not
// need an artificial outer merge. Local loop transfers remain noncontinuing.
// Rules: rules/compiler/semantic_ir.md — §§69–70;
// rules/control-flow/flowcontrol_match.md — §§23,34.
func verifyFunctionMatchFlow(function *Function) error {
	if len(function.Matches) == 0 {
		return nil
	}
	type exitKey struct {
		match MatchID
		arm   int
	}
	branches := map[exitKey][]*Operation{}
	for _, block := range function.Blocks {
		if block == nil {
			continue
		}
		for index := range block.Operations {
			operation := &block.Operations[index]
			if operation.MatchStage == "body-exit" && operation.Kind == OpBranch {
				key := exitKey{operation.MatchID, operation.MatchArmIndex}
				branches[key] = append(branches[key], operation)
			}
		}
	}
	for _, match := range function.Matches {
		plan := sema.ResolvedMatchPlan{Exhaustive: match.Exhaustive}
		for _, arm := range match.Arms {
			flow := sema.ResolvedMatchArmFlow(arm.Flow)
			if !flow.Valid() {
				return fmt.Errorf("match %d arm %d has invalid flow %q", match.ID, arm.SourceIndex, arm.Flow)
			}
			if match.ValueContext && flow == sema.MatchArmContinues || !match.ValueContext && flow == sema.MatchArmProducesValue {
				return fmt.Errorf("match %d arm %d flow disagrees with value context", match.ID, arm.SourceIndex)
			}
			plan.Arms = append(plan.Arms, sema.ResolvedMatchArm{Flow: flow})
			exits := branches[exitKey{match.ID, arm.SourceIndex}]
			if !flow.CanContinue() && len(exits) != 0 {
				return fmt.Errorf("match %d arm %d noncontinuing flow has a continuation edge", match.ID, arm.SourceIndex)
			}
			if flow.CanContinue() && len(exits) == 0 {
				return fmt.Errorf("match %d arm %d continuing flow lacks a continuation edge", match.ID, arm.SourceIndex)
			}
			for _, exit := range exits {
				if match.MergeBlock == 0 || len(exit.Successors) != 1 || exit.Successors[0].Block != match.MergeBlock {
					return fmt.Errorf("match %d arm %d continuation edge disagrees with resolved merge", match.ID, arm.SourceIndex)
				}
				arity := 0
				if match.ValueContext {
					arity = 1
				}
				if len(exit.Successors[0].Arguments) != arity {
					return fmt.Errorf("match %d arm %d continuation edge has invalid result arity", match.ID, arm.SourceIndex)
				}
			}
		}
		if !match.ValueContext && (match.MergeBlock != 0) != plan.CanContinue() {
			return fmt.Errorf("match %d continuation block disagrees with resolved arm flow", match.ID)
		}
	}
	return nil
}
