package linking

import (
	"errors"
	"math/rand"
	"reflect"
	"sync"
	"testing"

	"sec/internal/diagnostics"
)

// TestNativeDependencyCyclePolicy covers logical dependencies independently of
// physical archive extraction, including provider, import-library and framework
// relationships. Exact reasons and the selected environment remain available.
// Rules: rules/compiler/linking.md — §§4,6-7,29-31,63-64.
func TestNativeDependencyCyclePolicy(t *testing.T) {
	graph := NativeDependencyGraph{Environment: "target-variant", Nodes: []LogicalNativeDependencyIdentity{"shared-provider", "framework", "import-library"}, Dependencies: []NativeDependencyEdge{
		{From: "shared-provider", To: "framework", Reason: "provider-required framework"},
		{From: "framework", To: "import-library", Reason: "target import contract"},
		{From: "import-library", To: "shared-provider", Reason: "provider dependency"},
	}}
	var baseline NativeDependencyCycleAnalysis
	for _, capability := range []NativeCycleCapability{NativeCyclesUnknown, NativeCyclesUnsupported, NativeCyclesSupported} {
		policy, err := NewNativeDependencyCyclePolicy(graph.Environment, "toolchain", capability)
		if err != nil {
			t.Fatal(err)
		}
		analysis, err := policy.Validate(graph)
		if capability != NativeCyclesSupported {
			var failure *NativeDependencyCycleError
			if !errors.As(err, &failure) || !reflect.DeepEqual(analysis, NativeDependencyCycleAnalysis{}) || failure.Analysis.Capability != capability || len(failure.Analysis.Cycle) != 3 || failure.DiagnosticID() != diagnostics.LinkResolution || failure.Help() == "" {
				t.Fatal(analysis, err)
			}
			continue
		}
		if err != nil || len(analysis.Cycle) != 3 || analysis.Environment != graph.Environment || analysis.Toolchain != "toolchain" || analysis.Capability != capability {
			t.Fatal(analysis, err)
		}
		baseline = analysis
	}
	policy, err := NewNativeDependencyCyclePolicy(graph.Environment, "toolchain", NativeCyclesSupported)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(29))
	for i := 0; i < 40; i++ {
		rng.Shuffle(len(graph.Nodes), func(i, j int) { graph.Nodes[i], graph.Nodes[j] = graph.Nodes[j], graph.Nodes[i] })
		rng.Shuffle(len(graph.Dependencies), func(i, j int) {
			graph.Dependencies[i], graph.Dependencies[j] = graph.Dependencies[j], graph.Dependencies[i]
		})
		actual, err := policy.Validate(graph)
		if err != nil || !reflect.DeepEqual(actual, baseline) {
			t.Fatal("logical graph order changed witness", actual, err)
		}
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := policy.Validate(graph)
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	baseline.Cycle[0].Reason = "mutated"
	if fresh, err := policy.Validate(graph); err != nil || fresh.Cycle[0].Reason == "mutated" {
		t.Fatal("cycle evidence aliases graph", fresh, err)
	}
}

// TestNativeDependencyCycleValidation refuses malformed and cross-variant
// facts, handles duplicate edges and tests empty, acyclic and self-cycle graphs.
// Rules: rules/compiler/linking.md — §§4,29,59,66-67.
func TestNativeDependencyCycleValidation(t *testing.T) {
	for _, test := range []struct {
		environment, toolchain string
		capability             NativeCycleCapability
	}{{"", "tool", NativeCyclesSupported}, {"env", "", NativeCyclesSupported}, {"env", "tool", "host-default"}} {
		if value, err := NewNativeDependencyCyclePolicy(test.environment, test.toolchain, test.capability); err == nil || value != (NativeDependencyCyclePolicy{}) {
			t.Fatal("invalid policy issued", value, err)
		}
	}
	policy, err := NewNativeDependencyCyclePolicy("env", "tool", NativeCyclesUnsupported)
	if err != nil {
		t.Fatal(err)
	}
	graph := NativeDependencyGraph{Environment: "env", Nodes: []LogicalNativeDependencyIdentity{"a", "b"}, Dependencies: []NativeDependencyEdge{{From: "a", To: "b", Reason: "required"}, {From: "a", To: "b", Reason: "required"}}}
	if analysis, err := policy.Validate(graph); err != nil || len(analysis.Cycle) != 0 {
		t.Fatal("acyclic graph required cycle support", analysis, err)
	}
	if analysis, err := policy.Validate(NativeDependencyGraph{Environment: "env"}); err != nil || len(analysis.Cycle) != 0 {
		t.Fatal("empty graph rejected", analysis, err)
	}
	graph.Dependencies = []NativeDependencyEdge{{From: "a", To: "a", Reason: "self contract"}}
	var failure *NativeDependencyCycleError
	if _, err := policy.Validate(graph); !errors.As(err, &failure) || len(failure.Analysis.Cycle) != 1 {
		t.Fatal("logical self cycle ignored", err)
	}
	if _, err := (NativeDependencyCyclePolicy{}).Validate(graph); err == nil {
		t.Fatal("zero policy accepted")
	}
	for _, invalid := range []NativeDependencyGraph{
		{Environment: "other-variant"},
		{Environment: "env", Nodes: []LogicalNativeDependencyIdentity{""}},
		{Environment: "env", Nodes: []LogicalNativeDependencyIdentity{"a", "a"}},
		{Environment: "env", Nodes: []LogicalNativeDependencyIdentity{"a"}, Dependencies: []NativeDependencyEdge{{From: "a", To: "b", Reason: "dangling"}}},
		{Environment: "env", Nodes: []LogicalNativeDependencyIdentity{"a"}, Dependencies: []NativeDependencyEdge{{From: "a", To: "a"}}},
	} {
		if analysis, err := policy.Validate(invalid); err == nil || !reflect.DeepEqual(analysis, NativeDependencyCycleAnalysis{}) {
			t.Fatal("invalid graph accepted", analysis, err)
		}
	}
}
