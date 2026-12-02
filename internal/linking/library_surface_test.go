package linking

import (
	"context"
	"debug/elf"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// TestLibrarySurfaceRoots preserves explicit binary entries without internal
// callers and retains pre-existing lifecycle roots. Other declarations, even
// potentially public ones, are not automatically promoted into the surface.
// Rules: rules/compiler/linking.md — §§35-36,38,46.
func TestLibrarySurfaceRoots(t *testing.T) {
	entry, helper, unused, shutdown := archiveTestSymbol(t, "entry"), archiveTestSymbol(t, "helper"), archiveTestSymbol(t, "unused-public"), archiveTestSymbol(t, "shutdown")
	graph := LinkReachabilityGraph{Scope: "library/variant", Nodes: []ArchiveSymbol{entry, helper, unused, shutdown}, Roots: []LinkRoot{{ID: "shutdown", Kind: LinkRootShutdown, Symbol: shutdown, Reason: "required shutdown facility"}}, Dependencies: []LinkDependency{{From: entry, To: helper, Reason: "required support"}}}
	for _, kind := range []OutputArtifactKind{OutputStaticLibrary, OutputSharedLibrary} {
		surface := LibraryBinarySurface{ID: "binary-surface", Scope: graph.Scope, Kind: kind, Origin: "artifact-contract", Entries: []ArchiveSymbol{entry, entry}}
		baseline, err := ResolveLibrarySurface(graph, surface)
		if err != nil || len(baseline.Surface.Entries) != 1 || baseline.Surface.Entries[0] != entry || len(baseline.Reachability.Reachable) != 3 || len(baseline.Reachability.Roots) != 2 {
			t.Fatal(baseline, err)
		}
		for _, cause := range baseline.Reachability.Causes {
			if cause.Symbol == unused {
				t.Fatal("declaration existence implied binary surface")
			}
			if cause.Symbol == entry && cause.Depth != 0 {
				t.Fatal("library entry required an internal caller", cause)
			}
		}
		augmented := graph
		augmented.Roots = append([]LinkRoot(nil), baseline.Reachability.Roots...)
		again, err := ResolveLibrarySurface(augmented, surface)
		if err != nil || !reflect.DeepEqual(baseline, again) {
			t.Fatal("repeated explicit surface was not idempotent", again, err)
		}
		rng := rand.New(rand.NewSource(46))
		for i := 0; i < 40; i++ {
			rng.Shuffle(len(graph.Nodes), func(i, j int) { graph.Nodes[i], graph.Nodes[j] = graph.Nodes[j], graph.Nodes[i] })
			actual, err := ResolveLibrarySurface(graph, surface)
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Fatal("node ordering changed surface requirements", actual, err)
			}
		}
		var group sync.WaitGroup
		for i := 0; i < 16; i++ {
			group.Add(1)
			go func() {
				defer group.Done()
				actual, err := ResolveLibrarySurface(graph, surface)
				if err != nil || !reflect.DeepEqual(actual, baseline) {
					t.Error(actual, err)
				}
			}()
		}
		group.Wait()
		baseline.Surface.Entries[0] = unused
		baseline.Reachability.Roots[0].Reason = "mutated"
		fresh, err := ResolveLibrarySurface(graph, surface)
		if err != nil || reflect.DeepEqual(fresh, baseline) || surface.Entries[0] != entry || graph.Roots[0].Reason != "required shutdown facility" {
			t.Fatal("result aliases surface/graph input", fresh, err)
		}
		surface.Entries = nil
		empty, err := ResolveLibrarySurface(graph, surface)
		if err != nil || len(empty.Reachability.Roots) != 1 || len(empty.Reachability.Reachable) != 1 || empty.Reachability.Reachable[0] != shutdown {
			t.Fatal("empty surface inferred public roots or lost lifecycle roots", empty, err)
		}
	}
}

// TestLibrarySurfaceValidation requires the declared binary artifact contract
// rather than accepting unresolved, cross-artifact or executable surfaces.
// Rules: rules/compiler/linking.md — §§34-36,46.
func TestLibrarySurfaceValidation(t *testing.T) {
	entry := archiveTestSymbol(t, "entry")
	graph := LinkReachabilityGraph{Scope: "library", Nodes: []ArchiveSymbol{entry}}
	valid := LibraryBinarySurface{ID: "surface", Scope: graph.Scope, Kind: OutputStaticLibrary, Origin: "artifact-contract", Entries: []ArchiveSymbol{entry}}
	for _, change := range []func(*LibraryBinarySurface){
		func(s *LibraryBinarySurface) { s.ID = "" },
		func(s *LibraryBinarySurface) { s.Origin = "" },
		func(s *LibraryBinarySurface) { s.Scope = "another-artifact" },
		func(s *LibraryBinarySurface) { s.Kind = OutputExecutable },
		func(s *LibraryBinarySurface) { s.Kind = OutputObject },
		func(s *LibraryBinarySurface) { s.Entries = []ArchiveSymbol{{}} },
		func(s *LibraryBinarySurface) { s.Entries = []ArchiveSymbol{archiveTestSymbol(t, "absent")} },
	} {
		surface := valid
		change(&surface)
		if result, err := ResolveLibrarySurface(graph, surface); err == nil || !reflect.DeepEqual(result, ResolvedLibrarySurface{}) {
			t.Fatal("invalid library contract accepted", result, err)
		}
	}
	resolved, err := ResolveLibrarySurface(graph, valid)
	if err != nil {
		t.Fatal(err)
	}
	conflict := resolved.Reachability.Roots[0]
	conflict.Kind = LinkRootRuntime
	graph.Roots = []LinkRoot{conflict}
	if _, err := ResolveLibrarySurface(graph, valid); err == nil {
		t.Fatal("contradictory existing surface-root metadata accepted")
	}
	graph.Roots = nil
	seen := map[LinkRootIdentity]bool{}
	for _, pair := range [][2]string{{"a", "bc"}, {"ab", "c"}, {"a|b", "c"}, {"a", "b|c"}} {
		surface := valid
		surface.ID, surface.Origin = LibrarySurfaceIdentity(pair[0]), pair[1]
		result, err := ResolveLibrarySurface(graph, surface)
		if err != nil || seen[result.Reachability.Roots[0].ID] {
			t.Fatal("root requirement identity framing collision", result, err)
		}
		seen[result.Reachability.Roots[0].ID] = true
	}
}

// TestLibrarySurfaceClang consumes explicit library roots in static archive
// extraction and shared-library section retention, then links/runs a separate
// external consumer. C fixture visibility is explicit, not Sec C-export syntax
// or evidence that registered target/ABI producers and LinkPlan are integrated.
// Rules: rules/compiler/linking.md — §§26-27,35-36,44-46.
func TestLibrarySurfaceClang(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture explicitly selects GNU-compatible ELF library tooling")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed")
	}
	ar, err := exec.LookPath("ar")
	if err != nil {
		t.Skip("ar not installed")
	}
	entry, helper, unused := archiveTestSymbol(t, "library-entry"), archiveTestSymbol(t, "library-helper"), archiveTestSymbol(t, "library-unused")
	graph := LinkReachabilityGraph{Scope: "library-artifact", Nodes: []ArchiveSymbol{entry, helper, unused}, Dependencies: []LinkDependency{{From: entry, To: helper, Reason: "required implementation"}}}
	bindings := RetentionSymbolBindings{Scope: graph.Scope, Environment: "fixture-environment", Model: "fixture-ELF"}
	for _, symbol := range graph.Nodes {
		name, err := MangleNativeSymbol(symbol.Native)
		if err != nil {
			t.Fatal(err)
		}
		bindings.Symbols = append(bindings.Symbols, RetentionSymbolBinding{Symbol: symbol, Name: name.String()})
	}
	entryName, helperName, unusedName := bindings.Symbols[0].Name, bindings.Symbols[1].Name, bindings.Symbols[2].Name
	directory := t.TempDir()
	objects := map[LinkUnitIdentity]string{}
	for _, source := range []struct {
		id   LinkUnitIdentity
		code string
	}{
		{"entry", "extern int " + helperName + "(void); int " + entryName + "(void) { return " + helperName + "(); }"},
		{"helper", "__attribute__((visibility(\"hidden\"))) int " + helperName + "(void) { return 7; }"},
		{"unused", "__attribute__((visibility(\"hidden\"))) int " + unusedName + "(void) { return 99; }"},
	} {
		path := filepath.Join(directory, string(source.id)+".c")
		object := filepath.Join(directory, string(source.id)+".o")
		if err := os.WriteFile(path, []byte(source.code), 0600); err != nil {
			t.Fatal(err)
		}
		if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: object, Arguments: []string{"-O0", "-fPIC", "-ffunction-sections", "-c", path}}); err != nil {
			t.Fatal(err)
		}
		objects[source.id] = object
	}
	consumer := filepath.Join(directory, "consumer.c")
	if err := os.WriteFile(consumer, []byte("extern int "+entryName+"(void); int main(void) { return "+entryName+"() == 7 ? 0 : 1; }"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := StaticArchive{ID: "library", Members: []ArchiveLinkUnit{
		{ID: "entry", Definitions: []ArchiveSymbol{entry}, References: []ArchiveSymbol{helper}},
		{ID: "helper", Definitions: []ArchiveSymbol{helper}},
		{ID: "unused", Definitions: []ArchiveSymbol{unused}},
	}}
	if selected, err := SelectArchiveMembers(ArchiveSelectionRequest{Archives: []StaticArchive{archive}}); err != nil || len(selected.Members) != 0 {
		t.Fatal("unrooted definitions were selected without a binary contract", selected, err)
	}
	for _, kind := range []OutputArtifactKind{OutputStaticLibrary, OutputSharedLibrary} {
		t.Run(string(kind), func(t *testing.T) {
			resolved, err := ResolveLibrarySurface(graph, LibraryBinarySurface{ID: "library-surface", Scope: graph.Scope, Kind: kind, Origin: "declared-binary-contract", Entries: []ArchiveSymbol{entry}})
			if err != nil || len(resolved.Reachability.Reachable) != 2 {
				t.Fatal(resolved, err)
			}
			libraryGraph := graph
			libraryGraph.Roots = resolved.Reachability.Roots
			library := filepath.Join(directory, "library.a")
			if kind == OutputStaticLibrary {
				selected, err := ResolveArtifactSymbols(resolutionTestPolicy(t, kind, true), ArchiveSelectionRequest{Roots: resolved.Reachability.Reachable, Archives: []StaticArchive{archive}}, nil)
				if err != nil || len(selected.Selection.Members) != 2 {
					t.Fatal("surface did not retain archive entries/support", selected, err)
				}
				arguments := []string{"rcs", library}
				for _, member := range selected.Selection.Members {
					arguments = append(arguments, objects[member.Unit.ID])
				}
				if output, err := exec.Command(ar, arguments...).CombinedOutput(); err != nil {
					t.Fatalf("archive fixture: %v: %s", err, output)
				}
				if output, err := exec.Command(ar, "t", library).CombinedOutput(); err != nil || strings.Contains(string(output), "unused.o") {
					t.Fatalf("private unused member retained: %v: %s", err, output)
				}
			} else {
				library = filepath.Join(directory, "library.so")
				materializer, err := NewRetentionMaterializer(bindings.Environment, "fixture-gnu-driver", bindings.Model, GNUDriverSectionGC)
				if err != nil {
					t.Fatal(err)
				}
				retention, err := materializer.Materialize(libraryGraph, bindings)
				if err != nil {
					t.Fatal(err)
				}
				arguments := append([]string{"-shared", objects["entry"], objects["helper"], objects["unused"]}, retention.Arguments...)
				if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: library, Arguments: arguments}); err != nil {
					t.Fatal(err)
				}
				observed := observeRetentionELF(t, library, bindings)
				if err := ValidateLinkRetention(libraryGraph, observed); err != nil || len(observed.Symbols) != 2 {
					t.Fatal("library surface lost or unused implementation retained", observed, err)
				}
				file, err := elf.Open(library)
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				exports, err := file.DynamicSymbols()
				if err != nil {
					t.Fatal(err)
				}
				foundEntry := false
				for _, symbol := range exports {
					if symbol.Name == helperName || symbol.Name == unusedName {
						t.Fatal("private fixture implementation leaked into binary surface", symbol)
					}
					foundEntry = foundEntry || symbol.Name == entryName
				}
				if !foundEntry {
					t.Fatal("declared binary entry not consumable")
				}
			}
			program := filepath.Join(directory, "consumer-"+string(kind))
			if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: program, Arguments: []string{consumer, library}}); err != nil {
				t.Fatal("external consumer could not link", err)
			}
			if err := exec.Command(program).Run(); err != nil {
				t.Fatal("external consumer failed", err)
			}
		})
	}
}
