package deadlock

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strconv"
)

type CycleCandidateDetails struct {
	Binding  [32]byte
	Kind     GraphKind
	Scope    string
	Edges    []Edge
	Evidence map[EdgeID]EdgeEvidence
	Causes   []CauseFrame
}

// CycleCandidate is an immutable validated closed dependency walk, not a finding.
// Its binding qualifies selected edges, canonical evidence and cause prefixes
// in this snapshot. No new wire format or imported trust rule is defined here.
// Rules: rules/analysis/deadlock_analysis.md §§8,49–51,60–61,77–82.
type CycleCandidate struct{ snapshot CycleCandidateDetails }

// NewCycleCandidate reuses canonical graph validation and requires the selected
// edges to form one nonempty directed closed walk with no duplicated edge IDs.
// Rotations identify the same candidate; parallel causes remain distinct.
// Rules: rules/analysis/deadlock_analysis.md §§8,49–51,60–61,82.
func NewCycleCandidate(graph Graph, cycle []EdgeID) (CycleCandidate, error) {
	result, err := Analyze(graph)
	if err != nil {
		return CycleCandidate{}, err
	}
	if len(cycle) == 0 {
		return CycleCandidate{}, fmt.Errorf("cycle candidate requires a nonempty closed dependency walk")
	}
	byID := map[EdgeID]Edge{}
	for _, edge := range result.Edges {
		byID[edge.ID] = edge
	}
	candidate := CycleCandidate{snapshot: CycleCandidateDetails{Kind: result.Kind, Scope: result.Scope, Evidence: map[EdgeID]EdgeEvidence{}}}
	seen := map[EdgeID]bool{}
	for _, id := range canonicalCycle(cycle) {
		edge, ok := byID[id]
		if !ok || seen[id] {
			return CycleCandidate{}, fmt.Errorf("missing or duplicate cycle edge %q", id)
		}
		seen[id] = true
		candidate.snapshot.Edges = append(candidate.snapshot.Edges, edge)
		candidate.snapshot.Evidence[id] = cloneEdgeEvidence(result.Evidence[id])
	}
	for i, edge := range candidate.snapshot.Edges {
		if edge.To != candidate.snapshot.Edges[(i+1)%len(cycle)].From {
			return CycleCandidate{}, fmt.Errorf("cycle edge %q does not connect to its successor", edge.ID)
		}
	}
	// Analyze prunes to its preferred cycles; an explicitly selected alternative
	// needs the original validated prefix table, not a fabricated direct path.
	frames, err := validateCauses(graph.Causes, candidate.snapshot.Evidence)
	if err != nil {
		return CycleCandidate{}, err
	}
	retained := map[CauseID]bool{}
	for _, edge := range candidate.snapshot.Edges {
		for id := candidate.snapshot.Evidence[edge.ID].Cause; id != "" && !retained[id]; id = frames[id].Parent {
			retained[id] = true
		}
	}
	for id := range retained {
		candidate.snapshot.Causes = append(candidate.snapshot.Causes, frames[id])
	}
	sort.Slice(candidate.snapshot.Causes, func(i, j int) bool { return candidate.snapshot.Causes[i].ID < candidate.snapshot.Causes[j].ID })
	candidate.snapshot.Binding = cycleCandidateBinding(candidate.snapshot)
	return candidate, nil
}

// Details detaches selected dependencies and all nested path/uncertainty data.
// Rules: rules/analysis/deadlock_analysis.md §§49,60–61,82.
func (c CycleCandidate) Details() CycleCandidateDetails {
	d := c.snapshot
	d.Edges = append([]Edge(nil), d.Edges...)
	d.Causes = append([]CauseFrame(nil), d.Causes...)
	d.Evidence = make(map[EdgeID]EdgeEvidence, len(c.snapshot.Evidence))
	for id, fact := range c.snapshot.Evidence {
		d.Evidence[id] = cloneEdgeEvidence(fact)
	}
	return d
}

// cycleCandidateBinding prevents stale proof reuse after a selected dependency,
// proof/context/path/source fact or call prefix changes. Unrelated graph edges
// do not justify invalidating the same scoped candidate. Length framing avoids
// identity collisions; this private fingerprint is not a serialization schema.
// Rules: rules/analysis/deadlock_analysis.md §§49–51,61,77–82.
func cycleCandidateBinding(d CycleCandidateDetails) [32]byte {
	digest := sha256.New()
	put := func(parts ...string) {
		for _, part := range parts {
			writeNoCycleProofPart(digest, part)
		}
	}
	put("sec.deadlock.cycle.v1", string(d.Kind), d.Scope)
	for _, edge := range d.Edges {
		e := d.Evidence[edge.ID]
		put("edge", string(edge.ID), string(edge.From), string(edge.To), string(e.Strength), strconv.FormatBool(e.PreciseIdentity), e.Origin, e.Context, e.File, strconv.Itoa(e.Line), strconv.Itoa(e.Column), string(e.Cause))
		uncertainty := append([]string(nil), e.Uncertainty...)
		sort.Strings(uncertainty)
		last := ""
		for i, u := range uncertainty {
			if i == 0 || u != last {
				put("uncertainty", u)
			}
			last = u
		}
		if e.Path == nil {
			put("unknown-path")
		} else {
			put("path", strconv.FormatBool(e.Path.Widened))
			for _, term := range e.Path.Terms {
				put("term", term.Predicate, strconv.FormatBool(term.Negated))
			}
		}
	}
	for _, frame := range d.Causes {
		put("call", string(frame.ID), string(frame.Parent), frame.CallSite, frame.Caller, frame.Callee, frame.Execution, frame.File, strconv.Itoa(frame.Line), strconv.Itoa(frame.Column))
	}
	var sum [32]byte
	copy(sum[:], digest.Sum(nil))
	return sum
}
