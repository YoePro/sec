package deadlock

import (
	"fmt"
	"math/rand"
	"reflect"
	"sync"
	"testing"
)

// noCycleFixture supplies a finite producer scope with a sound conservative
// dependency projection. It does not claim whole-program/source analysis.
// Rules: rules/analysis/deadlock_analysis.md §§31,67.
func noCycleFixture(kind GraphKind) (Graph, NoCycleScope) {
	graph := Graph{Kind: kind, Scope: "producer-snapshot", Nodes: []NodeID{"isolated", "a", "b", "c"}, Edges: []Edge{{"ab-2", "a", "b"}, {"ab-1", "a", "b"}, {"bc", "b", "c"}, {"ac", "a", "c"}}}
	scope := NoCycleScope{GraphScope: graph.Scope, ResourceSet: "resource-set:v1", ContextRelation: "context-relation:v1", Origin: "coverage-producer:v1", Coverage: CoverageComplete, Assumptions: []string{"alias-safe conservative projection", "synchronous context closure"}}
	return graph, scope
}

// checkNoCycleCertificate independently checks the published ordering against
// every original dependency, including parallel edges and isolated vertices.
// Rules: rules/analysis/deadlock_analysis.md §§31,67.
func checkNoCycleCertificate(t *testing.T, graph Graph, proof NoCycleProof) {
	t.Helper()
	if !proof.Valid() {
		t.Fatal("missing proof")
	}
	details := proof.Details()
	if len(details.Order) != len(graph.Nodes) {
		t.Fatal("certificate omitted nodes", details)
	}
	rank := map[NodeID]int{}
	for i, node := range details.Order {
		if _, duplicate := rank[node]; duplicate {
			t.Fatal("certificate repeated node", details)
		}
		rank[node] = i
	}
	for _, node := range graph.Nodes {
		if _, exists := rank[node]; !exists {
			t.Fatal("certificate changed resource/context universe", details)
		}
	}
	for _, edge := range graph.Edges {
		if rank[edge.From] >= rank[edge.To] {
			t.Fatal("certificate contradicts a dependency", edge, details)
		}
	}
}

// TestScopedNoCycleProofs distinguishes lock-order and wait-for facts and never
// upgrades missing graph coverage or unresolved dependencies to positive safety.
// Rules: rules/analysis/deadlock_analysis.md §§7-8,31,51,63,67.
func TestScopedNoCycleProofs(t *testing.T) {
	for _, kind := range []GraphKind{LockOrderGraph, WaitForGraph} {
		graph, scope := noCycleFixture(kind)
		assessment, err := ProveNoCycle(graph, scope)
		if err != nil || !assessment.Proof.Valid() || assessment.Unavailable != "" {
			t.Fatal(assessment, err)
		}
		wantKind := NoLockOrderCycle
		if kind == WaitForGraph {
			wantKind = NoDeadlockCycle
		}
		if assessment.Proof.Details().Kind != wantKind || len(assessment.Analysis.Edges) != len(graph.Edges) {
			t.Fatal("graph kinds conflated or partial order changed", assessment)
		}
		checkNoCycleCertificate(t, graph, assessment.Proof)
		if valid, err := assessment.Proof.AppliesTo(graph, scope); err != nil || !valid {
			t.Fatal("issued proof could not be reused in its exact scope", err)
		}
		for _, coverage := range []DependencyCoverage{CoverageUnknown, CoverageIncomplete} {
			incomplete := scope
			incomplete.Coverage = coverage
			unproved, err := ProveNoCycle(graph, incomplete)
			if err != nil || unproved.Proof.Valid() || unproved.Unavailable != NoCycleCoverageUnproven {
				t.Fatal("absence of graph cycles inferred coverage", unproved, err)
			}
		}
		unresolved := scope
		unresolved.Unknowns = []string{"foreign callback wait relation unavailable"}
		if blocked, err := ProveNoCycle(graph, unresolved); err != nil || blocked.Proof.Valid() || blocked.Unavailable != NoCycleCoverageUnproven {
			t.Fatal("complete label concealed an unresolved dependency", blocked, err)
		}
		graph.Nodes, graph.Edges = nil, nil
		unknown := scope
		unknown.Coverage = CoverageUnknown
		if empty, err := ProveNoCycle(graph, unknown); err != nil || empty.Proof.Valid() {
			t.Fatal("empty graph silently proved whole-program safety", empty, err)
		}
		if empty, err := ProveNoCycle(graph, scope); err != nil || !empty.Proof.Valid() || len(empty.Proof.Details().Order) != 0 {
			t.Fatal("explicit complete empty scope was rejected", empty, err)
		}
	}
}

// TestNoCycleExhaustiveGraphs uses independent transitive closure as an oracle
// over all three-node directed graphs, including self-waits and mixed cycles.
// Cyclicity blocks a positive fact but never supplies a deadlock classification.
// Rules: rules/analysis/deadlock_analysis.md §§8,31,51,67.
func TestNoCycleExhaustiveGraphs(t *testing.T) {
	for _, kind := range []GraphKind{LockOrderGraph, WaitForGraph} {
		for mask := 0; mask < 1<<9; mask++ {
			graph, scope := noCycleFixture(kind)
			graph.Nodes, graph.Edges = []NodeID{"a", "b", "c"}, nil
			var reach [3][3]bool
			for from := 0; from < 3; from++ {
				for to := 0; to < 3; to++ {
					if mask&(1<<(3*from+to)) != 0 {
						reach[from][to] = true
						graph.Edges = append(graph.Edges, Edge{ID: EdgeID(fmt.Sprintf("%d-%d", from, to)), From: graph.Nodes[from], To: graph.Nodes[to]})
					}
				}
			}
			for via := 0; via < 3; via++ {
				for from := 0; from < 3; from++ {
					for to := 0; to < 3; to++ {
						reach[from][to] = reach[from][to] || reach[from][via] && reach[via][to]
					}
				}
			}
			cyclic := reach[0][0] || reach[1][1] || reach[2][2]
			assessment, err := ProveNoCycle(graph, scope)
			if err != nil || assessment.Proof.Valid() == cyclic {
				t.Fatal("positive fact disagreed with independent reachability", kind, mask, assessment, err)
			}
			if cyclic {
				if assessment.Unavailable != NoCycleCandidatePresent {
					t.Fatal("structural blocker classified incorrectly", assessment)
				}
			} else {
				checkNoCycleCertificate(t, graph, assessment.Proof)
			}
		}
	}
}

// TestNoCycleSnapshotBoundaries invalidates positive facts for any changed
// dependency or proof boundary, including still-acyclic changes. Explanation
// evidence alone cannot strengthen/weaken the structural scoped certificate.
// Rules: rules/analysis/deadlock_analysis.md §§67,77-82.
func TestNoCycleSnapshotBoundaries(t *testing.T) {
	graph, scope := noCycleFixture(LockOrderGraph)
	assessment, err := ProveNoCycle(graph, scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Graph, *NoCycleScope){
		func(g *Graph, s *NoCycleScope) { g.Kind = WaitForGraph },
		func(g *Graph, s *NoCycleScope) { g.Scope, s.GraphScope = "new-snapshot", "new-snapshot" },
		func(g *Graph, s *NoCycleScope) { g.Nodes = append(g.Nodes, "new-isolated") },
		func(g *Graph, s *NoCycleScope) { g.Edges = g.Edges[1:] },
		func(g *Graph, s *NoCycleScope) { g.Edges = append(g.Edges, Edge{"ca", "c", "a"}) },
		func(g *Graph, s *NoCycleScope) { s.ResourceSet = "other-resources" },
		func(g *Graph, s *NoCycleScope) { s.ContextRelation = "other-contexts" },
		func(g *Graph, s *NoCycleScope) { s.Origin = "different-producer" },
		func(g *Graph, s *NoCycleScope) { s.Assumptions = append(s.Assumptions, "additional assumption") },
		func(g *Graph, s *NoCycleScope) { s.Coverage = CoverageIncomplete },
		func(g *Graph, s *NoCycleScope) { s.Unknowns = []string{"unresolved alias"} },
	} {
		changedGraph, changedScope := graph, scope
		change(&changedGraph, &changedScope)
		if valid, err := assessment.Proof.AppliesTo(changedGraph, changedScope); err != nil || valid {
			t.Fatal("stale/cross-scope proof reused", err)
		}
	}
	graph.Evidence = map[EdgeID]EdgeEvidence{"ab-1": {Strength: Unknown, File: "new-source.sec", Line: 7}}
	if valid, err := assessment.Proof.AppliesTo(graph, scope); err != nil || !valid {
		t.Fatal("diagnostic evidence became an acyclicity premise", err)
	}
	if valid, err := (NoCycleProof{}).AppliesTo(graph, scope); err != nil || valid {
		t.Fatal("zero proof accepted", err)
	}
	// Identical delimiter-containing concatenations are distinct framed scopes.
	one, two := scope, scope
	one.ResourceSet, one.ContextRelation = "a|b", "c"
	two.ResourceSet, two.ContextRelation = "a", "b|c"
	first, err := ProveNoCycle(graph, one)
	if err != nil {
		t.Fatal(err)
	}
	if valid, err := first.Proof.AppliesTo(graph, two); err != nil || valid {
		t.Fatal("scope framing collided", err)
	}
}

// TestNoCycleDeterminismAndIsolation keeps graph/assumption permutations and
// concurrent readers stable; public result edits cannot mutate issued proofs.
// Rules: rules/analysis/deadlock_analysis.md §§67,82.
func TestNoCycleDeterminismAndIsolation(t *testing.T) {
	graph, scope := noCycleFixture(WaitForGraph)
	scope.Assumptions = append(scope.Assumptions, scope.Assumptions[0])
	baseline, err := ProveNoCycle(graph, scope)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(67))
	for i := 0; i < 80; i++ {
		rng.Shuffle(len(graph.Nodes), func(i, j int) { graph.Nodes[i], graph.Nodes[j] = graph.Nodes[j], graph.Nodes[i] })
		rng.Shuffle(len(graph.Edges), func(i, j int) { graph.Edges[i], graph.Edges[j] = graph.Edges[j], graph.Edges[i] })
		rng.Shuffle(len(scope.Assumptions), func(i, j int) {
			scope.Assumptions[i], scope.Assumptions[j] = scope.Assumptions[j], scope.Assumptions[i]
		})
		actual, err := ProveNoCycle(graph, scope)
		if err != nil || !reflect.DeepEqual(actual, baseline) {
			t.Fatal("input order changed proof or certificate", actual, err)
		}
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := ProveNoCycle(graph, scope)
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	details := baseline.Proof.Details()
	details.Order[0], details.Scope.Assumptions[0] = "mutated", "mutated"
	baseline.Analysis.Edges[0].ID = "mutated"
	scope.Assumptions[0] = "mutated input"
	if got := baseline.Proof.Details(); got.Order[0] == "mutated" || got.Scope.Assumptions[0] == "mutated" || got.Scope.Assumptions[0] == "mutated input" {
		t.Fatal("issued proof aliases caller-visible state", got)
	}
}

// TestNoCycleValidation rejects malformed graph/scope metadata atomically.
// Rules: rules/analysis/deadlock_analysis.md §§47-50,67,82.
func TestNoCycleValidation(t *testing.T) {
	graph, scope := noCycleFixture(LockOrderGraph)
	for _, change := range []func(*Graph, *NoCycleScope){
		func(g *Graph, s *NoCycleScope) { g.Edges = append(g.Edges, Edge{"bad", "a", "absent"}) },
		func(g *Graph, s *NoCycleScope) { s.GraphScope = "different-snapshot" },
		func(g *Graph, s *NoCycleScope) { s.ResourceSet = "" },
		func(g *Graph, s *NoCycleScope) { s.ContextRelation = "" },
		func(g *Graph, s *NoCycleScope) { s.Origin = "" },
		func(g *Graph, s *NoCycleScope) { s.Coverage = "assumed-complete" },
		func(g *Graph, s *NoCycleScope) { s.Assumptions = []string{""} },
		func(g *Graph, s *NoCycleScope) { s.Unknowns = []string{""} },
	} {
		changedGraph, changedScope := graph, scope
		change(&changedGraph, &changedScope)
		if got, err := ProveNoCycle(changedGraph, changedScope); err == nil || !reflect.DeepEqual(got, NoCycleAssessment{}) {
			t.Fatal("invalid query published partial facts", got, err)
		}
	}
}

// TestNoCycleDeepGraph keeps certificate production iterative on a long partial
// order, then removes the positive proof when a backedge introduces a cycle.
// Rules: rules/analysis/deadlock_analysis.md §§31,45,67,82.
func TestNoCycleDeepGraph(t *testing.T) {
	graph, scope := noCycleFixture(WaitForGraph)
	graph.Nodes, graph.Edges = nil, nil
	for i := 0; i < 3000; i++ {
		node := NodeID(fmt.Sprintf("n-%04d", i))
		graph.Nodes = append(graph.Nodes, node)
		if i > 0 {
			graph.Edges = append(graph.Edges, Edge{ID: EdgeID(fmt.Sprintf("e-%04d", i)), From: graph.Nodes[i-1], To: node})
		}
	}
	result, err := ProveNoCycle(graph, scope)
	if err != nil {
		t.Fatal(err)
	}
	checkNoCycleCertificate(t, graph, result.Proof)
	graph.Edges = append(graph.Edges, Edge{"back", graph.Nodes[len(graph.Nodes)-1], graph.Nodes[0]})
	if blocked, err := ProveNoCycle(graph, scope); err != nil || blocked.Proof.Valid() || blocked.Unavailable != NoCycleCandidatePresent {
		t.Fatal("cycle retained a positive proof", blocked, err)
	}
}
