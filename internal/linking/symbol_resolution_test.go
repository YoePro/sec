package linking

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// resolutionTestPolicy supplies synthetic resolved environment facts, never
// target qualification or a host/linker default.
// Rules: rules/compiler/linking.md — §§16,20-22.
func resolutionTestPolicy(t *testing.T, kind OutputArtifactKind, preserve bool, permissions ...SymbolImportPermission) SymbolResolutionPolicy {
	t.Helper()
	policy, err := NewSymbolResolutionPolicy("fixture-environment", kind, preserve, permissions)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

// TestArtifactResolutionOutputKinds distinguishes strict final images from
// explicitly reusable external requirements and environment-specific shared
// library policy. Missing requirements retain root/referrer provenance.
// Rules: rules/compiler/linking.md — §§16,20-22,64.
func TestArtifactResolutionOutputKinds(t *testing.T) {
	entry, needed, later := archiveTestSymbol(t, "entry"), archiveTestSymbol(t, "needed"), archiveTestSymbol(t, "later")
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{entry}, Inputs: []ArchiveLinkUnit{{ID: "main", Definitions: []ArchiveSymbol{entry}, References: []ArchiveSymbol{needed}}}, Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{{ID: "member", Definitions: []ArchiveSymbol{needed}, References: []ArchiveSymbol{later}}}}}}
	for _, kind := range []OutputArtifactKind{OutputExecutable, OutputObject, OutputStaticLibrary, OutputSharedLibrary} {
		t.Run(string(kind), func(t *testing.T) {
			result, err := ResolveArtifactSymbols(resolutionTestPolicy(t, kind, false), request, nil)
			var failure *ArtifactSymbolResolutionError
			if !errors.As(err, &failure) || !reflect.DeepEqual(result, ArtifactSymbolResolution{}) || failure.Output != kind || len(failure.Missing) != 1 || failure.Missing[0].Symbol != later || failure.Missing[0].Root || !reflect.DeepEqual(failure.Missing[0].ReferencedBy, []LinkUnitIdentity{"member"}) {
				t.Fatal(result, err)
			}
			if !strings.Contains(err.Error(), "member") || !strings.Contains(err.Error(), later.Native.String()) {
				t.Fatal(err)
			}
			if kind == OutputExecutable {
				if _, err := NewSymbolResolutionPolicy("fixture-environment", kind, true, nil); err == nil {
					t.Fatal("executable policy waived mandatory resolution")
				}
				return
			}
			result, err = ResolveArtifactSymbols(resolutionTestPolicy(t, kind, true), request, nil)
			if err != nil || len(result.Preserved) != 1 || result.Preserved[0].Symbol != later || len(result.Resolved) != 2 || len(result.Provided) != 2 || len(result.Selection.Members) != 1 {
				t.Fatal(result, err)
			}
			for _, resolved := range result.Resolved {
				if resolved.Mode != StaticDefinition || len(resolved.Units) != 1 {
					t.Fatal(resolved)
				}
			}
			result.Preserved[0].ReferencedBy[0] = "changed"
			if result.Selection.Unresolved[0].ReferencedBy[0] != "member" {
				t.Fatal("preserved metadata aliases selection")
			}
		})
	}
	// An unresolved root is retained as a root, not an anonymous external name.
	result, err := ResolveArtifactSymbols(resolutionTestPolicy(t, OutputObject, true), ArchiveSelectionRequest{Roots: []ArchiveSymbol{later}}, nil)
	if err != nil || len(result.Preserved) != 1 || !result.Preserved[0].Root {
		t.Fatal(result, err)
	}
}

// TestArtifactResolutionImports requires declared, exactly permitted imports;
// dynamic and platform modes remain distinct from included static definitions.
// Rules: rules/compiler/linking.md — §§11,18,20-22.
func TestArtifactResolutionImports(t *testing.T) {
	entry, platform := archiveTestSymbol(t, "entry"), archiveTestSymbol(t, "platform")
	foreign := ArchiveSymbol{ForeignProvider: "dependency", ForeignName: "call"}
	unused := ArchiveSymbol{ForeignProvider: "unused-dependency", ForeignName: "unreachable"}
	imports := []DeclaredSymbolImport{
		{Symbol: foreign, Mode: DynamicImport, Provider: "dependency"},
		{Symbol: platform, Mode: PlatformProvided, Provider: "platform"},
		{Symbol: unused, Mode: DynamicImport, Provider: "unused-dependency"},
	}
	permissions := []SymbolImportPermission{{Mode: DynamicImport, Provider: "dependency"}, {Mode: PlatformProvided, Provider: "platform"}}
	policy := resolutionTestPolicy(t, OutputExecutable, false, permissions...)
	permissions[0].Provider = "mutated"
	// A zero-length Available slice with spare capacity must not be overwritten.
	backing := []ArchiveSymbol{unused}
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{entry}, Available: backing[:0], Inputs: []ArchiveLinkUnit{{ID: "main", Definitions: []ArchiveSymbol{entry}, References: []ArchiveSymbol{foreign, platform}}}}
	result, err := ResolveArtifactSymbols(policy, request, imports)
	if err != nil || len(result.Resolved) != 3 || len(result.Preserved) != 0 || len(result.Provided) != 1 || backing[0] != unused {
		t.Fatal(result, err)
	}
	modes := map[ArchiveSymbol]SymbolResolutionMode{}
	for _, resolved := range result.Resolved {
		modes[resolved.Symbol] = resolved.Mode
	}
	if modes[foreign] != DynamicImport || modes[platform] != PlatformProvided || modes[entry] != StaticDefinition {
		t.Fatal(modes)
	}
	if _, exists := modes[unused]; exists {
		t.Fatal("unused declaration activated an import")
	}
	// Denied live imports are collected together, with no permissive fallback.
	_, err = ResolveArtifactSymbols(resolutionTestPolicy(t, OutputExecutable, false), request, imports)
	var failure *ArtifactSymbolResolutionError
	if !errors.As(err, &failure) || len(failure.DeniedImports) != 2 || len(failure.Missing) != 0 {
		t.Fatal(err)
	}
	for _, denied := range failure.DeniedImports {
		if !reflect.DeepEqual(denied.Requirement.ReferencedBy, []LinkUnitIdentity{"main"}) || denied.Import.Symbol != denied.Requirement.Symbol {
			t.Fatal("denied import lost activation provenance", denied)
		}
	}
	if !strings.Contains(err.Error(), "PlatformProvided") || !strings.Contains(err.Error(), "DynamicImport") {
		t.Fatal(err)
	}
	// Modes are exact: a dynamic-provider permission does not permit platform mode.
	_, err = ResolveArtifactSymbols(resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: DynamicImport, Provider: "platform"}), request, imports)
	if !errors.As(err, &failure) || len(failure.DeniedImports) != 2 {
		t.Fatal(err)
	}
	// The immutable policy and input facts can be reused concurrently.
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := ResolveArtifactSymbols(policy, request, imports)
			if err != nil || !reflect.DeepEqual(actual, result) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
}

// TestArtifactResolutionRejectsPolicyBypasses fails closed on unqualified
// availability, contradictory provider metadata and unresolved environment data.
// Rules: rules/compiler/linking.md — §§20-22,32.
func TestArtifactResolutionRejectsPolicyBypasses(t *testing.T) {
	symbol := archiveTestSymbol(t, "symbol")
	policy := resolutionTestPolicy(t, OutputObject, true)
	if _, err := ResolveArtifactSymbols(SymbolResolutionPolicy{}, ArchiveSelectionRequest{}, nil); err == nil {
		t.Fatal("unresolved policy accepted")
	}
	if _, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{Available: []ArchiveSymbol{symbol}}, nil); err == nil {
		t.Fatal("unqualified availability bypass")
	}
	for _, permission := range []SymbolImportPermission{{}, {Mode: StaticDefinition, Provider: "provider"}, {Mode: DynamicImport}} {
		if _, err := NewSymbolResolutionPolicy("environment", OutputObject, true, []SymbolImportPermission{permission}); err == nil {
			t.Fatal("invalid permission", permission)
		}
	}
	if _, err := NewSymbolResolutionPolicy("", OutputObject, true, nil); err == nil {
		t.Fatal("missing environment accepted")
	}
	if _, err := NewSymbolResolutionPolicy("environment", "future-output", false, nil); err == nil {
		t.Fatal("unresolved artifact kind accepted")
	}
	for _, imports := range [][]DeclaredSymbolImport{
		{{Symbol: symbol, Mode: StaticDefinition, Provider: "provider"}},
		{{Symbol: symbol, Mode: DynamicImport}},
		{{Mode: DynamicImport, Provider: "provider"}},
		{{Symbol: ArchiveSymbol{ForeignName: "call", ForeignProvider: "one"}, Mode: DynamicImport, Provider: "two"}},
		{{Symbol: symbol, Mode: DynamicImport, Provider: "one"}, {Symbol: symbol, Mode: DynamicImport, Provider: "two"}},
	} {
		if _, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{}, imports); err == nil {
			t.Fatal("contradictory import metadata accepted", imports)
		}
	}
	// Explicit import/static collisions need provider/interposition resolution;
	// policy must not invent a static-or-dynamic winner.
	_, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{Roots: []ArchiveSymbol{symbol}, Inputs: []ArchiveLinkUnit{{ID: "unit", Definitions: []ArchiveSymbol{symbol}}}}, []DeclaredSymbolImport{{Symbol: symbol, Mode: DynamicImport, Provider: "provider"}})
	if err == nil || !strings.Contains(err.Error(), "explicit provider resolution") {
		t.Fatal(err)
	}
	// Ambiguous lazy providers cannot masquerade as reusable external obligations.
	_, err = ResolveArtifactSymbols(policy, ArchiveSelectionRequest{Roots: []ArchiveSymbol{symbol}, Archives: []StaticArchive{{ID: "archive", Members: []ArchiveLinkUnit{{ID: "one", Definitions: []ArchiveSymbol{symbol}}, {ID: "two", Definitions: []ArchiveSymbol{symbol}}}}}}, nil)
	var failure *ArtifactSymbolResolutionError
	if !errors.As(err, &failure) || len(failure.Missing) != 1 || len(failure.Missing[0].Candidates) != 2 {
		t.Fatal(err)
	}
}
