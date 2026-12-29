package deadlock

import "sort"

type resourceFlowState struct {
	reachable bool
	held      map[NodeID]HeldCertainty
	waits     map[NodeID]bool
}

// copyResourceState preserves independent finite held/wait sets at transfers.
// Rules: rules/analysis/deadlock_analysis.md §§12,14,19,59.
func copyResourceState(in resourceFlowState) resourceFlowState {
	out := resourceFlowState{reachable: in.reachable, held: map[NodeID]HeldCertainty{}, waits: map[NodeID]bool{}}
	for id, value := range in.held {
		out.held[id] = value
	}
	for id, value := range in.waits {
		out.waits[id] = value
	}
	return out
}

// joinResourceState computes the may/must held lattice: a hold definite on only
// some reachable predecessors is possible, not definite or absent. Unreachable
// predecessors are bottom. Waiting is independently joined by possible union.
// Rules: rules/analysis/deadlock_analysis.md §§12,14,18(5),19–20.
func joinResourceState(left, right resourceFlowState) resourceFlowState {
	if !left.reachable {
		return copyResourceState(right)
	}
	if !right.reachable {
		return copyResourceState(left)
	}
	out := copyResourceState(left)
	for id, value := range out.held {
		if right.held[id] != value {
			out.held[id] = PossiblyHeld
		}
	}
	for id, value := range right.held {
		if left.held[id] != value {
			out.held[id] = PossiblyHeld
		}
	}
	for id := range right.waits {
		out.waits[id] = true
	}
	return out
}

// sameResourceState compares fixed-point data without relying on map order.
// Rules: rules/analysis/deadlock_analysis.md §§12,44,59,82.
func sameResourceState(a, b resourceFlowState) bool {
	if a.reachable != b.reachable || len(a.held) != len(b.held) || len(a.waits) != len(b.waits) {
		return false
	}
	for id, v := range a.held {
		if b.held[id] != v {
			return false
		}
	}
	for id := range a.waits {
		if !b.waits[id] {
			return false
		}
	}
	return true
}

// applyResourceEvent consumes an already resolved ownership event. Waiting and
// failed acquisition never grant a hold; success ends that wait and establishes
// ownership. A proven full release ends only its canonical resource; an uncertain
// release weakens only an existing affected hold, never creates one.
// Rules: rules/analysis/deadlock_analysis.md §§13–19,27–29,33,42.
func applyResourceEvent(state *resourceFlowState, event ResourceEvent) {
	switch event.Kind {
	case AcquireWait:
		state.waits[event.Resource] = true
	case AcquireSucceeded:
		delete(state.waits, event.Resource)
		state.held[event.Resource] = DefinitelyHeld
	case AcquireFailed:
		delete(state.waits, event.Resource)
	case HoldEnded:
		delete(state.held, event.Resource)
	case HoldMayEnd:
		if state.held[event.Resource] != NotHeld {
			state.held[event.Resource] = PossiblyHeld
		}
	}
}

// snapshotResourceState publishes canonical ordered copies with explicit
// reachability. Neither a missing resource nor an empty snapshot proves global
// freedom from deadlock outside the producer's represented scope.
// Rules: rules/analysis/deadlock_analysis.md §§12,14,18(5),19,67.
func snapshotResourceState(in resourceFlowState) ResourceState {
	out := ResourceState{Reachable: in.reachable, Held: []HeldResource{}, PossibleWaits: []NodeID{}}
	for id, value := range in.held {
		out.Held = append(out.Held, HeldResource{id, value})
	}
	sort.Slice(out.Held, func(i, j int) bool { return out.Held[i].Resource < out.Held[j].Resource })
	for id := range in.waits {
		out.PossibleWaits = append(out.PossibleWaits, id)
	}
	sort.Slice(out.PossibleWaits, func(i, j int) bool { return out.PossibleWaits[i] < out.PossibleWaits[j] })
	return out
}
