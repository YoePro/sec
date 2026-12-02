package linking

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
)

// foreignReferenceFixture separates an entry, a private foreign caller and two
// provider-qualified declarations with the same spelling. Only an explicit use
// of the caller can activate its foreign requirement.
// Rules: rules/compiler/linking.md — §§11,34-41.
func foreignReferenceFixture(t *testing.T) (LinkReachabilityGraph, []DeclaredSymbolImport) {
	t.Helper()
	entry, caller := archiveTestSymbol(t, "entry"), archiveTestSymbol(t, "foreign-caller")
	one := ArchiveSymbol{ForeignProvider: "one", ForeignName: "invoke"}
	two := ArchiveSymbol{ForeignProvider: "two", ForeignName: "invoke"}
	graph := LinkReachabilityGraph{
		Scope: "fixture-artifact", Nodes: []ArchiveSymbol{entry, caller, one, two},
		Roots:        []LinkRoot{{ID: "entry-contract", Kind: LinkRootExecutable, Symbol: entry, Reason: "entry contract"}},
		Dependencies: []LinkDependency{{From: caller, To: one, Reason: "foreign address use"}},
	}
	declarations := []DeclaredSymbolImport{
		{Symbol: one, Mode: DynamicImport, Provider: "one", RequiredVersions: ImportVersionRequirements{Environment: "fixture-environment", Symbol: LinkVersionConstraint{Scheme: "fixture-symbol-version", Expression: "API_7"}}},
		{Symbol: two, Mode: DynamicImport, Provider: "two"},
	}
	return graph, declarations
}

// TestForeignReferenceActivation connects root closure to the existing artifact
// resolver: unused declarations do not require permission, whereas reachable
// references require exact provider/mode permission and preserve version duties.
// Rules: rules/compiler/linking.md — §§20-22,33-41,64.
func TestForeignReferenceActivation(t *testing.T) {
	graph, declarations := foreignReferenceFixture(t)
	denied := resolutionTestPolicy(t, OutputExecutable, false)
	unused, err := CollectForeignReferenceRequirements(graph)
	if err != nil || len(unused.Symbols) != 0 || len(unused.Reachability.Reachable) != 1 {
		t.Fatal(unused, err)
	}
	if resolved, err := ResolveArtifactSymbols(denied, ArchiveSelectionRequest{Roots: unused.Symbols}, declarations); err != nil || len(resolved.Resolved) != 0 || len(resolved.Selection.Requirements) != 0 {
		t.Fatal("declaration or dead caller activated an import", resolved, err)
	}
	graph.Dependencies = append(graph.Dependencies,
		LinkDependency{From: graph.Nodes[0], To: graph.Nodes[1], Reason: "live callable address"},
		LinkDependency{From: graph.Nodes[1], To: graph.Nodes[0], Reason: "recursive call"})
	live, err := CollectForeignReferenceRequirements(graph)
	if err != nil || !reflect.DeepEqual(live.Symbols, []ArchiveSymbol{declarations[0].Symbol}) {
		t.Fatal("missing live reference or provider identities collapsed", live, err)
	}
	var cause LinkReachabilityCause
	for _, candidate := range live.Reachability.Causes {
		if candidate.Symbol == live.Symbols[0] {
			cause = candidate
		}
	}
	if cause.Root != "entry-contract" || cause.Depth != 2 || cause.Predecessor != graph.Nodes[1] || cause.Reason != "foreign address use" {
		t.Fatal("lost actual root/use provenance", cause)
	}
	var failure *ArtifactSymbolResolutionError
	if _, err := ResolveArtifactSymbols(denied, ArchiveSelectionRequest{Roots: live.Symbols}, declarations); !errors.As(err, &failure) || len(failure.DeniedImports) != 1 || failure.DeniedImports[0].Import != declarations[0] {
		t.Fatal("live denied provider/version requirement lost", err)
	}
	if _, err := ResolveArtifactSymbols(denied, ArchiveSelectionRequest{Roots: live.Symbols}, nil); !errors.As(err, &failure) || len(failure.Missing) != 1 || failure.Missing[0].Symbol != declarations[0].Symbol {
		t.Fatal("undeclared live reference accepted", err)
	}
	for _, mode := range []SymbolResolutionMode{DynamicImport, PlatformProvided} {
		imports := append([]DeclaredSymbolImport(nil), declarations...)
		imports[0].Mode = mode
		policy := resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: mode, Provider: "one"})
		resolved, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{Roots: live.Symbols}, imports)
		if err != nil || len(resolved.Resolved) != 1 || resolved.Resolved[0].Mode != mode || resolved.Resolved[0].RequiredVersions != declarations[0].RequiredVersions {
			t.Fatal("lost exact permitted route or version duties", resolved, err)
		}
	}
	// Foreign identity does not require dynamic linkage: the same obligation
	// can select a static provider member without any import permission.
	request := ArchiveSelectionRequest{Roots: live.Symbols, Archives: []StaticArchive{{ID: "provider-one", Members: []ArchiveLinkUnit{{ID: "foreign-definition", Definitions: live.Symbols}}}}}
	resolved, err := ResolveArtifactSymbols(denied, request, nil)
	if err != nil || len(resolved.Selection.Members) != 1 || len(resolved.Resolved) != 1 || resolved.Resolved[0].Mode != StaticDefinition {
		t.Fatal("foreign reference forced dynamic linkage", resolved, err)
	}
}

// TestForeignReferenceContractsAndSnapshots covers direct ABI roots without a
// Sec caller, deterministic projection, detached evidence and concurrent reuse.
// Rules: rules/compiler/linking.md — §§34-41,59,64.
func TestForeignReferenceContractsAndSnapshots(t *testing.T) {
	graph, declarations := foreignReferenceFixture(t)
	graph.Roots = append(graph.Roots, LinkRoot{ID: "abi-contract", Kind: LinkRootRuntime, Symbol: declarations[1].Symbol, Reason: "retained runtime ABI contract"})
	graph.Dependencies = append(graph.Dependencies, LinkDependency{From: graph.Nodes[0], To: graph.Nodes[1], Reason: "call"})
	baseline, err := CollectForeignReferenceRequirements(graph)
	if err != nil || len(baseline.Symbols) != 2 {
		t.Fatal(baseline, err)
	}
	rng := rand.New(rand.NewSource(41))
	for i := 0; i < 40; i++ {
		rng.Shuffle(len(graph.Nodes), func(i, j int) { graph.Nodes[i], graph.Nodes[j] = graph.Nodes[j], graph.Nodes[i] })
		rng.Shuffle(len(graph.Roots), func(i, j int) { graph.Roots[i], graph.Roots[j] = graph.Roots[j], graph.Roots[i] })
		rng.Shuffle(len(graph.Dependencies), func(i, j int) {
			graph.Dependencies[i], graph.Dependencies[j] = graph.Dependencies[j], graph.Dependencies[i]
		})
		actual, err := CollectForeignReferenceRequirements(graph)
		if err != nil || !reflect.DeepEqual(actual, baseline) {
			t.Fatal("producer order changed requirements", actual, err)
		}
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := CollectForeignReferenceRequirements(graph)
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	baseline.Symbols[0] = ArchiveSymbol{}
	baseline.Reachability.Roots[0].Reason = "mutated"
	baseline.Reachability.Causes[0].Reason = "mutated"
	fresh, err := CollectForeignReferenceRequirements(graph)
	if err != nil || fresh.Symbols[0] == (ArchiveSymbol{}) || reflect.DeepEqual(fresh, baseline) {
		t.Fatal("result aliases reusable producer or liveness facts", fresh, err)
	}
	graph.Roots = nil
	empty, err := CollectForeignReferenceRequirements(graph)
	if err != nil || len(empty.Symbols) != 0 || len(empty.Reachability.Reachable) != 0 {
		t.Fatal("edges alone created imports", empty, err)
	}
	graph.Dependencies[0].To = ArchiveSymbol{ForeignProvider: "unknown", ForeignName: "invoke"}
	if invalid, err := CollectForeignReferenceRequirements(graph); err == nil || !reflect.DeepEqual(invalid, ForeignReferenceRequirements{}) {
		t.Fatal("unrooted malformed metadata escaped validation", invalid, err)
	}
}

// TestForeignReferenceDeadStrippingClang reproduces an unresolved foreign call
// in an unused function. GC can remove it without a provider; retaining its
// caller requires the provider. This tests ELF transport, not Sec ABI support.
// Rules: rules/compiler/linking.md — §§21,34-41,44-45,64.
func TestForeignReferenceDeadStrippingClang(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture explicitly selects GNU-compatible ELF section GC")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed")
	}
	graph, declarations := foreignReferenceFixture(t)
	directory := t.TempDir()
	source, object, provider, program := filepath.Join(directory, "caller.c"), filepath.Join(directory, "caller.o"), filepath.Join(directory, "provider.c"), filepath.Join(directory, "program")
	for path, code := range map[string]string{
		source:   "extern int invoke(void);\nint unused_caller(void) { return invoke(); }\nint main(void) { return 0; }\n",
		provider: "int invoke(void) { return 7; }\n",
	} {
		if err := os.WriteFile(path, []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "fixture-gnu", Output: object, Arguments: []string{"-O0", "-ffunction-sections", "-c", source}}); err != nil {
		t.Fatal(err)
	}
	dead, err := CollectForeignReferenceRequirements(graph)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveArtifactSymbols(resolutionTestPolicy(t, OutputExecutable, false), ArchiveSelectionRequest{Roots: dead.Symbols}, declarations); err != nil {
		t.Fatal(err)
	}
	for _, transport := range []ResponseFileStyle{"", GNUResponseFile} {
		if err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "fixture-gnu", Output: program, Arguments: []string{object, "-Wl,--gc-sections"}, ResponseFile: transport}); err != nil {
			t.Fatal("dead foreign reference incorrectly required provider", err)
		}
		if err := exec.Command(program).Run(); err != nil {
			t.Fatal(err)
		}
	}
	graph.Dependencies = append(graph.Dependencies, LinkDependency{From: graph.Nodes[0], To: graph.Nodes[1], Reason: "retained callable address"})
	live, err := CollectForeignReferenceRequirements(graph)
	if err != nil || len(live.Symbols) != 1 {
		t.Fatal(live, err)
	}
	var failure *Failure
	liveArguments := []string{object, "-Wl,--gc-sections", "-Xlinker", "--undefined=unused_caller"}
	if err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "fixture-gnu", Output: program, Arguments: liveArguments}); !errors.As(err, &failure) || failure.Class != LinkResolutionFailure {
		t.Fatal("retained foreign reference did not require provider", err)
	}
	if err := exec.Command(program).Run(); err != nil {
		t.Fatal("failed relink replaced last good program", err)
	}
	// Supply a concrete static definition for the same canonical requirement.
	request := ArchiveSelectionRequest{Roots: live.Symbols, Inputs: []ArchiveLinkUnit{{ID: "provider", Definitions: live.Symbols}}}
	if _, err := ResolveArtifactSymbols(resolutionTestPolicy(t, OutputExecutable, false), request, nil); err != nil {
		t.Fatal(err)
	}
	if err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "fixture-gnu", Output: program, Arguments: append(liveArguments, provider)}); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(program).Run(); err != nil {
		t.Fatal(err)
	}
}
