package deadlock

import (
	"reflect"
	"testing"
)

func synchronousTestInput(t *testing.T, events []ResourceEvent) SynchronousCallInput {
	t.Helper()
	summary := SummaryInput{Callable: "module/work", Flow: ResourceFlow{Scope: "plan/snapshot", Entry: "body",
		Resources: []NodeID{"external", "cache"}, Blocks: []ResourceBlock{{ID: "body", Events: events}}},
		Resources: []SymbolicResource{{ID: "external", Root: ParameterRoot}, {ID: "cache", Root: StaticRoot, Key: "module/static-cache"}}, ReturnBlocks: []FlowBlockID{"body"}}
	return SynchronousCallInput{Summary: summaryTestBuild(t, summary), Caller: "module/main", Context: "canonical/execution-1",
		Call:  SummaryCall{Scope: "plan/snapshot", Site: "caller/site", Bindings: []CallResourceBinding{{"external", "A"}, {"cache", "B"}}, Relations: []ResourceAlias{{"A", "B", AliasDisjoint}}},
		Entry: ResourceState{Reachable: true, Held: []HeldResource{{"A", DefinitelyHeld}}}}
}

func synchronousTestRun(t *testing.T, input SynchronousCallInput) SynchronousCallResult {
	t.Helper()
	out, err := AnalyzeSynchronousCall(input)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSynchronousCallPropagatesCallerHeldAndStaticOrder(t *testing.T) {
	for _, certainty := range []HeldCertainty{DefinitelyHeld, PossiblyHeld} {
		in := synchronousTestInput(t, []ResourceEvent{{"wait-cache", AcquireWait, "cache"}, {"take-cache", AcquireSucceeded, "cache"}, {"end-cache", HoldEnded, "cache"}})
		// A caller-only resource need not appear in the callee signature/origins.
		in.Resources = []NodeID{"caller-only", "pending"}
		in.Entry.Held = append(in.Entry.Held, HeldResource{"caller-only", certainty})
		in.Entry.PossibleWaits = []NodeID{"pending"}
		in.Call.Relations = append(in.Call.Relations, ResourceAlias{"caller-only", "B", AliasDisjoint})
		out := synchronousTestRun(t, in)
		if len(out.Instantiation.Analysis.Orders) != 2 || len(out.LockOrder.Edges) != 2 {
			t.Fatal(out)
		}
		for _, order := range out.Instantiation.Analysis.Orders {
			want := DefinitelyHeld
			if order.From == "caller-only" {
				want = certainty
			}
			if order.To != "B" || order.PredecessorHeld != want {
				t.Fatal(order)
			}
		}
		if len(out.Instantiation.Analysis.Waits) != 1 || out.Instantiation.Analysis.Waits[0].Resource != "B" {
			t.Fatal(out.Instantiation.Analysis.Waits)
		}
		continuation := out.Instantiation.HeldOnReturn
		if resourceTestHeld(continuation, "caller-only") != certainty || resourceTestHeld(continuation, "A") != DefinitelyHeld || resourceTestHeld(continuation, "B") != NotHeld || !reflect.DeepEqual(continuation.PossibleWaits, []NodeID{"pending"}) {
			t.Fatal(continuation)
		}
		for _, evidence := range out.LockOrder.Evidence {
			if evidence.Context != in.Context || evidence.Strength != Unknown || evidence.Origin != "take-cache" {
				t.Fatal("context lost or invented proof", evidence)
			}
		}
		if len(out.LockOrder.Causes) != 1 || out.LockOrder.Causes[0].Execution != "synchronous" || out.LockOrder.Causes[0].Caller != in.Caller || out.LockOrder.Causes[0].Callee != "module/work" {
			t.Fatal(out.LockOrder.Causes)
		}
		if _, err := Analyze(out.LockOrder); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSynchronousCallCanonicalReleaseAndTransferEndInheritedHold(t *testing.T) {
	for _, cause := range []FlowEventID{"release", "transfer-authority-away"} {
		in := synchronousTestInput(t, []ResourceEvent{{cause, HoldEnded, "external"}, {"take-cache", AcquireSucceeded, "cache"}})
		out := synchronousTestRun(t, in)
		if len(out.Instantiation.Analysis.Orders) != 0 || len(out.LockOrder.Edges) != 0 || resourceTestHeld(out.Instantiation.HeldOnReturn, "A") != NotHeld || resourceTestHeld(out.Instantiation.HeldOnReturn, "B") != DefinitelyHeld {
			t.Fatal(out)
		}
	}
}

func TestSynchronousCallConditionalAndUncertainInheritedRelease(t *testing.T) {
	in := synchronousTestInput(t, nil)
	raw, _ := in.Summary.Details()
	raw.Input.Flow.Blocks = []ResourceBlock{
		{ID: "body", Successors: []FlowBlockID{"left", "right"}},
		{ID: "left", Events: []ResourceEvent{{"release", HoldEnded, "external"}}, Successors: []FlowBlockID{"join"}},
		{ID: "right", Successors: []FlowBlockID{"join"}},
		{ID: "join", Events: []ResourceEvent{{"take", AcquireSucceeded, "cache"}}},
	}
	raw.Input.ReturnBlocks = []FlowBlockID{"join"}
	in.Summary = summaryTestBuild(t, raw.Input)
	out := synchronousTestRun(t, in)
	if len(out.Instantiation.Analysis.Orders) != 1 || out.Instantiation.Analysis.Orders[0].PredecessorHeld != PossiblyHeld || resourceTestHeld(out.Instantiation.HeldOnReturn, "A") != PossiblyHeld {
		t.Fatal(out)
	}
	for _, relation := range []ResourceAliasRelation{AliasUnknown, AliasPossible, AliasDisjoint} {
		in = synchronousTestInput(t, []ResourceEvent{{"release", HoldEnded, "external"}, {"take", AcquireSucceeded, "cache"}})
		in.Call.Bindings[0].Actual = "possibly-aliasing-release-target"
		in.Resources = []NodeID{"A"}
		in.Call.Relations = []ResourceAlias{{"A", "possibly-aliasing-release-target", relation}}
		out = synchronousTestRun(t, in)
		want := PossiblyHeld
		if relation == AliasDisjoint {
			want = DefinitelyHeld
		}
		if resourceTestHeld(out.Instantiation.HeldOnReturn, "A") != want || len(out.Instantiation.Analysis.Orders) != 1 || out.Instantiation.Analysis.Orders[0].PredecessorHeld != want {
			t.Fatal(relation, out)
		}
	}
}

func TestSynchronousCallHasNoIndependentContextOrCompletionWait(t *testing.T) {
	in := synchronousTestInput(t, nil)
	in.Summary.input.Execution = []ExecutionEffect{{ID: "canonical-effect", Kind: "canonical-foreign-effect", Target: "foreign/completion", Uncertainty: []string{"unknown provider"}}}
	out := synchronousTestRun(t, in)
	if out.Context != in.Context || len(out.Instantiation.Analysis.Waits) != 0 || len(out.Instantiation.HeldOnReturn.PossibleWaits) != 0 || len(out.LockOrder.Edges) != 0 || out.LockOrder.Kind != LockOrderGraph {
		t.Fatal(out)
	}
	if out.Instantiation.Execution[0].Target != "foreign/completion" {
		t.Fatal("rewrote foreign effect context", out)
	}
	// An ordinary recursive call is also the same context, not a second actor.
	in.Caller = "module/work"
	out = synchronousTestRun(t, in)
	if out.Context != in.Context || len(out.LockOrder.Edges) != 0 {
		t.Fatal(out)
	}
}

func TestSynchronousCallContinuationComposesIntoNextCallee(t *testing.T) {
	in := synchronousTestInput(t, []ResourceEvent{{"take-cache", AcquireSucceeded, "cache"}})
	first := synchronousTestRun(t, in)
	next := synchronousTestInput(t, []ResourceEvent{{"take-next", AcquireSucceeded, "cache"}})
	next.Caller = "module/work"
	next.Call.Site = "nested/site"
	next.Call.Bindings[1].Actual = "C"
	next.Resources = []NodeID{"B"}
	next.Entry = first.Instantiation.HeldOnReturn
	next.Call.Relations = []ResourceAlias{{"A", "C", AliasDisjoint}, {"B", "C", AliasDisjoint}}
	second := synchronousTestRun(t, next)
	if len(second.LockOrder.Edges) != 2 || second.Context != first.Context {
		t.Fatal(second)
	}
	for _, id := range []NodeID{"A", "B", "C"} {
		if resourceTestHeld(second.Instantiation.HeldOnReturn, id) != DefinitelyHeld {
			t.Fatal(second)
		}
	}
	// Consuming the returned state must not mutate the previous call result.
	second.Instantiation.HeldOnReturn.Held[0].Certainty = PossiblyHeld
	if resourceTestHeld(first.Instantiation.HeldOnReturn, "A") != DefinitelyHeld {
		t.Fatal("shared continuation")
	}
}
