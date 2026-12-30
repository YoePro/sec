package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// DiscardConsumption describes which incoming paths retain terminal ownership.
// This is an ownership action, including trivial values, not a promise that a
// destructor is needed. The resolved type-level plan determines that separately.
// Rules: rules/control-flow/discard.md §§5,32; rules/memory/destruction.md §12.
type DiscardConsumption string

const (
	DiscardConsumeNever       DiscardConsumption = "never"
	DiscardConsumeAlways      DiscardConsumption = "always"
	DiscardConsumeIfAvailable DiscardConsumption = "if-available"
)

// ResolvedDiscardConvergence is the accepted transition of a tracked Place.
// Before refers only to continuing incoming paths; After is always Unavailable.
// Cancellations name only the consumed Place's responsibility. Cleanup planning
// selects its live incarnation on each path, never a sibling's registration.
// An already unavailable Place has no consumption or new cancellation.
// Rules: rules/control-flow/discard.md §§5(5),26,32,35–36;
// rules/memory/ownership.md §§20–23; rules/memory/destruction.md §§11–13.
type ResolvedDiscardConvergence struct {
	Source        lexer.Token
	Place         Place
	Before        DiscardSourceState
	After         DiscardSourceState
	Consumption   DiscardConsumption
	Cancellations []ResolvedOwnedCleanupCancellation
	// Moved lists the stored-field paths of Place that ended before the discard,
	// which destroys only the rest. MovedConditional reports one that ended on
	// only some paths.
	Moved            [][]string
	MovedConditional bool
	// Settled reports that Place holds nothing to destroy on any path.
	Settled bool
}

// ResolvedDiscardConvergenceOf returns detached validated transition facts,
// without inference, symbol lookup or mutation. Unknown and rejected sites have
// no consumable plan; fresh expression results are not tracked Place transitions.
// Rules: rules/compiler/compiler_analysis.md — immutable analysis results;
// rules/control-flow/discard.md §§35–36.
func (a *Analyzer) ResolvedDiscardConvergenceOf(stmt *ast.DiscardStatement) (ResolvedDiscardConvergence, bool) {
	if a == nil || stmt == nil {
		return ResolvedDiscardConvergence{}, false
	}
	plan, ok := a.discardConvergence[stmt]
	if !ok {
		return ResolvedDiscardConvergence{}, false
	}
	plan.Place = cloneSlicePlanPlace(plan.Place)
	plan.Moved = cloneCleanupMovedPaths(plan.Moved)
	plan.Cancellations = append([]ResolvedOwnedCleanupCancellation(nil), plan.Cancellations...)
	for i := range plan.Cancellations {
		plan.Cancellations[i].Place = cloneSlicePlanPlace(plan.Cancellations[i].Place)
	}
	return plan, true
}

// recordDiscardConvergence freezes the accepted, post-validation transition.
// State certainty and conditional cleanup policy come from the same incoming
// lattice element; diagnostic reasons do not select destruction policy.
// Rules: rules/control-flow/discard.md §§5(5),32,35; destruction.md §§11–13.
func (a *Analyzer) recordDiscardConvergence(stmt *ast.DiscardStatement, place Place, before DiscardSourceState) {
	if a.summaryPass {
		return
	}
	// A loop site is checked at first entry and again under backedge state.
	// Joining visits preserves the first iteration's responsibility instead
	// of overwriting it with the later unavailable/no-op observation.
	if previous, exists := a.discardConvergence[stmt]; exists && previous.Before != before {
		before = DiscardSourceConditional
	}
	consumption := DiscardConsumeAlways
	switch before {
	case DiscardSourceConditional:
		consumption = DiscardConsumeIfAvailable
	case DiscardSourceUnavailable:
		consumption = DiscardConsumeNever
	}
	token := expressionToken(stmt.Value)
	var cancellations []ResolvedOwnedCleanupCancellation
	if consumption != DiscardConsumeNever {
		cancellations = a.ResolvedOwnedCleanupCancellationsAt(token.File, token.Line, token.Column)
	}
	a.discardConvergence[stmt] = ResolvedDiscardConvergence{Source: stmt.Token, Place: cloneSlicePlanPlace(place), Before: before, After: DiscardSourceUnavailable, Consumption: consumption, Cancellations: cancellations}
}

// recordIncompleteDiscard is recordDiscardConvergence for an owner that lost
// the listed fields before. A site a loop checks again under other state acts
// only on what each path still owns.
// Rules: rules/control-flow/discard.md — §§ 26(1), 26(4), 35; rules/memory/destruction.md — § 12.
func (a *Analyzer) recordIncompleteDiscard(stmt *ast.DiscardStatement, place Place, moved [][]string, conditional bool) {
	if a.summaryPass {
		return
	}
	_, visited := a.discardConvergence[stmt]
	a.recordDiscardConvergence(stmt, place, DiscardSourceAvailable)
	plan := a.discardConvergence[stmt]
	plan.Moved, plan.MovedConditional = moved, conditional || visited
	a.discardConvergence[stmt] = plan
}
