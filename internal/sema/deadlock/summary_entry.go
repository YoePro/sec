package deadlock

import "fmt"

// summaryCallEntry binds abstract entry requirements and, for actual calls,
// validates them against canonical caller facts rather than inventing holds.
// Every inherited hold/wait remains in the same flow until a normalized callee
// event changes it. Missing positive preconditions fail closed, not as a source
// deadlock diagnostic. An unreachable call cannot manufacture reachable effects.
// Rules: rules/analysis/deadlock_analysis.md §§12–20,23,38,41–43,90.
func summaryCallEntry(input SummaryInput, bindings summaryCallBindings, caller *ResourceState) (ResourceState, error) {
	required := resourceFlowState{reachable: !input.Flow.EntryUnreachable, held: map[NodeID]HeldCertainty{}, waits: map[NodeID]bool{}}
	for _, held := range input.Flow.InitialHeld {
		id := bindings.actual[held.Resource]
		if held.Certainty == DefinitelyHeld || required.held[id] == NotHeld {
			required.held[id] = held.Certainty
		}
	}
	for _, id := range input.Flow.InitialWaits {
		required.waits[bindings.actual[id]] = true
	}
	if caller == nil {
		return snapshotResourceState(required), nil
	}
	// Reuse the flow validator for caller state, including duplicates, dangling
	// resources, invalid held certainty and unreachable states with stale facts.
	validated, err := prepareResourceFlow(ResourceFlow{Scope: input.Flow.Scope,
		Resources: bindings.resources, Entry: "caller-entry", Blocks: []ResourceBlock{{ID: "caller-entry"}},
		InitialHeld: caller.Held, InitialWaits: caller.PossibleWaits, EntryUnreachable: !caller.Reachable})
	if err != nil {
		return ResourceState{}, fmt.Errorf("invalid caller state: %w", err)
	}
	actual := validated.initial
	if !actual.reachable || !required.reachable {
		return snapshotResourceState(resourceFlowState{}), nil
	}
	// Iterate canonical resource order so missing-proof diagnostics are stable.
	for _, id := range bindings.resources {
		want, have := required.held[id], actual.held[id]
		if (want == DefinitelyHeld && have != DefinitelyHeld) || (want == PossiblyHeld && have == NotHeld) {
			return ResourceState{}, fmt.Errorf("caller does not establish required entry hold %q", id)
		}
		if required.waits[id] && !actual.waits[id] {
			return ResourceState{}, fmt.Errorf("caller does not establish required entry wait %q", id)
		}
	}
	return snapshotResourceState(actual), nil
}
