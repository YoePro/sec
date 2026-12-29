package deadlock

import (
	"fmt"
	"sort"
)

// LockOrderInput projects one canonical flow snapshot. Evidence is optional and
// keyed by successful acquisition event. Its Strength is the producer-established
// upper bound for that event's normalized predecessor relationships, not just
// proof that the acquisition instruction exists. Omitted evidence stays Unknown.
// Context/path/call metadata never manufactures source coverage or realizability.
// Rules: rules/analysis/deadlock_analysis.md §§5–8,12–20,47–51,61.
type LockOrderInput struct {
	Flow     ResourceFlow
	Evidence map[FlowEventID]EdgeEvidence
	Causes   []CauseFrame
}

// ProjectLockOrder connects canonical resource flow to the existing graph/SCC
// engine. It emits only successful nested-acquisition relationships, preserving
// separate static causes (including parallel/self edges), with at most events ×
// resources edges, never one per runtime path/instance. Waits, failed
// acquisitions and released predecessors cannot manufacture acquisition edges.
// It supplies neither source producers nor whole-program dependency coverage.
// Rules: rules/analysis/deadlock_analysis.md §§5–8,12–20,47–51,59–61,82.
func ProjectLockOrder(input LockOrderInput) (Graph, error) {
	flow, err := AnalyzeResourceFlow(input.Flow)
	if err != nil {
		return Graph{}, err
	}
	events := map[FlowEventID]ResourceEvent{}
	for _, block := range input.Flow.Blocks {
		for _, event := range block.Events {
			events[event.ID] = event
		}
	}
	ids := make([]FlowEventID, 0, len(input.Evidence))
	for id := range input.Evidence {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	facts := make(map[FlowEventID]EdgeEvidence, len(ids))
	// Validate all metadata, including acquisitions that emit no order edges.
	validation := make(map[EdgeID]EdgeEvidence, len(ids))
	for _, id := range ids {
		if event, ok := events[id]; !ok || event.Kind != AcquireSucceeded {
			return Graph{}, fmt.Errorf("lock-order evidence requires a successful acquisition event %q", id)
		}
		fact, err := canonicalEdgeEvidence(input.Evidence[id])
		if err != nil {
			return Graph{}, fmt.Errorf("invalid acquisition evidence %q: %w", id, err)
		}
		facts[id] = fact
		validation[EdgeID(id)] = fact
	}
	if _, err := validateCauses(input.Causes, validation); err != nil {
		return Graph{}, err
	}
	graph := Graph{Kind: LockOrderGraph, Scope: flow.Scope,
		Nodes: append([]NodeID(nil), input.Flow.Resources...),
		Edges: []Edge{}, Evidence: map[EdgeID]EdgeEvidence{},
		Causes: append([]CauseFrame(nil), input.Causes...)}
	sort.Slice(graph.Nodes, func(i, j int) bool { return graph.Nodes[i] < graph.Nodes[j] })
	sort.Slice(graph.Causes, func(i, j int) bool { return graph.Causes[i].ID < graph.Causes[j].ID })
	for _, order := range flow.Orders {
		// Length framing makes identities collision-free even with delimiters in
		// opaque event/resource identities. Scope is carried by the graph itself.
		id := EdgeID(fmt.Sprintf("acquire:%d:%s%d:%s%d:%s", len(order.At), order.At, len(order.From), order.From, len(order.To), order.To))
		graph.Edges = append(graph.Edges, Edge{ID: id, From: order.From, To: order.To})
		fact := cloneEdgeEvidence(facts[order.At]) // Already canonical, or zero/Unknown.
		if fact.Origin == "" {
			fact.Origin = string(order.At)
		}
		graph.Evidence[id] = heldOrderEvidence(fact, order.PredecessorHeld)
	}
	sort.Slice(graph.Edges, func(i, j int) bool {
		a, b := graph.Edges[i], graph.Edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.ID < b.ID
	})
	return graph, nil
}
