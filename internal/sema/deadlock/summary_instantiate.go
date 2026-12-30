package deadlock

import (
	"fmt"
	"sort"
)

type BoundResourceOrigin struct {
	Symbolic SymbolicResource
	Actual   NodeID
}

// SelfAliasCandidate is an acquisition/wait at a known exclusive non-reentrant
// resource already represented as held. It is not a classified deadlock: the
// existing witness gate still owns reachability, blocking and progress proofs.
// Rules: rules/analysis/deadlock_analysis.md §§8–9,28–29,32,40,43,51.
type SelfAliasCandidate struct {
	At              FlowEventID
	Resource        NodeID
	Held            HeldCertainty
	SymbolicOrigins []NodeID
}

// InstantiatedSummary exposes caller-bound transfers consumable by the existing
// flow/projection engine, plus retained origins, execution and alias precision.
// EventOrigins maps namespaced and synthetic transfers to callee event causes.
// Missing relations remain Unknown, not implicit Disjoint facts.
// Rules: rules/analysis/deadlock_analysis.md §§38–43,47,49,82.
type InstantiatedSummary struct {
	Callable, Site  string
	Flow            ResourceFlow
	Analysis        ResourceFlowResult
	HeldOnReturn    ResourceState
	Origins         []BoundResourceOrigin
	Relations       []ResourceAlias
	EventOrigins    map[FlowEventID]FlowEventID
	Execution       []ExecutionEffect
	EffectsComplete bool
	Uncertainty     []string
	SelfAliases     []SelfAliasCandidate
}

// summaryCallID length-frames call-local identities, avoiding collisions with
// delimiters, Unicode or synthetic alias-release events and other call sites.
// Rules: rules/analysis/deadlock_analysis.md §§43,47,49,82.
func summaryCallID(kind, site, id, extra string) string {
	return fmt.Sprintf("%s:%d:%s%d:%s%d:%s", kind, len(site), site, len(id), id, len(extra), extra)
}

// InstantiateFunctionSummary binds symbolic origins to canonical actual
// resources and re-solves transfers, rather than relabeling precomputed edges.
// This exposes parameter self-aliasing and makes releases through equal aliases
// affect the same hold. A release through an unknown/may alias weakens affected
// holds instead of preserving false definite ownership. Disjoint proofs retain
// precision. No AST, resource spelling or implicit reentrancy rule is consulted.
// Rules: rules/analysis/deadlock_analysis.md §§5,19,28–29,32,38–43,47,82,90.
func InstantiateFunctionSummary(summary FunctionSummary, call SummaryCall) (InstantiatedSummary, error) {
	return instantiateFunctionSummary(summary, call, nil, nil)
}

// instantiateFunctionSummary shares canonical binding/transfer logic between
// abstract summary queries and synchronous calls carrying actual caller state.
// Rules: rules/analysis/deadlock_analysis.md §§23,38–43,82,90.
func instantiateFunctionSummary(summary FunctionSummary, call SummaryCall, callerResources []NodeID, entry *ResourceState) (InstantiatedSummary, error) {
	details, err := summary.Details()
	if err != nil {
		return InstantiatedSummary{}, err
	}
	in := details.Input
	b, err := prepareSummaryCall(in, call, callerResources)
	if err != nil {
		return InstantiatedSummary{}, err
	}
	out := InstantiatedSummary{Callable: in.Callable, Site: call.Site,
		Flow:         ResourceFlow{Scope: call.Scope, Resources: b.resources},
		EventOrigins: map[FlowEventID]FlowEventID{}, Execution: in.Execution,
		EffectsComplete: in.EffectsComplete, Uncertainty: in.Uncertainty}
	blockID := func(id FlowBlockID) FlowBlockID {
		return FlowBlockID(summaryCallID("block", call.Site, string(id), ""))
	}
	out.Flow.Entry = blockID(in.Flow.Entry)
	initial, err := summaryCallEntry(in, b, entry)
	if err != nil {
		return InstantiatedSummary{}, err
	}
	out.Flow.InitialHeld = initial.Held
	out.Flow.InitialWaits = initial.PossibleWaits
	out.Flow.EntryUnreachable = !initial.Reachable
	for _, r := range in.Resources {
		out.Origins = append(out.Origins, BoundResourceOrigin{r, b.actual[r.ID]})
	}
	for pair, relation := range b.relations {
		out.Relations = append(out.Relations, ResourceAlias{pair.left, pair.right, relation})
	}
	sort.Slice(out.Relations, func(i, j int) bool {
		a, c := out.Relations[i], out.Relations[j]
		if a.Left != c.Left {
			return a.Left < c.Left
		}
		return a.Right < c.Right
	})
	for _, block := range in.Flow.Blocks {
		bound := ResourceBlock{ID: blockID(block.ID)}
		for _, next := range block.Successors {
			bound.Successors = append(bound.Successors, blockID(next))
		}
		for _, event := range block.Events {
			id := FlowEventID(summaryCallID("event", call.Site, string(event.ID), ""))
			actual := b.actual[event.Resource]
			bound.Events = append(bound.Events, ResourceEvent{ID: id, Kind: event.Kind, Resource: actual})
			out.EventOrigins[id] = event.ID
			if event.Kind == HoldEnded || event.Kind == HoldMayEnd {
				for _, other := range b.resources {
					if relation := b.relation(actual, other); relation != AliasSame && relation != AliasDisjoint {
						weaken := FlowEventID(summaryCallID("alias-release", call.Site, string(event.ID), string(other)))
						bound.Events = append(bound.Events, ResourceEvent{ID: weaken, Kind: HoldMayEnd, Resource: other})
						out.EventOrigins[weaken] = event.ID
					}
				}
			}
		}
		out.Flow.Blocks = append(out.Flow.Blocks, bound)
	}
	for i := range out.Execution {
		e := &out.Execution[i]
		e.ID = summaryCallID("effect", call.Site, e.ID, "")
		if e.Resource != "" {
			e.Resource = b.actual[e.Resource]
		}
	}
	out.Analysis, err = AnalyzeResourceFlow(out.Flow)
	if err != nil {
		return InstantiatedSummary{}, err
	}
	var returns []FlowBlockID
	for _, id := range in.ReturnBlocks {
		returns = append(returns, blockID(id))
	}
	out.HeldOnReturn = summaryReturnState(out.Analysis, returns)
	// Candidate detection consumes re-solved before states, so an earlier release
	// through any equal alias cannot leave a stale apparent self-hold.
	byEvent := map[FlowEventID]ResourceEvent{}
	for _, block := range out.Flow.Blocks {
		for _, event := range block.Events {
			byEvent[event.ID] = event
		}
	}
	for _, block := range out.Analysis.Blocks {
		for _, point := range block.Points {
			event := byEvent[point.Event]
			if !point.Before.Reachable || !b.exclusive[event.Resource] || (event.Kind != AcquireWait && event.Kind != AcquireSucceeded) {
				continue
			}
			for _, held := range point.Before.Held {
				if held.Resource != event.Resource {
					continue
				}
				candidate := SelfAliasCandidate{At: event.ID, Resource: event.Resource, Held: held.Certainty}
				for _, origin := range out.Origins {
					if origin.Actual == event.Resource {
						candidate.SymbolicOrigins = append(candidate.SymbolicOrigins, origin.Symbolic.ID)
					}
				}
				out.SelfAliases = append(out.SelfAliases, candidate)
			}
		}
	}
	return out, nil
}
