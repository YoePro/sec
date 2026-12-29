package deadlock

// AnalyzeResourceFlow solves a finite flow-sensitive may/must fixed point over
// canonical resource events and CFG edges. It replays final entry states to
// produce point-local facts, so provisional loop/join states cannot leak as
// definite held/order evidence. This does not produce source events, graph
// coverage, generalized wait-for graphs, proof-strength classifications or
// deadlock diagnostics; those consumers/producers retain their own obligations.
// Rules: rules/analysis/deadlock_analysis.md §§5–6,12–20,44,47,59,82.
func AnalyzeResourceFlow(flow ResourceFlow) (ResourceFlowResult, error) {
	p, err := prepareResourceFlow(flow)
	if err != nil {
		return ResourceFlowResult{}, err
	}
	incoming := make([]resourceFlowState, len(p.blocks))
	outgoing := make([]resourceFlowState, len(p.blocks))
	queue := []int{p.entry}
	queued := make([]bool, len(p.blocks))
	queued[p.entry] = true
	for head := 0; head < len(queue); head++ {
		id := queue[head]
		queued[id] = false
		state := resourceFlowState{}
		if id == p.entry {
			state = copyResourceState(p.initial)
		}
		for _, pred := range p.predecessors[id] {
			state = joinResourceState(state, outgoing[pred])
		}
		incoming[id] = state
		if !state.reachable {
			continue
		}
		next := copyResourceState(state)
		for _, event := range p.blocks[id].Events {
			applyResourceEvent(&next, event)
		}
		if sameResourceState(outgoing[id], next) {
			continue
		}
		outgoing[id] = next
		for _, succ := range p.blocks[id].Successors {
			to := p.index[succ]
			if !queued[to] {
				queue = append(queue, to)
				queued[to] = true
			}
		}
	}
	result := ResourceFlowResult{Scope: flow.Scope, Blocks: []ResourceBlockState{}, Orders: []AcquisitionOrder{}, Waits: []AcquisitionWait{}}
	for i, block := range p.blocks {
		current := copyResourceState(incoming[i])
		output := ResourceBlockState{Block: block.ID, Entry: snapshotResourceState(current), Points: []ResourcePoint{}}
		for _, event := range block.Events {
			before := snapshotResourceState(current)
			if current.reachable {
				if event.Kind == AcquireWait {
					result.Waits = append(result.Waits, AcquisitionWait{At: event.ID, Resource: event.Resource, HeldBefore: snapshotResourceState(current).Held})
				}
				if event.Kind == AcquireSucceeded {
					for _, held := range before.Held {
						result.Orders = append(result.Orders, AcquisitionOrder{From: held.Resource, To: event.Resource, At: event.ID, PredecessorHeld: held.Certainty})
					}
				}
				applyResourceEvent(&current, event)
			}
			output.Points = append(output.Points, ResourcePoint{Event: event.ID, Before: before, After: snapshotResourceState(current)})
		}
		output.Exit = snapshotResourceState(current)
		result.Blocks = append(result.Blocks, output)
	}
	return result, nil
}
