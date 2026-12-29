package deadlock

import (
	"fmt"
	"reflect"
	"testing"
)

func resourceTestEvent(id string, kind ResourceEventKind, resource NodeID) ResourceEvent {
	return ResourceEvent{ID: FlowEventID(id), Kind: kind, Resource: resource}
}
func resourceTestBlock(result ResourceFlowResult, id FlowBlockID) ResourceBlockState {
	for _, block := range result.Blocks {
		if block.Block == id {
			return block
		}
	}
	panic("missing block")
}
func resourceTestHeld(state ResourceState, id NodeID) HeldCertainty {
	for _, held := range state.Held {
		if held.Resource == id {
			return held.Certainty
		}
	}
	return NotHeld
}
func resourceTestRun(t *testing.T, flow ResourceFlow) ResourceFlowResult {
	t.Helper()
	r, err := AnalyzeResourceFlow(flow)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestResourceFlowWaitSuccessFailureAndReleaseIntervals(t *testing.T) {
	flow := ResourceFlow{Scope: "canonical-snapshot", Resources: []NodeID{"A", "B", "C"}, Entry: "entry", Blocks: []ResourceBlock{{ID: "entry", Events: []ResourceEvent{
		resourceTestEvent("own-a", AcquireSucceeded, "A"),
		resourceTestEvent("wait-b", AcquireWait, "B"),
		resourceTestEvent("fail-b", AcquireFailed, "B"),
		resourceTestEvent("own-c", AcquireSucceeded, "C"),
		resourceTestEvent("end-a", HoldEnded, "A"),
		resourceTestEvent("end-c", HoldEnded, "C"),
		resourceTestEvent("own-b", AcquireSucceeded, "B"),
	}}}}
	result := resourceTestRun(t, flow)
	points := result.Blocks[0].Points
	if !reflect.DeepEqual(result.Orders, []AcquisitionOrder{{From: "A", To: "C", At: "own-c", PredecessorHeld: DefinitelyHeld}}) {
		t.Fatal(result.Orders)
	}
	if len(result.Waits) != 1 || result.Waits[0].Resource != "B" || resourceTestHeld(points[1].After, "B") != NotHeld || !reflect.DeepEqual(points[1].After.PossibleWaits, []NodeID{"B"}) {
		t.Fatal(result.Waits, points[1])
	}
	if len(points[2].After.PossibleWaits) != 0 || resourceTestHeld(points[2].After, "A") != DefinitelyHeld || resourceTestHeld(points[2].After, "B") != NotHeld {
		t.Fatal("failure granted ownership or released another hold", points[2])
	}
	if resourceTestHeld(points[4].After, "A") != NotHeld || resourceTestHeld(points[4].After, "C") != DefinitelyHeld {
		t.Fatal("release interval not localized", points[4])
	}
	if resourceTestHeld(result.Blocks[0].Exit, "B") != DefinitelyHeld {
		t.Fatal(result.Blocks[0].Exit)
	}
}

func TestResourceFlowJoinsDefinitePossibleAndUnreachable(t *testing.T) {
	for _, bothRelease := range []bool{false, true} {
		flow := ResourceFlow{Scope: "joined", Resources: []NodeID{"A", "B", "Q"}, Entry: "start", InitialHeld: []HeldResource{{"Q", DefinitelyHeld}}, Blocks: []ResourceBlock{
			{ID: "start", Events: []ResourceEvent{resourceTestEvent("own-a", AcquireSucceeded, "A")}, Successors: []FlowBlockID{"left", "right"}},
			{ID: "left", Events: []ResourceEvent{resourceTestEvent("release-left", HoldEnded, "A")}, Successors: []FlowBlockID{"join"}},
			{ID: "right", Successors: []FlowBlockID{"join"}},
			{ID: "join", Events: []ResourceEvent{resourceTestEvent("own-b", AcquireSucceeded, "B")}},
			{ID: "unreachable", Events: []ResourceEvent{resourceTestEvent("orphan-wait", AcquireWait, "B"), resourceTestEvent("orphan-own", AcquireSucceeded, "B")}, Successors: []FlowBlockID{"join"}},
		}}
		if bothRelease {
			flow.Blocks[2].Events = []ResourceEvent{resourceTestEvent("release-right", HoldEnded, "A")}
		}
		result := resourceTestRun(t, flow)
		join := resourceTestBlock(result, "join")
		expected := PossiblyHeld
		if bothRelease {
			expected = NotHeld
		}
		if resourceTestHeld(join.Entry, "A") != expected || resourceTestHeld(join.Entry, "Q") != DefinitelyHeld {
			t.Fatal(join.Entry)
		}
		found := false
		for _, order := range result.Orders {
			if order.At == "own-b" && order.From == "A" {
				found = true
				if order.PredecessorHeld != PossiblyHeld {
					t.Fatal("conditional hold became definite", order)
				}
			}
		}
		if found == bothRelease {
			t.Fatal("order does not match held interval", result.Orders)
		}
		orphan := resourceTestBlock(result, "unreachable")
		if orphan.Entry.Reachable || orphan.Exit.Reachable || len(orphan.Points[1].After.Held) != 0 || len(result.Waits) != 0 {
			t.Fatal("unreachable effects leaked", orphan, result.Waits)
		}
	}
}

func TestResourceFlowWaitEndsOnlyOnItsCanonicalResult(t *testing.T) {
	flow := ResourceFlow{Scope: "wait-results", Resources: []NodeID{"A", "B"}, Entry: "start", Blocks: []ResourceBlock{
		{ID: "start", Events: []ResourceEvent{resourceTestEvent("wait-a", AcquireWait, "A")}, Successors: []FlowBlockID{"success", "failure"}},
		{ID: "success", Events: []ResourceEvent{resourceTestEvent("own-a", AcquireSucceeded, "A")}, Successors: []FlowBlockID{"join"}},
		{ID: "failure", Events: []ResourceEvent{resourceTestEvent("fail-a", AcquireFailed, "A")}, Successors: []FlowBlockID{"join"}},
		{ID: "join", Events: []ResourceEvent{resourceTestEvent("own-b", AcquireSucceeded, "B")}},
	}}
	result := resourceTestRun(t, flow)
	join := resourceTestBlock(result, "join")
	if resourceTestHeld(join.Entry, "A") != PossiblyHeld || len(join.Entry.PossibleWaits) != 0 {
		t.Fatal(join.Entry)
	}
	if len(result.Orders) != 1 || result.Orders[0].PredecessorHeld != PossiblyHeld {
		t.Fatal(result.Orders)
	}
}

func TestResourceFlowUncertainReleaseKeepsOtherHolds(t *testing.T) {
	flow := ResourceFlow{Scope: "uncertain-release", Resources: []NodeID{"A", "B", "C", "Q"}, Entry: "start", InitialHeld: []HeldResource{{"A", DefinitelyHeld}, {"Q", DefinitelyHeld}}, Blocks: []ResourceBlock{{ID: "start", Events: []ResourceEvent{
		resourceTestEvent("maybe-a", HoldMayEnd, "A"), resourceTestEvent("maybe-absent", HoldMayEnd, "C"), resourceTestEvent("own-b", AcquireSucceeded, "B"),
	}}}}
	result := resourceTestRun(t, flow)
	before := result.Blocks[0].Points[2].Before
	if resourceTestHeld(before, "A") != PossiblyHeld || resourceTestHeld(before, "Q") != DefinitelyHeld || resourceTestHeld(before, "C") != NotHeld {
		t.Fatal(before)
	}
	expected := []AcquisitionOrder{{From: "A", To: "B", At: "own-b", PredecessorHeld: PossiblyHeld}, {From: "Q", To: "B", At: "own-b", PredecessorHeld: DefinitelyHeld}}
	if !reflect.DeepEqual(result.Orders, expected) {
		t.Fatal(result.Orders)
	}
}

func TestResourceFlowFixedPointPublishesNoProvisionalMustHolds(t *testing.T) {
	flow := ResourceFlow{Scope: "loop", Resources: []NodeID{"A", "B"}, Entry: "header", InitialHeld: []HeldResource{{"A", DefinitelyHeld}}, Blocks: []ResourceBlock{
		{ID: "header", Events: []ResourceEvent{resourceTestEvent("acquire-b", AcquireSucceeded, "B")}, Successors: []FlowBlockID{"release", "exit"}},
		{ID: "release", Events: []ResourceEvent{resourceTestEvent("release-a", HoldEnded, "A"), resourceTestEvent("release-b", HoldEnded, "B")}, Successors: []FlowBlockID{"header"}},
		{ID: "exit"},
	}}
	result := resourceTestRun(t, flow)
	header := resourceTestBlock(result, "header")
	if resourceTestHeld(header.Entry, "A") != PossiblyHeld {
		t.Fatal(header.Entry)
	}
	for _, order := range result.Orders {
		if order.From == "A" && order.At == "acquire-b" && order.PredecessorHeld != PossiblyHeld {
			t.Fatal("provisional first iteration escaped", order)
		}
	}
	if len(result.Orders) != 1 {
		t.Fatal(result.Orders)
	}
}

func TestResourceFlowDeterministicDetachedAndDeep(t *testing.T) {
	flow := ResourceFlow{Scope: "stable", Resources: []NodeID{"A", "B"}, Entry: "z", InitialHeld: []HeldResource{{"A", DefinitelyHeld}}, Blocks: []ResourceBlock{{ID: "z", Successors: []FlowBlockID{"b", "a"}}, {ID: "b", Events: []ResourceEvent{resourceTestEvent("own-b", AcquireSucceeded, "B")}}, {ID: "a", Events: []ResourceEvent{resourceTestEvent("wait", AcquireWait, "B")}}}}
	expected := resourceTestRun(t, flow)
	flow.Resources[0], flow.Resources[1] = flow.Resources[1], flow.Resources[0]
	flow.Blocks[0].Successors[0], flow.Blocks[0].Successors[1] = flow.Blocks[0].Successors[1], flow.Blocks[0].Successors[0]
	flow.Blocks[0], flow.Blocks[2] = flow.Blocks[2], flow.Blocks[0]
	if actual := resourceTestRun(t, flow); !reflect.DeepEqual(expected, actual) {
		t.Fatal("input ordering changed canonical facts")
	}
	changed := resourceTestRun(t, flow)
	changed.Blocks[0].Entry.Held[0].Resource = "mutated"
	changed.Waits[0].HeldBefore[0].Resource = "changed"
	changed.Orders[0].From = "changed"
	if !reflect.DeepEqual(expected, resourceTestRun(t, flow)) {
		t.Fatal("result aliasing")
	}
	// Lexically reverse block order forces worklist propagation rather than a
	// coincidentally topologically ordered input or recursive traversal.
	const size = 5000
	chain := ResourceFlow{Scope: "deep", Entry: FlowBlockID(fmt.Sprintf("%06d", size))}
	for i := size; i > 0; i-- {
		b := ResourceBlock{ID: FlowBlockID(fmt.Sprintf("%06d", i))}
		if i > 1 {
			b.Successors = []FlowBlockID{FlowBlockID(fmt.Sprintf("%06d", i-1))}
		}
		chain.Blocks = append(chain.Blocks, b)
	}
	result := resourceTestRun(t, chain)
	if len(result.Blocks) != size || !result.Blocks[0].Entry.Reachable || len(result.Orders) != 0 {
		t.Fatal("deep reachability failed")
	}
}
