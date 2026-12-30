package deadlock

import "fmt"

// Details returns independent graph, type/category and localized-uncertainty
// snapshots. Unknown-wait causes resolve through the full Graph.Causes table.
// Rules: rules/analysis/deadlock_analysis.md §§35,49,60–61,67,82.
func (p WaitForProjection) Details() WaitForDetails {
	d := p.details
	d.Graph.Nodes = append([]NodeID(nil), d.Graph.Nodes...)
	d.Graph.Edges = append([]Edge(nil), d.Graph.Edges...)
	d.Graph.Causes = append([]CauseFrame(nil), d.Graph.Causes...)
	d.Graph.Evidence = map[EdgeID]EdgeEvidence{}
	for id, fact := range p.details.Graph.Evidence {
		d.Graph.Evidence[id] = cloneEdgeEvidence(fact)
	}
	d.Nodes = map[NodeID]WaitNode{}
	for id, node := range p.details.Nodes {
		d.Nodes[id] = node
	}
	d.Kinds = map[EdgeID]WaitDependencyKind{}
	for id, kind := range p.details.Kinds {
		d.Kinds[id] = kind
	}
	d.UnknownForeignWaits = append([]UnknownForeignWait(nil), d.UnknownForeignWaits...)
	for i := range d.UnknownForeignWaits {
		d.UnknownForeignWaits[i].Evidence = cloneEdgeEvidence(d.UnknownForeignWaits[i].Evidence)
	}
	return d
}

// ProveNoCycle keeps localized unresolved waits in the positive-proof query.
// A producer's coverage claim cannot erase them simply because the known-edge
// graph is acyclic. The existing scoped proof consumer still owns validation
// and certification; no whole-program coverage is manufactured here.
// Rules: rules/analysis/deadlock_analysis.md §§8,35(4)–(5),51,63,67,82.
func (p WaitForProjection) ProveNoCycle(scope NoCycleScope) (NoCycleAssessment, error) {
	if p.details.Graph.Scope == "" {
		return NoCycleAssessment{}, fmt.Errorf("unavailable wait-for projection")
	}
	scope.Unknowns = append([]string(nil), scope.Unknowns...)
	for _, unknown := range p.details.UnknownForeignWaits {
		scope.Unknowns = append(scope.Unknowns, fmt.Sprintf("unresolved foreign wait %d:%s", len(unknown.ID), unknown.ID))
	}
	for _, id := range p.details.Graph.Nodes {
		if p.details.Nodes[id].Kind == WaitUnknownProgress {
			scope.Unknowns = append(scope.Unknowns, fmt.Sprintf("unresolved progress %d:%s", len(id), id))
		}
	}
	return ProveNoCycle(p.details.Graph, scope)
}
