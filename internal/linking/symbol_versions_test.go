package linking

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// TestImportVersionTransport preserves target-owned provider and symbol
// requirements independently across every output kind and declared import mode.
// Resolving an import route does not discharge these opaque obligations.
// Rules: rules/compiler/linking.md — §§16,20-22,30,33.
func TestImportVersionTransport(t *testing.T) {
	foreign := ArchiveSymbol{ForeignProvider: "library", ForeignName: "invoke"}
	native := archiveTestSymbol(t, "platform-runtime-helper")
	for _, kind := range []OutputArtifactKind{OutputExecutable, OutputObject, OutputStaticLibrary, OutputSharedLibrary} {
		for _, mode := range []SymbolResolutionMode{DynamicImport, PlatformProvided} {
			for _, symbol := range []ArchiveSymbol{foreign, native} {
				for _, versions := range []ImportVersionRequirements{
					{},
					{Environment: "fixture-environment", Provider: LinkVersionConstraint{Scheme: "package-build-contract", Expression: "release >= 4; ABI family β"}},
					{Environment: "fixture-environment", Symbol: LinkVersionConstraint{Scheme: "target-symbol-version", Expression: "LIBRARY_2.7"}},
					{Environment: "fixture-environment", Provider: LinkVersionConstraint{Scheme: "provider-contract", Expression: "release=5"}, Symbol: LinkVersionConstraint{Scheme: "symbol-contract", Expression: "api/7\nbyte-exact"}},
				} {
					policy := resolutionTestPolicy(t, kind, false, SymbolImportPermission{Mode: mode, Provider: "library"})
					imported := DeclaredSymbolImport{Symbol: symbol, Mode: mode, Provider: "library", RequiredVersions: versions}
					result, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{Roots: []ArchiveSymbol{symbol}}, []DeclaredSymbolImport{imported})
					if err != nil || len(result.Resolved) != 1 || result.Resolved[0].Symbol != symbol || result.Resolved[0].RequiredVersions != versions || result.Resolved[0].Mode != mode || result.Resolved[0].Provider != "library" {
						t.Fatal("import identity, route or exact version bytes changed", kind, imported, result, err)
					}
				}
			}
		}
	}
}

// TestImportVersionDeniedAndUnused retains version evidence on live denied
// imports; a version constraint on an unused declaration cannot activate it,
// grant import permission or invent a dependency on another provider.
// Rules: rules/compiler/linking.md — §§20-21,33,41,63-64.
func TestImportVersionDeniedAndUnused(t *testing.T) {
	symbol := ArchiveSymbol{ForeignProvider: "library", ForeignName: "invoke"}
	versions := ImportVersionRequirements{Environment: "fixture-environment", Provider: LinkVersionConstraint{Scheme: "provider-version", Expression: ">=5"}, Symbol: LinkVersionConstraint{Scheme: "symbol-version", Expression: "API_7"}}
	imports := []DeclaredSymbolImport{{Symbol: symbol, Mode: DynamicImport, Provider: "library", RequiredVersions: versions}}
	policy := resolutionTestPolicy(t, OutputExecutable, false)
	request := ArchiveSelectionRequest{Inputs: []ArchiveLinkUnit{{ID: "caller", References: []ArchiveSymbol{symbol}}}}
	result, err := ResolveArtifactSymbols(policy, request, imports)
	var denied *ArtifactSymbolResolutionError
	if !errors.As(err, &denied) || !reflect.DeepEqual(result, ArtifactSymbolResolution{}) || len(denied.DeniedImports) != 1 || denied.DeniedImports[0].Import.RequiredVersions != versions || !reflect.DeepEqual(denied.DeniedImports[0].Requirement.ReferencedBy, []LinkUnitIdentity{"caller"}) {
		t.Fatal("lost denied version/reference evidence", result, err)
	}
	for _, evidence := range []string{versions.Environment, versions.Provider.Scheme, versions.Provider.Expression, versions.Symbol.Scheme, versions.Symbol.Expression} {
		if !strings.Contains(err.Error(), evidence) {
			t.Fatalf("diagnostic omits %q: %v", evidence, err)
		}
	}
	denied.DeniedImports[0].Import.RequiredVersions.Provider.Expression = "mutated"
	if imports[0].RequiredVersions != versions {
		t.Fatal("denied evidence aliases producer data")
	}
	unused, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{}, imports)
	if err != nil || len(unused.Resolved) != 0 || len(unused.Selection.Requirements) != 0 {
		t.Fatal("unused version metadata activated an import", unused, err)
	}
}

// TestImportVersionValidation rejects incomplete/cross-target requirements and
// leaves differing declarations to owning canonical constraint resolution. It
// never guesses version ordering, combines expressions or chooses by list order.
// Rules: rules/compiler/linking.md — §§4,32-33.
func TestImportVersionValidation(t *testing.T) {
	symbol := ArchiveSymbol{ForeignProvider: "library", ForeignName: "invoke"}
	policy := resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: DynamicImport, Provider: "library"})
	valid := ImportVersionRequirements{Environment: "fixture-environment", Symbol: LinkVersionConstraint{Scheme: "target-version", Expression: "api/v2"}}
	for name, versions := range map[string]ImportVersionRequirements{
		"missing environment": {Symbol: valid.Symbol},
		"different variant":   {Environment: "another-environment", Symbol: valid.Symbol},
		"empty requirements":  {Environment: "fixture-environment"},
		"provider no scheme":  {Environment: "fixture-environment", Provider: LinkVersionConstraint{Expression: "5"}},
		"provider no value":   {Environment: "fixture-environment", Provider: LinkVersionConstraint{Scheme: "provider-version"}},
		"symbol no scheme":    {Environment: "fixture-environment", Symbol: LinkVersionConstraint{Expression: "API_2"}},
		"symbol no value":     {Environment: "fixture-environment", Symbol: LinkVersionConstraint{Scheme: "symbol-version"}},
	} {
		t.Run(name, func(t *testing.T) {
			// Validate even unused declaration metadata, as with import identity
			// and mode validation; invalid metadata is not an unused permission.
			result, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{}, []DeclaredSymbolImport{{Symbol: symbol, Mode: DynamicImport, Provider: "library", RequiredVersions: versions}})
			if err == nil || !reflect.DeepEqual(result, ArtifactSymbolResolution{}) {
				t.Fatal("invalid version metadata accepted", result, err)
			}
		})
	}
	first := DeclaredSymbolImport{Symbol: symbol, Mode: DynamicImport, Provider: "library", RequiredVersions: valid}
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{symbol}}
	if result, err := ResolveArtifactSymbols(policy, request, []DeclaredSymbolImport{first, first}); err != nil || len(result.Resolved) != 1 || result.Resolved[0].RequiredVersions != valid {
		t.Fatal("identical repeated version facts rejected", result, err)
	}
	second := first
	second.RequiredVersions.Symbol.Expression = "api/v3"
	var message string
	for _, imports := range [][]DeclaredSymbolImport{{first, second}, {second, first}} {
		result, err := ResolveArtifactSymbols(policy, request, imports)
		if err == nil || !strings.Contains(err.Error(), "version requirements") || !reflect.DeepEqual(result, ArtifactSymbolResolution{}) {
			t.Fatal("differing versions silently selected or merged", result, err)
		}
		if message != "" && message != err.Error() {
			t.Fatal("list order became version precedence")
		}
		message = err.Error()
	}
}

// TestImportVersionSnapshots keeps successful route metadata detached and stable
// across concurrent queries. Required versions neither decorate canonical native
// identity nor silently turn into proof of a versioned artifact implementation.
// Rules: rules/compiler/linking.md — §§8-11,33.
func TestImportVersionSnapshots(t *testing.T) {
	symbol := archiveTestSymbol(t, "runtime")
	policy := resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: PlatformProvided, Provider: "platform"})
	versions := ImportVersionRequirements{Environment: "fixture-environment", Provider: LinkVersionConstraint{Scheme: "platform-ABI", Expression: "revision-9"}}
	imports := []DeclaredSymbolImport{{Symbol: symbol, Mode: PlatformProvided, Provider: "platform", RequiredVersions: versions}}
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{symbol}}
	baseline, err := ResolveArtifactSymbols(policy, request, imports)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := ResolveArtifactSymbols(policy, request, imports)
			if err != nil || !reflect.DeepEqual(actual, baseline) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	baseline.Resolved[0].RequiredVersions.Provider.Expression = "mutated output"
	fresh, err := ResolveArtifactSymbols(policy, request, imports)
	if err != nil || fresh.Resolved[0].RequiredVersions != versions || imports[0].RequiredVersions != versions {
		t.Fatal("output aliases version input", fresh, err)
	}
	imports[0].RequiredVersions.Provider.Expression = "later producer edit"
	if fresh.Resolved[0].RequiredVersions != versions || fresh.Resolved[0].Symbol.Native != symbol.Native {
		t.Fatal("producer edit changed earlier result or canonical identity")
	}
}
