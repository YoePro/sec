package deadlock

import (
	"fmt"
	"sort"
)

type preparedResourceFlow struct {
	blocks       []ResourceBlock
	index        map[FlowBlockID]int
	predecessors [][]int
	entry        int
	initial      resourceFlowState
}

// prepareResourceFlow rejects duplicate/dangling identities and unsupported
// events before publishing facts, including malformed unreachable blocks.
// Scope/NodeID are the existing producer snapshot/resource identities; no alias,
// capacity, reentrancy, source reachability or thread policy is inferred here.
// Rules: rules/analysis/deadlock_analysis.md §§5,12–20,23,27–29,41–43,47,82.
func prepareResourceFlow(flow ResourceFlow) (preparedResourceFlow, error) {
	p := preparedResourceFlow{index: map[FlowBlockID]int{}, initial: resourceFlowState{reachable: !flow.EntryUnreachable, held: map[NodeID]HeldCertainty{}, waits: map[NodeID]bool{}}}
	if flow.Scope == "" || flow.Entry == "" {
		return p, fmt.Errorf("resource flow requires a canonical scope and entry")
	}
	resources := map[NodeID]bool{}
	for _, id := range flow.Resources {
		if id == "" || resources[id] {
			return p, fmt.Errorf("empty or duplicate resource identity %q", id)
		}
		resources[id] = true
	}
	if flow.EntryUnreachable && (len(flow.InitialHeld) != 0 || len(flow.InitialWaits) != 0) {
		return p, fmt.Errorf("unreachable entry cannot carry held or waiting facts")
	}
	for _, held := range flow.InitialHeld {
		if !resources[held.Resource] || (held.Certainty != DefinitelyHeld && held.Certainty != PossiblyHeld) || p.initial.held[held.Resource] != NotHeld {
			return p, fmt.Errorf("invalid or duplicate initial hold %q", held.Resource)
		}
		p.initial.held[held.Resource] = held.Certainty
	}
	for _, id := range flow.InitialWaits {
		if !resources[id] || p.initial.waits[id] {
			return p, fmt.Errorf("invalid or duplicate initial wait %q", id)
		}
		p.initial.waits[id] = true
	}
	p.blocks = append([]ResourceBlock(nil), flow.Blocks...)
	sort.Slice(p.blocks, func(i, j int) bool { return p.blocks[i].ID < p.blocks[j].ID })
	events := map[FlowEventID]bool{}
	for i := range p.blocks {
		b := &p.blocks[i]
		if b.ID == "" {
			return p, fmt.Errorf("empty resource-flow block")
		}
		if _, ok := p.index[b.ID]; ok {
			return p, fmt.Errorf("duplicate resource-flow block %q", b.ID)
		}
		p.index[b.ID] = i
		b.Events = append([]ResourceEvent(nil), b.Events...)
		b.Successors = append([]FlowBlockID(nil), b.Successors...)
		sort.Slice(b.Successors, func(i, j int) bool { return b.Successors[i] < b.Successors[j] })
		for _, event := range b.Events {
			if event.ID == "" || events[event.ID] || !resources[event.Resource] || event.Kind < AcquireWait || event.Kind > HoldMayEnd {
				return p, fmt.Errorf("invalid or duplicate canonical resource event %q", event.ID)
			}
			events[event.ID] = true
		}
	}
	var ok bool
	p.entry, ok = p.index[flow.Entry]
	if !ok {
		return p, fmt.Errorf("missing resource-flow entry %q", flow.Entry)
	}
	p.predecessors = make([][]int, len(p.blocks))
	for i, b := range p.blocks {
		for j, id := range b.Successors {
			to, ok := p.index[id]
			if !ok || (j > 0 && id == b.Successors[j-1]) {
				return p, fmt.Errorf("dangling or duplicate resource-flow successor %q", id)
			}
			p.predecessors[to] = append(p.predecessors[to], i)
		}
	}
	return p, nil
}
