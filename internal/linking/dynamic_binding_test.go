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
	"strings"
	"sync"
	"testing"
)

// dynamicBindingFixture supplies an explicit logical provider route whose
// target-owned model permits provider alternatives, not first-provider choice.
// Rules: rules/compiler/linking.md — §§20,32-33.
func dynamicBindingFixture() (DynamicResolutionContract, DeclaredSymbolImport) {
	contract := DynamicResolutionContract{ID: "lookup-contract", Environment: "fixture-environment", Mode: DynamicImport, Provider: "logical-lookup-route", Kind: SymbolInterposition, Model: "fixture-ELF-preemptible", Origin: "qualified-target-binding", EligibleProviders: []NativeProviderIdentity{"library-provider", "artifact-provider"}}
	imported := DeclaredSymbolImport{Symbol: ArchiveSymbol{ForeignProvider: contract.Provider, ForeignName: "hook"}, Mode: contract.Mode, Provider: contract.Provider, RequiredVersions: ImportVersionRequirements{Environment: contract.Environment, Symbol: LinkVersionConstraint{Scheme: "target-symbol-version", Expression: "API_7"}}}
	return contract, imported
}

// TestDynamicBindingPermission requires explicit environment contracts and
// independent live import permission; no declaration creates roots or grants
// provider ambiguity, and exact routes retain their default interpretation.
// Rules: rules/compiler/linking.md — §§20-22,32-33,41,49,64.2.
func TestDynamicBindingPermission(t *testing.T) {
	for _, kind := range []DynamicResolutionKind{LoaderSymbolLookup, SymbolInterposition} {
		for _, mode := range []SymbolResolutionMode{DynamicImport, PlatformProvided} {
			contract, imported := dynamicBindingFixture()
			contract.Kind, contract.Mode, imported.Mode = kind, mode, mode
			permission := SymbolImportPermission{Mode: mode, Provider: contract.Provider}
			policy, err := NewSymbolResolutionPolicy(contract.Environment, OutputExecutable, false, nil, contract)
			if err != nil {
				t.Fatal(err)
			}
			if result, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{}, []DeclaredSymbolImport{imported}); err != nil || len(result.Resolved) != 0 {
				t.Fatal("contract or declaration became a root", result, err)
			}
			request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{imported.Symbol}}
			var denied *ArtifactSymbolResolutionError
			if _, err := ResolveArtifactSymbols(policy, request, []DeclaredSymbolImport{imported}); !errors.As(err, &denied) || len(denied.DeniedImports) != 1 || denied.DiagnosticID() != "S1263" || denied.Help() == "" {
				t.Fatal("contract granted import permission", err)
			}
			for _, evidence := range []string{string(contract.ID), contract.Model, contract.Origin, string(kind), "artifact-provider", "library-provider", "API_7"} {
				if !strings.Contains(denied.Error(), evidence) {
					t.Fatal("denied diagnostic lost contract evidence", evidence, denied)
				}
			}
			denied.DeniedImports[0].DynamicResolution.EligibleProviders[0] = "mutated"
			policy, err = NewSymbolResolutionPolicy(contract.Environment, OutputExecutable, false, []SymbolImportPermission{permission}, contract)
			if err != nil {
				t.Fatal(err)
			}
			result, err := ResolveArtifactSymbols(policy, request, []DeclaredSymbolImport{imported})
			if err != nil || len(result.Resolved) != 1 || len(result.Resolved[0].Units) != 0 {
				t.Fatal(result, err)
			}
			binding := result.Resolved[0]
			if binding.Provider != contract.Provider || binding.DynamicResolution.ID != contract.ID || binding.DynamicResolution.Kind != kind || !reflect.DeepEqual(binding.DynamicResolution.EligibleProviders, []NativeProviderIdentity{"artifact-provider", "library-provider"}) || binding.RequiredVersions != imported.RequiredVersions {
				t.Fatal("dynamic lookup chose a winner or lost its obligations", binding)
			}
			plain := resolutionTestPolicy(t, OutputExecutable, false, permission)
			exact, err := ResolveArtifactSymbols(plain, request, []DeclaredSymbolImport{imported})
			if err != nil || !reflect.DeepEqual(exact.Resolved[0].DynamicResolution, DynamicResolutionContract{}) {
				t.Fatal("permission alone inferred a dynamic symbol model", exact, err)
			}
			// Foreign/platform contracts cannot relax native Sec identity rules.
			imported.Symbol = archiveTestSymbol(t, "native-provider")
			if _, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{}, []DeclaredSymbolImport{imported}); err == nil {
				t.Fatal("unused native route acquired provider ambiguity")
			}
		}
	}
}

// TestDynamicBindingSnapshots keeps contract/provider permutations independent
// of lookup semantics, detaches policy/output slices and supports shared readers.
// Rules: rules/compiler/linking.md — §§32,49,59,65.
func TestDynamicBindingSnapshots(t *testing.T) {
	contract, imported := dynamicBindingFixture()
	contract.EligibleProviders = append(contract.EligibleProviders, "artifact-provider")
	permission := SymbolImportPermission{Mode: imported.Mode, Provider: imported.Provider}
	policy, err := NewSymbolResolutionPolicy(contract.Environment, OutputSharedLibrary, false, []SymbolImportPermission{permission}, contract)
	if err != nil {
		t.Fatal(err)
	}
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{imported.Symbol}}
	baseline, err := ResolveArtifactSymbols(policy, request, []DeclaredSymbolImport{imported})
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(32))
	for i := 0; i < 40; i++ {
		rng.Shuffle(len(contract.EligibleProviders), func(i, j int) {
			contract.EligibleProviders[i], contract.EligibleProviders[j] = contract.EligibleProviders[j], contract.EligibleProviders[i]
		})
		permuted, err := NewSymbolResolutionPolicy(contract.Environment, OutputSharedLibrary, false, []SymbolImportPermission{permission}, contract)
		if err != nil {
			t.Fatal(err)
		}
		actual, err := ResolveArtifactSymbols(permuted, request, []DeclaredSymbolImport{imported})
		if err != nil || !reflect.DeepEqual(actual, baseline) {
			t.Fatal("provider order selected dynamic semantics", actual, err)
		}
	}
	contract.EligibleProviders[0] = "input-mutation"
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := ResolveArtifactSymbols(policy, request, []DeclaredSymbolImport{imported})
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	baseline.Resolved[0].DynamicResolution.EligibleProviders[0] = "output-mutation"
	fresh, err := ResolveArtifactSymbols(policy, request, []DeclaredSymbolImport{imported})
	if err != nil || reflect.DeepEqual(fresh, baseline) || fresh.Resolved[0].DynamicResolution.EligibleProviders[0] != "artifact-provider" {
		t.Fatal("mutable dynamic facts escaped policy snapshot", fresh, err)
	}
}

// TestDynamicBindingValidation rejects unresolved/contradictory model facts
// instead of treating target names or candidate order as permission.
// Rules: rules/compiler/linking.md — §§4,20,32,49.
func TestDynamicBindingValidation(t *testing.T) {
	contract, _ := dynamicBindingFixture()
	for _, change := range []func(*DynamicResolutionContract){
		func(c *DynamicResolutionContract) { c.ID = "" },
		func(c *DynamicResolutionContract) { c.Environment = "other-variant" },
		func(c *DynamicResolutionContract) { c.Mode = StaticDefinition },
		func(c *DynamicResolutionContract) { c.Provider = "" },
		func(c *DynamicResolutionContract) { c.Kind = "host-default" },
		func(c *DynamicResolutionContract) { c.Model = "" },
		func(c *DynamicResolutionContract) { c.Origin = "" },
		func(c *DynamicResolutionContract) { c.EligibleProviders = nil },
		func(c *DynamicResolutionContract) { c.EligibleProviders = []NativeProviderIdentity{""} },
	} {
		changed := contract
		change(&changed)
		if policy, err := NewSymbolResolutionPolicy(contract.Environment, OutputExecutable, false, nil, changed); err == nil || !reflect.DeepEqual(policy, SymbolResolutionPolicy{}) {
			t.Fatal("unqualified dynamic contract accepted", changed, err)
		}
	}
	for _, other := range []DynamicResolutionContract{contract,
		{ID: "conflicting-route", Environment: contract.Environment, Mode: contract.Mode, Provider: contract.Provider, Kind: LoaderSymbolLookup, Model: contract.Model, Origin: contract.Origin, EligibleProviders: contract.EligibleProviders},
		{ID: contract.ID, Environment: contract.Environment, Mode: PlatformProvided, Provider: "different-route", Kind: contract.Kind, Model: contract.Model, Origin: contract.Origin, EligibleProviders: contract.EligibleProviders},
	} {
		if _, err := NewSymbolResolutionPolicy(contract.Environment, OutputExecutable, false, nil, contract, other); err == nil {
			t.Fatal("conflicting contract selected by order")
		}
	}
}

// TestDynamicInterpositionClang demonstrates why a declared preemptible symbol
// model cannot assume the local library provider wins. ELF resolves hook to the
// executable; binding locally changes the result. These are C transport fixtures,
// not Sec C exports, registered-target qualification or optimizer implementation.
// Rules: rules/compiler/linking.md — §§12,32,49.
func TestDynamicInterpositionClang(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fixture explicitly selects GNU-compatible ELF interposition")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("Clang not installed")
	}
	contract, imported := dynamicBindingFixture()
	policy, err := NewSymbolResolutionPolicy(contract.Environment, OutputExecutable, false, []SymbolImportPermission{{Mode: imported.Mode, Provider: imported.Provider}}, contract)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{Roots: []ArchiveSymbol{imported.Symbol}}, []DeclaredSymbolImport{imported})
	if err != nil || resolved.Resolved[0].DynamicResolution.Kind != SymbolInterposition || len(resolved.Resolved[0].DynamicResolution.EligibleProviders) != 2 {
		t.Fatal(resolved, err)
	}
	directory := t.TempDir()
	librarySource, consumerSource := filepath.Join(directory, "provider.c"), filepath.Join(directory, "consumer.c")
	for path, code := range map[string]string{
		librarySource:  "int hook(void) { return 3; } int invoke(void) { return hook(); }\n",
		consumerSource: "extern int invoke(void); int hook(void) { return 7; } int main(void) { return invoke() == 7 ? 0 : 1; }\n",
	} {
		if err := os.WriteFile(path, []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	for _, bindLocally := range []bool{false, true} {
		library := filepath.Join(directory, "provider.so")
		arguments := []string{"-shared", "-fPIC", librarySource}
		if bindLocally {
			arguments = append(arguments, "-Wl,-Bsymbolic")
		}
		if err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "fixture-ELF", Output: library, Arguments: arguments}); err != nil {
			t.Fatal(err)
		}
		program := filepath.Join(directory, "consumer")
		if err := RunDriver(ctx, DriverRequest{Tool: clang, Target: "fixture-ELF", Output: program, Arguments: []string{consumerSource, library, "-Wl,--export-dynamic-symbol=hook"}, ResponseFile: GNUResponseFile}); err != nil {
			t.Fatal(err)
		}
		err := exec.Command(program).Run()
		if !bindLocally && err != nil {
			t.Fatal("declared interposition behavior lost", err)
		}
		if bindLocally {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatal("fixture did not expose invalid local-provider assumption", err)
			}
		}
	}
}
