package linking

import (
	"errors"
	"reflect"
	"sync"
	"testing"
)

// TestArchiveLinkageCategories preserves all canonical roles, including foreign
// reference metadata, through actual lazy archive selection and symbol policy.
// Category metadata does not grant import permission or demand other members.
// Rules: rules/compiler/linking.md — §§12-14,18,20-21,26-27,36.
func TestArchiveLinkageCategories(t *testing.T) {
	categories := []BinaryLinkageCategory{LinkagePrivate, LinkageNativeInternal, LinkageNativeLinkable, LinkageForeignImport, LinkageGeneratedEntry, LinkageGeneratedRuntime, LinkageGeneratedCallback, LinkagePlatformRequired}
	unit := ArchiveLinkUnit{ID: "selected", Linkage: map[ArchiveSymbol]BinaryLinkageCategory{}}
	var foreign ArchiveSymbol
	for _, category := range categories {
		symbol := archiveTestSymbol(t, string(category))
		if category == LinkageForeignImport {
			symbol = ArchiveSymbol{ForeignProvider: "library", ForeignName: "invoke"}
			foreign = symbol
			unit.References = append(unit.References, symbol)
		} else {
			unit.Definitions = append(unit.Definitions, symbol)
		}
		unit.Linkage[symbol] = category
	}
	unused := archiveTestSymbol(t, "unused-generated-entry")
	request := ArchiveSelectionRequest{Roots: unit.Definitions[:1], Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{
		unit,
		{ID: "unused", Definitions: []ArchiveSymbol{unused}, Linkage: map[ArchiveSymbol]BinaryLinkageCategory{unused: LinkageGeneratedEntry}},
	}}}}
	selected, err := SelectArchiveMembers(request)
	if err != nil || len(selected.Members) != 1 || selected.Members[0].Unit.ID != "selected" || !reflect.DeepEqual(selected.Members[0].Unit.Linkage, unit.Linkage) || len(selected.Unresolved) != 1 || selected.Unresolved[0].Symbol != foreign {
		t.Fatal("lost linkage metadata or fabricated retention/resolution", selected, err)
	}
	imported := []DeclaredSymbolImport{{Symbol: foreign, Mode: DynamicImport, Provider: "library"}}
	if _, err := ResolveArtifactSymbols(resolutionTestPolicy(t, OutputExecutable, false), request, imported); err == nil {
		t.Fatal("ForeignImport category granted environment import permission")
	}
	resolved, err := ResolveArtifactSymbols(resolutionTestPolicy(t, OutputExecutable, false, SymbolImportPermission{Mode: DynamicImport, Provider: "library"}), request, imported)
	if err != nil || len(resolved.Selection.Members) != 1 || !reflect.DeepEqual(resolved.Selection.Members[0].Unit.Linkage, unit.Linkage) {
		t.Fatal("artifact policy lost categories", resolved, err)
	}
	// Neither a private category blocks an explicit root nor generated/platform
	// roles create one: retention must still come from the artifact's root owner.
	request.Roots = nil
	if result, err := SelectArchiveMembers(request); err != nil || len(result.Members) != 0 || len(result.Requirements) != 0 {
		t.Fatal("binary role became an automatic root", result, err)
	}
}

// TestArchiveLinkageUnknownAndInvalid distinguishes absent producer facts from
// explicit invalid categories and rejects metadata detached from real symbols,
// on direct inputs and on selected or unused lazy archive members alike.
// Rules: rules/compiler/linking.md — §§8,13-14,18,26-27.
func TestArchiveLinkageUnknownAndInvalid(t *testing.T) {
	symbol, absent := archiveTestSymbol(t, "symbol"), archiveTestSymbol(t, "absent")
	unit := ArchiveLinkUnit{ID: "unit", Definitions: []ArchiveSymbol{symbol}}
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{symbol}, Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{unit}}}}
	result, err := SelectArchiveMembers(request)
	if err != nil || len(result.Members) != 1 || result.Members[0].Unit.Linkage != nil {
		t.Fatal("missing fact inferred a category", result, err)
	}
	for name, metadata := range map[string]map[ArchiveSymbol]BinaryLinkageCategory{
		"zero category":       {symbol: ""},
		"source visibility":   {symbol: "public"},
		"unknown category":    {symbol: "weak"},
		"absent symbol":       {absent: LinkageNativeLinkable},
		"invalid identity":    {ArchiveSymbol{}: LinkagePrivate},
		"unqualified foreign": {{ForeignName: "invoke"}: LinkageForeignImport},
	} {
		t.Run(name, func(t *testing.T) {
			bad := unit
			bad.Linkage = metadata
			for _, input := range []ArchiveSelectionRequest{
				{Inputs: []ArchiveLinkUnit{bad}},
				{Roots: []ArchiveSymbol{symbol}, Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{bad}}}},
				{Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{bad}}}},
			} {
				if result, err := SelectArchiveMembers(input); err == nil || !reflect.DeepEqual(result, ArchiveSelection{}) {
					t.Fatal("malformed category metadata accepted", result, err)
				}
			}
		})
	}
}

// TestArchiveLinkageSnapshots keeps category maps detached and deterministic
// across producer map insertion order, concurrent readers and output mutation.
// Rules: rules/compiler/linking.md — §§14,26-27,59.
func TestArchiveLinkageSnapshots(t *testing.T) {
	a, b := archiveTestSymbol(t, "a"), archiveTestSymbol(t, "b")
	first := ArchiveLinkUnit{ID: "unit", Definitions: []ArchiveSymbol{b, a}, Linkage: map[ArchiveSymbol]BinaryLinkageCategory{a: LinkageNativeLinkable, b: LinkageGeneratedCallback}}
	second := first
	second.Definitions = []ArchiveSymbol{a, b}
	second.Linkage = map[ArchiveSymbol]BinaryLinkageCategory{b: LinkageGeneratedCallback, a: LinkageNativeLinkable}
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{a}, Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{first}}}}
	baseline, err := SelectArchiveMembers(request)
	if err != nil {
		t.Fatal(err)
	}
	other, err := SelectArchiveMembers(ArchiveSelectionRequest{Roots: []ArchiveSymbol{a}, Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{second}}}})
	if err != nil || !reflect.DeepEqual(baseline, other) {
		t.Fatal("metadata registration order changed result", other, err)
	}
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := SelectArchiveMembers(request)
			if err != nil || !reflect.DeepEqual(baseline, actual) {
				t.Error(actual, err)
			}
		}()
	}
	group.Wait()
	other.Members[0].Unit.Linkage[a] = LinkagePrivate
	again, err := SelectArchiveMembers(request)
	if err != nil || !reflect.DeepEqual(baseline, again) || first.Linkage[a] != LinkageNativeLinkable {
		t.Fatal("result alias changed producer facts", again, err)
	}
	first.Linkage[b] = LinkageGeneratedRuntime
	if baseline.Members[0].Unit.Linkage[b] != LinkageGeneratedCallback {
		t.Fatal("later producer mutation changed earlier result")
	}
}

// TestArchiveLinkageDoesNotAuthorizeCoalescing keeps generated binary roles
// separate from explicit definition-equivalence and ABI compatibility proofs.
// Rules: rules/compiler/linking.md — §§14,23-25.
func TestArchiveLinkageDoesNotAuthorizeCoalescing(t *testing.T) {
	symbol := archiveTestSymbol(t, "generated")
	units := []ArchiveLinkUnit{
		{ID: "first", Definitions: []ArchiveSymbol{symbol}, Linkage: map[ArchiveSymbol]BinaryLinkageCategory{symbol: LinkageGeneratedRuntime}},
		{ID: "second", Definitions: []ArchiveSymbol{symbol}, Linkage: map[ArchiveSymbol]BinaryLinkageCategory{symbol: LinkageGeneratedRuntime}},
	}
	var conflict *NativeDefinitionConflictError
	if _, err := SelectArchiveMembers(ArchiveSelectionRequest{Inputs: units}); !errors.As(err, &conflict) || len(conflict.Conflicts) != 1 || conflict.Conflicts[0].Reason != NativeDefinitionNotCoalescible {
		t.Fatal("category alone authorized duplicate definitions", err)
	}
	for i := range units {
		units[i].Coalescing = map[BinarySymbolIdentity]NativeCoalescing{symbol.Native: coalescingFixture()}
	}
	if _, err := SelectArchiveMembers(ArchiveSelectionRequest{Inputs: units}); err != nil {
		t.Fatal("explicit compatible coalescing broken by category metadata", err)
	}
}
