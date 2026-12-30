package deadlock

import (
	"fmt"
	"reflect"
	"testing"
)

func waitForTestInput() WaitForInput {
	return WaitForInput{Scope: "plan/snapshot", Nodes: []WaitNode{{WaitExecution, "main"}, {WaitExecution, "worker"}, {WaitResource, "lock"}, {WaitThreadCompletion, "joined"}}, Dependencies: []WaitDependency{
		{ID: "main-join", Kind: ExecutionWaitsFor, From: WaitNode{WaitExecution, "main"}, To: WaitNode{WaitThreadCompletion, "joined"}},
		{ID: "join-provider", Kind: ProgressProvidedBy, From: WaitNode{WaitThreadCompletion, "joined"}, To: WaitNode{WaitExecution, "worker"}},
		{ID: "worker-lock", Kind: ExecutionWaitsFor, From: WaitNode{WaitExecution, "worker"}, To: WaitNode{WaitResource, "lock"}},
		{ID: "lock-owner", Kind: ResourceOwnedBy, From: WaitNode{WaitResource, "lock"}, To: WaitNode{WaitExecution, "main"}},
	}}
}

func waitForTestRun(t *testing.T, input WaitForInput) WaitForProjection {
	t.Helper()
	out, err := ProjectWaitFor(input)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func waitForTestCycles(t *testing.T, graph Graph) []Component {
	t.Helper()
	result, err := Analyze(graph)
	if err != nil {
		t.Fatal(err)
	}
	var cycles []Component
	for _, c := range result.Components {
		if len(c.Cycle) > 0 {
			cycles = append(cycles, c)
		}
	}
	return cycles
}

func TestWaitForMixedCompletionResourceCycleUsesExistingWitnessGate(t *testing.T) {
	in := waitForTestInput()
	for i := range in.Dependencies {
		in.Dependencies[i].Evidence = EdgeEvidence{Strength: ProvenPossible, PreciseIdentity: true, Context: "producer/context", File: "testdata/deadlock.sec", Line: i + 1, Column: 2, Path: &PathConditionSummary{}}
	}
	projection := waitForTestRun(t, in)
	d := projection.Details()
	cycles := waitForTestCycles(t, d.Graph)
	if d.Graph.Kind != WaitForGraph || len(cycles) != 1 || len(cycles[0].Members) != 4 || len(cycles[0].Cycle) != 4 {
		t.Fatal(d, cycles)
	}
	if len(d.Kinds) != 4 || d.Kinds["main-join"] != ExecutionWaitsFor || d.Kinds["join-provider"] != ProgressProvidedBy || d.Kinds["lock-owner"] != ResourceOwnedBy {
		t.Fatal(d.Kinds)
	}
	candidate := classificationCandidate(t, d.Graph, cycles[0].Cycle)
	if got := classificationAssess(t, candidate, CycleWitness{}); got.Class != DeadlockUnknown {
		t.Fatal("graph cyclicity manufactured proof", got)
	}
	if got := classificationAssess(t, candidate, classificationWitness(candidate)); got.Class != ProvenDeadlock {
		t.Fatal(got)
	}
	// This is a synthetic verified witness consumer test, not a source/runtime
	// join producer. Removing a dependency must remove this structural cycle.
	in.Dependencies = in.Dependencies[:3]
	if cycles := waitForTestCycles(t, waitForTestRun(t, in).Details().Graph); len(cycles) != 0 {
		t.Fatal(cycles)
	}
}

func TestWaitForAllCanonicalProgressCategories(t *testing.T) {
	for _, kind := range []WaitNodeKind{WaitTaskCompletion, WaitThreadCompletion, WaitForeignCompletion, WaitEventProgress, WaitPlatformProgress, WaitAvailability, WaitResource, WaitUnknownProgress} {
		t.Run(string(kind), func(t *testing.T) {
			ctx := WaitNode{WaitExecution, "execution"}
			progress := WaitNode{kind, "progress"}
			in := WaitForInput{Scope: "snapshot", Nodes: []WaitNode{ctx, progress}, Dependencies: []WaitDependency{{ID: "wait", Kind: ExecutionWaitsFor, From: ctx, To: progress}, {ID: "provider", Kind: ProgressProvidedBy, From: progress, To: ctx}}}
			d := waitForTestRun(t, in).Details()
			cycles := waitForTestCycles(t, d.Graph)
			if len(cycles) != 1 || len(cycles[0].Cycle) != 2 {
				t.Fatal(d, cycles)
			}
			for _, e := range d.Graph.Evidence {
				if e.Strength != Unknown {
					t.Fatal("node kind manufactured dependency proof", e)
				}
			}
		})
	}
	// Foreign completion may depend on callback/event progress, not just a
	// directly named owner. Keep this explicit canonical relationship intact.
	in := WaitForInput{Scope: "foreign/snapshot", Nodes: []WaitNode{{WaitForeignCompletion, "ffi"}, {WaitEventProgress, "callback"}}, Dependencies: []WaitDependency{{ID: "progress-chain", Kind: ProgressProvidedBy, From: WaitNode{WaitForeignCompletion, "ffi"}, To: WaitNode{WaitEventProgress, "callback"}}}}
	if d := waitForTestRun(t, in).Details(); len(d.Graph.Edges) != 1 {
		t.Fatal(d)
	}
}

func TestWaitForTypedOpaqueIdentitiesAndParallelCauses(t *testing.T) {
	in := WaitForInput{Scope: "snapshot"}
	for _, kind := range []WaitNodeKind{WaitExecution, WaitResource, WaitTaskCompletion, WaitForeignCompletion} {
		in.Nodes = append(in.Nodes, WaitNode{kind, "same:🙂/identity"})
	}
	in.Dependencies = []WaitDependency{{ID: "first", Kind: ExecutionWaitsFor, From: in.Nodes[0], To: in.Nodes[1]}, {ID: "second", Kind: ExecutionWaitsFor, From: in.Nodes[0], To: in.Nodes[1]}}
	d := waitForTestRun(t, in).Details()
	if len(d.Graph.Nodes) != 4 || len(d.Nodes) != 4 || len(d.Graph.Edges) != 2 {
		t.Fatal("typed identities or causes collapsed", d)
	}
	if d.Graph.Edges[0].From != d.Graph.Edges[1].From || d.Graph.Edges[0].To != d.Graph.Edges[1].To {
		t.Fatal(d.Graph.Edges)
	}
	for id, node := range d.Nodes {
		got, err := canonicalWaitNode(node)
		if err != nil || got != id {
			t.Fatal(node, got, err)
		}
	}
}

func TestWaitForDeterministicOrderAndSourceContextPathProvenance(t *testing.T) {
	in := waitForTestInput()
	in.Causes = []CauseFrame{{ID: "call", CallSite: "canonical/site", Caller: "caller", Callee: "callee", Execution: "canonical-execution"}}
	in.Dependencies[0].Evidence = EdgeEvidence{Cause: "call", Context: "main", Origin: "source-event", File: "testdata/deadlock.sec", Line: 8, Column: 3, Uncertainty: []string{"capacity unproven"}, Path: &PathConditionSummary{Terms: []PathTerm{{Predicate: "condition"}}, Widened: true}, Strength: ConservativePossible}
	p := waitForTestRun(t, in)
	baseline := p.Details()
	for l, h := 0, len(in.Nodes)-1; l < h; l, h = l+1, h-1 {
		in.Nodes[l], in.Nodes[h] = in.Nodes[h], in.Nodes[l]
	}
	for l, h := 0, len(in.Dependencies)-1; l < h; l, h = l+1, h-1 {
		in.Dependencies[l], in.Dependencies[h] = in.Dependencies[h], in.Dependencies[l]
	}
	if got := waitForTestRun(t, in).Details(); !reflect.DeepEqual(baseline, got) {
		t.Fatal("registration order changed output")
	}
	result, err := Analyze(baseline.Graph)
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range result.Components {
		if len(c.Cycle) > 0 {
			details, err := result.CycleDetails(n)
			if err != nil {
				t.Fatal(err)
			}
			for _, edge := range details {
				if edge.Edge == "main-join" && (edge.Evidence.Context != "main" || edge.Evidence.Path == nil || !edge.Evidence.Path.Widened || len(edge.Calls) != 1 || edge.Evidence.Origin != "source-event") {
					t.Fatal(edge)
				}
			}
		}
	}
	// Mutating either the caller's original data or a returned view cannot
	// mutate the published immutable dependency/provenance snapshot.
	in.Dependencies[3].Evidence.Path.Terms[0].Predicate = "caller mutation"
	baseline.Graph.Evidence["main-join"].Uncertainty[0] = "reader mutation"
	baseline.Graph.Evidence["main-join"].Path.Terms[0].Predicate = "reader mutation"
	again := p.Details()
	if again.Graph.Evidence["main-join"].Path.Terms[0].Predicate != "condition" || again.Graph.Evidence["main-join"].Uncertainty[0] != "capacity unproven" {
		t.Fatal(again)
	}
}

func TestWaitForFiniteLargeProgressChain(t *testing.T) {
	in := WaitForInput{Scope: "snapshot"}
	for i := 0; i < 3000; i++ {
		in.Nodes = append(in.Nodes, WaitNode{WaitAvailability, fmt.Sprint(i)})
		if i > 0 {
			in.Dependencies = append(in.Dependencies, WaitDependency{ID: EdgeID(fmt.Sprint(i)), Kind: ProgressProvidedBy, From: in.Nodes[i-1], To: in.Nodes[i]})
		}
	}
	d := waitForTestRun(t, in).Details()
	if len(d.Graph.Nodes) != 3000 || len(d.Graph.Edges) != 2999 || len(waitForTestCycles(t, d.Graph)) != 0 {
		t.Fatal("finite canonical chain corrupted")
	}
}
