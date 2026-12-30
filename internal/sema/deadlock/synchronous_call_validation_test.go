package deadlock

import (
	"reflect"
	"sync"
	"testing"
)

func TestSynchronousCallChecksEntryRequirementsRatherThanInventingHolds(t *testing.T) {
	in := synchronousTestInput(t, []ResourceEvent{{"take", AcquireSucceeded, "cache"}})
	raw, _ := in.Summary.Details()
	raw.Input.Flow.InitialHeld = []HeldResource{{"external", DefinitelyHeld}}
	in.Summary = summaryTestBuild(t, raw.Input)
	for _, held := range []HeldCertainty{NotHeld, PossiblyHeld, DefinitelyHeld} {
		in.Entry.Held = nil
		if held != NotHeld {
			in.Entry.Held = []HeldResource{{"A", held}}
		}
		out, err := AnalyzeSynchronousCall(in)
		if held == DefinitelyHeld {
			if err != nil || len(out.LockOrder.Edges) != 1 {
				t.Fatal(out, err)
			}
		} else if err == nil || out.Context != "" {
			t.Fatal("invented required ownership", out, err)
		}
	}
	raw.Input.Flow.InitialHeld = []HeldResource{{"external", PossiblyHeld}}
	in.Summary = summaryTestBuild(t, raw.Input)
	in.Entry.Held = []HeldResource{{"A", PossiblyHeld}}
	out := synchronousTestRun(t, in)
	if out.Instantiation.Analysis.Orders[0].PredecessorHeld != PossiblyHeld {
		t.Fatal(out)
	}
	// Possible pending waits must also be carried by the actual caller.
	raw.Input.Flow.InitialHeld = nil
	raw.Input.Flow.InitialWaits = []NodeID{"external"}
	in.Summary = summaryTestBuild(t, raw.Input)
	if _, err := AnalyzeSynchronousCall(in); err == nil {
		t.Fatal("invented required entry wait")
	}
	in.Entry.PossibleWaits = []NodeID{"A"}
	synchronousTestRun(t, in)
}

func TestSynchronousCallRejectsInvalidCallerAndResources(t *testing.T) {
	tests := []struct {
		name string
		edit func(*SynchronousCallInput)
	}{
		{"missing caller", func(in *SynchronousCallInput) { in.Caller = "" }},
		{"missing context", func(in *SynchronousCallInput) { in.Context = "" }},
		{"duplicate resources", func(in *SynchronousCallInput) { in.Resources = []NodeID{"A", "A"} }},
		{"empty resource", func(in *SynchronousCallInput) { in.Resources = []NodeID{""} }},
		{"dangling hold", func(in *SynchronousCallInput) { in.Entry.Held = []HeldResource{{"absent", DefinitelyHeld}} }},
		{"duplicate hold", func(in *SynchronousCallInput) { in.Entry.Held = append(in.Entry.Held, in.Entry.Held[0]) }},
		{"invalid hold certainty", func(in *SynchronousCallInput) { in.Entry.Held[0].Certainty = NotHeld }},
		{"dangling wait", func(in *SynchronousCallInput) { in.Entry.PossibleWaits = []NodeID{"absent"} }},
		{"duplicate wait", func(in *SynchronousCallInput) { in.Entry.PossibleWaits = []NodeID{"A", "A"} }},
		{"stale unreachable hold", func(in *SynchronousCallInput) { in.Entry.Reachable = false }},
		{"stale unreachable wait", func(in *SynchronousCallInput) { in.Entry = ResourceState{PossibleWaits: []NodeID{"A"}} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := synchronousTestInput(t, nil)
			tt.edit(&in)
			out, err := AnalyzeSynchronousCall(in)
			if err == nil || out.Context != "" {
				t.Fatal("invalid caller state published", out, err)
			}
		})
	}
}

func TestSynchronousCallUnreachableAndNonReturningPaths(t *testing.T) {
	in := synchronousTestInput(t, []ResourceEvent{{"wait", AcquireWait, "cache"}, {"take", AcquireSucceeded, "cache"}})
	in.Entry = ResourceState{}
	out := synchronousTestRun(t, in)
	if out.Instantiation.HeldOnReturn.Reachable || len(out.LockOrder.Edges) != 0 || len(out.Instantiation.Analysis.Waits) != 0 || len(out.Instantiation.SelfAliases) != 0 {
		t.Fatal(out)
	}
	for _, block := range out.Instantiation.Analysis.Blocks {
		if block.Entry.Reachable || block.Exit.Reachable {
			t.Fatal(block)
		}
	}
	// A reachable callee with no normal return cannot manufacture a continuation.
	in = synchronousTestInput(t, []ResourceEvent{{"take", AcquireSucceeded, "cache"}})
	raw, _ := in.Summary.Details()
	raw.Input.ReturnBlocks = nil
	in.Summary = summaryTestBuild(t, raw.Input)
	out = synchronousTestRun(t, in)
	if out.Instantiation.HeldOnReturn.Reachable || len(out.LockOrder.Edges) != 1 {
		t.Fatal(out)
	}
	// An unreachable entry in a source summary remains unreachable after binding.
	raw.Input.Flow.EntryUnreachable = true
	raw.Input.ReturnBlocks = []FlowBlockID{"body"}
	in.Summary = summaryTestBuild(t, raw.Input)
	out = synchronousTestRun(t, in)
	if out.Instantiation.HeldOnReturn.Reachable || len(out.LockOrder.Edges) != 0 {
		t.Fatal(out)
	}
}

func TestSynchronousCallDetachedConcurrentAndOrderIndependent(t *testing.T) {
	in := synchronousTestInput(t, []ResourceEvent{{"wait", AcquireWait, "cache"}, {"take", AcquireSucceeded, "cache"}})
	in.Resources = []NodeID{"unrelated", "A"}
	in.Entry.PossibleWaits = []NodeID{"unrelated"}
	baseline := synchronousTestRun(t, in)
	permuted := in
	permuted.Resources = []NodeID{"A", "unrelated"}
	permuted.Call = in.Call
	permuted.Call.Bindings = []CallResourceBinding{in.Call.Bindings[1], in.Call.Bindings[0]}
	if got := synchronousTestRun(t, permuted); !reflect.DeepEqual(baseline, got) {
		t.Fatal("registration order affected result")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 20; n++ {
				out, err := AnalyzeSynchronousCall(in)
				if err != nil {
					t.Error(err)
					return
				}
				out.Instantiation.Flow.InitialWaits[0] = "reader mutation"
				out.Instantiation.Analysis.Blocks[0].Entry.Held[0].Certainty = PossiblyHeld
				out.LockOrder.Causes[0].Execution = "changed"
			}
		}()
	}
	wg.Wait()
	if got := synchronousTestRun(t, in); !reflect.DeepEqual(baseline, got) || in.Entry.PossibleWaits[0] != "unrelated" || in.Entry.Held[0].Certainty != DefinitelyHeld {
		t.Fatal("mutated input or another snapshot")
	}
}

func TestResourceFlowEntryWaitsAreCanonicalAndDetached(t *testing.T) {
	flow := ResourceFlow{Scope: "plan/snapshot", Entry: "body", Resources: []NodeID{"A", "B"}, InitialWaits: []NodeID{"B", "A"}, Blocks: []ResourceBlock{{ID: "body", Events: []ResourceEvent{{"failed", AcquireFailed, "A"}}}}}
	out := resourceTestRun(t, flow)
	if !reflect.DeepEqual(out.Blocks[0].Entry.PossibleWaits, []NodeID{"A", "B"}) || !reflect.DeepEqual(out.Blocks[0].Exit.PossibleWaits, []NodeID{"B"}) {
		t.Fatal(out)
	}
	out.Blocks[0].Entry.PossibleWaits[0] = "mutated"
	if flow.InitialWaits[0] != "B" || out.Blocks[0].Points[0].Before.PossibleWaits[0] != "A" {
		t.Fatal("shared entry wait storage")
	}
	flow.InitialWaits = []NodeID{"missing"}
	if _, err := AnalyzeResourceFlow(flow); err == nil {
		t.Fatal("dangling wait accepted")
	}
	flow.InitialWaits = []NodeID{"A", "A"}
	if _, err := AnalyzeResourceFlow(flow); err == nil {
		t.Fatal("duplicate wait accepted")
	}
}
