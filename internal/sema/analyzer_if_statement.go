package sema

import (
	"math/big"
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// analyzeIfStatement applies canonical condition, Option binding, availability
// and variant facts independently to reachable branches, then merges only the
// continuing ownership/state paths. Result checks retain their source proof.
// Rules: rules/control-flow/flowcontrol_if.md — §27 "Sema and flow-analysis requirements";
// rules/declarations/unions.md — §§8.1–8.4;
// rules/errors/errorhandling.md — §§6.1–6.2.
func (a *Analyzer) analyzeIfStatement(stmt *ast.IfStatement) {
	var optionBinding matchPatternInfo
	optionBindingValid := false
	var availabilityTest *ResolvedAvailabilityTest
	var stateTest *ResolvedStateTest
	constantCondition := false
	constantConditionKnown := false
	if stmt.OptionBinding != nil {
		optionBinding, optionBindingValid = a.resolveOptionIfBinding(stmt)
	} else if stmt.Condition != nil {
		conditionType, _ := a.inferExpression(stmt.Condition)
		if conditionType.Kind != InvalidType && conditionType.Kind != BoolType {
			// flowcontrol_if.md §§3,11,28; diagnostics.md §§2–3,7:
			// ordinary and try conditions share the mandatory bool contract.
			a.addErrorAtTokenWithMetadata(expressionToken(stmt.Condition), diagnostics.IfConditionNotBool,
				"Use an explicit comparison, membership or state test that produces bool. A try condition must have bool as its successful result type; Sec has no implicit truthiness conversion.",
				"%s", nonBoolConditionMessage(stmt.Condition, "if", conditionType))
		}
		if conditionType.Kind == BoolType {
			constantCondition, constantConditionKnown = a.constantBooleanValue(stmt.Condition)
		}
		if availabilityExpr, ok := stmt.Condition.(*ast.AvailabilityExpression); ok {
			if fact, resolved := a.resolvedAvailabilityTests[availabilityExpr]; resolved {
				availabilityTest = &fact
			}
		}
		if stateExpr, ok := stmt.Condition.(*ast.StateTestExpression); ok {
			if fact, resolved := a.resolvedStateTests[stateExpr]; resolved {
				stateTest = &fact
			}
		}
	}

	availabilityCondition := stmt.OptionBinding == nil && testsAvailability(stmt.Condition)
	a.wantBlockExitConstants(stmt.Consequence, stmt.Alternative)
	defer func() {
		delete(a.blockExitConstInts, stmt.Consequence)
		delete(a.blockExitConstInts, stmt.Alternative)
	}()
	before := copyAssigned(a.assigned)
	beforeMoved := copyMoved(a.moved)
	beforeMoveReasons := copyAvailabilityStates(a.availabilityStates)
	beforeClosedResources := copyResourceLifecycleStates(a.closedResources)
	beforeBorrows := copyBorrows(a.borrows)
	beforeLocalRefContainers := copyLocalRefContainers(a.localRefContainers)
	beforeArenaGenerations := copyArenaGenerations(a.arenaGenerations)
	thenReachable := true
	elseReachable := true
	if constantConditionKnown && constantCondition {
		elseReachable = false
		a.diagnoseConstantConditionUnreachableBlock(stmt.Alternative, "branch")
	} else if constantConditionKnown {
		thenReachable = false
		a.diagnoseConstantConditionUnreachableBlock(stmt.Consequence, "branch")
	} else if availabilityTest != nil && availabilityTest.StaticallyKnown {
		thenReachable = availabilityTest.Value
		elseReachable = !availabilityTest.Value
	} else if stateTest != nil && stateTest.StaticallyKnown {
		thenReachable = stateTest.Value
		elseReachable = !stateTest.Value
		switch {
		case stateTest.Empty && !stateTest.Value:
			a.diagnoseImpossibleStateTestBlock(stmt.Consequence, stateTest.Binding)
		case !stateTest.Empty && !stateTest.Value:
			a.diagnoseKnownVariantBlock(stmt.Consequence, *stateTest)
		case !stateTest.Empty:
			a.diagnoseKnownVariantBlock(stmt.Alternative, *stateTest)
		}
	} else if stmt.OptionBinding == nil {
		if value, known := a.relationalConditionValue(stmt.Condition); known {
			thenReachable = value
			elseReachable = !value
			if value {
				a.diagnoseRelationallyUnreachableBlock(stmt.Alternative, true, "branch")
			} else {
				a.diagnoseRelationallyUnreachableBlock(stmt.Consequence, false, "branch")
			}
		}
	}
	refinementCount := len(a.activeConditionFacts)
	if stmt.OptionBinding == nil && stmt.Condition != nil && thenReachable {
		a.recordConditionFact(stmt.Condition, ConditionFactBranchTrue, stmt.Token)
	}
	resultBinding, resultTrueState, resultStateKnown := ifResultStateTest(stmt)
	if stmt.OptionBinding != nil {
		resultStateKnown = resultStateKnown && optionBindingValid
	} else {
		conditionType, typed := a.ResolvedTypeOf(stmt.Condition)
		resultStateKnown = resultStateKnown && typed && conditionType.Kind == BoolType
	}
	if resultStateKnown && thenReachable {
		a.recordResultStateFact(resultBinding, resultTrueState, statementToken(stmt))
	}
	var thenBranch branchAnalysis
	siblings := a.startConstantBranches()
	defer func() { siblings.finishFirstIteration(a, stmt.Alternative == nil) }()
	callableStart := a.startCallableBranches()
	siblings.enter(a)
	if optionBindingValid {
		thenBranch = a.analyzeOptionBindingBranchWithCallGraphReachability(stmt, optionBinding, thenReachable)
	} else if availabilityCondition {
		thenBranch = a.analyzeConditionBranch(stmt.Consequence, stmt.Condition, true, thenReachable)
	} else if stateTest != nil {
		thenBranch = a.analyzeStateTestBranch(stmt.Consequence, *stateTest, true, thenReachable)
	} else {
		thenBranch = a.analyzeBranchBlockWithCallGraphReachability(stmt.Consequence, thenReachable)
	}
	a.activeConditionFacts = a.activeConditionFacts[:refinementCount]
	if !thenReachable {
		thenBranch.continues = false
	}
	if stmt.Alternative != nil {
		var elseBranch branchAnalysis
		siblings.enter(a)
		elseRefinementCount := len(a.activeConditionFacts)
		if stmt.OptionBinding == nil && elseReachable {
			a.recordPathConditionFact(stmt.Condition, false)
		}
		if resultStateKnown {
			a.recordResultStateFact(resultBinding, oppositeResultState(resultTrueState), statementToken(stmt))
		}
		if availabilityCondition {
			elseBranch = a.analyzeConditionBranch(stmt.Alternative, stmt.Condition, false, elseReachable)
		} else if stateTest != nil {
			elseBranch = a.analyzeStateTestBranch(stmt.Alternative, *stateTest, false, elseReachable)
		} else {
			elseBranch = a.analyzeBranchBlockWithCallGraphReachability(stmt.Alternative, elseReachable)
		}
		a.activeConditionFacts = a.activeConditionFacts[:elseRefinementCount]
		siblings.finish(a)
		if !elseReachable {
			elseBranch.continues = false
		}
		if stmt.OptionBinding == nil && thenBranch.continues != elseBranch.continues {
			// Only one branch reaches the code after the if, so its
			// condition value holds there until the enclosing block ends.
			a.recordPathConditionFact(stmt.Condition, thenBranch.continues)
		}
		if resultStateKnown && thenBranch.continues != elseBranch.continues {
			// Only one branch reaches the code after the if, so its state
			// holds there until the enclosing block ends.
			state := resultTrueState
			if elseBranch.continues {
				state = oppositeResultState(resultTrueState)
			}
			a.recordResultStateFact(resultBinding, state, statementToken(stmt))
		}
		joinVariants := []knownVariantSet{}
		if thenBranch.continues {
			joinVariants = append(joinVariants, a.blockExitKnownVariants[stmt.Consequence])
		}
		if elseBranch.continues {
			joinVariants = append(joinVariants, a.blockExitKnownVariants[stmt.Alternative])
		}
		defer a.assertKnownVariants(intersectKnownVariants(joinVariants))
		joinConstants := []map[string]*big.Int{}
		if thenBranch.continues {
			joinConstants = append(joinConstants, a.blockExitConstInts[stmt.Consequence])
		}
		if elseBranch.continues {
			joinConstants = append(joinConstants, a.blockExitConstInts[stmt.Alternative])
		}
		defer a.mergeBranchExitConstants(joinConstants)
		a.recordResolvedIfFlow(stmt, thenReachable, elseReachable, thenBranch, elseBranch)
		related := a.relateBranchEpochs(beforeArenaGenerations, thenBranch, elseBranch)
		thenBranch, elseBranch = related[0], related[1]
		a.assigned = mergeContinuingAssigned(before, thenBranch, elseBranch)
		a.moved, a.availabilityStates = mergeContinuingMoveState(beforeMoved, beforeMoveReasons, thenBranch, elseBranch)
		a.closedResources = mergeContinuingClosedResources(beforeClosedResources, thenBranch, elseBranch)
		a.borrows = mergeContinuingBorrows(beforeBorrows, thenBranch, elseBranch)
		a.localRefContainers = mergeContinuingLocalRefContainers(beforeLocalRefContainers, thenBranch, elseBranch)
		a.arenaGenerations = mergeContinuingArenaGenerations(beforeArenaGenerations, thenBranch, elseBranch)
		a.mergeContinuingReferenceOrigins(thenBranch, elseBranch)
		var continuing []*ast.BlockStatement
		if thenBranch.continues {
			continuing = append(continuing, stmt.Consequence)
		}
		if elseBranch.continues {
			continuing = append(continuing, stmt.Alternative)
		}
		a.joinBranchCallables(callableStart, continuing...)
		return
	}

	fallthroughBranch := branchAnalysis{
		assigned:           before,
		moved:              beforeMoved,
		availabilityStates: beforeMoveReasons,
		closedResources:    beforeClosedResources,
		borrows:            beforeBorrows,
		localRefContainers: beforeLocalRefContainers,
		arenaGenerations:   beforeArenaGenerations,
		continues:          elseReachable,
	}
	if availabilityCondition {
		fallthroughBranch = a.refinedAvailabilityFallthrough(fallthroughBranch, stmt.Condition, false)
		fallthroughBranch.continues = elseReachable
	}
	if stateTest != nil {
		if binding, refined := stateTestRefinement(*stateTest, false); refined {
			fallthroughBranch.assigned = copyAssigned(fallthroughBranch.assigned)
			fallthroughBranch.assigned[binding] = true
		}
	}
	if stmt.OptionBinding == nil && !thenBranch.continues && elseReachable {
		a.recordPathConditionFact(stmt.Condition, false)
	}
	if resultStateKnown && !thenBranch.continues && elseReachable {
		// The true branch exits, so the code after the if sees the opposite
		// state until the enclosing block ends.
		a.recordResultStateFact(resultBinding, oppositeResultState(resultTrueState), statementToken(stmt))
	}
	joinVariants := []knownVariantSet{}
	if thenBranch.continues {
		joinVariants = append(joinVariants, a.blockExitKnownVariants[stmt.Consequence])
	}
	if fallthroughBranch.continues && stmt.OptionBinding == nil && stmt.Condition != nil {
		joinVariants = append(joinVariants, a.knownVariantsAfterNegation(stmt.Condition))
	} else if fallthroughBranch.continues {
		joinVariants = append(joinVariants, a.currentKnownVariants())
	}
	defer a.assertKnownVariants(intersectKnownVariants(joinVariants))
	joinConstants := []map[string]*big.Int{}
	if thenBranch.continues {
		joinConstants = append(joinConstants, a.blockExitConstInts[stmt.Consequence])
	}
	if fallthroughBranch.continues {
		joinConstants = append(joinConstants, copyConstInts(a.constInts))
	}
	defer a.mergeBranchExitConstants(joinConstants)
	a.recordResolvedIfFlow(stmt, thenReachable, elseReachable, thenBranch, fallthroughBranch)
	related := a.relateBranchEpochs(beforeArenaGenerations, thenBranch, fallthroughBranch)
	thenBranch, fallthroughBranch = related[0], related[1]
	a.assigned = mergeContinuingAssigned(before, thenBranch, fallthroughBranch)
	a.moved, a.availabilityStates = mergeContinuingMoveState(beforeMoved, beforeMoveReasons, thenBranch, fallthroughBranch)
	a.closedResources = mergeContinuingClosedResources(beforeClosedResources, thenBranch, fallthroughBranch)
	a.borrows = mergeContinuingBorrows(beforeBorrows, thenBranch, fallthroughBranch)
	a.localRefContainers = mergeContinuingLocalRefContainers(beforeLocalRefContainers, thenBranch, fallthroughBranch)
	a.arenaGenerations = mergeContinuingArenaGenerations(beforeArenaGenerations, thenBranch, fallthroughBranch)
	a.mergeContinuingReferenceOrigins(thenBranch, fallthroughBranch)
	var continuing []*ast.BlockStatement
	if thenBranch.continues {
		continuing = append(continuing, stmt.Consequence)
	}
	if fallthroughBranch.continues {
		continuing = append(continuing, nil)
	}
	a.joinBranchCallables(callableStart, continuing...)
}
