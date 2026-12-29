package deadlock

import (
	"fmt"
	"math/rand"
	"reflect"
	"sync"
	"testing"
)

func classificationCauses(graph *Graph) {
	graph.Causes = []CauseFrame{
		{ID: "inner", Parent: "outer", CallSite: "call2", Caller: "middle", Callee: "body", Execution: "synchronous"},
		{ID: "outer", CallSite: "call1", Caller: "root", Callee: "middle", Execution: "synchronous"},
		{ID: "unused", CallSite: "other-call", Caller: "unused-root", Callee: "unused-body"},
	}
	fact := graph.Evidence["wait"]
	fact.Cause = "inner"
	graph.Evidence["wait"] = fact
}

// Binding must follow all selected proof dependencies, rather than graph shape
// alone. It ignores unrelated edges/prefixes and canonicalizes cycle rotation,
// path conjunction order and uncertainty sets without relying on map iteration.
// Rules: rules/analysis/deadlock_analysis.md §§49–51,61,77–82.
func TestCycleCandidateDependencyBinding(t *testing.T) {
	graph, cycle := classificationFixture()
	classificationCauses(&graph)
	base := classificationCandidate(t, graph, cycle)
	proof := classificationWitness(base)
	for _, test := range []struct {
		name string
		edit func(*Graph)
	}{
		{"scope", func(g *Graph) { g.Scope = "other-snapshot" }},
		{"graph kind", func(g *Graph) { g.Kind = LockOrderGraph }},
		{"edge endpoints", func(g *Graph) {
			g.Nodes[0] = "new-execution"
			g.Edges[0].From = "new-execution"
			g.Edges[1].To = "new-execution"
		}},
		{"edge strength", func(g *Graph) { e := g.Evidence["wait"]; e.Strength = ConservativePossible; g.Evidence["wait"] = e }},
		{"identity precision", func(g *Graph) { e := g.Evidence["wait"]; e.PreciseIdentity = false; g.Evidence["wait"] = e }},
		{"execution", func(g *Graph) { e := g.Evidence["wait"]; e.Context = "other-instance"; g.Evidence["wait"] = e }},
		{"origin", func(g *Graph) { e := g.Evidence["wait"]; e.Origin = "other-origin"; g.Evidence["wait"] = e }},
		{"source", func(g *Graph) { e := g.Evidence["wait"]; e.Column++; g.Evidence["wait"] = e }},
		{"path", func(g *Graph) { g.Evidence["wait"].Path.Terms[0].Negated = true }},
		{"missing path", func(g *Graph) { e := g.Evidence["wait"]; e.Path = nil; g.Evidence["wait"] = e }},
		{"widening", func(g *Graph) { g.Evidence["wait"].Path.Widened = true }},
		{"uncertainty", func(g *Graph) {
			e := g.Evidence["wait"]
			e.Uncertainty = []string{"new unresolved condition"}
			g.Evidence["wait"] = e
		}},
		{"cause frame", func(g *Graph) { g.Causes[1].Caller = "other-root" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			g, ids := classificationFixture()
			classificationCauses(&g)
			test.edit(&g)
			candidate := classificationCandidate(t, g, ids)
			if candidate.Details().Binding == base.Details().Binding {
				t.Fatal("changed dependency retained binding")
			}
			if got, err := candidate.Assess(proof); err == nil || !reflect.DeepEqual(got, CycleAssessment{}) {
				t.Fatal("stale proof accepted", got, err)
			}
		})
	}
	graph.Nodes = append(graph.Nodes, "isolated", "other")
	graph.Edges = append(graph.Edges, Edge{"unrelated", "isolated", "other"})
	graph.Causes[2].Caller = "changed-unused-root"
	rng := rand.New(rand.NewSource(517782))
	for i := 0; i < 30; i++ {
		rng.Shuffle(len(graph.Nodes), func(i, j int) { graph.Nodes[i], graph.Nodes[j] = graph.Nodes[j], graph.Nodes[i] })
		rng.Shuffle(len(graph.Edges), func(i, j int) { graph.Edges[i], graph.Edges[j] = graph.Edges[j], graph.Edges[i] })
		rng.Shuffle(len(graph.Causes), func(i, j int) { graph.Causes[i], graph.Causes[j] = graph.Causes[j], graph.Causes[i] })
		candidate := classificationCandidate(t, graph, []EdgeID{cycle[1], cycle[0]})
		if candidate.Details().Binding != base.Details().Binding {
			t.Fatal("unrelated edits/registration order changed proof dependencies")
		}
		w := classificationWitness(candidate)
		rng.Shuffle(len(w.Facts), func(i, j int) { w.Facts[i], w.Facts[j] = w.Facts[j], w.Facts[i] })
		if got := classificationAssess(t, candidate, w); !reflect.DeepEqual(got, classificationAssess(t, base, proof)) {
			t.Fatal("registration order changed assessment", got)
		}
	}
	graph, cycle = classificationFixture()
	graph.Edges = graph.Edges[:1]
	delete(graph.Evidence, "owned-by")
	if _, err := NewCycleCandidate(graph, cycle); err == nil {
		t.Fatal("removed supporting edge still yielded a candidate")
	}
}

func TestCycleCandidateSelectedAlternativeKeepsItsOwnCallEvidence(t *testing.T) {
	graph, cycle := classificationFixture()
	classificationCauses(&graph)
	graph.Edges = append(graph.Edges, Edge{"alternate", "execution", "resource"})
	graph.Evidence["alternate"] = EdgeEvidence{Strength: ConservativePossible, Cause: "inner", Context: "other"}
	// The preferred cycle does not select this weaker parallel cause, but an
	// explicitly selected candidate must keep that cause's real prefix chain.
	candidate := classificationCandidate(t, graph, []EdgeID{"alternate", cycle[1]})
	d := candidate.Details()
	if len(d.Causes) != 2 || d.Evidence["alternate"].Cause != "inner" || d.Causes[0].ID != "inner" || d.Causes[1].ID != "outer" {
		t.Fatal(d)
	}
	if got := classificationAssess(t, candidate, classificationWitness(candidate)); got.Class != PotentialDeadlock {
		t.Fatal(got)
	}
}

func TestCycleAssessmentSnapshotsAndConcurrentReaders(t *testing.T) {
	graph, cycle := classificationFixture()
	classificationCauses(&graph)
	candidate := classificationCandidate(t, graph, cycle)
	witness := classificationWitness(candidate)
	baseline := classificationAssess(t, candidate, witness)
	d := candidate.Details()
	d.Edges[0].From = "changed"
	d.Evidence["wait"].Path.Terms[0].Predicate = "changed"
	d.Causes[0].Caller = "changed"
	graph.Evidence["wait"].Path.Terms[0].Predicate = "input mutation"
	if got := classificationAssess(t, candidate, witness); !reflect.DeepEqual(got, baseline) {
		t.Fatal("candidate leaked mutable snapshot", got)
	}
	assessment, err := candidate.Assess(witness)
	if err != nil {
		t.Fatal(err)
	}
	changed := assessment.Details()
	changed.Edges[0] = "changed"
	changed.Facts[0].State = WitnessRefuted
	if got := assessment.Details(); !reflect.DeepEqual(got, baseline) {
		t.Fatal("assessment leaked mutable snapshot", got)
	}
	witness.Facts[0].State = WitnessUnproven
	if !reflect.DeepEqual(assessment.Details(), baseline) {
		t.Fatal("assessment aliases witness input")
	}
	witness = classificationWitness(candidate)
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := 0; j < 20; j++ {
				got, err := candidate.Assess(witness)
				if err != nil || !reflect.DeepEqual(got.Details(), baseline) {
					t.Error("immutable readers disagree", err)
				}
			}
		}()
	}
	workers.Wait()
}

func TestCycleRefutationIsLocalAndProofRemovalNeverStrengthens(t *testing.T) {
	graph, cycle := classificationFixture()
	graph.Nodes = append(graph.Nodes, "other-execution", "other-resource")
	graph.Edges = append(graph.Edges, Edge{"other-wait", "other-execution", "other-resource"}, Edge{"other-owner", "other-resource", "other-execution"})
	for _, id := range []EdgeID{"other-wait", "other-owner"} {
		graph.Evidence[id] = EdgeEvidence{Strength: ProvenPossible, PreciseIdentity: true, Context: "other-instance"}
	}
	candidate := classificationCandidate(t, graph, cycle)
	w := classificationWitness(candidate)
	for i := range w.Facts {
		if w.Facts[i].Obligation == NoGuaranteedCycleEscape {
			w.Facts[i].State = WitnessRefuted
			break
		}
	}
	if got := classificationAssess(t, candidate, w); !got.Excluded || got.Class != "" {
		t.Fatal("guaranteed progress failed to refute candidate", got)
	}
	other := classificationCandidate(t, graph, []EdgeID{"other-wait", "other-owner"})
	if got := classificationAssess(t, other, classificationWitness(other)); got.Class != ProvenDeadlock {
		t.Fatal("local refutation erased independent cycle", got)
	}
	// Exhaustively remove subsets of four distinct required proofs. No lack of
	// information is allowed to create a stronger result than complete evidence.
	full := classificationWitness(candidate)
	for mask := 1; mask < 16; mask++ {
		partial := classificationWitness(candidate)
		for i := 0; i < 4; i++ {
			if mask&(1<<i) != 0 {
				partial.Facts[i].State = WitnessUnproven
				partial.Facts[i].EvidenceID = ""
			}
		}
		got := classificationAssess(t, candidate, partial)
		if got.Class == ProvenDeadlock || got.Excluded || len(full.Facts) != len(got.Facts) {
			t.Fatal("proof deletion strengthened a result", mask, got)
		}
	}
}

func TestCycleClassificationLargeFiniteWitness(t *testing.T) {
	const size = 2000
	graph := Graph{Kind: WaitForGraph, Scope: "large-finite-witness", Evidence: map[EdgeID]EdgeEvidence{}}
	var cycle []EdgeID
	for i := 0; i < size; i++ {
		graph.Nodes = append(graph.Nodes, NodeID(fmt.Sprintf("node%04d", i)))
	}
	for i := range graph.Nodes {
		id := EdgeID(fmt.Sprintf("edge%04d", i))
		cycle = append(cycle, id)
		graph.Edges = append(graph.Edges, Edge{id, graph.Nodes[i], graph.Nodes[(i+1)%size]})
		graph.Evidence[id] = EdgeEvidence{Strength: ProvenPossible, PreciseIdentity: true, Context: "canonical-instance"}
	}
	candidate := classificationCandidate(t, graph, cycle)
	got := classificationAssess(t, candidate, classificationWitness(candidate))
	if got.Class != ProvenDeadlock || len(got.Facts) != size*6+2 {
		t.Fatal(got.Class, len(got.Facts))
	}
}
