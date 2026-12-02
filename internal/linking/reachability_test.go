package linking

import (
	"fmt"
	"math/rand"
	"reflect"
	"sync"
	"testing"
)

// TestLinkReachabilityRootKinds preserves every explicit artifact-root family
// and dependencies that need not have an ordinary Sec caller.
// Rules: rules/compiler/linking.md — §§34-43.
func TestLinkReachabilityRootKinds(t *testing.T) {
	for _, kind := range []LinkRootKind{LinkRootExecutable, LinkRootLibrarySurface, LinkRootRuntime, LinkRootInitialization, LinkRootShutdown, LinkRootStaticStorage, LinkRootCallback, LinkRootPlatform} {
		t.Run(string(kind), func(t *testing.T) {
			root, dependency := archiveTestSymbol(t, "root"), archiveTestSymbol(t, "dependency")
			graph := LinkReachabilityGraph{Scope: "artifact/variant", Nodes: []ArchiveSymbol{dependency, root}, Roots: []LinkRoot{{ID: "root", Kind: kind, Symbol: root, Reason: "canonical owner requirement"}}, Dependencies: []LinkDependency{{From: root, To: dependency, Reason: "required support facility"}}}
			result, err := AnalyzeLinkReachability(graph)
			if err != nil || result.Scope != graph.Scope || len(result.Reachable) != 2 || !reflect.DeepEqual(result.Roots, graph.Roots) {
				t.Fatal(result, err)
			}
			for _, cause := range result.Causes {
				if cause.Root != "root" {
					t.Fatal(cause)
				}
				if cause.Symbol == dependency && (cause.Predecessor != root || cause.Depth != 1 || cause.Reason != "required support facility") {
					t.Fatal(cause)
				}
				if cause.Symbol == root && (cause.Predecessor != (ArchiveSymbol{}) || cause.Depth != 0 || cause.Reason != "canonical owner requirement") {
					t.Fatal(cause)
				}
			}
		})
	}
}

// TestLinkReachabilityCanonicalPaths handles recursion, multiple root paths and
// unused declarations. Stable breadth-first causes retain one shortest path and
// all explicit roots, independent of registration/traversal/worker order.
// Rules: rules/compiler/linking.md — §§34-43,64.
func TestLinkReachabilityCanonicalPaths(t *testing.T) {
	entry, adapter, main, helper, unused := archiveTestSymbol(t, "entry"), archiveTestSymbol(t, "adapter"), archiveTestSymbol(t, "main"), archiveTestSymbol(t, "helper"), archiveTestSymbol(t, "unused-public-or-thunk")
	graph := LinkReachabilityGraph{Scope: "executable", Nodes: []ArchiveSymbol{unused, main, entry, adapter, helper}, Roots: []LinkRoot{
		{ID: "z-entry", Kind: LinkRootExecutable, Symbol: entry, Reason: "physical entry"},
		{ID: "a-runtime", Kind: LinkRootRuntime, Symbol: helper, Reason: "required runtime"},
		{ID: "b-runtime", Kind: LinkRootRuntime, Symbol: helper, Reason: "another independent owner"},
	}, Dependencies: []LinkDependency{
		{From: entry, To: adapter, Reason: "startup"}, {From: adapter, To: main, Reason: "entry adapter"},
		{From: main, To: helper, Reason: "call"}, {From: helper, To: main, Reason: "reentry"},
		{From: entry, To: adapter, Reason: "startup"}, // identical duplicate fact
		{From: entry, To: adapter, Reason: "z-parallel reason"},
	}}
	result, err := AnalyzeLinkReachability(graph)
	if err != nil || len(result.Reachable) != 4 || len(result.Roots) != 3 || len(result.Causes) != 4 {
		t.Fatal(result, err)
	}
	for _, cause := range result.Causes {
		if cause.Symbol == unused {
			t.Fatal("declaration existence implied root")
		}
		if cause.Symbol == helper && (cause.Depth != 0 || cause.Root != "a-runtime") {
			t.Fatal("root seed displaced by longer path", cause)
		}
		if cause.Symbol == main && (cause.Depth != 1 || cause.Root != "a-runtime" || cause.Predecessor != helper) {
			t.Fatal("not a shortest cause", cause)
		}
		if cause.Symbol == adapter && (cause.Reason != "startup" || cause.Root != "z-entry") {
			t.Fatal("unstable parallel-edge tie", cause)
		}
	}
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 80; i++ {
		rng.Shuffle(len(graph.Nodes), func(i, j int) { graph.Nodes[i], graph.Nodes[j] = graph.Nodes[j], graph.Nodes[i] })
		rng.Shuffle(len(graph.Roots), func(i, j int) { graph.Roots[i], graph.Roots[j] = graph.Roots[j], graph.Roots[i] })
		rng.Shuffle(len(graph.Dependencies), func(i, j int) {
			graph.Dependencies[i], graph.Dependencies[j] = graph.Dependencies[j], graph.Dependencies[i]
		})
		actual, err := AnalyzeLinkReachability(graph)
		if err != nil || !reflect.DeepEqual(result, actual) {
			t.Fatal("input order changed reachability", actual, err)
		}
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := AnalyzeLinkReachability(graph)
			if err != nil || !reflect.DeepEqual(result, actual) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	result.Roots[0].Reason = "mutated"
	result.Reachable[0] = unused
	result.Causes[0].Reason = "mutated"
	actual, err := AnalyzeLinkReachability(graph)
	if err != nil || reflect.DeepEqual(actual, result) {
		t.Fatal("result alias", err)
	}
	graph.Roots = nil
	empty, err := AnalyzeLinkReachability(graph)
	if err != nil || len(empty.Reachable) != 0 || len(empty.Causes) != 0 {
		t.Fatal("unrooted declarations retained", empty, err)
	}
}

// TestLinkReachabilityFeedsResolution exercises root closure, archive extraction
// and executable import permissions together using producer-supplied metadata.
// This does not claim that source root producers or the driver are wired yet.
// Rules: rules/compiler/linking.md — §§20-22,26-28,34-43.
func TestLinkReachabilityFeedsResolution(t *testing.T) {
	entry, callback := archiveTestSymbol(t, "entry"), archiveTestSymbol(t, "retained-callback")
	foreign := ArchiveSymbol{ForeignProvider: "foreign-library", ForeignName: "call"}
	unused := ArchiveSymbol{ForeignProvider: "unused-library", ForeignName: "call"}
	graph := LinkReachabilityGraph{Scope: "artifact/target-variant", Nodes: []ArchiveSymbol{entry, callback, foreign, unused}, Roots: []LinkRoot{{ID: "entry", Kind: LinkRootExecutable, Symbol: entry, Reason: "physical entry"}}, Dependencies: []LinkDependency{
		{From: entry, To: callback, Reason: "live callback-address contract"},
		{From: callback, To: foreign, Reason: "foreign call"},
	}}
	reachable, err := AnalyzeLinkReachability(graph)
	if err != nil {
		t.Fatal(err)
	}
	request := ArchiveSelectionRequest{Roots: reachable.Reachable, Inputs: []ArchiveLinkUnit{{ID: "main", Definitions: []ArchiveSymbol{entry}}}, Archives: []StaticArchive{{ID: "generated", Members: []ArchiveLinkUnit{{ID: "callback", Definitions: []ArchiveSymbol{callback}, References: []ArchiveSymbol{foreign}}}}}}
	policy := resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: DynamicImport, Provider: "foreign-library"})
	result, err := ResolveArtifactSymbols(policy, request, []DeclaredSymbolImport{
		{Symbol: foreign, Mode: DynamicImport, Provider: "foreign-library"},
		{Symbol: unused, Mode: DynamicImport, Provider: "unused-library"},
	})
	if err != nil || len(result.Resolved) != 3 || len(result.Selection.Members) != 1 || result.Selection.Members[0].Unit.ID != "callback" {
		t.Fatal(result, err)
	}
	for _, symbol := range result.Resolved {
		if symbol.Symbol == unused {
			t.Fatal("unused declaration activated provider")
		}
	}
}

// TestLinkReachabilityValidation rejects incomplete/dangling producer metadata
// instead of treating absent facts as a positive whole-program retention proof.
// Rules: rules/compiler/linking.md — §§34-35,40,64.
func TestLinkReachabilityValidation(t *testing.T) {
	known, missing := archiveTestSymbol(t, "known"), archiveTestSymbol(t, "missing")
	valid := LinkRoot{ID: "root", Kind: LinkRootExecutable, Symbol: known, Reason: "entry"}
	for name, graph := range map[string]LinkReachabilityGraph{
		"scope":                  {},
		"invalid node":           {Scope: "scope", Nodes: []ArchiveSymbol{{}}},
		"duplicate node":         {Scope: "scope", Nodes: []ArchiveSymbol{known, known}},
		"missing root symbol":    {Scope: "scope", Roots: []LinkRoot{valid}},
		"duplicate root":         {Scope: "scope", Nodes: []ArchiveSymbol{known}, Roots: []LinkRoot{valid, valid}},
		"unknown category":       {Scope: "scope", Nodes: []ArchiveSymbol{known}, Roots: []LinkRoot{{ID: "root", Kind: "public", Symbol: known, Reason: "visibility"}}},
		"missing root ID":        {Scope: "scope", Nodes: []ArchiveSymbol{known}, Roots: []LinkRoot{{Kind: LinkRootRuntime, Symbol: known, Reason: "runtime"}}},
		"missing reason":         {Scope: "scope", Nodes: []ArchiveSymbol{known}, Roots: []LinkRoot{{ID: "root", Kind: LinkRootRuntime, Symbol: known}}},
		"dangling dependency":    {Scope: "scope", Nodes: []ArchiveSymbol{known}, Dependencies: []LinkDependency{{From: known, To: missing, Reason: "call"}}},
		"unexplained dependency": {Scope: "scope", Nodes: []ArchiveSymbol{known}, Dependencies: []LinkDependency{{From: known, To: known}}},
	} {
		t.Run(name, func(t *testing.T) {
			result, err := AnalyzeLinkReachability(graph)
			if err == nil || !reflect.DeepEqual(result, LinkReachability{}) {
				t.Fatal(result, err)
			}
		})
	}
	if _, err := AnalyzeLinkReachability(LinkReachabilityGraph{Scope: "empty-scope"}); err != nil {
		t.Fatal(err)
	}
}

// TestLinkReachabilityDeepChain keeps storage/call dependency traversal iterative
// and reconstructible through bounded parent prefixes, even with a back edge.
// Rules: rules/compiler/linking.md — §§34-40,64.
func TestLinkReachabilityDeepChain(t *testing.T) {
	const count = 4000
	graph := LinkReachabilityGraph{Scope: "deep"}
	for i := 0; i < count; i++ {
		graph.Nodes = append(graph.Nodes, archiveTestSymbol(t, fmt.Sprint(i)))
	}
	graph.Roots = []LinkRoot{{ID: "root", Kind: LinkRootShutdown, Symbol: graph.Nodes[0], Reason: "shutdown plan"}}
	for i := 1; i < count; i++ {
		graph.Dependencies = append(graph.Dependencies, LinkDependency{From: graph.Nodes[i-1], To: graph.Nodes[i], Reason: "required support"})
	}
	graph.Dependencies = append(graph.Dependencies, LinkDependency{From: graph.Nodes[count-1], To: graph.Nodes[0], Reason: "cycle"})
	result, err := AnalyzeLinkReachability(graph)
	if err != nil || len(result.Reachable) != count || len(result.Causes) != count {
		t.Fatal(len(result.Reachable), err)
	}
	causes := map[ArchiveSymbol]LinkReachabilityCause{}
	for _, cause := range result.Causes {
		causes[cause.Symbol] = cause
	}
	current := graph.Nodes[count-1]
	for depth := count - 1; depth >= 0; depth-- {
		cause := causes[current]
		if cause.Root != "root" || cause.Depth != depth {
			t.Fatal(cause)
		}
		current = cause.Predecessor
	}
}
