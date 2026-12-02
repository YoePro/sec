package linking

import (
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sec/internal/diagnostics"
)

// TestLinkRetentionAllowsOnlyUnreachableRemoval exhausts stripping choices for
// every root family. Keeping unused code is legal; removing roots or mandatory
// support is illegal even when there is no ordinary Sec call to that root.
// Rules: rules/compiler/linking.md — §§35-44,46.
func TestLinkRetentionAllowsOnlyUnreachableRemoval(t *testing.T) {
	for _, kind := range []LinkRootKind{LinkRootExecutable, LinkRootLibrarySurface, LinkRootRuntime, LinkRootInitialization, LinkRootShutdown, LinkRootStaticStorage, LinkRootCallback, LinkRootPlatform} {
		t.Run(string(kind), func(t *testing.T) {
			root, dependency, unused := archiveTestSymbol(t, "root"), archiveTestSymbol(t, "support"), archiveTestSymbol(t, "unused")
			graph := LinkReachabilityGraph{Scope: "artifact/variant", Nodes: []ArchiveSymbol{root, dependency, unused}, Roots: []LinkRoot{{ID: "required", Kind: kind, Symbol: root, Reason: "artifact obligation"}}, Dependencies: []LinkDependency{{From: root, To: dependency, Reason: "required support"}}}
			for mask := 0; mask < 8; mask++ {
				observation := LinkRetentionObservation{Scope: graph.Scope}
				for i, symbol := range graph.Nodes {
					if mask&(1<<i) != 0 {
						observation.Symbols = append(observation.Symbols, symbol)
					}
				}
				err := ValidateLinkRetention(graph, observation)
				wantSuccess := mask&3 == 3
				if (err == nil) != wantSuccess {
					t.Fatalf("survival mask %03b: %v", mask, err)
				}
				if !wantSuccess {
					var failure *LinkRetentionError
					if !errors.As(err, &failure) {
						t.Fatalf("unstructured retention failure: %v", err)
					}
					wantMissing := 2
					if mask&1 != 0 {
						wantMissing--
					}
					if mask&2 != 0 {
						wantMissing--
					}
					if len(failure.Missing) != wantMissing {
						t.Fatal("lost missing obligations", failure)
					}
				}
			}
		})
	}
}

// TestLinkRetentionCanonicalEvidence retains complete, stable witness prefixes
// even when only a parent or only a leaf was stripped. Foreign requirements use
// canonical provider-qualified identity, not symbol-name matching.
// Rules: rules/compiler/linking.md — §§40-45,63-64.
func TestLinkRetentionCanonicalEvidence(t *testing.T) {
	entry, callback := archiveTestSymbol(t, "entry"), archiveTestSymbol(t, "callback")
	foreign := ArchiveSymbol{ForeignProvider: "library-a", ForeignName: "invoke"}
	other := ArchiveSymbol{ForeignProvider: "library-b", ForeignName: "invoke"}
	graph := LinkReachabilityGraph{Scope: "app/variant", Nodes: []ArchiveSymbol{entry, callback, foreign, other}, Roots: []LinkRoot{{ID: "entry", Kind: LinkRootExecutable, Symbol: entry, Reason: "physical entry"}}, Dependencies: []LinkDependency{
		{From: entry, To: callback, Reason: "callback address contract"},
		{From: callback, To: foreign, Reason: "foreign call"},
		{From: foreign, To: callback, Reason: "callback reentry"},
	}}
	observation := LinkRetentionObservation{Scope: graph.Scope, Symbols: []ArchiveSymbol{entry, other}}
	var expected *LinkRetentionError
	if err := ValidateLinkRetention(graph, observation); !errors.As(err, &expected) || len(expected.Missing) != 2 {
		t.Fatal("same-named foreign provider masked removal", err)
	}
	definition, ok := diagnostics.Lookup(expected.DiagnosticID())
	if !ok || definition.ID != diagnostics.LinkArtifactVerification || expected.Help() == "" {
		t.Fatal("missing registered diagnostic/help", expected)
	}
	for _, text := range []string{graph.Scope, "entry", "callback address contract", "foreign call", "library-a"} {
		if !strings.Contains(expected.Error(), text) {
			t.Fatalf("missing diagnostic evidence %q: %v", text, expected)
		}
	}
	bySymbol := map[ArchiveSymbol]LinkReachabilityCause{}
	for _, cause := range expected.Reachability.Causes {
		bySymbol[cause.Symbol] = cause
	}
	for _, missing := range expected.Missing {
		cause := missing
		for cause.Depth > 0 {
			parent, found := bySymbol[cause.Predecessor]
			if !found || parent.Depth != cause.Depth-1 || parent.Root != cause.Root {
				t.Fatal("broken diagnostic witness", cause)
			}
			cause = parent
		}
		if cause.Symbol != entry || cause.Reason != "physical entry" {
			t.Fatal("lost root witness", cause)
		}
	}
	rng := rand.New(rand.NewSource(44))
	for i := 0; i < 50; i++ {
		rng.Shuffle(len(graph.Nodes), func(i, j int) { graph.Nodes[i], graph.Nodes[j] = graph.Nodes[j], graph.Nodes[i] })
		rng.Shuffle(len(graph.Dependencies), func(i, j int) {
			graph.Dependencies[i], graph.Dependencies[j] = graph.Dependencies[j], graph.Dependencies[i]
		})
		rng.Shuffle(len(observation.Symbols), func(i, j int) {
			observation.Symbols[i], observation.Symbols[j] = observation.Symbols[j], observation.Symbols[i]
		})
		var actual *LinkRetentionError
		if err := ValidateLinkRetention(graph, observation); !errors.As(err, &actual) || !reflect.DeepEqual(expected, actual) || expected.Error() != actual.Error() {
			t.Fatal("producer order changed retention diagnostics", err)
		}
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			var actual *LinkRetentionError
			if err := ValidateLinkRetention(graph, observation); !errors.As(err, &actual) || !reflect.DeepEqual(expected, actual) {
				t.Error("concurrent query changed evidence", err)
			}
		}()
	}
	group.Wait()
	expected.Reachability.Roots[0].Reason = "mutated"
	expected.Missing[0].Reason = "mutated"
	var fresh *LinkRetentionError
	if err := ValidateLinkRetention(graph, observation); !errors.As(err, &fresh) || reflect.DeepEqual(expected, fresh) || graph.Roots[0].Reason != "physical entry" {
		t.Fatal("retention evidence aliases producer data", err)
	}
}

// TestLinkRetentionMetadata cannot mistake malformed or cross-Variant survival
// observations for proof that required canonical obligations survived.
// Rules: rules/compiler/linking.md — §§34-45,67.
func TestLinkRetentionMetadata(t *testing.T) {
	root, outside := archiveTestSymbol(t, "root"), archiveTestSymbol(t, "outside")
	valid := LinkReachabilityGraph{Scope: "app/variant-a", Nodes: []ArchiveSymbol{root}, Roots: []LinkRoot{{ID: "entry", Kind: LinkRootExecutable, Symbol: root, Reason: "physical entry"}}}
	for _, test := range []struct {
		name  string
		graph LinkReachabilityGraph
		seen  LinkRetentionObservation
	}{
		{"zero graph", LinkReachabilityGraph{}, LinkRetentionObservation{}},
		{"other variant", valid, LinkRetentionObservation{Scope: "app/variant-b", Symbols: []ArchiveSymbol{root}}},
		{"unscoped observation", valid, LinkRetentionObservation{Symbols: []ArchiveSymbol{root}}},
		{"unknown identity", valid, LinkRetentionObservation{Scope: valid.Scope, Symbols: []ArchiveSymbol{root, outside}}},
		{"invalid identity", valid, LinkRetentionObservation{Scope: valid.Scope, Symbols: []ArchiveSymbol{root, {}}}},
		{"duplicate evidence", valid, LinkRetentionObservation{Scope: valid.Scope, Symbols: []ArchiveSymbol{root, root}}},
		{"omitted root node", LinkReachabilityGraph{Scope: valid.Scope, Roots: valid.Roots}, LinkRetentionObservation{Scope: valid.Scope}},
		{"dangling edge", LinkReachabilityGraph{Scope: valid.Scope, Nodes: valid.Nodes, Roots: valid.Roots, Dependencies: []LinkDependency{{From: root, To: outside, Reason: "missing support"}}}, LinkRetentionObservation{Scope: valid.Scope, Symbols: valid.Nodes}},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateLinkRetention(test.graph, test.seen)
			var missing *LinkRetentionError
			if err == nil || errors.As(err, &missing) {
				t.Fatal("invalid metadata accepted or misclassified as stripping", err)
			}
		})
	}
	unrooted := LinkReachabilityGraph{Scope: valid.Scope, Nodes: valid.Nodes}
	if err := ValidateLinkRetention(unrooted, LinkRetentionObservation{Scope: valid.Scope}); err != nil {
		t.Fatal("unrooted declaration became an obligation", err)
	}
	if err := ValidateLinkRetention(LinkReachabilityGraph{Scope: "empty"}, LinkRetentionObservation{Scope: "empty"}); err != nil {
		t.Fatal("scoped empty artifact rejected", err)
	}
}

// TestLinkRetentionAfterArchiveResolution validates survival of address-retained
// callbacks after canonical archive selection, even without ordinary code calls.
// Successful symbol resolution cannot authorize later removal of a live thunk.
// Rules: rules/compiler/linking.md — §§27,42,44-45.
func TestLinkRetentionAfterArchiveResolution(t *testing.T) {
	entry, callback, unused := archiveTestSymbol(t, "entry"), archiveTestSymbol(t, "callback"), archiveTestSymbol(t, "unused")
	graph := LinkReachabilityGraph{Scope: "app/variant", Nodes: []ArchiveSymbol{entry, callback, unused}, Roots: []LinkRoot{{ID: "entry", Kind: LinkRootExecutable, Symbol: entry, Reason: "physical entry"}}, Dependencies: []LinkDependency{{From: entry, To: callback, Reason: "callback address contract"}}}
	live, err := AnalyzeLinkReachability(graph)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveArtifactSymbols(resolutionTestPolicy(t, OutputExecutable, false), ArchiveSelectionRequest{
		Roots:  live.Reachable,
		Inputs: []ArchiveLinkUnit{{ID: "app", Definitions: []ArchiveSymbol{entry}}},
		Archives: []StaticArchive{{ID: "callbacks", Members: []ArchiveLinkUnit{
			{ID: "callback", Definitions: []ArchiveSymbol{callback}},
			{ID: "unused", Definitions: []ArchiveSymbol{unused}},
		}}},
	}, nil)
	if err != nil || len(resolved.Selection.Members) != 1 {
		t.Fatal("callback archive closure failed", resolved, err)
	}
	if err := ValidateLinkRetention(graph, LinkRetentionObservation{Scope: graph.Scope, Symbols: resolved.Provided}); err != nil {
		t.Fatal("valid lazy extraction rejected", err)
	}
	var failure *LinkRetentionError
	if err := ValidateLinkRetention(graph, LinkRetentionObservation{Scope: graph.Scope, Symbols: []ArchiveSymbol{entry}}); !errors.As(err, &failure) || len(failure.Missing) != 1 || failure.Missing[0].Symbol != callback || failure.Missing[0].Reason != "callback address contract" {
		t.Fatal("resolved callback could subsequently be stripped", err)
	}
}
