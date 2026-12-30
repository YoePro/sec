package deadlock

import (
	"fmt"
	"sort"
)

// ProjectWaitFor builds a finite typed mixed graph from canonical dependency
// facts, retaining every cause/evidence record and isolated declared node. It
// reuses the existing graph/SCC and witness consumers; a cycle is not classified
// here. Unidentified foreign waits are retained locally, with no speculative
// connections to any resource/provider, and cannot certify a positive proof.
// Rules: rules/analysis/deadlock_analysis.md §§4–9,23–29,35–37,47–51,60,67,82.
func ProjectWaitFor(input WaitForInput) (WaitForProjection, error) {
	if input.Scope == "" {
		return WaitForProjection{}, fmt.Errorf("wait-for projection requires a canonical scope")
	}
	d := WaitForDetails{Graph: Graph{Kind: WaitForGraph, Scope: input.Scope, Evidence: map[EdgeID]EdgeEvidence{}},
		Nodes: map[NodeID]WaitNode{}, Kinds: map[EdgeID]WaitDependencyKind{}}
	for _, node := range input.Nodes {
		id, err := canonicalWaitNode(node)
		if err != nil {
			return WaitForProjection{}, err
		}
		if _, duplicate := d.Nodes[id]; duplicate {
			return WaitForProjection{}, fmt.Errorf("duplicate wait-for node %q", id)
		}
		d.Nodes[id] = node
		d.Graph.Nodes = append(d.Graph.Nodes, id)
	}
	sort.Slice(d.Graph.Nodes, func(i, j int) bool { return d.Graph.Nodes[i] < d.Graph.Nodes[j] })
	allEvidence := map[EdgeID]EdgeEvidence{}
	for _, dependency := range input.Dependencies {
		if dependency.ID == "" {
			return WaitForProjection{}, fmt.Errorf("empty wait dependency identity")
		}
		if _, duplicate := allEvidence[dependency.ID]; duplicate {
			return WaitForProjection{}, fmt.Errorf("duplicate wait dependency %q", dependency.ID)
		}
		from, err := canonicalWaitNode(dependency.From)
		if err != nil {
			return WaitForProjection{}, err
		}
		to, err := canonicalWaitNode(dependency.To)
		if err != nil {
			return WaitForProjection{}, err
		}
		if _, ok := d.Nodes[from]; !ok {
			return WaitForProjection{}, fmt.Errorf("undeclared wait dependency source %q", dependency.ID)
		}
		if _, ok := d.Nodes[to]; !ok {
			return WaitForProjection{}, fmt.Errorf("undeclared wait dependency target %q", dependency.ID)
		}
		if err := validateWaitDependency(dependency); err != nil {
			return WaitForProjection{}, err
		}
		fact, err := canonicalEdgeEvidence(dependency.Evidence)
		if err != nil {
			return WaitForProjection{}, fmt.Errorf("wait dependency %q: %w", dependency.ID, err)
		}
		if fact.Origin == "" {
			fact.Origin = string(dependency.ID)
		}
		allEvidence[dependency.ID] = fact
		d.Graph.Edges = append(d.Graph.Edges, Edge{ID: dependency.ID, From: from, To: to})
		d.Graph.Evidence[dependency.ID], d.Kinds[dependency.ID] = fact, dependency.Kind
	}
	for _, unknown := range input.UnknownForeignWaits {
		if unknown.ID == "" || unknown.ForeignOrigin == "" || unknown.Reason == "" || unknown.Context.Kind != WaitExecution {
			return WaitForProjection{}, fmt.Errorf("invalid localized foreign wait %q", unknown.ID)
		}
		if _, duplicate := allEvidence[unknown.ID]; duplicate {
			return WaitForProjection{}, fmt.Errorf("duplicate localized foreign wait %q", unknown.ID)
		}
		context, err := canonicalWaitNode(unknown.Context)
		if err != nil {
			return WaitForProjection{}, err
		}
		if _, ok := d.Nodes[context]; !ok {
			return WaitForProjection{}, fmt.Errorf("undeclared foreign wait context %q", unknown.ID)
		}
		fact, err := canonicalEdgeEvidence(unknown.Evidence)
		if err != nil {
			return WaitForProjection{}, fmt.Errorf("foreign wait %q: %w", unknown.ID, err)
		}
		if fact.Strength != Unknown || fact.PreciseIdentity {
			return WaitForProjection{}, fmt.Errorf("unidentified foreign wait cannot claim a precise or strong dependency %q", unknown.ID)
		}
		if fact.Context != "" && fact.Context != unknown.Context.ID {
			return WaitForProjection{}, fmt.Errorf("foreign wait context evidence mismatch %q", unknown.ID)
		}
		fact.Context = unknown.Context.ID
		if fact.Origin == "" {
			fact.Origin = unknown.ForeignOrigin
		}
		unknown.Evidence = fact
		allEvidence[unknown.ID] = fact
		d.UnknownForeignWaits = append(d.UnknownForeignWaits, unknown)
	}
	// Validate unknown-observation cause references too, even though no graph
	// edge can legitimately be emitted for their unidentified dependency.
	if _, err := validateCauses(input.Causes, allEvidence); err != nil {
		return WaitForProjection{}, err
	}
	d.Graph.Causes = append([]CauseFrame(nil), input.Causes...)
	sort.Slice(d.Graph.Causes, func(i, j int) bool { return d.Graph.Causes[i].ID < d.Graph.Causes[j].ID })
	canonical, err := Analyze(d.Graph)
	if err != nil {
		return WaitForProjection{}, err
	}
	d.Graph.Edges, d.Graph.Evidence = canonical.Edges, canonical.Evidence
	// Keep the full validated prefix table for both graph and unknown-wait
	// explanations; SCC representative pruning must not erase the latter.
	sort.Slice(d.UnknownForeignWaits, func(i, j int) bool { return d.UnknownForeignWaits[i].ID < d.UnknownForeignWaits[j].ID })
	return WaitForProjection{details: d}, nil
}
