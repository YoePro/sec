package deadlock

import (
	"fmt"
	"math/rand"
	"testing"
)

// Compare the entire projected graph with concrete held-set enumeration, not
// just the abstract flow outputs used by the projection. Every missing/extra
// relationship and every incorrectly strengthened edge fails this oracle.
// Rules: rules/analysis/deadlock_analysis.md §§6,12–20,49–51,82.
func TestLockOrderProjectionConcreteOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(192950))
	for iteration := 0; iteration < 160; iteration++ {
		input := LockOrderInput{Flow: ResourceFlow{Scope: fmt.Sprintf("projection-oracle-%d", iteration), Resources: []NodeID{"A", "B", "C"}, Entry: "b0"}, Evidence: map[FlowEventID]EdgeEvidence{}}
		for _, resource := range input.Flow.Resources {
			if certainty := rng.Intn(3); certainty != 0 {
				input.Flow.InitialHeld = append(input.Flow.InitialHeld, HeldResource{resource, HeldCertainty(certainty)})
			}
		}
		for i := 0; i < 6; i++ {
			block := ResourceBlock{ID: FlowBlockID(fmt.Sprintf("b%d", i))}
			for j, count := 0, rng.Intn(5); j < count; j++ {
				event := ResourceEvent{ID: FlowEventID(fmt.Sprintf("event%d-%d", i, j)), Kind: ResourceEventKind(1 + rng.Intn(5)), Resource: input.Flow.Resources[rng.Intn(3)]}
				block.Events = append(block.Events, event)
				if event.Kind == AcquireSucceeded && rng.Intn(4) != 0 {
					strength := []ProofStrength{Unknown, ConservativePossible, ProvenPossible}[rng.Intn(3)]
					input.Evidence[event.ID] = EdgeEvidence{Strength: strength}
				}
			}
			for j := 0; j < 6; j++ {
				if rng.Intn(4) == 0 {
					block.Successors = append(block.Successors, FlowBlockID(fmt.Sprintf("b%d", j)))
				}
			}
			input.Flow.Blocks = append(input.Flow.Blocks, block)
		}
		states := concreteResourceOracle(input.Flow)
		type key struct{ event, from, to string }
		expected := map[key]ProofStrength{}
		for _, block := range input.Flow.Blocks {
			for _, event := range block.Events {
				if event.Kind != AcquireSucceeded {
					continue
				}
				before := states[event.ID]
				for i, resource := range input.Flow.Resources {
					count := 0
					for _, state := range before {
						if state.held&(1<<i) != 0 {
							count++
						}
					}
					if count == 0 {
						continue
					}
					strength := input.Evidence[event.ID].Strength
					if count < len(before) && strength == ProvenPossible {
						strength = ConservativePossible
					}
					expected[key{string(event.ID), string(resource), string(event.Resource)}] = strength
				}
			}
		}
		graph := projectionRun(t, input)
		if len(graph.Edges) != len(expected) {
			t.Fatalf("case %d: graph has %d edges, concrete oracle wants %d", iteration, len(graph.Edges), len(expected))
		}
		for _, edge := range graph.Edges {
			fact := graph.Evidence[edge.ID]
			k := key{fact.Origin, string(edge.From), string(edge.To)}
			want, ok := expected[k]
			if !ok || fact.Strength != want {
				t.Fatalf("case %d: unexpected edge/evidence %+v %+v, want %q (exists=%v)", iteration, edge, fact, want, ok)
			}
			delete(expected, k)
		}
		if len(expected) != 0 {
			t.Fatal("missing concrete acquisition relationships", iteration, expected)
		}
		analysis, err := Analyze(graph)
		if err != nil {
			t.Fatal(err)
		}
		checkResult(t, graph, analysis)
	}
}

func TestLockOrderProjectionFiniteLoopCauses(t *testing.T) {
	input := LockOrderInput{Flow: ResourceFlow{Scope: "finite-loop", Resources: []NodeID{"A", "B", "isolated"}, Entry: "loop",
		InitialHeld: []HeldResource{{"A", DefinitelyHeld}}, Blocks: []ResourceBlock{{ID: "loop", Successors: []FlowBlockID{"loop"}}}}}
	const sites = 4000
	for i := 0; i < sites; i++ {
		input.Flow.Blocks[0].Events = append(input.Flow.Blocks[0].Events,
			resourceTestEvent(fmt.Sprintf("acquire-%05d", i), AcquireSucceeded, "B"),
			resourceTestEvent(fmt.Sprintf("release-%05d", i), HoldEnded, "B"))
	}
	graph := projectionRun(t, input)
	if len(graph.Edges) != sites || len(graph.Nodes) != 3 {
		t.Fatal("loop caused unbounded expansion or erased distinct causes", len(graph.Edges), len(graph.Nodes))
	}
	result, err := Analyze(graph)
	if err != nil || len(result.Components) != 3 || len(result.Condensation) != 1 || len(result.Condensation[0].Edges) != sites {
		t.Fatal("parallel causes lost in compact graph", err)
	}
}

func TestLockOrderProjectionPreservesParallelProofs(t *testing.T) {
	input := LockOrderInput{Flow: ResourceFlow{Scope: "parallel-proof", Resources: []NodeID{"A", "B"}, Entry: "entry",
		InitialHeld: []HeldResource{{"A", DefinitelyHeld}}, Blocks: []ResourceBlock{{ID: "entry", Events: []ResourceEvent{
			resourceTestEvent("weak", AcquireSucceeded, "B"),
			resourceTestEvent("release-b", HoldEnded, "B"),
			resourceTestEvent("strong", AcquireSucceeded, "B"),
			resourceTestEvent("release-a", HoldEnded, "A"),
			resourceTestEvent("back", AcquireSucceeded, "A"),
		}}}}, Evidence: map[FlowEventID]EdgeEvidence{
		"weak":   {Strength: Unknown, Context: "unknown-context"},
		"strong": {Strength: ProvenPossible, Context: "strong-context", Path: &PathConditionSummary{}},
		"back":   {Strength: ProvenPossible, Context: "strong-context", Path: &PathConditionSummary{}},
	}}
	graph := projectionRun(t, input)
	if len(graph.Edges) != 3 {
		t.Fatal("distinct causes were merged", graph)
	}
	result, err := Analyze(graph)
	if err != nil {
		t.Fatal(err)
	}
	details, err := result.CycleDetails(0)
	if err != nil || len(details) != 2 {
		t.Fatal(details, err)
	}
	for _, detail := range details {
		if detail.Evidence.Origin == "weak" || detail.Evidence.Strength != ProvenPossible || detail.Evidence.Context != "strong-context" {
			t.Fatal("representative combined incompatible cause metadata", detail)
		}
	}
}
