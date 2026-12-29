package deadlock

import (
	"math/rand"
	"reflect"
	"sync"
	"testing"
)

func projectionFixture() LockOrderInput {
	flow := ResourceFlow{Scope: "projection-snapshot", Resources: []NodeID{"isolated", "A", "B", "C"}, Entry: "start", Blocks: []ResourceBlock{
		{ID: "start", Events: []ResourceEvent{resourceTestEvent("a", AcquireSucceeded, "A")}, Successors: []FlowBlockID{"left", "right"}},
		{ID: "left", Events: []ResourceEvent{resourceTestEvent("release-a", HoldEnded, "A")}, Successors: []FlowBlockID{"join"}},
		{ID: "right", Successors: []FlowBlockID{"join"}},
		{ID: "join", Events: []ResourceEvent{
			resourceTestEvent("ab", AcquireSucceeded, "B"),
			resourceTestEvent("release-joined-a", HoldEnded, "A"),
			resourceTestEvent("wait-c", AcquireWait, "C"),
			resourceTestEvent("fail-c", AcquireFailed, "C"),
			resourceTestEvent("ba", AcquireSucceeded, "A"),
		}},
		{ID: "unreachable", Events: []ResourceEvent{resourceTestEvent("orphan-c", AcquireSucceeded, "C")}},
	}}
	evidence := map[FlowEventID]EdgeEvidence{}
	for _, id := range []FlowEventID{"ab", "ba"} {
		evidence[id] = EdgeEvidence{Strength: ProvenPossible, PreciseIdentity: true,
			File: "source.sec", Line: 12, Column: 4, Context: "canonical-execution",
			Cause: "inner", Path: &PathConditionSummary{Terms: []PathTerm{{Predicate: "predicate-q"}, {Predicate: "predicate-p", Negated: true}}}}
	}
	return LockOrderInput{Flow: flow, Evidence: evidence, Causes: []CauseFrame{
		{ID: "inner", Parent: "outer", CallSite: "call-two", Caller: "middle", Callee: "body", Execution: "synchronous"},
		{ID: "outer", CallSite: "call-one", Caller: "root", Callee: "middle", Execution: "synchronous"},
	}}
}

func projectionRun(t *testing.T, input LockOrderInput) Graph {
	t.Helper()
	graph, err := ProjectLockOrder(input)
	if err != nil {
		t.Fatal(err)
	}
	return graph
}

// The flow-to-graph-to-cycle chain preserves weaker held state and complete
// provenance. A candidate cycle is still not a simultaneous-wait proof.
// Rules: rules/analysis/deadlock_analysis.md §§6–8,12–20,49–51,61,82.
func TestLockOrderProjectionFlowToCycle(t *testing.T) {
	graph := projectionRun(t, projectionFixture())
	if graph.Kind != LockOrderGraph || graph.Scope != "projection-snapshot" || len(graph.Nodes) != 4 || len(graph.Edges) != 2 {
		t.Fatal(graph)
	}
	for _, edge := range graph.Edges {
		fact := graph.Evidence[edge.ID]
		want := ProvenPossible
		if edge.From == "A" && edge.To == "B" {
			want = ConservativePossible
			if !reflect.DeepEqual(fact.Uncertainty, []string{"predecessor resource is only possibly held"}) {
				t.Fatal("lost conditional hold", fact)
			}
		} else if edge.From != "B" || edge.To != "A" {
			t.Fatal("wait/failure/orphan acquired a resource", edge)
		}
		if fact.Strength != want || fact.Origin == "" || fact.Context != "canonical-execution" || fact.Cause != "inner" || fact.Path == nil || fact.Path.Terms[0].Predicate != "predicate-p" {
			t.Fatal("lost or strengthened evidence", fact)
		}
	}
	result, err := Analyze(graph)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, graph, result)
	if len(result.Components[0].Cycle) != 2 || quality(result.Components[0].Cycle, result.Evidence).proof != 1 {
		t.Fatal(result)
	}
	details, err := result.CycleDetails(0)
	if err != nil || len(details) != 2 {
		t.Fatal(details, err)
	}
	for _, detail := range details {
		if !detail.CauseAvailable || len(detail.Calls) != 2 || detail.Calls[0].ID != "outer" || detail.Calls[1].ID != "inner" || detail.Evidence.Context != "canonical-execution" || detail.Evidence.Path == nil {
			t.Fatal("cycle explanation lost provenance", detail)
		}
	}
	assessment, err := ProveNoCycle(graph, NoCycleScope{GraphScope: graph.Scope, ResourceSet: "resources", ContextRelation: "contexts", Origin: "test"})
	if err != nil || assessment.Proof.Valid() || assessment.Unavailable != NoCycleCoverageUnproven {
		t.Fatal("projection fabricated coverage", assessment, err)
	}
}

func TestLockOrderProjectionNeverUpgradesProducerEvidence(t *testing.T) {
	for _, held := range []HeldCertainty{DefinitelyHeld, PossiblyHeld} {
		for _, strength := range []ProofStrength{Unknown, ConservativePossible, ProvenPossible} {
			for _, widened := range []bool{false, true} {
				input := LockOrderInput{Flow: ResourceFlow{Scope: "caps", Resources: []NodeID{"A", "B"}, Entry: "entry",
					InitialHeld: []HeldResource{{"A", held}}, Blocks: []ResourceBlock{{ID: "entry", Events: []ResourceEvent{resourceTestEvent("b", AcquireSucceeded, "B")}}}},
					Evidence: map[FlowEventID]EdgeEvidence{"b": {Strength: strength, Path: &PathConditionSummary{Widened: widened}}}}
				graph := projectionRun(t, input)
				got := graph.Evidence[graph.Edges[0].ID]
				want := strength
				if want == ProvenPossible && (held == PossiblyHeld || widened) {
					want = ConservativePossible
				}
				if got.Strength != want {
					t.Fatalf("held=%v producer=%q widened=%v: got %q want %q", held, strength, widened, got.Strength, want)
				}
			}
		}
	}
	input := projectionFixture()
	input.Evidence = nil
	for _, fact := range projectionRun(t, input).Evidence {
		if fact.Strength != Unknown || fact.Context != "" || fact.Path != nil {
			t.Fatal("missing metadata manufactured proof", fact)
		}
	}
}

func TestLockOrderProjectionDeterministicDetachedAndConcurrent(t *testing.T) {
	input := projectionFixture()
	baseline := projectionRun(t, input)
	rng := rand.New(rand.NewSource(4929))
	for i := 0; i < 40; i++ {
		rng.Shuffle(len(input.Flow.Resources), func(i, j int) {
			input.Flow.Resources[i], input.Flow.Resources[j] = input.Flow.Resources[j], input.Flow.Resources[i]
		})
		rng.Shuffle(len(input.Flow.Blocks), func(i, j int) {
			input.Flow.Blocks[i], input.Flow.Blocks[j] = input.Flow.Blocks[j], input.Flow.Blocks[i]
		})
		rng.Shuffle(len(input.Causes), func(i, j int) { input.Causes[i], input.Causes[j] = input.Causes[j], input.Causes[i] })
		for _, fact := range input.Evidence {
			rng.Shuffle(len(fact.Path.Terms), func(i, j int) { fact.Path.Terms[i], fact.Path.Terms[j] = fact.Path.Terms[j], fact.Path.Terms[i] })
		}
		if got := projectionRun(t, input); !reflect.DeepEqual(got, baseline) {
			t.Fatal("registration order changed graph", got)
		}
	}
	var workers sync.WaitGroup
	for i := 0; i < 6; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			got, err := ProjectLockOrder(input)
			if err != nil || !reflect.DeepEqual(got, baseline) {
				t.Error("concurrent projection changed graph", err)
			}
		}()
	}
	workers.Wait()
	graph := projectionRun(t, input)
	result, err := Analyze(graph)
	if err != nil {
		t.Fatal(err)
	}
	details, err := result.CycleDetails(0)
	if err != nil {
		t.Fatal(err)
	}
	details[0].Evidence.Path.Terms[0].Predicate = "detail mutation"
	details[0].Evidence.Uncertainty = append(details[0].Evidence.Uncertainty, "detail mutation")
	details[0].Calls[0].Caller = "detail mutation"
	for _, fact := range graph.Evidence {
		fact.Path.Terms[0].Predicate = "graph mutation"
	}
	again, _ := result.CycleDetails(0)
	if again[0].Evidence.Path.Terms[0].Predicate != "predicate-p" || again[0].Calls[0].Caller != "root" {
		t.Fatal("explanation aliases graph or previous details", again)
	}
	for _, fact := range input.Evidence {
		fact.Path.Terms[0].Predicate = "input mutation"
	}
	if baseline.Evidence[baseline.Edges[0].ID].Path.Terms[0].Predicate != "predicate-p" || result.Evidence[result.Edges[0].ID].Path.Terms[0].Predicate != "predicate-p" {
		t.Fatal("published graph/evidence aliases input")
	}
}

func TestLockOrderProjectionReleasedPredecessorAndOpaqueIDs(t *testing.T) {
	input := LockOrderInput{Flow: ResourceFlow{Scope: "opaque", Resources: []NodeID{"ä:1", "1:ä", "unused"}, Entry: "entry",
		InitialHeld: []HeldResource{{"ä:1", DefinitelyHeld}}, Blocks: []ResourceBlock{{ID: "entry", Events: []ResourceEvent{
			resourceTestEvent("self:1", AcquireSucceeded, "ä:1"),
			resourceTestEvent("end:1", HoldEnded, "ä:1"),
			resourceTestEvent("new:1", AcquireSucceeded, "1:ä"),
			resourceTestEvent("to:ä", AcquireSucceeded, "ä:1"),
			resourceTestEvent("to:1", AcquireSucceeded, "1:ä"),
		}}}}}
	graph := projectionRun(t, input)
	seen := map[EdgeID]bool{}
	for _, edge := range graph.Edges {
		if seen[edge.ID] || graph.Evidence[edge.ID].Origin == "new:1" {
			t.Fatal("identity collision or released predecessor retained", edge)
		}
		seen[edge.ID] = true
	}
	if len(seen) != 4 {
		t.Fatal("self/parallel relationships erased", graph)
	}
	result, err := Analyze(graph)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, graph, result)
}
