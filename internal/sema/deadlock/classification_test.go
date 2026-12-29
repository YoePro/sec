package deadlock

import (
	"fmt"
	"reflect"
	"testing"
)

// These are synthetic verified-producer fixtures for the proof CONSUMER; they
// do not claim that source, platform or runtime witness producers already exist.
func classificationFixture() (Graph, []EdgeID) {
	graph := Graph{Kind: WaitForGraph, Scope: "canonical-witness-snapshot", Nodes: []NodeID{"execution", "resource"},
		Edges: []Edge{{"wait", "execution", "resource"}, {"owned-by", "resource", "execution"}}, Evidence: map[EdgeID]EdgeEvidence{}}
	for _, edge := range graph.Edges {
		graph.Evidence[edge.ID] = EdgeEvidence{Strength: ProvenPossible, PreciseIdentity: true,
			Context: "canonical-execution", Origin: "canonical-" + string(edge.ID), File: "source.sec", Line: 4, Column: 2,
			Path: &PathConditionSummary{Terms: []PathTerm{{Predicate: "canonical-predicate"}}}}
	}
	return graph, []EdgeID{"wait", "owned-by"}
}

func classificationCandidate(t *testing.T, graph Graph, cycle []EdgeID) CycleCandidate {
	t.Helper()
	candidate, err := NewCycleCandidate(graph, cycle)
	if err != nil {
		t.Fatal(err)
	}
	return candidate
}

func classificationWitness(candidate CycleCandidate) CycleWitness {
	d := candidate.Details()
	witness := CycleWitness{Binding: d.Binding, Producer: "verified-test-producer", WitnessID: "one-joint-witness"}
	// Enumerate the rulebook obligations independently of the gate's tables.
	for _, edge := range d.Edges {
		for _, kind := range []WitnessObligation{ParticipantReachable, ResourceIdentityCompatible, BlockingSemanticsValid,
			OwnershipProgressDependency, CapacityAllowsBlockedState, NoGuaranteedCycleEscape} {
			witness.Facts = append(witness.Facts, WitnessFact{Obligation: kind, Edge: edge.ID, State: WitnessProven, EvidenceID: fmt.Sprintf("derivation:%s:%s", kind, edge.ID)})
		}
	}
	for _, kind := range []WitnessObligation{JointPathCompatible, JointExecutionCompatible} {
		witness.Facts = append(witness.Facts, WitnessFact{Obligation: kind, State: WitnessProven, EvidenceID: "derivation:" + string(kind)})
	}
	return witness
}

func classificationAssess(t *testing.T, candidate CycleCandidate, witness CycleWitness) CycleAssessmentDetails {
	t.Helper()
	assessment, err := candidate.Assess(witness)
	if err != nil {
		t.Fatal(err)
	}
	return assessment.Details()
}

// Every wait dependency needs its own reachability, identity, blocking,
// ownership/progress, capacity and escape proof, plus joint path/execution
// proofs. One missing proof is enough to prevent ProvenDeadlock.
// Rules: rules/analysis/deadlock_analysis.md §§8–9,49–58,86–89.
func TestCycleClassificationRequiresEveryWitnessObligation(t *testing.T) {
	graph, cycle := classificationFixture()
	candidate := classificationCandidate(t, graph, cycle)
	complete := classificationWitness(candidate)
	got := classificationAssess(t, candidate, complete)
	if got.Class != ProvenDeadlock || got.Excluded || len(got.Reasons) != 0 || len(got.Facts) != 14 {
		t.Fatal(got)
	}
	for i, original := range complete.Facts {
		t.Run(string(original.Obligation)+"/"+string(original.Edge), func(t *testing.T) {
			witness := classificationWitness(candidate)
			witness.Facts = append(witness.Facts[:i], witness.Facts[i+1:]...)
			got := classificationAssess(t, candidate, witness)
			want := PotentialDeadlock
			if original.Obligation == ParticipantReachable {
				want = DeadlockUnknown
			}
			if got.Class != want || got.Excluded || len(got.Reasons) == 0 || len(got.Facts) != 14 {
				t.Fatal("missing proof strengthened candidate", got)
			}
			witness = classificationWitness(candidate)
			witness.Facts[i].State = WitnessRefuted
			got = classificationAssess(t, candidate, witness)
			if !got.Excluded || got.Class != "" {
				t.Fatal("proven incompatible/escaping witness produced a finding", got)
			}
		})
	}
}

func TestCycleClassificationUnknownVersusMeaningfulPotential(t *testing.T) {
	graph, cycle := classificationFixture()
	candidate := classificationCandidate(t, graph, cycle)
	if got := classificationAssess(t, candidate, CycleWitness{}); got.Class != DeadlockUnknown || got.Excluded {
		t.Fatal("cyclicity invented reachability", got)
	}
	witness := classificationWitness(candidate)
	for i := range witness.Facts {
		if witness.Facts[i].Obligation != ParticipantReachable {
			witness.Facts[i].State = WitnessUnproven
			witness.Facts[i].EvidenceID = ""
		}
	}
	if got := classificationAssess(t, candidate, witness); got.Class != PotentialDeadlock || got.Excluded {
		t.Fatal("supported reachable cycle lost", got)
	}
	for _, test := range []struct {
		name string
		edit func(*EdgeEvidence)
		want DeadlockClass
	}{
		{"unknown dependency", func(e *EdgeEvidence) { e.Strength = Unknown }, DeadlockUnknown},
		{"conservative dependency", func(e *EdgeEvidence) { e.Strength = ConservativePossible }, PotentialDeadlock},
		{"imprecise identity", func(e *EdgeEvidence) { e.PreciseIdentity = false }, PotentialDeadlock},
		{"unknown execution identity", func(e *EdgeEvidence) { e.Context = "" }, PotentialDeadlock},
		{"widened path", func(e *EdgeEvidence) { e.Path.Widened = true }, PotentialDeadlock},
	} {
		t.Run(test.name, func(t *testing.T) {
			g, ids := classificationFixture()
			fact := g.Evidence["wait"]
			test.edit(&fact)
			g.Evidence["wait"] = fact
			c := classificationCandidate(t, g, ids)
			got := classificationAssess(t, c, classificationWitness(c))
			if got.Class != test.want || got.Excluded {
				t.Fatal("producer witness upgraded deficient dependency facts", got)
			}
		})
	}
	graph.Kind = LockOrderGraph
	candidate = classificationCandidate(t, graph, cycle)
	if got := classificationAssess(t, candidate, classificationWitness(candidate)); got.Class != PotentialDeadlock || got.Excluded {
		t.Fatal("order inversion became a proven blocked state", got)
	}
}

// No second execution context is fabricated by the consumer. A producer may
// prove a self-wait, a two-edge resource cycle or a longer mixed wait cycle.
// Rules: rules/analysis/deadlock_analysis.md §§7–11,51–56.
func TestCycleClassificationDifferentWaitShapes(t *testing.T) {
	for _, size := range []int{1, 2, 3, 7} {
		graph := Graph{Kind: WaitForGraph, Scope: fmt.Sprintf("wait-shape-%d", size), Evidence: map[EdgeID]EdgeEvidence{}}
		var cycle []EdgeID
		for i := 0; i < size; i++ {
			graph.Nodes = append(graph.Nodes, NodeID(fmt.Sprintf("node%d", i)))
		}
		for i := 0; i < size; i++ {
			id := EdgeID(fmt.Sprintf("dependency%d", i))
			cycle = append(cycle, id)
			graph.Edges = append(graph.Edges, Edge{id, graph.Nodes[i], graph.Nodes[(i+1)%size]})
			graph.Evidence[id] = EdgeEvidence{Strength: ProvenPossible, PreciseIdentity: true, Context: "producer-instance"}
		}
		candidate := classificationCandidate(t, graph, cycle)
		got := classificationAssess(t, candidate, classificationWitness(candidate))
		if got.Class != ProvenDeadlock || got.Excluded {
			t.Fatal(size, got)
		}
	}
}

func TestCycleClassificationMalformedCandidatesAndProofs(t *testing.T) {
	graph, cycle := classificationFixture()
	for _, ids := range [][]EdgeID{nil, {"wait"}, {"missing"}, {"wait", "owned-by", "wait"}} {
		if got, err := NewCycleCandidate(graph, ids); err == nil || !reflect.DeepEqual(got, CycleCandidate{}) {
			t.Fatal("invalid candidate accepted", ids, err)
		}
	}
	candidate := classificationCandidate(t, graph, cycle)
	for _, test := range []struct {
		name string
		edit func(*CycleWitness)
	}{
		{"stale binding", func(w *CycleWitness) { w.Binding[0] ^= 1 }},
		{"missing producer", func(w *CycleWitness) { w.Producer = "" }},
		{"missing joint witness", func(w *CycleWitness) { w.WitnessID = "" }},
		{"missing derivation", func(w *CycleWitness) { w.Facts[0].EvidenceID = "" }},
		{"duplicate", func(w *CycleWitness) { w.Facts = append(w.Facts, w.Facts[0]) }},
		{"foreign edge", func(w *CycleWitness) { w.Facts[0].Edge = "other" }},
		{"blanket per-edge proof", func(w *CycleWitness) { w.Facts[0].Edge = "" }},
		{"joint proof on one edge", func(w *CycleWitness) { w.Facts[len(w.Facts)-1].Edge = "wait" }},
		{"unknown kind", func(w *CycleWitness) { w.Facts[0].Obligation = "invented" }},
		{"unknown state", func(w *CycleWitness) { w.Facts[0].State = "trusted-looking" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			witness := classificationWitness(candidate)
			test.edit(&witness)
			got, err := candidate.Assess(witness)
			if err == nil || !reflect.DeepEqual(got, CycleAssessment{}) {
				t.Fatal("invalid proof published assessment", got, err)
			}
		})
	}
	if _, err := (CycleCandidate{}).Assess(CycleWitness{}); err == nil {
		t.Fatal("zero candidate issued assessment")
	}
	if (CycleAssessment{}).Details().Class == ProvenDeadlock {
		t.Fatal("zero assessment is proof")
	}
}
