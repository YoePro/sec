package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sort"
	"strings"
)

// placeAvailability separates continuing-path certainty from why ownership
// ended. This sparse map is the only record of ended Places; available/uninitialized
// roots and partial aggregates retain the existing assigned/projection model.
// Reasons are diagnostic provenance and never encode an availability state.
// Rules: rules/memory/ownership.md §§5–6,20–21; rules/memory/destruction.md §11.1.
type placeAvailability uint8

const (
	availabilityUnavailable placeAvailability = iota
	availabilityConditional
	availabilityAvailable
)

type unavailablePlaceState struct {
	// Source is where ownership ended, or the first of several ends.
	Source       lexer.Token
	Availability placeAvailability
	Reasons      string
	Origins      []AvailabilityOrigin
	// Settled marks a conditional end of a value or its payload whose owner holds nothing to
	// destroy on any path, so its end needs no state (emptied_variants.go).
	Settled bool
}

type placeAvailabilityStates map[string]unavailablePlaceState

// joinPlaceAvailability is the continuing-path availability lattice: agreeing
// predecessors preserve certainty; Available and Unavailable join to Conditional,
// which also absorbs any further predecessor. Diagnostic causes stay separate.
// Rules: rules/memory/ownership.md §§5–6,20–21; destruction.md §11.1.
func joinPlaceAvailability(left, right placeAvailability) placeAvailability {
	if left == right {
		return left
	}
	return availabilityConditional
}

// unavailableState records a definite ownership end independently of its cause.
// Rules: rules/memory/ownership.md §§5.5,6.
func unavailableState(reasons string, source lexer.Token) unavailablePlaceState {
	return unavailablePlaceState{Source: source, Availability: availabilityUnavailable, Reasons: reasons}
}

// renameAvailabilityEnd states the cause of the end a move of name has just
// recorded; where it ended stays.
// Rules: rules/memory/ownership.md §6.
func (a *Analyzer) renameAvailabilityEnd(name, reason string) {
	if state, ended := a.availabilityStates[name]; ended {
		a.availabilityStates[name] = unavailableState(reason, state.Source)
	}
}

// isConditionallyUnavailable tests the availability dimension, never prose.
// Rules: rules/memory/ownership.md §5.6.
func isConditionallyUnavailable(state unavailablePlaceState) bool {
	return state.Availability == availabilityConditional
}

// copyAvailabilityStates detaches a flow snapshot and its ownership origins.
// Rules: rules/memory/ownership.md §§20–21.
func copyAvailabilityStates(in placeAvailabilityStates) placeAvailabilityStates {
	out := make(placeAvailabilityStates, len(in))
	for place, state := range in {
		state.Origins = append([]AvailabilityOrigin(nil), state.Origins...)
		out[place] = state
	}
	return out
}

// mergeContinuingMoveState retains every reason as provenance and separately
// joins certainty. Non-continuing paths cannot make a continuing Place
// conditional; conditional input stays conditional through nested joins.
// Rules: rules/memory/ownership.md §§5–6,20–21.
func mergeContinuingMoveState(beforeStates placeAvailabilityStates, branches ...branchAnalysis) placeAvailabilityStates {
	states := placeAvailabilityStates{}
	keys := map[string]bool{}
	paths := []branchAnalysis{}
	for _, branch := range branches {
		if !branch.continues {
			continue
		}
		paths = append(paths, branch)
		for key := range branch.availabilityStates {
			keys[key] = true
		}
	}
	if len(paths) == 0 {
		return copyAvailabilityStates(beforeStates)
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		var origins []AvailabilityOrigin
		var reasons []string
		certainty := availabilityAvailable
		for i, branch := range paths {
			state, ends := branchPlaceAvailability(branch, key)
			if i == 0 {
				certainty = state
			} else {
				certainty = joinPlaceAvailability(certainty, state)
			}
			origins = append(origins, ends...)
			for _, end := range ends {
				reasons = append(reasons, end.Reason)
			}
		}
		if certainty == availabilityAvailable {
			continue
		}
		origins = canonicalAvailabilityOrigins(origins)
		token := lexer.Token{}
		if len(origins) > 0 {
			token = origins[0].Source
		}
		states[key] = unavailablePlaceState{Source: token, Availability: certainty, Reasons: joinAvailabilityReasons(reasons), Origins: origins,
			Settled: certainty == availabilityConditional && emptiedOnEveryPath(key, paths)}
	}
	return states
}

// currentPlaceAvailability projects stored certainty for an ownership query.
// Rules: rules/memory/ownership.md §§5,20–21.
func (a *Analyzer) currentPlaceAvailability(place Place) (known bool, available bool) {
	if assigned, tracked := a.assigned[place.Root]; tracked && !assigned {
		return true, false
	}
	_, movedKey, _, unavailable := a.unavailablePlace(place)
	if !unavailable {
		return true, true
	}
	if isConditionallyUnavailable(a.availabilityStates[movedKey]) {
		return false, false
	}
	return true, false
}

// refineConditionAvailability narrows the current state to the paths on which
// condition has the given value. A conjunction that holds, or a disjunction
// that does not, ran its right operand, so the state after that operand counts:
// a value the right operand consumed is not available again. It reports whether
// condition proves anything about availability.
//
// Rules:
//   - rules/memory/ownership.md — §§5.6, 20–21 control-flow merge and refinement
//   - rules/foundations/operators.md — "Short-circuit evaluation" and "Path-sensitive effects"
func (a *Analyzer) refineConditionAvailability(condition ast.Expression, holds bool) bool {
	switch condition := condition.(type) {
	case *ast.AvailabilityExpression:
		fact, resolved := a.resolvedAvailabilityTests[condition]
		if resolved {
			a.applyAvailabilityRefinement(fact.Place, holds != fact.Negated)
		}
		return resolved
	case *ast.PrefixExpression:
		return condition.Operator == "!" && a.refineConditionAvailability(condition.Right, !holds)
	case *ast.InfixExpression:
		state, recorded := a.logicalRHSAvailability[condition]
		if !recorded || (condition.Operator == "&&") != holds {
			return false
		}
		a.availabilityStates, a.assigned = copyAvailabilityStates(state.availabilityStates), copyAssigned(state.assigned)
		a.refineConditionAvailability(condition.Right, holds)
		return true
	}
	return false
}

// testsAvailability reports whether the value of condition can depend on an
// ownership test.
// Rules: rules/memory/ownership.md — § 21.
func testsAvailability(condition ast.Expression) bool {
	switch condition := condition.(type) {
	case *ast.AvailabilityExpression:
		return true
	case *ast.PrefixExpression:
		return condition.Operator == "!" && testsAvailability(condition.Right)
	case *ast.InfixExpression:
		return (condition.Operator == "&&" || condition.Operator == "||") && (testsAvailability(condition.Left) || testsAvailability(condition.Right))
	}
	return false
}

// analyzeConditionBranch analyzes the branch entered when condition has the
// given value, with the availability that value proves, and restores the
// incoming state after capturing the branch result.
//
// Rules:
//   - rules/memory/ownership.md — §§20–21 control-flow merge and refinement
func (a *Analyzer) analyzeConditionBranch(block *ast.BlockStatement, condition ast.Expression, holds bool, reachable bool) branchAnalysis {
	previousReasons, previousAssigned := a.availabilityStates, a.assigned
	a.availabilityStates, a.assigned = copyAvailabilityStates(previousReasons), copyAssigned(previousAssigned)
	a.refineConditionAvailability(condition, holds)
	branch := a.analyzeBranchBlockWithCallGraphReachability(block, reachable)
	a.availabilityStates, a.assigned = previousReasons, previousAssigned
	return branch
}

// refinedAvailabilityFallthrough refines only the continuing branch snapshot
// and restores the caller's flow state after capturing the result.
// Rules: rules/memory/ownership.md §§20–21.
func (a *Analyzer) refinedAvailabilityFallthrough(branch branchAnalysis, condition ast.Expression, holds bool) branchAnalysis {
	previousReasons, previousAssigned := a.availabilityStates, a.assigned
	a.availabilityStates, a.assigned = copyAvailabilityStates(branch.availabilityStates), copyAssigned(branch.assigned)
	a.refineConditionAvailability(condition, holds)
	branch.availabilityStates, branch.assigned = a.availabilityStates, a.assigned
	a.availabilityStates, a.assigned = previousReasons, previousAssigned
	return branch
}

// applyAvailabilityRefinement repairs related conditional masks on a positive
// test and makes only existing related masks definite on a negative test. It
// never fabricates a wholly moved owner from a partially unavailable aggregate.
// Rules: rules/memory/ownership.md §§5.4–5.6,20–21.
func (a *Analyzer) applyAvailabilityRefinement(place Place, available bool) {
	if available {
		key := place.String()
		for movedKey, reason := range a.availabilityStates {
			if !isConditionallyUnavailable(reason) {
				continue
			}
			if placeKeysOverlap(movedKey, key) {
				delete(a.availabilityStates, movedKey)
			}
		}
		if place.String() == place.Root {
			a.assigned[place.Root] = true
		}
		return
	}
	// Something the Place needs is gone. Only a single possible cause is proven;
	// of several, each may still hold its value (§ 21.1).
	key, cause := place.String(), ""
	for movedKey, state := range a.availabilityStates {
		if !placeKeysOverlap(movedKey, key) {
			continue
		}
		if cause != "" || !isConditionallyUnavailable(state) {
			return
		}
		cause = movedKey
	}
	if cause != "" {
		state := a.availabilityStates[cause]
		state.Availability = availabilityUnavailable
		a.availabilityStates[cause] = state
	}
}

// placeKeysOverlap reports that one of two Place spellings contains the other.
// Rules: rules/memory/ownership.md — § 4.
func placeKeysOverlap(left, right string) bool {
	within := func(inner, outer string) bool {
		return inner == outer || strings.HasPrefix(inner, outer+".") || strings.HasPrefix(inner, outer+"[")
	}
	return within(left, right) || within(right, left)
}
