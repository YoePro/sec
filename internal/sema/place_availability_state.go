package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sort"
	"strings"
)

// placeAvailability separates continuing-path certainty from why ownership
// ended. This sparse map accompanies moved Places; available/uninitialized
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
	Availability placeAvailability
	Reasons      string
	Origins      []AvailabilityOrigin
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
func unavailableState(reasons string) unavailablePlaceState {
	return unavailablePlaceState{Availability: availabilityUnavailable, Reasons: reasons}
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
func mergeContinuingMoveState(beforeMoved map[string]lexer.Token, beforeStates placeAvailabilityStates, branches ...branchAnalysis) (map[string]lexer.Token, placeAvailabilityStates) {
	moved := map[string]lexer.Token{}
	states := placeAvailabilityStates{}
	keys := map[string]bool{}
	paths := []branchAnalysis{}
	for _, branch := range branches {
		if !branch.continues {
			continue
		}
		paths = append(paths, branch)
		for key := range branch.moved {
			keys[key] = true
		}
	}
	if len(paths) == 0 {
		return copyMoved(beforeMoved), copyAvailabilityStates(beforeStates)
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
		moved[key] = token
		states[key] = unavailablePlaceState{Availability: certainty, Reasons: joinAvailabilityReasons(reasons), Origins: origins}
	}
	return moved, states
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

// analyzeAvailabilityBranchWithCallGraphReachability applies only the branch
// refinement proven by the ownership query and restores the incoming analysis
// state after capturing the branch result.
//
// Rules:
//   - rules/memory/ownership.md — §§20–21 control-flow merge and refinement
func (a *Analyzer) analyzeAvailabilityBranchWithCallGraphReachability(block *ast.BlockStatement, fact ResolvedAvailabilityTest, refineAvailable bool, reachable bool) branchAnalysis {
	previousMoved, previousReasons := a.moved, a.availabilityStates
	previousAssigned := a.assigned
	a.moved, a.availabilityStates = copyMoved(previousMoved), copyAvailabilityStates(previousReasons)
	a.assigned = copyAssigned(previousAssigned)
	a.applyAvailabilityRefinement(fact.Place, refineAvailable)
	branch := a.analyzeBranchBlockWithCallGraphReachability(block, reachable)
	a.moved, a.availabilityStates, a.assigned = previousMoved, previousReasons, previousAssigned
	return branch
}

// refinedAvailabilityFallthrough refines only the continuing branch snapshot
// and restores the caller's flow state after capturing the result.
// Rules: rules/memory/ownership.md §§20–21.
func (a *Analyzer) refinedAvailabilityFallthrough(branch branchAnalysis, fact ResolvedAvailabilityTest, refineAvailable bool) branchAnalysis {
	previousMoved, previousReasons := a.moved, a.availabilityStates
	previousAssigned := a.assigned
	a.moved, a.availabilityStates = copyMoved(branch.moved), copyAvailabilityStates(branch.availabilityStates)
	a.assigned = copyAssigned(branch.assigned)
	a.applyAvailabilityRefinement(fact.Place, refineAvailable)
	branch.moved, branch.availabilityStates, branch.assigned = copyMoved(a.moved), copyAvailabilityStates(a.availabilityStates), copyAssigned(a.assigned)
	a.moved, a.availabilityStates, a.assigned = previousMoved, previousReasons, previousAssigned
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
			if movedKey == key || strings.HasPrefix(key, movedKey+".") || strings.HasPrefix(key, movedKey+"[") || strings.HasPrefix(movedKey, key+".") || strings.HasPrefix(movedKey, key+"[") {
				delete(a.moved, movedKey)
				delete(a.availabilityStates, movedKey)
			}
		}
		if place.String() == place.Root {
			a.assigned[place.Root] = true
		}
		return
	}
	for movedKey, reason := range a.availabilityStates {
		if isConditionallyUnavailable(reason) && (movedKey == place.String() || strings.HasPrefix(movedKey, place.String()+".") || strings.HasPrefix(movedKey, place.String()+"[")) {
			reason.Availability = availabilityUnavailable
			a.availabilityStates[movedKey] = reason
		}
	}
}
