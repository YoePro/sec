package linking

import (
	"context"
	"debug/elf"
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

// retentionMaterializationFixture supplies a live callback contract, its support
// dependency and an unused implementation entity, with explicit target names.
// Rules: rules/compiler/linking.md — §§34-45.
func retentionMaterializationFixture(t *testing.T) (LinkReachabilityGraph, RetentionSymbolBindings) {
	t.Helper()
	root, helper, unused := archiveTestSymbol(t, "callback"), archiveTestSymbol(t, "helper"), archiveTestSymbol(t, "unused")
	graph := LinkReachabilityGraph{Scope: "fixture-artifact", Nodes: []ArchiveSymbol{root, helper, unused}, Roots: []LinkRoot{{ID: "callback-contract", Kind: LinkRootCallback, Symbol: root, Reason: "live foreign callback address contract"}}, Dependencies: []LinkDependency{{From: root, To: helper, Reason: "required helper"}}}
	bindings := RetentionSymbolBindings{Scope: graph.Scope, Environment: "fixture-environment", Model: "fixture-ELF"}
	for _, symbol := range graph.Nodes {
		name, err := MangleNativeSymbol(symbol.Native)
		if err != nil {
			t.Fatal(err)
		}
		bindings.Symbols = append(bindings.Symbols, RetentionSymbolBinding{Symbol: symbol, Name: name.String()})
	}
	return graph, bindings
}

// TestRetentionMaterialization follows canonical liveness rather than binding
// registration order. Unreachable names do not gain retention requirements and
// literal commas/whitespace cannot turn physical names into driver options.
// Rules: rules/compiler/linking.md — §§34-45,59.
func TestRetentionMaterialization(t *testing.T) {
	graph, bindings := retentionMaterializationFixture(t)
	bindings.Symbols[0].Name = "literal,name with whitespace"
	materializer, err := NewRetentionMaterializer(bindings.Environment, "fixture-toolchain", bindings.Model, GNUDriverSectionGC)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := materializer.Materialize(graph, bindings)
	if err != nil || len(baseline.Bindings) != 2 || len(baseline.Arguments) != 5 || baseline.Arguments[0] != "-Wl,--gc-sections" || baseline.Environment != bindings.Environment || baseline.Model != bindings.Model || baseline.Toolchain != "fixture-toolchain" || baseline.Strategy != GNUDriverSectionGC {
		t.Fatal(baseline, err)
	}
	for i, binding := range baseline.Bindings {
		if baseline.Arguments[1+2*i] != "-Xlinker" || baseline.Arguments[2+2*i] != "--undefined="+binding.Name || binding.Symbol == graph.Nodes[2] {
			t.Fatal("physical binding split into options or unused symbol retained", baseline)
		}
	}
	rng := rand.New(rand.NewSource(45))
	for i := 0; i < 40; i++ {
		rng.Shuffle(len(graph.Nodes), func(i, j int) { graph.Nodes[i], graph.Nodes[j] = graph.Nodes[j], graph.Nodes[i] })
		rng.Shuffle(len(bindings.Symbols), func(i, j int) { bindings.Symbols[i], bindings.Symbols[j] = bindings.Symbols[j], bindings.Symbols[i] })
		actual, err := materializer.Materialize(graph, bindings)
		if err != nil || !reflect.DeepEqual(baseline, actual) {
			t.Fatal("registration order changed retention invocation", actual, err)
		}
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := materializer.Materialize(graph, bindings)
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	baseline.Bindings[0].Name = "changed"
	baseline.Arguments[0] = "changed"
	baseline.Reachability.Roots[0].Reason = "changed"
	fresh, err := materializer.Materialize(graph, bindings)
	if err != nil || reflect.DeepEqual(fresh, baseline) || graph.Roots[0].Reason != "live foreign callback address contract" {
		t.Fatal("output aliases producer facts", fresh, err)
	}
	graph.Roots = nil
	empty, err := materializer.Materialize(graph, bindings)
	if err != nil || len(empty.Bindings) != 0 || !reflect.DeepEqual(empty.Arguments, []string{"-Wl,--gc-sections"}) {
		t.Fatal("unrooted binding became live", empty, err)
	}
}

// TestRetentionMaterializationValidation rejects missing/contradictory physical
// evidence and cross-artifact/target/model mappings before enabling GC.
// Rules: rules/compiler/linking.md — §§4,8-11,34-45,52-53.
func TestRetentionMaterializationValidation(t *testing.T) {
	graph, bindings := retentionMaterializationFixture(t)
	for _, test := range []struct {
		environment, toolchain, model string
		strategy                      RetentionStrategy
	}{{"", "tool", "model", GNUDriverSectionGC}, {"env", "", "model", GNUDriverSectionGC}, {"env", "tool", "", GNUDriverSectionGC}, {"env", "tool", "model", ""}, {"env", "tool", "model", "host-default"}} {
		if materializer, err := NewRetentionMaterializer(test.environment, test.toolchain, test.model, test.strategy); err == nil || materializer != (RetentionMaterializer{}) {
			t.Fatal("unsupported policy issued", materializer, err)
		}
	}
	materializer, err := NewRetentionMaterializer(bindings.Environment, "toolchain", bindings.Model, GNUDriverSectionGC)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (RetentionMaterializer{}).Materialize(graph, bindings); err == nil {
		t.Fatal("zero policy accepted")
	}
	for _, change := range []func(*RetentionSymbolBindings){
		func(b *RetentionSymbolBindings) { b.Scope = "another-artifact" },
		func(b *RetentionSymbolBindings) { b.Environment = "another-environment" },
		func(b *RetentionSymbolBindings) { b.Model = "another-model" },
		func(b *RetentionSymbolBindings) { b.Symbols = b.Symbols[:1] },
		func(b *RetentionSymbolBindings) { b.Symbols[0].Name = "" },
		func(b *RetentionSymbolBindings) { b.Symbols[0].Name = "bad\x00name" },
		func(b *RetentionSymbolBindings) { b.Symbols[0].Symbol = ArchiveSymbol{} },
		func(b *RetentionSymbolBindings) { b.Symbols[0].Symbol = archiveTestSymbol(t, "unknown") },
		func(b *RetentionSymbolBindings) { b.Symbols = append(b.Symbols, b.Symbols[0]) },
		func(b *RetentionSymbolBindings) { b.Symbols[1].Name = b.Symbols[0].Name },
	} {
		changed := bindings
		changed.Symbols = append([]RetentionSymbolBinding(nil), bindings.Symbols...)
		change(&changed)
		if result, err := materializer.Materialize(graph, changed); err == nil || !reflect.DeepEqual(result, RetentionInvocation{}) {
			t.Fatal("invalid mapping materialized", result, err)
		}
	}
	// Identical foreign spellings from different providers cannot silently
	// collapse into one physical root without owning disambiguation policy.
	one := ArchiveSymbol{ForeignProvider: "one", ForeignName: "invoke"}
	two := ArchiveSymbol{ForeignProvider: "two", ForeignName: "invoke"}
	graph.Nodes = []ArchiveSymbol{one, two}
	graph.Roots = []LinkRoot{{ID: "one", Kind: LinkRootPlatform, Symbol: one, Reason: "platform requirement"}, {ID: "two", Kind: LinkRootPlatform, Symbol: two, Reason: "platform requirement"}}
	graph.Dependencies = nil
	bindings.Symbols = []RetentionSymbolBinding{{Symbol: one, Name: "invoke"}, {Symbol: two, Name: "invoke"}}
	if _, err := materializer.Materialize(graph, bindings); err == nil {
		t.Fatal("ambiguous physical foreign name accepted")
	}
	bindings.Symbols[1].Name = "provider-two-invoke"
	if result, err := materializer.Materialize(graph, bindings); err != nil || len(result.Bindings) != 2 {
		t.Fatal("explicit foreign disambiguation lost", result, err)
	}
}

// observeRetentionELF reads independently produced symbol tables for fixture
// obligations only; unrelated runtime/entry symbols stay outside this scope.
// Rules: rules/compiler/linking.md — §§44-45,50-51.
func observeRetentionELF(t *testing.T, path string, bindings RetentionSymbolBindings) LinkRetentionObservation {
	t.Helper()
	file, err := elf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	symbols, err := file.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, symbol := range symbols {
		names[symbol.Name] = true
	}
	observation := LinkRetentionObservation{Scope: bindings.Scope}
	for _, binding := range bindings.Symbols {
		if names[binding.Name] {
			observation.Symbols = append(observation.Symbols, binding.Symbol)
		}
	}
	return observation
}

// TestRetentionSectionGCClang proves callback/helper/static-storage survival
// under actual ELF section GC while an unused function is stripped. The baseline
// drops these obligations; independent artifact observation detects the loss.
// This fixture verifies transport, not registered-target or Sec ABI support.
// Rules: rules/compiler/linking.md — §§42,44-45,50-51,58.
func TestRetentionSectionGCClang(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture explicitly selects GNU-compatible ELF section GC")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed")
	}
	graph, bindings := retentionMaterializationFixture(t)
	callback, helper, unused := bindings.Symbols[0].Name, bindings.Symbols[1].Name, bindings.Symbols[2].Name
	storage := archiveTestSymbol(t, "shutdown-storage")
	storageName, err := MangleNativeSymbol(storage.Native)
	if err != nil {
		t.Fatal(err)
	}
	graph.Nodes = append(graph.Nodes, storage)
	graph.Roots = append(graph.Roots, LinkRoot{ID: "shutdown-storage", Kind: LinkRootStaticStorage, Symbol: storage, Reason: "storage required during shutdown"})
	bindings.Symbols = append(bindings.Symbols, RetentionSymbolBinding{Symbol: storage, Name: storageName.String()})
	directory := t.TempDir()
	source, object, program := filepath.Join(directory, "fixture.c"), filepath.Join(directory, "fixture.o"), filepath.Join(directory, "program")
	code := "int " + helper + "(void) { return 7; }\nint " + callback + "(void) { return " + helper + "(); }\nint " + unused + "(void) { return 8; }\nint " + storageName.String() + " = 11;\nint main(void) { return 0; }\n"
	if err := os.WriteFile(source, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: object, Arguments: []string{"-O0", "-ffunction-sections", "-fdata-sections", "-c", source}}); err != nil {
		t.Fatal(err)
	}
	if observation := observeRetentionELF(t, object, bindings); len(observation.Symbols) != 4 {
		t.Fatal("fixture did not emit all code/storage before linking", observation)
	}
	if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: program, Arguments: []string{object, "-Wl,--gc-sections"}}); err != nil {
		t.Fatal(err)
	}
	baseline := observeRetentionELF(t, program, bindings)
	var failure *LinkRetentionError
	if err := ValidateLinkRetention(graph, baseline); len(baseline.Symbols) != 0 || !errors.As(err, &failure) || len(failure.Missing) != 3 {
		t.Fatal("baseline did not reproduce required callback loss", baseline, err)
	}
	materializer, err := NewRetentionMaterializer(bindings.Environment, "fixture-gnu-driver", bindings.Model, GNUDriverSectionGC)
	if err != nil {
		t.Fatal(err)
	}
	invocation, err := materializer.Materialize(graph, bindings)
	if err != nil {
		t.Fatal(err)
	}
	for _, transport := range []ResponseFileStyle{"", GNUResponseFile} {
		arguments := append([]string{object}, invocation.Arguments...)
		if err := RunDriver(context.Background(), DriverRequest{Tool: clang, Target: "fixture-gnu", Output: program, Arguments: arguments, ResponseFile: transport}); err != nil {
			t.Fatal(err)
		}
		observed := observeRetentionELF(t, program, bindings)
		if err := ValidateLinkRetention(graph, observed); err != nil || len(observed.Symbols) != 3 {
			t.Fatal("required symbols lost or unused function retained", observed, err)
		}
		if err := exec.Command(program).Run(); err != nil {
			t.Fatal("retention-materialized program failed", transport, err)
		}
	}
}
