package deadlock

import (
	"reflect"
	"testing"
)

func TestLockOrderProjectionRejectsInvalidMetadataAtomically(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*LockOrderInput)
	}{
		{"unknown event", func(in *LockOrderInput) { in.Evidence["missing"] = EdgeEvidence{} }},
		{"wait event", func(in *LockOrderInput) { in.Evidence["wait-c"] = EdgeEvidence{} }},
		{"failed event", func(in *LockOrderInput) { in.Evidence["fail-c"] = EdgeEvidence{} }},
		{"bad strength", func(in *LockOrderInput) { in.Evidence["ab"] = EdgeEvidence{Strength: "invented"} }},
		{"bad location", func(in *LockOrderInput) { in.Evidence["ab"] = EdgeEvidence{Line: -1} }},
		{"empty predicate", func(in *LockOrderInput) {
			in.Evidence["ab"] = EdgeEvidence{Path: &PathConditionSummary{Terms: []PathTerm{{}}}}
		}},
		{"contradictory predicate", func(in *LockOrderInput) {
			in.Evidence["ab"] = EdgeEvidence{Path: &PathConditionSummary{Terms: []PathTerm{{Predicate: "p"}, {Predicate: "p", Negated: true}}}}
		}},
		{"missing call", func(in *LockOrderInput) { in.Evidence["ab"] = EdgeEvidence{Cause: "missing"} }},
		{"disconnected calls", func(in *LockOrderInput) { in.Causes[0].Caller = "other" }},
		{"unreachable metadata", func(in *LockOrderInput) { in.Evidence["orphan-c"] = EdgeEvidence{Column: -1} }},
		{"nonordering metadata", func(in *LockOrderInput) { in.Evidence["a"] = EdgeEvidence{Cause: "missing"} }},
		{"invalid CFG", func(in *LockOrderInput) {
			in.Flow.Blocks[0].Successors = append(in.Flow.Blocks[0].Successors, "missing")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			in := projectionFixture()
			test.edit(&in)
			got, err := ProjectLockOrder(in)
			if err == nil || !reflect.DeepEqual(got, Graph{}) {
				t.Fatal("invalid input published partial graph", got, err)
			}
		})
	}
}

func TestDependencyPathEvidenceNormalizationAndUnknown(t *testing.T) {
	graph := Graph{Kind: LockOrderGraph, Scope: "paths", Nodes: []NodeID{"A"}, Edges: []Edge{{"self", "A", "A"}}, Evidence: map[EdgeID]EdgeEvidence{
		"self": {Origin: "acquisition", Context: "execution", Path: &PathConditionSummary{Terms: []PathTerm{{Predicate: "q"}, {Predicate: "p"}, {Predicate: "q"}}}},
	}}
	result, err := Analyze(graph)
	if err != nil {
		t.Fatal(err)
	}
	fact := result.Evidence["self"]
	if fact.Strength != Unknown || fact.Origin != "acquisition" || fact.Context != "execution" || !reflect.DeepEqual(fact.Path.Terms, []PathTerm{{Predicate: "p"}, {Predicate: "q"}}) {
		t.Fatal("path normalization inferred proof or lost provenance", fact)
	}
	graph.Evidence["self"] = EdgeEvidence{Path: &PathConditionSummary{}}
	explicit, err := Analyze(graph)
	if err != nil || explicit.Evidence["self"].Path == nil {
		t.Fatal("unrestricted path became unavailable", explicit, err)
	}
	graph.Evidence["self"] = EdgeEvidence{}
	unknown, err := Analyze(graph)
	if err != nil || unknown.Evidence["self"].Path != nil {
		t.Fatal("unavailable path became unrestricted", unknown, err)
	}
	graph.Evidence["self"] = EdgeEvidence{Path: &PathConditionSummary{Terms: []PathTerm{{Predicate: "p"}, {Predicate: "p", Negated: true}}}}
	if got, err := Analyze(graph); err == nil || !reflect.DeepEqual(got, Result{}) {
		t.Fatal("malformed generic edge evidence accepted", got, err)
	}
	result.Evidence["self"].Path.Terms[0].Predicate = ""
	if _, err := result.CycleDetails(0); err == nil {
		t.Fatal("mutated malformed explanation accepted")
	}
}
