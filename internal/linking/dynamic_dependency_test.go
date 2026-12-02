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
	"slices"
	"sync"
	"testing"
)

// dynamicDependencyFixture supplies explicit logical, provider, loader and tool
// path identities. The misleading .a extension must never imply extraction.
// Rules: rules/compiler/linking.md — §§6-7,30-33.
func dynamicDependencyFixture(t *testing.T) (NativeDependencySelectionRequest, []DynamicDependencyRealization, []DeclaredSymbolImport) {
	t.Helper()
	request := NativeDependencySelectionRequest{Environment: "fixture-environment", Dependency: "logical-library", Candidates: []NativeDependencyCandidate{{ID: "qualified-realization", Provider: "canonical-provider", Origins: []string{"binding-requirement"}}}}
	realizations := []DynamicDependencyRealization{{Environment: request.Environment, Candidate: "qualified-realization", Provider: "canonical-provider", Kind: DynamicSharedLibrary, LoaderIdentity: "target-loader-provider", Path: filepath.Join(t.TempDir(), "not-a-static-archive.a")}}
	imports := []DeclaredSymbolImport{{Symbol: ArchiveSymbol{ForeignProvider: "canonical-provider", ForeignName: "invoke"}, Mode: DynamicImport, Provider: "canonical-provider", RequiredVersions: ImportVersionRequirements{Environment: request.Environment, Provider: LinkVersionConstraint{Scheme: "target-provider-version", Expression: "release >= 7"}, Symbol: LinkVersionConstraint{Scheme: "target-symbol-version", Expression: "API_2"}}}}
	return request, realizations, imports
}

// TestDynamicDependencyRealizations keeps target realizations separate from the
// logical contract and retains provider/symbol version obligations on every
// output kind. Import libraries and frameworks never enter archive extraction.
// Rules: rules/compiler/linking.md — §§6-7,16,20-22,30-33.
func TestDynamicDependencyRealizations(t *testing.T) {
	request, realizations, imports := dynamicDependencyFixture(t)
	for _, kind := range []DynamicDependencyRealizationKind{DynamicSharedLibrary, DynamicImportLibrary, DynamicFramework} {
		for _, output := range []OutputArtifactKind{OutputExecutable, OutputObject, OutputStaticLibrary, OutputSharedLibrary} {
			realizations[0].Kind = kind
			policy := resolutionTestPolicy(t, output, false, SymbolImportPermission{Mode: DynamicImport, Provider: "canonical-provider"})
			result, err := ResolveDynamicDependency(policy, request, realizations, imports)
			if err != nil || result.Selection.Dependency != request.Dependency || result.Selection.Selected.Provider != "canonical-provider" || result.Realization != realizations[0] || len(result.Resolution.Resolved) != 1 || len(result.Resolution.Selection.Members) != 0 || len(result.Resolution.Provided) != 0 || result.Resolution.Output != output {
				t.Fatal("physical realization changed logical provider semantics", result, err)
			}
			resolved := result.Resolution.Resolved[0]
			if resolved.Mode != DynamicImport || resolved.Provider != imports[0].Provider || resolved.Symbol != imports[0].Symbol || resolved.RequiredVersions != imports[0].RequiredVersions || len(resolved.Units) != 0 {
				t.Fatal("provider relationship became archive extraction or lost version duties", resolved)
			}
		}
	}
	// An explicitly selected dependency is not itself a symbol use or ABI root.
	empty, err := ResolveDynamicDependency(resolutionTestPolicy(t, OutputExecutable, false), request, realizations, nil)
	if err != nil || len(empty.Resolution.Resolved) != 0 || len(empty.Resolution.Selection.Requirements) != 0 {
		t.Fatal("dependency metadata invented a live import", empty, err)
	}
	var denied *ArtifactSymbolResolutionError
	if _, err := ResolveDynamicDependency(resolutionTestPolicy(t, OutputExecutable, false), request, realizations, imports); !errors.As(err, &denied) || len(denied.DeniedImports) != 1 || denied.DeniedImports[0].Import != imports[0] {
		t.Fatal("dynamic realization granted import permission", err)
	}
}

// TestDynamicDependencySelection reuses owning-rule selection rather than path
// or candidate ordering. Results retain all origins and are detached/concurrent.
// Rules: rules/compiler/linking.md — §§6-7,30-32,54-55,59,65.
func TestDynamicDependencySelection(t *testing.T) {
	request, realizations, imports := dynamicDependencyFixture(t)
	otherImport := imports[0]
	otherImport.Symbol = archiveTestSymbol(t, "native-dynamic-provider-helper")
	otherImport.RequiredVersions.Symbol.Expression = "NATIVE_API_3"
	imports = append(imports, otherImport, imports[0])
	request.Candidates = append(request.Candidates, NativeDependencyCandidate{ID: "another-realization", Provider: "another-provider", Origins: []string{"package-requirement"}})
	other := realizations[0]
	other.Candidate, other.Provider, other.LoaderIdentity = "another-realization", "another-provider", "different-loader-provider"
	realizations = append(realizations, other)
	policy := resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: DynamicImport, Provider: "canonical-provider"})
	var ambiguous *NativeDependencyResolutionError
	if _, err := ResolveDynamicDependency(policy, request, realizations, imports); !errors.As(err, &ambiguous) || len(ambiguous.Candidates) != 2 {
		t.Fatal("physical path chose a provider", err)
	}
	request.Choice = NativeDependencyChoice{Environment: request.Environment, Dependency: request.Dependency, Candidate: "qualified-realization", Rule: "canonical-binding-selection"}
	baseline, err := ResolveDynamicDependency(policy, request, realizations, imports)
	if err != nil || baseline.Selection.Rule != request.Choice.Rule {
		t.Fatal(baseline, err)
	}
	rng := rand.New(rand.NewSource(30))
	for i := 0; i < 40; i++ {
		rng.Shuffle(len(request.Candidates), func(i, j int) {
			request.Candidates[i], request.Candidates[j] = request.Candidates[j], request.Candidates[i]
		})
		rng.Shuffle(len(realizations), func(i, j int) { realizations[i], realizations[j] = realizations[j], realizations[i] })
		rng.Shuffle(len(imports), func(i, j int) { imports[i], imports[j] = imports[j], imports[i] })
		actual, err := ResolveDynamicDependency(policy, request, realizations, imports)
		if err != nil || !reflect.DeepEqual(actual, baseline) {
			t.Fatal("producer order changed dynamic relationship", actual, err)
		}
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := ResolveDynamicDependency(policy, request, realizations, imports)
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	baseline.Selection.Selected.Origins[0] = "mutated"
	baseline.Selection.Candidates[0].Origins[0] = "mutated"
	baseline.Resolution.Resolved[0].RequiredVersions.Symbol.Expression = "mutated"
	fresh, err := ResolveDynamicDependency(policy, request, realizations, imports)
	if err != nil || reflect.DeepEqual(fresh, baseline) || len(fresh.Resolution.Resolved) != 2 || fresh.Resolution.Resolved[0].RequiredVersions.Symbol.Expression == "mutated" {
		t.Fatal("output aliases producer facts", fresh, err)
	}
}

// TestDynamicDependencyValidation refuses missing/contradictory scoped provider
// facts, duplicate realizations and route changes before any tool invocation.
// Rules: rules/compiler/linking.md — §§4,6-7,20-21,30-33,54-55,66.
func TestDynamicDependencyValidation(t *testing.T) {
	request, realizations, imports := dynamicDependencyFixture(t)
	policy := resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: DynamicImport, Provider: "canonical-provider"})
	if _, err := ResolveDynamicDependency(SymbolResolutionPolicy{}, request, realizations, imports); err == nil {
		t.Fatal("unresolved policy accepted")
	}
	other := request
	other.Environment = "different-target-variant"
	if _, err := ResolveDynamicDependency(policy, other, realizations, imports); err == nil {
		t.Fatal("cross-variant dependency accepted")
	}
	for name, changed := range map[string][]DynamicDependencyRealization{
		"missing selected": nil,
		"duplicate":        {realizations[0], realizations[0]},
	} {
		t.Run(name, func(t *testing.T) {
			if result, err := ResolveDynamicDependency(policy, request, changed, imports); err == nil || !reflect.DeepEqual(result, DynamicDependency{}) {
				t.Fatal(result, err)
			}
		})
	}
	for _, change := range []func(*DynamicDependencyRealization){
		func(r *DynamicDependencyRealization) { r.Environment = "other" },
		func(r *DynamicDependencyRealization) { r.Candidate = "unknown" },
		func(r *DynamicDependencyRealization) { r.Provider = "other" },
		func(r *DynamicDependencyRealization) { r.Kind = "static-archive" },
		func(r *DynamicDependencyRealization) { r.LoaderIdentity = "" },
		func(r *DynamicDependencyRealization) { r.LoaderIdentity = "bad\x00loader" },
		func(r *DynamicDependencyRealization) { r.Path = "relative-library" },
		func(r *DynamicDependencyRealization) { r.Path += "\x00" },
	} {
		changed := []DynamicDependencyRealization{realizations[0]}
		change(&changed[0])
		if result, err := ResolveDynamicDependency(policy, request, changed, imports); err == nil || !reflect.DeepEqual(result, DynamicDependency{}) {
			t.Fatal("invalid realization accepted", changed, result, err)
		}
	}
	for _, change := range []func(*DeclaredSymbolImport){
		func(i *DeclaredSymbolImport) { i.Mode = StaticDefinition },
		func(i *DeclaredSymbolImport) { i.Mode = PlatformProvided },
		func(i *DeclaredSymbolImport) { i.Provider = "other" },
		func(i *DeclaredSymbolImport) { i.Symbol.ForeignProvider = "other" },
		func(i *DeclaredSymbolImport) { i.RequiredVersions.Environment = "other" },
		func(i *DeclaredSymbolImport) { i.RequiredVersions.Symbol.Scheme = "" },
	} {
		changed := []DeclaredSymbolImport{imports[0]}
		change(&changed[0])
		if result, err := ResolveDynamicDependency(policy, request, realizations, changed); err == nil || !reflect.DeepEqual(result, DynamicDependency{}) {
			t.Fatal("invalid live import accepted", changed, result, err)
		}
	}
}

// TestDynamicDependencyClang proves the selected shared library is an external
// loader provider, not archive extraction. ELF DT_NEEDED uses its explicit
// loader identity; a separate consumer calls it through direct/response linking.
// This qualifies component transport only, not a registered target or Sec ABI.
// Rules: rules/compiler/linking.md — §§30-31,50-51,58.
func TestDynamicDependencyClang(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture explicitly selects ELF dynamic linkage")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed")
	}
	request, realizations, imports := dynamicDependencyFixture(t)
	directory := t.TempDir()
	realizations[0].LoaderIdentity = "fixture-provider.so"
	realizations[0].Path = filepath.Join(directory, realizations[0].LoaderIdentity)
	// This fixture has no physical symbol/provider versions to verify. Opaque
	// target-owned version transport is tested above, without fabricating proof.
	imports[0].RequiredVersions = ImportVersionRequirements{}
	policy := resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: DynamicImport, Provider: "canonical-provider"})
	dependency, err := ResolveDynamicDependency(policy, request, realizations, imports)
	if err != nil {
		t.Fatal(err)
	}
	provider, consumer := filepath.Join(directory, "provider.c"), filepath.Join(directory, "consumer.c")
	for path, code := range map[string]string{
		provider: "int invoke(void) { return 7; }\n",
		consumer: "extern int invoke(void); int main(void) { return invoke() == 7 ? 0 : 1; }\n",
	} {
		if err := os.WriteFile(path, []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "fixture-ELF", Output: dependency.Realization.Path, Arguments: []string{"-shared", "-fPIC", provider, "-Xlinker", "-soname", "-Xlinker", dependency.Realization.LoaderIdentity}}); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(directory, "consumer")
	for _, transport := range []ResponseFileStyle{"", GNUResponseFile} {
		arguments := []string{consumer, dependency.Realization.Path, "-Xlinker", "-rpath", "-Xlinker", directory}
		if err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "fixture-ELF", Output: program, Arguments: arguments, ResponseFile: transport}); err != nil {
			t.Fatal(err)
		}
		image, err := elf.Open(program)
		if err != nil {
			t.Fatal(err)
		}
		libraries, err := image.ImportedLibraries()
		image.Close()
		if err != nil || !slices.Contains(libraries, dependency.Realization.LoaderIdentity) || slices.Contains(libraries, dependency.Realization.Path) {
			t.Fatal("logical provider lost explicit loader identity", libraries, err)
		}
		if err := exec.Command(program).Run(); err != nil {
			t.Fatal("external provider consumer failed", transport, err)
		}
	}
}
