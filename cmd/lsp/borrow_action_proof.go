package main

import (
	"sec/internal/lexer"
	"sec/internal/sema"
)

// borrowEndActionProven admits only a compiler-proven ordinary local holder.
// A direct reference holder is non-owning: moving its existing discard ends the
// borrow, never destroys/copies the referent or materializes a replacement.
// Dynamic epochs, raw/unsafe guarantees, pinning, hardware/volatile storage,
// derived/joined origins and absent identity/proof are withheld. PartialMoveSafe
// is Sema's positive local/nonvolatile-root fact, not inferred from source names.
// Rules: rules/memory/lifetime_analysis.md §§22.3,31.3,33.1,33.3;
// rules/memory/borrowing.md §§22.2,32–33; rules/tooling/lsp.md §9.4.
func borrowEndActionProven(fact sema.ResolvedBorrowFact) bool {
	p, f := fact.Plan.Place, fact.Plan.Facts
	if fact.Holder == "" || fact.HolderToken.File == "" || fact.HolderToken.Line <= 0 || fact.HolderToken.Column <= 0 ||
		fact.Plan.Implicit || fact.Plan.Temporary || fact.Plan.Reborrow ||
		f.Validity != sema.ReferenceValidityProven || f.Provenance != sema.ReferenceProvenanceLocal ||
		f.ProofProvenance != "lexical-borrow" || f.Borrow == 0 || f.Lifetime == 0 ||
		f.Pinned || f.AddressStability != sema.AddressStabilityStable ||
		f.AddressSpace != sema.AddressSpaceOrdinary || f.InvalidationDomain != 0 || f.EpochDependency != 0 ||
		p.RootID == 0 || p.RootKind != sema.PlaceRootLocal || !p.PartialMoveSafe ||
		p.StorageOrigin != sema.StorageOriginAutomatic || p.AddressSpace != sema.AddressSpaceOrdinary ||
		p.StorageIdentity == 0 || len(p.Projections) != 0 || p.AmbiguousProvenance || len(p.AlternativeOrigins) != 0 ||
		len(f.OriginPlaces) != 1 || len(f.StorageIdentities) != 1 || f.StorageIdentities[0] != p.StorageIdentity {
		return false
	}
	origin := f.OriginPlaces[0]
	if origin.RootID != p.RootID || origin.RootKind != p.RootKind || origin.StorageIdentity != p.StorageIdentity ||
		origin.StorageOrigin != p.StorageOrigin || origin.AddressSpace != p.AddressSpace ||
		!origin.PartialMoveSafe || origin.AmbiguousProvenance || len(origin.AlternativeOrigins) != 0 || len(origin.Projections) != 0 {
		return false
	}
	return (f.Kind == sema.ReferenceSharedDirect && !f.MutableAuthority && fact.Plan.CopyClass == sema.CopyTrivial) ||
		(f.Kind == sema.ReferenceMutableDirect && f.MutableAuthority && fact.Plan.CopyClass == sema.CopyMoveOnly)
}

// borrowActionEndsHolder requires the selected discard to be Sema's recorded
// end of this exact holder, not an identically spelled shadow or another drop.
// Rules: rules/memory/lifetime_analysis.md §§33.1,33.3;
// rules/memory/borrowing.md §§22.2,32–33; rules/tooling/lsp.md §9.4.
func borrowActionEndsHolder(fact sema.ResolvedBorrowFact, discard lexer.Token) bool {
	for _, end := range fact.Ends {
		if end.Holder == fact.Holder && end.Binding != 0 && end.Before.Line == 0 &&
			end.Place.RootID != 0 && end.Place.RootKind == sema.PlaceRootLocal &&
			end.Place.RootToken.File == fact.HolderToken.File && end.Place.RootToken.Line == fact.HolderToken.Line &&
			end.Place.RootToken.Column == fact.HolderToken.Column &&
			end.Source.File == discard.File && end.Source.Line == discard.Line && end.Source.Column == discard.Column {
			return true
		}
	}
	return false
}

// borrowActionPreservesTokens prevents formatter language corrections from
// extending a proven discard-only transform into another semantic edit. The
// shared formatter may change whitespace; every semantic token must survive
// exactly, including string values and volatile/hardware operation spellings.
// Rules: rules/memory/lifetime_analysis.md §33.3; rules/tooling/lsp.md §9.4;
// rules/tooling/formatter.md §4(15).
func borrowActionPreservesTokens(proposal, formatted string) bool {
	left, right := lexer.New(proposal), lexer.New(formatted)
	for {
		a, b := left.NextToken(), right.NextToken()
		if a.Type != b.Type || a.Lexeme != b.Lexeme {
			return false
		}
		if a.Type == lexer.EOF {
			return true
		}
	}
}
