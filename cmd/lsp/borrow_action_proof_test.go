package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/sema"
)

func borrowProofFixture() sema.ResolvedBorrowFact {
	p := sema.Place{RootID: 1, RootKind: sema.PlaceRootLocal, StorageIdentity: 1, StorageOrigin: sema.StorageOriginAutomatic, AddressSpace: sema.AddressSpaceOrdinary, PartialMoveSafe: true}
	return sema.ResolvedBorrowFact{Holder: "holder", HolderToken: lexer.Token{File: "main.sec", Line: 3, Column: 9}, Plan: sema.ResolvedReferencePlan{Place: p, CopyClass: sema.CopyTrivial, Facts: sema.ReferenceFacts{
		Kind: sema.ReferenceSharedDirect, Provenance: sema.ReferenceProvenanceLocal, Validity: sema.ReferenceValidityProven, ProofProvenance: "lexical-borrow",
		Borrow: 1, Lifetime: 1, AddressSpace: sema.AddressSpaceOrdinary, AddressStability: sema.AddressStabilityStable, OriginPlaces: []sema.Place{p}, StorageIdentities: []sema.StorageIdentityID{1},
	}}}
}

// No absence/default/unsafe assertion may substitute for a compiler proof.
// Rules: rules/memory/lifetime_analysis.md §§31.3,33.1,33.3.
func TestLifetimeActionProofBoundary(t *testing.T) {
	base := borrowProofFixture()
	if !borrowEndActionProven(base) {
		t.Fatal("ordinary compiler-proven local reference rejected")
	}
	mutable := borrowProofFixture()
	mutable.Plan.Facts.Kind = sema.ReferenceMutableDirect
	mutable.Plan.Facts.MutableAuthority = true
	mutable.Plan.CopyClass = sema.CopyMoveOnly
	if !borrowEndActionProven(mutable) {
		t.Fatal("ordinary mutable holder rejected")
	}
	mutations := map[string]func(*sema.ResolvedBorrowFact){
		"no holder":             func(f *sema.ResolvedBorrowFact) { f.Holder = "" },
		"no declaration":        func(f *sema.ResolvedBorrowFact) { f.HolderToken.File = "" },
		"implicit":              func(f *sema.ResolvedBorrowFact) { f.Plan.Implicit = true },
		"temporary owner":       func(f *sema.ResolvedBorrowFact) { f.Plan.Temporary = true },
		"reborrow":              func(f *sema.ResolvedBorrowFact) { f.Plan.Reborrow = true },
		"unproven":              func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.Validity = "" },
		"dynamic epoch":         func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.Validity = sema.ReferenceValidityDynamicEpoch },
		"unsafe contract":       func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.ProofProvenance = sema.ReferenceProofUnsafeContract },
		"unknown proof":         func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.ProofProvenance = "" },
		"raw provenance":        func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.Provenance = sema.ReferenceProvenanceRawPointer },
		"joined provenance":     func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.Provenance = sema.ReferenceProvenanceJoined },
		"no borrow ID":          func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.Borrow = 0 },
		"no lifetime ID":        func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.Lifetime = 0 },
		"pinned":                func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.Pinned = true },
		"unstable address":      func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.AddressStability = "" },
		"MMIO fact":             func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.AddressSpace = sema.AddressSpaceMMIO },
		"target space":          func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.AddressSpace = 99 },
		"invalidation":          func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.InvalidationDomain = 1 },
		"epoch dependency":      func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.EpochDependency = 1 },
		"no root ID":            func(f *sema.ResolvedBorrowFact) { f.Plan.Place.RootID = 0 },
		"parameter":             func(f *sema.ResolvedBorrowFact) { f.Plan.Place.RootKind = sema.PlaceRootParameter },
		"not nonvolatile local": func(f *sema.ResolvedBorrowFact) { f.Plan.Place.PartialMoveSafe = false },
		"static":                func(f *sema.ResolvedBorrowFact) { f.Plan.Place.StorageOrigin = sema.StorageOriginStatic },
		"MMIO place":            func(f *sema.ResolvedBorrowFact) { f.Plan.Place.AddressSpace = sema.AddressSpaceMMIO },
		"no storage ID":         func(f *sema.ResolvedBorrowFact) { f.Plan.Place.StorageIdentity = 0 },
		"ambiguous place":       func(f *sema.ResolvedBorrowFact) { f.Plan.Place.AmbiguousProvenance = true },
		"alternative place":     func(f *sema.ResolvedBorrowFact) { f.Plan.Place.AlternativeOrigins = []sema.Place{{}} },
		"unknown origins":       func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.OriginPlaces = nil },
		"multiple origins": func(f *sema.ResolvedBorrowFact) {
			f.Plan.Facts.OriginPlaces = append(f.Plan.Facts.OriginPlaces, sema.Place{})
		},
		"different origin":  func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.OriginPlaces[0].RootID = 2 },
		"volatile origin":   func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.OriginPlaces[0].PartialMoveSafe = false },
		"unknown storage":   func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.StorageIdentities = nil },
		"different storage": func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.StorageIdentities[0] = 2 },
		"unknown kind":      func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.Kind = "" },
		"wrong authority":   func(f *sema.ResolvedBorrowFact) { f.Plan.Facts.MutableAuthority = true },
		"owned copy class":  func(f *sema.ResolvedBorrowFact) { f.Plan.CopyClass = sema.CopyMoveOnly },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			f := borrowProofFixture()
			mutate(&f)
			if borrowEndActionProven(f) {
				t.Fatal("unsupported fact admitted")
			}
		})
	}
}

func TestLifetimeActionRequiresExactCanonicalEnd(t *testing.T) {
	f := borrowProofFixture()
	token := lexer.Token{File: "main.sec", Line: 6, Column: 5}
	f.Ends = []sema.ReferenceLifetimeEnd{{Holder: f.Holder, Binding: 1, Source: token, Place: sema.Place{RootID: 2, RootKind: sema.PlaceRootLocal, RootToken: f.HolderToken}}}
	if !borrowActionEndsHolder(f, token) {
		t.Fatal("canonical end rejected")
	}
	for _, mutate := range []func(*sema.ResolvedBorrowFact){
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Holder = "shadow" },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Binding = 0 },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Place.RootID = 0 },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Place.RootKind = sema.PlaceRootParameter },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Place.RootToken.Line++ },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Place.RootToken.Column++ },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Place.RootToken.File = "shadow.sec" },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Source.File = "other.sec" },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Source.Line++ },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Source.Column++ },
		func(f *sema.ResolvedBorrowFact) { f.Ends[0].Before.Line = 7 },
	} {
		copy := f
		copy.Ends = append([]sema.ReferenceLifetimeEnd{}, f.Ends...)
		mutate(&copy)
		if borrowActionEndsHolder(copy, token) {
			t.Fatal("different/implicit end admitted")
		}
	}
}

func TestLifetimeActionFormatterCannotExtendSemanticEdit(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "tooling", "lifetime_action_proof", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	source, formatted := read("proposal.sec"), read("formatted.sec")
	if !borrowActionPreservesTokens(source, formatted) {
		t.Fatal("whitespace change rejected")
	}
	for _, changed := range []string{
		strings.Replace(formatted, "ref value", "value.Clone()", 1),
		strings.Replace(formatted, "discard h", "discard value", 1),
		strings.Replace(formatted, "discard h", "discard h\n    discard h", 1),
		strings.Replace(formatted, "ref value", "ref mut value", 1),
		strings.Replace(formatted, "discard h", "discard h.ToString()", 1),
	} {
		if borrowActionPreservesTokens(source, changed) {
			t.Fatal("formatter added another semantic change", changed)
		}
	}
}
