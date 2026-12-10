package sema

import "sec/internal/lexer"

// mergeLoopMoveState joins only reachable loop exits with the canonical
// availability lattice. A possibly zero-iteration loop retains its entry path;
// a constant-true loop has only break exits. Return/termination paths never
// contribute ownership state to a later discard or reinitialization.
// Rules: rules/control-flow/flowcontrol_while.md §§19–20,28–29;
// rules/control-flow/flowcontrol_for.md §§30–31,42;
// rules/memory/ownership.md §§20–23; destruction.md §§11–13.
func mergeLoopMoveState(beforeMoved map[string]lexer.Token, beforeReasons placeAvailabilityStates, loopMoved map[string]lexer.Token, loopReasons placeAvailabilityStates, frame loopBreakFrame, zeroIteration, conditionExit, bodyFallsThrough bool) (map[string]lexer.Token, placeAvailabilityStates) {
	var exits []branchAnalysis
	if zeroIteration {
		exits = append(exits, branchAnalysis{continues: true, moved: beforeMoved, availabilityStates: beforeReasons})
	}
	if conditionExit {
		if bodyFallsThrough {
			exits = append(exits, branchAnalysis{continues: true, moved: loopMoved, availabilityStates: loopReasons})
		}
		for _, edge := range frame.continues {
			exits = append(exits, branchAnalysis{continues: true, moved: edge.moved, availabilityStates: edge.availabilityStates})
		}
	}
	for _, edge := range frame.breaks {
		exits = append(exits, branchAnalysis{continues: true, moved: edge.moved, availabilityStates: edge.availabilityStates})
	}
	return mergeContinuingMoveState(beforeMoved, beforeReasons, exits...)
}

// loopBackedgeMoveState joins initial entry and every continuing backedge;
// taking the first unavailable predecessor would incorrectly suppress the
// first iteration's discard and the zero-iteration cleanup responsibility.
// Rules: rules/control-flow/flowcontrol_while.md §§28–29;
// rules/control-flow/flowcontrol_for.md §§30–31,42;
// rules/memory/ownership.md §§20–23; destruction.md §§11–12.
func loopBackedgeMoveState(entryMoved map[string]lexer.Token, entryReasons placeAvailabilityStates, loopMoved map[string]lexer.Token, loopReasons placeAvailabilityStates, frame loopBreakFrame, bodyFallsThrough bool) (map[string]lexer.Token, placeAvailabilityStates) {
	branches := []branchAnalysis{{continues: true, moved: entryMoved, availabilityStates: entryReasons}}
	if bodyFallsThrough {
		branches = append(branches, branchAnalysis{continues: true, moved: loopMoved, availabilityStates: loopReasons})
	}
	for _, edge := range frame.continues {
		branches = append(branches, branchAnalysis{continues: true, moved: edge.moved, availabilityStates: edge.availabilityStates})
	}
	return mergeContinuingMoveState(entryMoved, entryReasons, branches...)
}
