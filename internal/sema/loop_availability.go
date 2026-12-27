package sema

// mergeLoopMoveState joins only reachable loop exits with the canonical
// availability lattice. A possibly zero-iteration loop retains its entry path;
// a constant-true loop has only break exits. Return/termination paths never
// contribute ownership state to a later discard or reinitialization.
// Rules: rules/control-flow/flowcontrol_while.md §§19–20,28–29;
// rules/control-flow/flowcontrol_for.md §§30–31,42;
// rules/memory/ownership.md §§20–23; destruction.md §§11–13.
func mergeLoopMoveState(beforeReasons placeAvailabilityStates, loopReasons placeAvailabilityStates, frame loopBreakFrame, zeroIteration, conditionExit, bodyFallsThrough bool) placeAvailabilityStates {
	var exits []branchAnalysis
	if zeroIteration {
		exits = append(exits, branchAnalysis{continues: true, availabilityStates: beforeReasons})
	}
	if conditionExit {
		if bodyFallsThrough {
			exits = append(exits, branchAnalysis{continues: true, availabilityStates: loopReasons})
		}
		for _, edge := range frame.continues {
			exits = append(exits, branchAnalysis{continues: true, availabilityStates: edge.availabilityStates})
		}
	}
	for _, edge := range frame.breaks {
		exits = append(exits, branchAnalysis{continues: true, availabilityStates: edge.availabilityStates})
	}
	return mergeContinuingMoveState(beforeReasons, exits...)
}

// loopBackedgeMoveState joins initial entry and every continuing backedge;
// taking the first unavailable predecessor would incorrectly suppress the
// first iteration's discard and the zero-iteration cleanup responsibility.
// Rules: rules/control-flow/flowcontrol_while.md §§28–29;
// rules/control-flow/flowcontrol_for.md §§30–31,42;
// rules/memory/ownership.md §§20–23; destruction.md §§11–12.
func loopBackedgeMoveState(entryReasons placeAvailabilityStates, loopReasons placeAvailabilityStates, frame loopBreakFrame, bodyFallsThrough bool) placeAvailabilityStates {
	branches := []branchAnalysis{{continues: true, availabilityStates: entryReasons}}
	if bodyFallsThrough {
		branches = append(branches, branchAnalysis{continues: true, availabilityStates: loopReasons})
	}
	for _, edge := range frame.continues {
		branches = append(branches, branchAnalysis{continues: true, availabilityStates: edge.availabilityStates})
	}
	return mergeContinuingMoveState(entryReasons, branches...)
}
