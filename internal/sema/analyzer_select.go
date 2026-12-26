package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// analyzeSelectStatement prepares all candidate operands once in source order,
// then checks each possible selected commit/body from that common prepared
// state. Only continuing selected paths contribute to the ownership merge.
// Rules: rules/concurrency/select.md — §§4,7–9,35,39–42;
// rules/concurrency/cancellation.md — §§14,26.
func (a *Analyzer) analyzeSelectStatement(stmt *ast.SelectStatement) {
	delete(a.resolvedSelectPlans, stmt)
	errorsBefore := len(a.errors)
	if len(stmt.Branches) == 0 {
		a.addErrorAtToken(stmt.Token, "select requires at least one branch")
		return
	}
	if stmt.DefaultNotFinalToken.Type != "" {
		a.addErrorAtToken(stmt.DefaultNotFinalToken, "default branch must be last in select")
	}
	for _, token := range stmt.DuplicateDefaultTokens {
		a.addErrorAtToken(token, "select may contain only one default branch")
	}
	if stmt.UnreachableTimeoutToken.Type != "" {
		a.addErrorAtToken(stmt.UnreachableTimeoutToken, "timeout branch is unreachable because default executes immediately")
	}
	a.checkMutexGuardsAcrossSelect(stmt.Token)

	seenExclusive := []selectResource{}
	seenMovedMessages := map[string]selectResource{}
	prepared := make([]*preparedSelectBranch, 0, len(stmt.Branches))
	for _, branch := range stmt.Branches {
		if branch == nil {
			continue
		}
		prepared = append(prepared, a.prepareSelectBranch(branch))
		if resource, ok := a.selectExclusiveResource(branch); ok {
			if previous, exists := conflictingSelectResource(seenExclusive, resource); exists {
				kind := resource.Kind
				if previous.Kind == kind {
					a.addErrorAtTokenWithPrevious(branch.Token, previous.Token, "%s %s is used by more than one branch in the same select", kind, resource.Root)
				} else {
					a.addErrorAtTokenWithPrevious(branch.Token, previous.Token, "resource %s is used by more than one branch in the same select as %s and %s", resource.Root, previous.Kind, kind)
				}
			} else {
				seenExclusive = append(seenExclusive, resource)
			}
		}
		if resource, ok := a.selectMovedMessageResource(branch); ok {
			if previous, exists := seenMovedMessages[resource.Root]; exists {
				a.addErrorAtTokenWithPrevious(branch.Token, previous.Token, "message value %s is moved by multiple select branches", resource.Root)
			} else {
				seenMovedMessages[resource.Root] = resource
			}
		}
	}
	for _, candidate := range prepared {
		a.validatePreparedSelectOwnership(candidate)
	}
	plan, resolved := a.resolveSelectPreparation(prepared)
	if resolved && len(a.errors) == errorsBefore {
		a.diagnoseSelectDefaultReachability(plan)
	}
	// A proved zero timeout is immediately ready, even without default.
	// Operand evaluation and selected bodies retain their ordinary effects.
	if !selectHasDefault(stmt) && (!resolved || plan.MayWait) {
		a.recordBlockingOperation("select without default", stmt.Token)
	}
	// Ordinary preparation effects happen regardless of which branch commits.
	beforeAssigned := copyAssigned(a.assigned)
	beforeMoved := copyMoved(a.moved)
	beforeMoveReasons := copyAvailabilityStates(a.availabilityStates)
	beforeClosedResources := copyResourceLifecycleStates(a.closedResources)
	beforeBorrows := copyBorrows(a.borrows)
	beforeLocalRefContainers := copyLocalRefContainers(a.localRefContainers)
	beforeArenaGenerations := copyArenaGenerations(a.arenaGenerations)
	branches := make([]branchAnalysis, 0, len(prepared))
	for _, candidate := range prepared {
		branches = append(branches, a.analyzeSelectBranchBody(candidate))
	}
	// select.md §§ 4(4), 35; cancellation.md §§ 14, 26: a select without
	// default continues only through a committed branch; cancellation that
	// wins first terminates the current execution and reaches no statement
	// after the select. Every branch already models its own path.
	branches = a.relateBranchEpochs(beforeArenaGenerations, branches...)
	a.assigned = mergeContinuingAssigned(beforeAssigned, branches...)
	a.moved, a.availabilityStates = mergeContinuingMoveState(beforeMoved, beforeMoveReasons, branches...)
	a.closedResources = mergeContinuingClosedResources(beforeClosedResources, branches...)
	a.borrows = mergeContinuingBorrows(beforeBorrows, branches...)
	a.localRefContainers = mergeContinuingLocalRefContainers(beforeLocalRefContainers, branches...)
	a.arenaGenerations = mergeContinuingArenaGenerations(beforeArenaGenerations, branches...)
	a.mergeContinuingReferenceOrigins(branches...)
	if resolved && len(a.errors) == errorsBefore {
		if a.resolvedSelectPlans == nil {
			a.resolvedSelectPlans = map[*ast.SelectStatement]ResolvedSelectPlan{}
		}
		a.resolvedSelectPlans[stmt] = plan
	}
}

// selectHasDefault identifies a non-waiting fallback without evaluating any
// candidate or treating the selected body as nonblocking.
// Rules: rules/concurrency/select.md — §33; rules/concurrency/blocking.md — §3(3).
func selectHasDefault(stmt *ast.SelectStatement) bool {
	for _, branch := range stmt.Branches {
		if branch != nil && branch.Kind == ast.SelectDefaultBranch {
			return true
		}
	}
	return false
}

// selectDefinitelyReturns checks every committed branch. A waiting select has
// no no-branch continuation: pre-commit cancellation terminates execution.
// Rules: rules/concurrency/select.md — §§4(4),35;
// rules/concurrency/cancellation.md — §§14,26.
func (a *Analyzer) selectDefinitelyReturns(stmt *ast.SelectStatement) bool {
	if stmt == nil || len(stmt.Branches) == 0 {
		return false
	}
	for _, branch := range stmt.Branches {
		if branch == nil || !a.blockDefinitelyReturns(branch.Body) {
			return false
		}
	}
	return true
}

// selectBranchResultType validates one candidate and retains only accepted
// ordinary result/handle facts for post-analysis tooling.
// Rules: rules/concurrency/select.md — §§20–26,30–32,54,58–59.
func (a *Analyzer) selectBranchResultType(branch *ast.SelectBranch) (result Type, accepted bool) {
	delete(a.selectBranchFacts, branch)
	defer func() {
		if !accepted || result.Kind == InvalidType {
			return
		}
		if a.selectBranchFacts == nil {
			a.selectBranchFacts = map[*ast.SelectBranch]SelectBranchInfo{}
		}
		info := SelectBranchInfo{Kind: branch.Kind, Result: semanticSnapshotType(result)}
		if branch.Kind == ast.SelectJoinBranch {
			if handle, ok := a.ResolvedTypeOf(branch.Value); ok {
				info.Handle = semanticSnapshotType(handle)
			}
		}
		a.selectBranchFacts[branch] = info
	}()

	switch branch.Kind {
	case ast.SelectDefaultBranch:
		return Type{Name: "void", Kind: VoidType}, true
	case ast.SelectTimeoutBranch:
		if branch.Value == nil {
			return Type{Kind: InvalidType}, false
		}
		if !a.validateSelectTimeout(branch.Value) {
			// The timeout form is recognized; retain its precise diagnostic.
			return Type{Kind: InvalidType}, true
		}
		return Type{Name: "void", Kind: VoidType}, true
	case ast.SelectOperationBranch:
		return a.selectableOperationType(branch.Value)
	case ast.SelectJoinBranch:
		// threads.md § 35, tasks.md § 17(13)–(16): a selected join commits
		// exactly the ordinary join in this branch's state; a non-selected
		// one changes nothing.
		if branch.Value == nil {
			return Type{Kind: InvalidType}, false
		}
		errorsBefore := len(a.errors)
		a.analyzeJoinCommit(&ast.JoinStatement{Token: branch.Token, Value: branch.Value}, false)
		if len(a.errors) != errorsBefore {
			return Type{Kind: InvalidType}, true
		}
		return Type{Name: "void", Kind: VoidType}, true
	default:
		return Type{Kind: InvalidType}, false
	}
}

// validateSelectTimeout infers preparation once in the canonical duration
// context. Only already-compatible duration or the ordinary exact contextual
// time-literal conversion is accepted; numeric values have no implicit unit.
// Rules: rules/concurrency/select.md — §30(2–5);
// rules/types/temporal.md — §5; rules/tooling/diagnostics.md — §7.
func (a *Analyzer) validateSelectTimeout(expr ast.Expression) bool {
	target, ok := a.CoreDurationType()
	if !ok {
		return false
	}
	actual, _ := a.inferExpressionWithExpected(expr, target)
	if actual.Kind == InvalidType {
		return false
	}
	if a.canInitialize(target, actual, expr) {
		return true
	}
	reason := a.durationConversionRejection(target, actual, expr)
	if reason == "" {
		reason = "after requires canonical duration; this value has no implicit conversion to duration"
	}
	a.addErrorAtTokenWithMetadata(expressionToken(expr), diagnostics.DurationConversionInvalid,
		"Use a duration value or an exact time literal such as 100<ms>. For an already typed time quantity, write duration(value), or try duration(value) when conversion can fail.",
		"invalid after operand %s: %s", typeDisplayName(actual), reason)
	return false
}
