package linking

import (
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// coalescingFixture is a synthetic canonical definition/ABI contract; it does
// not derive equivalence from a source name, target weak flag or byte equality.
// Rules: rules/compiler/linking.md — §§24-25.
func coalescingFixture() NativeCoalescing {
	return NativeCoalescing{Kind: CoalescingSpecialization, Definition: "canonical-instance-body-1", ABI: "canonical-call-ABI-1"}
}

// TestNativeCoalescing validates generated/specialization duplicates only when
// every included provider is explicitly marked and identities/ABI agree.
// Rules: rules/compiler/linking.md — §§23-25.
func TestNativeCoalescing(t *testing.T) {
	symbol := archiveTestSymbol(t, "shared-specialization").Native
	contract := coalescingFixture()
	definitions := []NativeDefinition{
		{Symbol: symbol, Unit: "one", Coalescing: contract},
		{Symbol: symbol, Unit: "two", Archive: "library", Coalescing: contract},
		{Symbol: symbol, Unit: "three", Coalescing: contract},
	}
	// An eligible origin need not use the same presentation category when the
	// canonical definition and ABI identities establish the same equivalence.
	definitions[2].Coalescing.Kind = CoalescingGenerated
	if err := ValidateNativeDefinitions(definitions); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []NativeCoalescingKind{CoalescingGenerated, CoalescingSpecialization} {
		singleton := definitions[:1]
		singleton[0].Coalescing.Kind = kind
		if err := ValidateNativeDefinitions(singleton); err != nil {
			t.Fatal(err)
		}
	}
	for name, test := range map[string]struct {
		change func(*NativeDefinition)
		reason NativeDefinitionConflictReason
	}{
		"unmarked":             {func(d *NativeDefinition) { d.Coalescing = NativeCoalescing{} }, NativeDefinitionNotCoalescible},
		"different definition": {func(d *NativeDefinition) { d.Coalescing.Definition = "other-definition" }, NativeDefinitionIdentityMismatch},
		"different ABI":        {func(d *NativeDefinition) { d.Coalescing.ABI = "other-ABI" }, NativeDefinitionABIMismatch},
		"both mismatches": {func(d *NativeDefinition) {
			d.Coalescing.Definition = "other-definition"
			d.Coalescing.ABI = "other-ABI"
		}, NativeDefinitionIdentityMismatch},
	} {
		t.Run(name, func(t *testing.T) {
			input := append([]NativeDefinition(nil), definitions...)
			test.change(&input[1])
			err := ValidateNativeDefinitions(input)
			var conflict *NativeDefinitionConflictError
			if !errors.As(err, &conflict) || len(conflict.Conflicts) != 1 || conflict.Conflicts[0].Reason != test.reason || len(conflict.Conflicts[0].Providers) != 3 {
				t.Fatal(err)
			}
			for _, provider := range conflict.Conflicts[0].Providers {
				if provider.Coalescing.Kind != "" && (!strings.Contains(err.Error(), string(provider.Coalescing.Definition)) || !strings.Contains(err.Error(), string(provider.Coalescing.ABI))) {
					t.Fatal("equivalence/ABI evidence omitted", err)
				}
			}
			baseline := err.Error()
			rng := rand.New(rand.NewSource(42))
			for i := 0; i < 30; i++ {
				rng.Shuffle(len(input), func(i, j int) { input[i], input[j] = input[j], input[i] })
				if err := ValidateNativeDefinitions(input); err == nil || err.Error() != baseline {
					t.Fatal("order-dependent equivalence decision", err)
				}
			}
		})
	}
}

// TestNativeCoalescingInvalidMetadata rejects half-contracts and unauthorized
// source/target categories even when no duplicate happens to be present yet.
// Rules: rules/compiler/linking.md — §§24-25.
func TestNativeCoalescingInvalidMetadata(t *testing.T) {
	symbol := archiveTestSymbol(t, "singleton").Native
	for name, contract := range map[string]NativeCoalescing{
		"missing origin":     {Definition: "definition", ABI: "ABI"},
		"missing definition": {Kind: CoalescingGenerated, ABI: "ABI"},
		"missing ABI":        {Kind: CoalescingSpecialization, Definition: "definition"},
		"weak":               {Kind: "weak", Definition: "definition", ABI: "ABI"},
		"link-once":          {Kind: "link-once", Definition: "definition", ABI: "ABI"},
		"source":             {Kind: "user-function", Definition: "definition", ABI: "ABI"},
	} {
		t.Run(name, func(t *testing.T) {
			err := ValidateNativeDefinitions([]NativeDefinition{{Symbol: symbol, Unit: "unit", Coalescing: contract}})
			var conflict *NativeDefinitionConflictError
			if err == nil || errors.As(err, &conflict) {
				t.Fatal(err)
			}
		})
	}
	// Two records for one unit/symbol are malformed metadata, even if marked
	// equivalently or carrying different coalescing proof data.
	first := NativeDefinition{Symbol: symbol, Unit: "unit", Coalescing: coalescingFixture()}
	second := first
	second.Coalescing.Definition = "another"
	if err := ValidateNativeDefinitions([]NativeDefinition{first, second}); err == nil || !strings.Contains(err.Error(), "repeated native definition record") {
		t.Fatal(err)
	}
}

// TestArchiveCoalescing keeps contracts on selected members, checks them with
// direct inputs, and detaches the metadata maps before exposing output.
// Rules: rules/compiler/linking.md — §§23-27.
func TestArchiveCoalescing(t *testing.T) {
	a, b, shared := archiveTestSymbol(t, "a"), archiveTestSymbol(t, "b"), archiveTestSymbol(t, "shared")
	contract := coalescingFixture()
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{a, b}, Inputs: []ArchiveLinkUnit{
		{ID: "main", Definitions: []ArchiveSymbol{shared}, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{shared.Native: contract}},
	}, Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{
		{ID: "a", Definitions: []ArchiveSymbol{a, shared}, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{shared.Native: contract}},
		{ID: "b", Definitions: []ArchiveSymbol{b, shared}, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{shared.Native: contract}},
	}}}}
	result, err := SelectArchiveMembers(request)
	if err != nil || len(result.Members) != 2 || len(result.Unresolved) != 0 {
		t.Fatal(result, err)
	}
	baseline, err := SelectArchiveMembers(request)
	if err != nil || !reflect.DeepEqual(baseline, result) {
		t.Fatal(err)
	}
	result.Members[0].Unit.Coalescing[shared.Native] = NativeCoalescing{}
	result.Members[1].Unit.Coalescing[shared.Native] = NativeCoalescing{}
	again, err := SelectArchiveMembers(request)
	if err != nil || !reflect.DeepEqual(baseline, again) {
		t.Fatal("mutable output changed input/next result", err)
	}
	// Incompatible ABI metadata fails at the integrated selected-input boundary.
	changed := contract
	changed.ABI = "incompatible-ABI"
	request.Archives[0].Members[1].Coalescing[shared.Native] = changed
	_, err = SelectArchiveMembers(request)
	var conflict *NativeDefinitionConflictError
	if !errors.As(err, &conflict) || conflict.Conflicts[0].Reason != NativeDefinitionABIMismatch || len(conflict.Conflicts[0].Providers) != 3 {
		t.Fatal(err)
	}
	// Bad equivalence on an unused member does not make it an included conflict.
	request.Roots = []ArchiveSymbol{a}
	if _, err := SelectArchiveMembers(request); err != nil {
		t.Fatal("unused definition participated in coalescing", err)
	}
}

// TestArchiveCoalescingMetadata validates that explicit records name real native
// definitions, including lazy members, rather than foreign names or references.
// Rules: rules/compiler/linking.md — §§18-19,24-27.
func TestArchiveCoalescingMetadata(t *testing.T) {
	symbol := archiveTestSymbol(t, "defined")
	missing := archiveTestSymbol(t, "missing")
	foreign := ArchiveSymbol{ForeignProvider: "foreign", ForeignName: "name"}
	for name, unit := range map[string]ArchiveLinkUnit{
		"missing definition": {ID: "unit", References: []ArchiveSymbol{symbol}, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{symbol.Native: coalescingFixture()}},
		"foreign":            {ID: "unit", Definitions: []ArchiveSymbol{foreign}, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{{}: coalescingFixture()}},
		"another symbol":     {ID: "unit", Definitions: []ArchiveSymbol{symbol}, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{missing.Native: coalescingFixture()}},
		"empty contract":     {ID: "unit", Definitions: []ArchiveSymbol{symbol}, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{symbol.Native: {}}},
		"partial contract":   {ID: "unit", Definitions: []ArchiveSymbol{symbol}, Coalescing: map[BinarySymbolIdentity]NativeCoalescing{symbol.Native: {Kind: CoalescingGenerated}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := SelectArchiveMembers(ArchiveSelectionRequest{Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{unit}}}}); err == nil {
				t.Fatal("malformed lazy metadata accepted")
			}
		})
	}
}
