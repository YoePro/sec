package deadlock

import "fmt"

// SynchronousCallInput binds one selected callee to the caller's canonical
// context and resource state. Resources declares additional caller resources,
// including any held/waiting resources not present in the callee signature.
// Call.Relations and NonReentrantExclusive may reference this combined universe.
// Only ordinary synchronous calls use this API; task/thread/callback execution
// boundaries must retain their separately resolved execution semantics.
// Rules: rules/analysis/deadlock_analysis.md §§23,38–43,49,81–82.
type SynchronousCallInput struct {
	Summary         FunctionSummary
	Call            SummaryCall
	Caller, Context string
	Resources       []NodeID
	Entry           ResourceState
}

// SynchronousCallResult retains caller-bound transfers and their compact
// lock-order graph. The continuation is Instantiation.HeldOnReturn, including
// inherited held/wait state; Reachable=false means no represented normal return.
// It supplies neither an independent call-completion wait nor a new execution
// context. Edge evidence stays Unknown until a canonical producer proves more.
// Rules: rules/analysis/deadlock_analysis.md §§6–9,23,38–43,49–51.
type SynchronousCallResult struct {
	Context       string
	Instantiation InstantiatedSummary
	LockOrder     Graph
}

// AnalyzeSynchronousCall propagates caller-held resources through the existing
// callee transfer solver and projects caller-to-callee orders in that SAME
// execution context. Canonical releases/transfers end inherited ownership
// before subsequent acquisitions; unknown aliases only weaken affected holds.
// Call entry requirements are checked, not assumed, and all validation completes
// before a result is published. A synchronous return creates no wait-for edge.
// Rules: rules/analysis/deadlock_analysis.md §§6–9,19,23,33,38–43,49–51,82,90.
func AnalyzeSynchronousCall(input SynchronousCallInput) (SynchronousCallResult, error) {
	if input.Caller == "" || input.Context == "" {
		return SynchronousCallResult{}, fmt.Errorf("synchronous call requires canonical caller and execution context")
	}
	bound, err := instantiateFunctionSummary(input.Summary, input.Call, input.Resources, &input.Entry)
	if err != nil {
		return SynchronousCallResult{}, err
	}
	// The call path is provenance, not proof of acquisition reachability or
	// cycle realizability. Unknown strength must remain Unknown in the graph.
	cause := CauseFrame{ID: CauseID(summaryCallID("sync-call", input.Call.Site, input.Caller, bound.Callable)),
		CallSite: input.Call.Site, Caller: input.Caller, Callee: bound.Callable, Execution: "synchronous"}
	evidence := map[FlowEventID]EdgeEvidence{}
	for _, block := range bound.Flow.Blocks {
		for _, event := range block.Events {
			if event.Kind == AcquireSucceeded {
				evidence[event.ID] = EdgeEvidence{Context: input.Context, Cause: cause.ID, Origin: string(bound.EventOrigins[event.ID])}
			}
		}
	}
	graph, err := ProjectLockOrder(LockOrderInput{Flow: bound.Flow, Evidence: evidence, Causes: []CauseFrame{cause}})
	if err != nil {
		return SynchronousCallResult{}, err
	}
	return SynchronousCallResult{Context: input.Context, Instantiation: bound, LockOrder: graph}, nil
}
