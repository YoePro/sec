package linking

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"sync"
	"testing"
)

// archiveTestSymbol uses the canonical constructor, not object/source spelling.
// Rules: rules/compiler/linking.md — §§8-9,18.
func archiveTestSymbol(t *testing.T, name string) ArchiveSymbol {
	t.Helper()
	input := symbolIdentityFixture()
	input.Declaration = SemanticDeclarationIdentity(name)
	id, err := NewBinarySymbolIdentity(input)
	if err != nil {
		t.Fatal(err)
	}
	return ArchiveSymbol{Native: id}
}

// TestArchiveFixedPoint extracts only reachable members, crosses archives in
// both directions, terminates cycles and preserves the exact reference causes.
// Rules: rules/compiler/linking.md — §§26-28,64.
func TestArchiveFixedPoint(t *testing.T) {
	a, b, c, dead, missing := archiveTestSymbol(t, "a"), archiveTestSymbol(t, "b"), archiveTestSymbol(t, "c"), archiveTestSymbol(t, "dead"), archiveTestSymbol(t, "missing")
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{a}, Archives: []StaticArchive{
		{ID: "first", Members: []ArchiveLinkUnit{
			{ID: "a", Definitions: []ArchiveSymbol{a}, References: []ArchiveSymbol{b, b}},
			{ID: "c", Definitions: []ArchiveSymbol{c}, References: []ArchiveSymbol{a}},
			{ID: "dead", Definitions: []ArchiveSymbol{dead}, References: []ArchiveSymbol{missing}},
		}},
		{ID: "second", Members: []ArchiveLinkUnit{{ID: "b", Definitions: []ArchiveSymbol{b}, References: []ArchiveSymbol{c}}}},
	}}
	result, err := SelectArchiveMembers(request)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Members) != 3 || len(result.Requirements) != 3 || len(result.Unresolved) != 0 {
		t.Fatal(result)
	}
	for i, id := range []LinkUnitIdentity{"a", "b", "c"} {
		if result.Members[i].Unit.ID != id {
			t.Fatal(result.Members)
		}
	}
	for _, requirement := range result.Requirements {
		switch requirement.Symbol {
		case a:
			if !requirement.Root || !reflect.DeepEqual(requirement.ReferencedBy, []LinkUnitIdentity{"c"}) {
				t.Fatal(requirement)
			}
		case b:
			if requirement.Root || !reflect.DeepEqual(requirement.ReferencedBy, []LinkUnitIdentity{"a"}) {
				t.Fatal(requirement)
			}
		case c:
			if !reflect.DeepEqual(requirement.ReferencedBy, []LinkUnitIdentity{"b"}) {
				t.Fatal(requirement)
			}
		default:
			t.Fatal("unused archive introduced requirement", requirement)
		}
	}
	// Permuting archives, members, roots and symbol order must preserve all output.
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 50; i++ {
		rng.Shuffle(len(request.Archives), func(i, j int) { request.Archives[i], request.Archives[j] = request.Archives[j], request.Archives[i] })
		for _, archive := range request.Archives {
			rng.Shuffle(len(archive.Members), func(i, j int) { archive.Members[i], archive.Members[j] = archive.Members[j], archive.Members[i] })
		}
		actual, err := SelectArchiveMembers(request)
		if err != nil || !reflect.DeepEqual(result, actual) {
			t.Fatalf("order changed fixed point: %+v %v", actual, err)
		}
	}
	// Independent concurrent selections must not mutate the shared request.
	var group sync.WaitGroup
	for i := 0; i < 16; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			actual, err := SelectArchiveMembers(request)
			if err != nil || !reflect.DeepEqual(result, actual) {
				t.Error("concurrent selection changed result", err)
			}
		}()
	}
	group.Wait()
	// A result owns its slices and cannot mutate either the request or next run.
	result.Members[0].Unit.Definitions[0] = missing
	result.Requirements[0].ReferencedBy[0] = "changed"
	again, err := SelectArchiveMembers(request)
	if err != nil || reflect.DeepEqual(result, again) {
		t.Fatal("result alias", err)
	}
}

// TestArchiveInputsAndForeignProviders avoids expanding members for already
// supplied symbols and keeps foreign providers distinct even for equal names.
// Rules: rules/compiler/linking.md — §§11,18,26-28,32.
func TestArchiveInputsAndForeignProviders(t *testing.T) {
	a, b := archiveTestSymbol(t, "a"), archiveTestSymbol(t, "b")
	foreign := ArchiveSymbol{ForeignProvider: "resolved-lib-one", ForeignName: "function"}
	other := ArchiveSymbol{ForeignProvider: "resolved-lib-two", ForeignName: "function"}
	request := ArchiveSelectionRequest{
		Roots: []ArchiveSymbol{a, a}, Available: []ArchiveSymbol{foreign},
		Inputs: []ArchiveLinkUnit{{ID: "main", Definitions: []ArchiveSymbol{a}, References: []ArchiveSymbol{b, foreign, other}}},
		Archives: []StaticArchive{{ID: "library", Members: []ArchiveLinkUnit{
			{ID: "unused-a", Definitions: []ArchiveSymbol{a}},
			{ID: "used-b", Definitions: []ArchiveSymbol{b}},
			{ID: "other-provider", Definitions: []ArchiveSymbol{other}},
		}}},
	}
	result, err := SelectArchiveMembers(request)
	if err != nil || len(result.Members) != 2 || len(result.Unresolved) != 0 {
		t.Fatal(result, err)
	}
	if result.Members[0].Unit.ID != "other-provider" || result.Members[1].Unit.ID != "used-b" {
		t.Fatal(result.Members)
	}
}

// TestArchiveUnresolvedAndAmbiguity never chooses a provider by container order
// or treats an unresolved symbol as legal for a final executable. Another
// required definition can nevertheless make an ambiguous symbol already provided.
// Rules: rules/compiler/linking.md — §§20-24,26-28.
func TestArchiveUnresolvedAndAmbiguity(t *testing.T) {
	a, b, missing := archiveTestSymbol(t, "a"), archiveTestSymbol(t, "b"), archiveTestSymbol(t, "missing")
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{a, missing}, Archives: []StaticArchive{
		{ID: "z", Members: []ArchiveLinkUnit{{ID: "z-unit", Definitions: []ArchiveSymbol{a}}}},
		{ID: "a", Members: []ArchiveLinkUnit{{ID: "a-unit", Definitions: []ArchiveSymbol{a, b}}}},
	}}
	result, err := SelectArchiveMembers(request)
	if err != nil || len(result.Members) != 0 || len(result.Unresolved) != 2 {
		t.Fatal(result, err)
	}
	for _, requirement := range result.Unresolved {
		if requirement.Symbol == a && !reflect.DeepEqual(requirement.Candidates, []LinkUnitIdentity{"a-unit", "z-unit"}) {
			t.Fatal(requirement)
		}
		if requirement.Symbol == missing && len(requirement.Candidates) != 0 {
			t.Fatal(requirement)
		}
	}
	// Candidate and source slices do not alias the other result view.
	request.Inputs = []ArchiveLinkUnit{{ID: "caller", References: []ArchiveSymbol{a}}}
	result, err = SelectArchiveMembers(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := range result.Unresolved {
		if result.Unresolved[i].Symbol != a {
			continue
		}
		result.Unresolved[i].Candidates[0] = "changed-provider"
		result.Unresolved[i].ReferencedBy[0] = "changed-source"
	}
	for _, requirement := range result.Requirements {
		if requirement.Symbol == a && (!reflect.DeepEqual(requirement.Candidates, []LinkUnitIdentity{"a-unit", "z-unit"}) || !reflect.DeepEqual(requirement.ReferencedBy, []LinkUnitIdentity{"caller"})) {
			t.Fatal("aliased unresolved view", requirement)
		}
	}
	// The unique b provider is needed independently, so it supplies a as well.
	request.Roots = append(request.Roots, b)
	result, err = SelectArchiveMembers(request)
	if err != nil || len(result.Members) != 1 || result.Members[0].Unit.ID != "a-unit" || len(result.Unresolved) != 1 || result.Unresolved[0].Symbol != missing {
		t.Fatal(result, err)
	}
	// The unresolved view is detached from the all-requirements view.
	for i := range result.Requirements {
		if result.Requirements[i].Symbol == missing {
			result.Requirements[i].Root = false
		}
	}
	if !result.Unresolved[0].Root {
		t.Fatal("unresolved view aliases requirements")
	}
}

// TestArchiveMetadataValidation fails closed on malformed canonical records,
// including unused members, without interpreting native names as identities.
// Rules: rules/compiler/linking.md — §§8,15,18,26.
func TestArchiveMetadataValidation(t *testing.T) {
	a := archiveTestSymbol(t, "a")
	for name, request := range map[string]ArchiveSelectionRequest{
		"empty unit":           {Inputs: []ArchiveLinkUnit{{}}},
		"duplicate units":      {Inputs: []ArchiveLinkUnit{{ID: "same"}}, Archives: []StaticArchive{{ID: "archive", Members: []ArchiveLinkUnit{{ID: "same"}}}}},
		"empty archive":        {Archives: []StaticArchive{{}}},
		"duplicate archives":   {Archives: []StaticArchive{{ID: "same"}, {ID: "same"}}},
		"invalid root":         {Roots: []ArchiveSymbol{{}}},
		"unqualified foreign":  {Roots: []ArchiveSymbol{{ForeignName: "function"}}},
		"mixed identities":     {Roots: []ArchiveSymbol{{Native: a.Native, ForeignName: "function", ForeignProvider: "provider"}}},
		"invalid available":    {Available: []ArchiveSymbol{{}}},
		"invalid definition":   {Archives: []StaticArchive{{ID: "archive", Members: []ArchiveLinkUnit{{ID: "unit", Definitions: []ArchiveSymbol{{}}}}}}},
		"duplicate definition": {Inputs: []ArchiveLinkUnit{{ID: "unit", Definitions: []ArchiveSymbol{a, a}}}},
		"invalid reference":    {Inputs: []ArchiveLinkUnit{{ID: "unit", References: []ArchiveSymbol{{}}}}},
	} {
		t.Run(name, func(t *testing.T) {
			result, err := SelectArchiveMembers(request)
			if err == nil || !reflect.DeepEqual(result, ArchiveSelection{}) {
				t.Fatal(result, err)
			}
		})
	}
	if result, err := SelectArchiveMembers(ArchiveSelectionRequest{}); err != nil || !reflect.DeepEqual(result, ArchiveSelection{}) {
		t.Fatal(result, err)
	}
}

// TestArchiveDeepDependencyChain keeps closure computation iterative: no runtime
// recursion, repeated left-to-right rescans or expansion of unrelated members.
// Rules: rules/compiler/linking.md — §§26-28.
func TestArchiveDeepDependencyChain(t *testing.T) {
	const count = 4000
	symbols := make([]ArchiveSymbol, count)
	for i := range symbols {
		symbols[i] = archiveTestSymbol(t, fmt.Sprint(i))
	}
	archive := StaticArchive{ID: "chain"}
	for i := 0; i < count; i++ {
		unit := ArchiveLinkUnit{ID: LinkUnitIdentity(fmt.Sprint(i)), Definitions: []ArchiveSymbol{symbols[i]}}
		if i+1 < count {
			unit.References = []ArchiveSymbol{symbols[i+1]}
		}
		archive.Members = append(archive.Members, unit)
	}
	result, err := SelectArchiveMembers(ArchiveSelectionRequest{Roots: symbols[:1], Archives: []StaticArchive{archive}})
	if err != nil || len(result.Members) != count || len(result.Unresolved) != 0 {
		t.Fatal(len(result.Members), err)
	}
}

// TestArchiveDuplicateNativeDefinitions validates all included definitions after
// extraction, while duplicate definitions in unused lazy members remain unused.
// Rules: rules/compiler/linking.md — §§23,26-28,64.
func TestArchiveDuplicateNativeDefinitions(t *testing.T) {
	a, b, shared, other := archiveTestSymbol(t, "a"), archiveTestSymbol(t, "b"), archiveTestSymbol(t, "shared"), archiveTestSymbol(t, "other")
	request := ArchiveSelectionRequest{Roots: []ArchiveSymbol{a, b}, Inputs: []ArchiveLinkUnit{{ID: "main", Definitions: []ArchiveSymbol{shared, other}}}, Archives: []StaticArchive{
		{ID: "one", Members: []ArchiveLinkUnit{{ID: "a", Definitions: []ArchiveSymbol{a, shared, other}}}},
		{ID: "two", Members: []ArchiveLinkUnit{{ID: "b", Definitions: []ArchiveSymbol{b, shared}}}},
	}}
	result, err := SelectArchiveMembers(request)
	var conflict *NativeDefinitionConflictError
	if !errors.As(err, &conflict) || len(conflict.Conflicts) != 2 || !reflect.DeepEqual(result, ArchiveSelection{}) {
		t.Fatal(result, err)
	}
	for _, item := range conflict.Conflicts {
		count := 2
		if item.Symbol == shared.Native {
			count = 3
		}
		if len(item.Providers) != count {
			t.Fatal(item)
		}
	}
	baseline := err.Error()
	request.Archives[0], request.Archives[1] = request.Archives[1], request.Archives[0]
	if _, err := SelectArchiveMembers(request); err == nil || err.Error() != baseline {
		t.Fatal(err)
	}
	// Only the explicit input is included now; neither archive is eagerly expanded.
	request.Roots = []ArchiveSymbol{shared}
	result, err = SelectArchiveMembers(request)
	if err != nil || len(result.Members) != 0 || len(result.Unresolved) != 0 {
		t.Fatal(result, err)
	}
	// Duplicate explicit input definitions are rejected even with no archive roots.
	request.Inputs = append(request.Inputs, ArchiveLinkUnit{ID: "another-input", Definitions: []ArchiveSymbol{shared}})
	if _, err := SelectArchiveMembers(request); !errors.As(err, &conflict) {
		t.Fatal(err)
	}
	// Dependency-qualified foreign definitions do not become native Sec conflicts.
	foreign := ArchiveSymbol{ForeignProvider: "foreign-library", ForeignName: "shared"}
	result, err = SelectArchiveMembers(ArchiveSelectionRequest{Inputs: []ArchiveLinkUnit{
		{ID: "foreign-one", Definitions: []ArchiveSymbol{foreign}},
		{ID: "foreign-two", Definitions: []ArchiveSymbol{foreign}},
	}})
	if err != nil {
		t.Fatal("native rule misapplied to foreign provider policy", err)
	}
}
