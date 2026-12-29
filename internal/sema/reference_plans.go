package sema

import (
	"fmt"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
)

// ReferenceKind is the P15 Semantic IR direct-reference category. Stable and
// weak handles are separate future categories and RawPtr is neither kind.
type ReferenceKind string

const (
	ReferenceSharedDirect  ReferenceKind = "shared-direct"
	ReferenceMutableDirect ReferenceKind = "mutable-direct"
)

// ReferenceValidityPolicy classifies how a direct reference's validity is
// established. Empty means neither proven nor dynamically checkable; such a
// reference must not reach Semantic IR as a safe reference.
type ReferenceValidityPolicy string

const (
	ReferenceValidityProven       ReferenceValidityPolicy = "proven"
	ReferenceValidityDynamicEpoch ReferenceValidityPolicy = "dynamic-epoch"
)

// ReferenceProvenanceKind is the semantic provenance class of a reference's
// origin storage.
type ReferenceProvenanceKind string

const (
	ReferenceProvenanceLocal     ReferenceProvenanceKind = "local"
	ReferenceProvenanceParameter ReferenceProvenanceKind = "parameter"
	ReferenceProvenanceReceiver  ReferenceProvenanceKind = "receiver"
	ReferenceProvenanceStatic    ReferenceProvenanceKind = "static"
	ReferenceProvenanceArena     ReferenceProvenanceKind = "arena"
	ReferenceProvenanceDerived   ReferenceProvenanceKind = "derived"
	ReferenceProvenanceUnknown   ReferenceProvenanceKind = "unknown"
	// ReferenceProvenanceJoined is a holder whose finite, proven alternatives
	// have different provenance kinds; OriginPlaces keep every alternative
	// (package15 § 20: a known finite origin set retains its alternatives).
	ReferenceProvenanceJoined ReferenceProvenanceKind = "joined"
	// ReferenceProvenanceRawPointer is a reference formed by RawPtr.AsRef or
	// RawPtr.AsRefMut (raw_pointers.md § 18A).
	ReferenceProvenanceRawPointer ReferenceProvenanceKind = "raw-pointer"
)

// ReferenceProofUnsafeContract names validity the unsafe caller asserts. It is
// never a compiler proof (raw_pointers.md §§ 18(4), 18A(4)).
const ReferenceProofUnsafeContract = "unsafe-caller-contract"

// ReferenceProofCallBounded names validity one check at a call established for
// that call alone (reference_model.md § 45(6)).
const ReferenceProofCallBounded = "call-bounded-validation"

// ReferenceFacts is the complete immutable fact set of one direct reference
// (package15.md § 31). There is no single "safe pointer" boolean: authority,
// validity, epoch dependency, address stability and provenance are separate.
type ReferenceFacts struct {
	Kind              ReferenceKind
	Referent          Type
	OriginPlaces      []Place
	StorageIdentities []StorageIdentityID
	AddressSpace      AddressSpaceID
	Borrow            BorrowID
	Lifetime          LifetimeID
	MutableAuthority  bool
	Validity          ReferenceValidityPolicy
	// ProofProvenance names the closed proof of a proven reference.
	ProofProvenance string
	// InvalidationDomain and EpochDependency identify the live incarnation a
	// dynamic-epoch reference depends on.
	InvalidationDomain InvalidationDomainID
	EpochDependency    EpochDependencyID
	// AddressStability replaces the withdrawn RelocationClass
	// (package15.md § 28 revised 2026-10-03; storage.md § 14); Pinned is the
	// separate pin dependency.
	AddressStability AddressStability
	Pinned           bool
	Provenance       ReferenceProvenanceKind
}

// Checkable reports whether the reference is proven or dynamically
// checkable; anything else must not be lowered as a safe reference.
func (facts ReferenceFacts) Checkable() bool {
	return facts.Validity == ReferenceValidityProven || facts.Validity == ReferenceValidityDynamicEpoch
}

// ResolvedReferencePlan is the read-only plan of one source reference
// creation or reborrow (package15.md § 33). `ref T` is CopyTrivial and
// `ref mut T` MoveOnly: copying a shared reference duplicates only the
// non-owning holder, and moving a mutable reference transfers the holder and
// its borrow obligation, never the referent (P15-21).
type ResolvedReferencePlan struct {
	Facts     ReferenceFacts
	Place     Place
	CopyClass CopyClassification
	// Reborrow is set when the borrowed Place is reached through an existing
	// reference; Implicit when the borrow is a marker-free call-site borrow.
	Reborrow bool
	Implicit bool
	// Temporary is set when the borrowed Place is the compiler-materialized
	// Place of a fresh owned argument or receiver, owned until the end of its
	// full expression (MD-076; borrowing.md § 5.4).
	Temporary bool
	Source    lexer.Token
}

// ResolvedReferenceUseKind is one reference-mediated access (package15.md § 36).
type ResolvedReferenceUseKind string

const (
	ReferenceUseRead     ResolvedReferenceUseKind = "read"
	ReferenceUseWrite    ResolvedReferenceUseKind = "write"
	ReferenceUseReborrow ResolvedReferenceUseKind = "reborrow"
	ReferenceUseEquality ResolvedReferenceUseKind = "equality"
	ReferenceUsePass     ResolvedReferenceUseKind = "pass"
	ReferenceUseReturn   ResolvedReferenceUseKind = "return"
	ReferenceUseEnd      ResolvedReferenceUseKind = "end"
)

// ResolvedReferenceUse is the read-only plan of one reference-mediated use:
// the reference facts, the validity policy to honour, and the ownership
// requirements of the access. The Semantic IR builder consumes it instead of
// re-running borrow checking or inferring behavior from syntax.
type ResolvedReferenceUse struct {
	Kind  ResolvedReferenceUseKind
	Place Place
	Facts ReferenceFacts
	// CopyTrivialRead reports a whole-value read of a copy-trivial referent;
	// TrivialReplacement a write whose referent is trivially replaceable.
	CopyTrivialRead    bool
	TrivialReplacement bool
	Source             lexer.Token
}

// ReferenceLifetimeEnd records a resolved end of a reference holder's borrow
// (package15.md § 49). It is compile-time structure, not runtime tracking.
type ReferenceLifetimeEnd struct {
	Holder string
	Place  Place
	Source lexer.Token
	// Binding is the holder's resolved binding. Before is the statement the
	// end precedes when Sema ended the borrow after its last required use in
	// a statement list (MD-065 § 8.1(9)); it is zero for scope-exit and
	// rebinding ends. HolderDepth and EndDepth are the scope depths of the
	// holder's declaration and of that statement list.
	Binding     BindingID
	Before      lexer.Token
	HolderDepth int
	EndDepth    int
}

// referenceProvenance classifies the origin storage of a Place.
func referenceProvenance(place Place) ReferenceProvenanceKind {
	switch {
	case place.Root == "" || place.AmbiguousProvenance:
		return ReferenceProvenanceUnknown
	case place.StorageOrigin == StorageOriginArena:
		return ReferenceProvenanceArena
	case place.RootKind == PlaceRootParameter:
		return ReferenceProvenanceParameter
	case place.RootKind == PlaceRootReceiver:
		return ReferenceProvenanceReceiver
	case place.RootKind == PlaceRootStatic || place.StorageOrigin == StorageOriginStatic:
		return ReferenceProvenanceStatic
	case place.RootKind == PlaceRootDeref:
		return ReferenceProvenanceDerived
	default:
		return ReferenceProvenanceLocal
	}
}

// referenceFactsForPlace derives the reference facts of a borrow of place
// created at site. Validity is classified independently of representation:
// a known non-Arena origin is proven (the Sema borrow/lifetime proof closes
// it), an Arena-backed origin is a dynamic-epoch reference on its Arena
// domain's live epoch, and unknown or ambiguous provenance is neither, so
// the reference is not lowerable as a safe reference (P15-25).
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 25-31
//   - rules/compiler/semantic_ir.md — §§ 45(5)-(13), 46(6)
//   - rules/memory/reference_model.md — §§ 33-34, 45
func (a *Analyzer) referenceFactsForPlace(place Place, mutable bool, site lexer.Token) ReferenceFacts {
	if mutable && typeContainsDynamicArray(place.Type, map[string]bool{}) {
		// The borrower may change an owning T[]'s length (P18 §§ 40-41).
		a.bumpDynamicArrayLengthEpoch()
	}
	facts := a.referenceFactsWithoutIdentity(place, mutable, site)
	key := referenceSiteKey(site)
	facts.Borrow = a.placeIdentities.borrow("borrow:" + key)
	facts.Lifetime = a.placeIdentities.lifetime("lifetime:" + key)
	return facts
}

func referenceSiteKey(site lexer.Token) string {
	location := sourceTokenLocation(site)
	return fmt.Sprintf("%s:%d:%d", location.File, location.Line, location.Column)
}

// referenceFactsWithoutIdentity derives the same facts with no borrow or
// lifetime identity yet; a holder or contained read takes them after
// analysis (allocateHolderReadIdentities).
func (a *Analyzer) referenceFactsWithoutIdentity(place Place, mutable bool, site lexer.Token) ReferenceFacts {
	facts := ReferenceFacts{
		Kind:             ReferenceSharedDirect,
		Referent:         semanticSnapshotType(place.Type),
		MutableAuthority: mutable,
		AddressSpace:     place.AddressSpace,
		AddressStability: AddressStabilityStable,
		Provenance:       referenceProvenance(place),
	}
	if mutable {
		facts.Kind = ReferenceMutableDirect
	}
	if facts.AddressSpace == AddressSpaceNone {
		facts.AddressSpace = AddressSpaceOrdinary
	}
	origins := append([]Place{clonePlace(place)}, clonePlaces(place.AlternativeOrigins)...)
	for index := range origins {
		origins[index].AlternativeOrigins = nil
	}
	facts.OriginPlaces = origins
	seen := map[StorageIdentityID]bool{}
	for _, origin := range origins {
		if origin.StorageIdentity != 0 && !seen[origin.StorageIdentity] {
			seen[origin.StorageIdentity] = true
			facts.StorageIdentities = append(facts.StorageIdentities, origin.StorageIdentity)
		}
	}
	sort.Slice(facts.StorageIdentities, func(i, j int) bool { return facts.StorageIdentities[i] < facts.StorageIdentities[j] })
	if symbol, ok := a.symbols.lookup(place.Root); ok && symbol.AddressStability != "" {
		facts.AddressStability = symbol.AddressStability
	}
	if a.reachedThroughRawReference(place) {
		// Sema knows no origin for these (raw_pointers.md § 18A(6)): whatever is
		// read or reborrowed through one rests on the same unsafe caller's
		// contract. Semantic IR checks every reference reaching the use.
		facts.Provenance, facts.ProofProvenance = ReferenceProvenanceRawPointer, ReferenceProofUnsafeContract
		facts.AddressStability, facts.Validity = AddressStabilityStable, ReferenceValidityProven
		facts.StorageIdentities, facts.InvalidationDomain, facts.EpochDependency = nil, 0, 0
		return facts
	}
	if facts.Provenance == ReferenceProvenanceUnknown {
		facts.AddressStability = AddressStabilityUnknown
		return facts
	}
	// A joined holder is represented when every alternative has the same
	// provenance and none is Arena-backed: the facts name every origin
	// storage and Semantic IR checks them against each reference reaching the
	// read. Mixed provenance or an Arena alternative (several epochs) has no
	// single-domain representation, so uncertainty is preserved (package 15
	// §§25–31; lifetime_analysis.md § 11).
	for _, root := range []string{place.ReferenceHolder, place.Root} {
		if symbol, ok := a.symbols.lookup(root); ok && len(symbol.Type.ReferenceOriginAlternatives) > 1 {
			if domain, generation, uniform := uniformArenaOriginJoin(symbol.Type.ReferenceOriginAlternatives); uniform {
				facts.Provenance = ReferenceProvenanceArena
				facts.Validity = ReferenceValidityDynamicEpoch
				facts.InvalidationDomain = a.placeIdentities.invalidationDomain("arena:" + domain)
				facts.EpochDependency = a.placeIdentities.epochDependency(fmt.Sprintf("arena:%s@%d", domain, generation))
				return facts
			}
			if a.uniformReferenceJoin(symbol.Type, origins) {
				continue
			}
			if !a.provenReferenceJoin(symbol.Type, origins) {
				facts.Provenance = ReferenceProvenanceUnknown
				facts.AddressStability = AddressStabilityUnknown
				return facts
			}
			facts.Provenance = ReferenceProvenanceJoined
		}
	}
	if domain, generation, arena := a.arenaOriginOfPlace(place); arena {
		facts.Provenance = ReferenceProvenanceArena
		facts.Validity = ReferenceValidityDynamicEpoch
		facts.InvalidationDomain = a.placeIdentities.invalidationDomain("arena:" + domain)
		facts.EpochDependency = a.placeIdentities.epochDependency(fmt.Sprintf("arena:%s@%d", domain, generation))
		return facts
	}
	facts.Validity = ReferenceValidityProven
	// A reference or slice into an owning T[] depends on the owner's
	// current backing incarnation; Sema rejects growth while it is live
	// (S1162), so it stays proven and names the backing domain.
	facts.InvalidationDomain = a.dynamicArrayBackingDomainOf(place)
	switch facts.Provenance {
	case ReferenceProvenanceStatic:
		facts.ProofProvenance = "static-storage"
	case ReferenceProvenanceParameter, ReferenceProvenanceReceiver:
		facts.ProofProvenance = "caller-owned-borrow"
	case ReferenceProvenanceDerived:
		facts.ProofProvenance = "reborrow-of-valid-reference"
	case ReferenceProvenanceJoined:
		facts.ProofProvenance = "joined-proven-origins"
	default:
		facts.ProofProvenance = "lexical-borrow"
	}
	if facts.AddressStability == AddressStabilityFixed {
		facts.ProofProvenance = "fixed-address-storage"
	}
	return facts
}

// reachedThroughRawReference reports a Place reached through a holder whose
// reference was formed from a raw pointer.
// Rules: rules/memory/raw_pointers.md — § 18A(4)-(6).
func (a *Analyzer) reachedThroughRawReference(place Place) bool {
	for _, name := range []string{place.ReferenceHolder, place.Root} {
		if symbol, ok := a.symbols.lookup(name); ok && symbol.RawReference {
			return true
		}
	}
	return false
}

// arenaOriginOfPlace reports the Arena domain and expected generation of a
// Place whose root is Arena-backed storage reached through a reference holder.
func (a *Analyzer) arenaOriginOfPlace(place Place) (string, int, bool) {
	symbol, ok := a.symbols.lookup(place.Root)
	if !ok || !typeCarriesReferenceOrigin(symbol.Type) || symbol.Type.ReferenceOriginStorage != StorageOriginArena || symbol.Type.ReferenceOriginName == "" {
		return "", 0, false
	}
	return symbol.Type.ReferenceOriginName, symbol.Type.ReferenceOriginGeneration, true
}

// placeReachedThroughReference reports a Place whose storage is reached
// through an existing reference holder rather than owned by its root.
func (a *Analyzer) placeReachedThroughReference(place Place) bool {
	if place.ReferenceHolder != "" {
		return true
	}
	for _, projection := range place.Projections {
		if projection.Kind == PlaceDereference {
			return true
		}
	}
	symbol, ok := a.symbols.lookup(place.Root)
	return ok && typeCarriesReferenceOrigin(symbol.Type)
}

// recordResolvedPlace publishes the analyzed Place of one expression; later
// resolutions of the same expression replace it with the newest flow facts.
func (a *Analyzer) recordResolvedPlace(expr ast.Expression, place Place) {
	if a.summaryPass || expr == nil {
		return
	}
	if a.resolvedPlaces == nil {
		a.resolvedPlaces = map[ast.Expression]Place{}
	}
	a.resolvedPlaces[expr] = clonePlace(place)
	if member, ok := expr.(*ast.MemberExpression); ok && len(place.Projections) == 0 {
		// A qualified static is named by its member (static.md §§ 5A, 8).
		if _, static := a.ResolvedStaticOf(member.Property); static {
			a.resolvedPlaces[member.Property] = clonePlace(place)
		}
	}
	if referent := dereferenceType(place.Type); place.Type.Kind == ReferenceType && ownsGrowableBacking(referent) {
		// A list is grown and observed through `ref mut list[T]`; its owner is
		// the referent Place (collections.md §§ 13.4-13.5).
		place = a.canonicalDereferencePlace(expr, clonePlace(place), place.Type)
	}
	a.recordDynamicArrayOwner(expr, place)
}

// recordReferencePlan publishes the plan of one reference creation or
// reborrow keyed by its exact AST node.
func (a *Analyzer) recordReferencePlan(node ast.Expression, place Place, mutable, implicit bool, site lexer.Token) {
	if a.summaryPass || node == nil {
		return
	}
	if a.resolvedReferencePlans == nil {
		a.resolvedReferencePlans = map[ast.Expression]ResolvedReferencePlan{}
	}
	plan := ResolvedReferencePlan{
		Facts:     a.referenceFactsForPlace(place, mutable, site),
		Place:     clonePlace(place),
		CopyClass: CopyTrivial,
		Reborrow:  a.placeReachedThroughReference(place),
		Implicit:  implicit,
		Source:    site,
	}
	if mutable {
		plan.CopyClass = CopyMoveOnly
	}
	a.resolvedReferencePlans[node] = plan
	if plan.Reborrow {
		a.recordReferenceUse(node, ReferenceUseReborrow, place, mutable, site)
	}
}

// recordReferenceUse publishes one reference-mediated use keyed by its exact
// AST node; a later, more specific use of the same node (a write after the
// read of its target) replaces the earlier one.
func (a *Analyzer) recordReferenceUse(node ast.Expression, kind ResolvedReferenceUseKind, place Place, mutable bool, site lexer.Token) {
	if a.summaryPass || node == nil {
		return
	}
	if a.resolvedReferenceUses == nil {
		a.resolvedReferenceUses = map[ast.Expression]ResolvedReferenceUse{}
	}
	use := ResolvedReferenceUse{
		Kind:   kind,
		Place:  clonePlace(place),
		Facts:  a.referenceFactsForPlace(place, mutable, site),
		Source: site,
	}
	use.CopyTrivialRead = kind == ReferenceUseRead && CopyClassificationOf(place.Type) == CopyTrivial
	use.TrivialReplacement = kind == ReferenceUseWrite && TriviallyDestructible(place.Type)
	a.resolvedReferenceUses[node] = use
	a.foldPathValidation(node, kind)
	if !a.foldedPathRead(node, use) {
		a.recordReferenceValidationEffect(use)
	}
}

// foldPathValidation leaves the validation effect of an access path to its
// outermost access: `r.a.b` forms one Place and is tested once. The
// intermediate may be visited before or after the outer access. An outer use
// that is not itself tested (a pass or return) gives the test back.
// Rules: rules/memory/reference_model.md — §§ 45, 79(1); rules/errors/panic.md — § 21.
func (a *Analyzer) foldPathValidation(node ast.Expression, kind ResolvedReferenceUseKind) {
	var through ast.Expression
	switch access := node.(type) {
	case *ast.MemberExpression:
		through = access.Object
	case *ast.IndexExpression:
		through = access.Left
	default:
		return
	}
	if a.foldedPathReads == nil {
		a.foldedPathReads = map[ast.Expression]bool{}
	}
	a.foldedPathReads[through] = kind == ReferenceUseRead || kind == ReferenceUseWrite || kind == ReferenceUseReborrow
	inner, visited := a.resolvedReferenceUses[through]
	switch {
	case !visited:
	case a.foldedPathRead(through, inner):
		a.callGraph.removeEffect(a.currentCallable, EffectMayPanicInvalidReference, inner.Source)
	case inner.Kind == ReferenceUseRead:
		a.recordReferenceValidationEffect(inner)
	}
}

// foldedPathRead reports an intermediate read whose outer access carries the
// validity test. An intermediate that is itself a reference is read on its own.
// Rules: rules/memory/reference_model.md — § 45.
func (a *Analyzer) foldedPathRead(node ast.Expression, use ResolvedReferenceUse) bool {
	return use.Kind == ReferenceUseRead && a.foldedPathReads[node] && !typeCarriesReferenceOrigin(use.Place.Type)
}

// recordReferenceReadUse marks an expression evaluated as a value through an
// existing reference as a read use.
func (a *Analyzer) recordReferenceReadUse(expr ast.Expression, typ Type) {
	if a.summaryPass || typ.Kind == InvalidType {
		return
	}
	_, dereference := dereferenceExpression(expr)
	switch expr.(type) {
	case *ast.Identifier, *ast.MemberExpression, *ast.IndexExpression:
	default:
		if !dereference {
			return
		}
	}
	place, ok := a.resolvedPlaces[expr]
	if !ok {
		place, ok = a.resolvePlace(expr)
	}
	// A reference, slice or view stored in an aggregate is read out with the
	// contained origins of its aggregate path (package15 § 101).
	if ok && !dereference && typeCarriesReferenceOrigin(typ) && (typ.Kind == SliceType || typ.Kind == StringViewType || typ.Kind == ReferenceType && typ.Element != nil && typ.Element.Kind == SliceType || !a.placeReachedThroughReference(place)) {
		switch expr := expr.(type) {
		case *ast.MemberExpression, *ast.IndexExpression:
			a.recordContainedRead(expr, place, typ)
		case *ast.Identifier:
			// An implicit member `f` is `self.f` (impl.md § 8).
			if symbol, bound := a.symbols.lookup(expr.Value); bound && symbol.ImplicitMember {
				if member, resolved := a.implicitMemberPlace(expr); resolved {
					a.recordContainedRead(expr, member, typ)
				}
			}
		}
	}
	// MD-063: `*r` is by definition a use through its holder's reference.
	if !ok || !dereference && !a.placeReachedThroughReference(place) {
		return
	}
	if existing, recorded := a.resolvedReferenceUses[expr]; recorded && existing.Kind != ReferenceUseRead {
		return
	}
	if identifier, ok := expr.(*ast.Identifier); ok {
		// Naming a reference holder reads the holder, not the referent.
		if symbol, found := a.symbols.lookup(identifier.Value); found && typeCarriesReferenceOrigin(symbol.Type) && typeCarriesReferenceOrigin(typ) {
			a.recordHolderRead(identifier, symbol)
			return
		}
	}
	a.recordReferenceUse(expr, ReferenceUseRead, place, false, expressionToken(expr))
}

// recordHolderRead publishes, for a direct reference holder kept in a mutable
// binding, the facts of the reference it holds at this read: the holder may
// have been rebound (references.md § 3.4(5)), so its referent Place carries
// every origin that can reach this point (lifetime_analysis.md § 11).
func (a *Analyzer) recordHolderRead(identifier *ast.Identifier, symbol Symbol) {
	if a.summaryPass || !symbol.Local || symbol.Type.Kind != ReferenceType && symbol.Type.Kind != StringViewType || symbol.Type.Kind == ReferenceType && symbol.Type.Element == nil {
		return
	}
	// The held reference's referent: the holder's origin Place with every
	// alternative a rebinding or join can bring here, else `*r`.
	place, ok := a.referencePlaceOrigin(identifier)
	if ok && symbol.Type.Kind == ReferenceType {
		place.Type = *symbol.Type.Element
		for index := range place.AlternativeOrigins {
			place.AlternativeOrigins[index].Type = *symbol.Type.Element
		}
	}
	if !ok {
		place, ok = a.resolvePlace(&ast.PrefixExpression{Token: identifier.Token, Operator: "*", Right: identifier})
	}
	if !ok {
		return
	}
	facts := a.referenceFactsWithoutIdentity(place, symbol.Type.ReferenceMutable, identifier.Token)
	a.resolvedHolderReads[identifier] = facts
}

// ResolvedHolderReadOf returns the facts of one read of a reference holder
// kept in a mutable binding.
func (a *Analyzer) ResolvedHolderReadOf(identifier *ast.Identifier) (ReferenceFacts, bool) {
	if a == nil || identifier == nil {
		return ReferenceFacts{}, false
	}
	facts, ok := a.resolvedHolderReads[identifier]
	return cloneReferenceFacts(facts), ok
}

// recordReferenceWriteUse marks an assignment target reached through a
// mutable reference as a write use.
func (a *Analyzer) recordReferenceWriteUse(target ast.Expression) {
	// Without `*`, assigning to a holder rebinds the holder and writes nothing
	// through it (references.md § 3.4(5); borrowing.md § 8.2).
	if identifier, plain := target.(*ast.Identifier); plain {
		if symbol, found := a.symbols.lookup(identifier.Value); found && typeCarriesReferenceOrigin(symbol.Type) {
			return
		}
	}
	place, ok := a.resolvePlace(target)
	_, dereference := dereferenceExpression(target)
	if !ok || !dereference && !a.placeReachedThroughReference(place) {
		return
	}
	a.recordReferenceUse(target, ReferenceUseWrite, place, true, expressionToken(target))
}

// recordReferenceLifetimeEnd records the resolved end of a holder's borrow.
func (a *Analyzer) recordReferenceLifetimeEnd(holder string, source lexer.Token) {
	a.recordReferenceLifetimeEndBefore(holder, source, lexer.Token{})
}

// recordReferenceLifetimeEndBefore records the end of a holder's borrow and,
// for a last-required-use end, the statement it precedes (MD-065).
func (a *Analyzer) recordReferenceLifetimeEndBefore(holder string, source lexer.Token, before lexer.Token) {
	if a.summaryPass || holder == "" {
		return
	}
	symbol, ok := a.symbols.lookup(holder)
	if !ok || !typeCarriesReferenceOrigin(symbol.Type) {
		return
	}
	place, ok := a.rootPlace(holder)
	if !ok {
		return
	}
	a.referenceLifetimeEnds = append(a.referenceLifetimeEnds, ReferenceLifetimeEnd{
		Holder: holder, Place: clonePlace(place), Source: source,
		Binding: a.bindingIDs[sourceTokenLocation(symbol.Token)], Before: before,
		HolderDepth: symbol.ScopeDepth, EndDepth: a.scopeDepth,
	})
}

// recordCallReferencePlans publishes the borrows of one validated call: an
// owned argument bound to a borrowed parameter is an implicit call-site
// borrow plan (borrowing.md § 15.2), and an existing reference passed on is a
// pass use. Non-holder mutable slice expressions retain their creation/return
// identity and publish a separate shared pass after selection.
// Rules: rules/memory/borrowing.md — §15.2(4), §15.3, §15.4;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§64–67.
func (a *Analyzer) recordCallReferencePlans(callee Function, args []ast.Expression, preparedSpreadValues []bool) {
	if a.summaryPass {
		return
	}
	for index, arg := range args {
		if index < len(preparedSpreadValues) && preparedSpreadValues[index] {
			continue
		}
		parameter, ok := functionParameterForArgument(callee, index)
		if !ok {
			return
		}
		mutable, borrowed := callParameterBorrowMode(parameter)
		if !borrowed {
			continue
		}
		place, ok := a.resolvePlace(arg)
		if !ok {
			if a.recordExpressionReferencePass(arg, mutable) {
				continue
			}
			a.recordTemporaryBorrowPlan(arg, mutable)
			continue
		}
		if argType, typed := a.expressionTypes[arg]; typed && typeCarriesReferenceOrigin(argType) {
			a.recordReferenceUse(arg, ReferenceUsePass, place, mutable, expressionToken(arg))
			continue
		}
		a.recordReferencePlan(arg, place, mutable, true, expressionToken(arg))
	}
}

// ResolvedPlaceOf returns the analyzed Place of an expression. It performs no
// Place resolution, borrow creation, origin inference or diagnostics.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — § 35 "Place-plan query"
func (a *Analyzer) ResolvedPlaceOf(expr ast.Expression) (Place, bool) {
	if a == nil || expr == nil {
		return Place{}, false
	}
	place, ok := a.resolvedPlaces[expr]
	if !ok {
		return Place{}, false
	}
	return clonePlace(place), true
}

// ResolvedReferencePlanOf returns the plan of one reference creation or
// reborrow keyed by its exact AST node (a ref expression, an implicitly
// borrowed call argument, or the bound identifier of a `ref`/`ref mut` match
// payload binding). It never creates borrows or re-resolves anything.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 33-34
func (a *Analyzer) ResolvedReferencePlanOf(expr ast.Expression) (ResolvedReferencePlan, bool) {
	if a == nil || expr == nil {
		return ResolvedReferencePlan{}, false
	}
	plan, ok := a.resolvedReferencePlans[expr]
	if !ok {
		return ResolvedReferencePlan{}, false
	}
	return cloneResolvedReferencePlan(plan), true
}

// ResolvedReferenceUseOf returns the reference-mediated use of one expression.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — § 36 "Reference use plan"
func (a *Analyzer) ResolvedReferenceUseOf(expr ast.Expression) (ResolvedReferenceUse, bool) {
	if a == nil || expr == nil {
		return ResolvedReferenceUse{}, false
	}
	use, ok := a.resolvedReferenceUses[expr]
	if !ok {
		return ResolvedReferenceUse{}, false
	}
	use.Place = clonePlace(use.Place)
	use.Facts = cloneReferenceFacts(use.Facts)
	return use, true
}

// ReferenceLifetimeEnds returns the resolved borrow ends in source order.
func (a *Analyzer) ReferenceLifetimeEnds() []ReferenceLifetimeEnd {
	if a == nil {
		return nil
	}
	out := make([]ReferenceLifetimeEnd, len(a.referenceLifetimeEnds))
	for index, end := range a.referenceLifetimeEnds {
		end.Place = clonePlace(end.Place)
		out[index] = end
	}
	return out
}

// ReferencePolicy returns the CompilationPlan reference policy of this
// analysis (default 64-bit logical epoch on every target).
func (a *Analyzer) ReferencePolicy() layout.ResolvedReferencePolicy {
	if a == nil {
		return layout.ResolvedReferencePolicy{}
	}
	return a.referencePolicy
}

func cloneReferenceFacts(facts ReferenceFacts) ReferenceFacts {
	facts.Referent = semanticSnapshotType(facts.Referent)
	facts.OriginPlaces = clonePlaces(facts.OriginPlaces)
	facts.StorageIdentities = append([]StorageIdentityID(nil), facts.StorageIdentities...)
	return facts
}

func cloneResolvedReferencePlan(plan ResolvedReferencePlan) ResolvedReferencePlan {
	plan.Facts = cloneReferenceFacts(plan.Facts)
	plan.Place = clonePlace(plan.Place)
	return plan
}

// recordReferenceExpressionUse classifies a value expression after inference:
// equality of two references is an equality use, and a value read through an
// existing reference a read use.
func (a *Analyzer) recordReferenceExpressionUse(expr ast.Expression, typ Type) {
	if a.summaryPass || typ.Kind == InvalidType {
		return
	}
	if infix, ok := expr.(*ast.InfixExpression); ok && (infix.Operator == "==" || infix.Operator == "!=") {
		left, leftTyped := a.expressionTypes[infix.Left]
		right, rightTyped := a.expressionTypes[infix.Right]
		if leftTyped && rightTyped && left.Kind == ReferenceType && right.Kind == ReferenceType {
			if place, placed := a.comparedReferencePlace(infix); placed {
				a.recordReferenceUse(expr, ReferenceUseEquality, place, false, infix.Token)
			}
		}
		return
	}
	a.recordReferenceReadUse(expr, typ)
}

// comparedReferencePlace returns the Place of one operand of a reference
// comparison: a holder, or the referent of a borrow or call result. An operand
// whose generation is tested at run time decides, since the comparison then
// may fail.
// Rules: rules/memory/references.md — § 20; rules/memory/reference_model.md — §§ 45, 47.
func (a *Analyzer) comparedReferencePlace(infix *ast.InfixExpression) (Place, bool) {
	var found Place
	placed := false
	for _, operand := range []ast.Expression{infix.Left, infix.Right} {
		place, ok := a.resolvePlace(operand)
		if !ok {
			place, ok = a.referencePlaceOrigin(operand)
		}
		if ok && (!placed || a.referenceFactsForPlace(place, false, infix.Token).Validity == ReferenceValidityDynamicEpoch) {
			found, placed = place, true
		}
	}
	return found, placed
}

// recordReferenceReturnUse marks a returned reference value as a return use.
func (a *Analyzer) recordReferenceReturnUse(value ast.Expression, returnType Type) {
	if a.summaryPass || value == nil || !typeCarriesReferenceOrigin(returnType) {
		return
	}
	if place, placed := a.resolvePlace(value); placed {
		a.recordReferenceUse(value, ReferenceUseReturn, place, returnType.ReferenceMutable, expressionToken(value))
	}
}

// recordReferenceParameterFacts publishes the facts of a ref or ref mut
// parameter as seen by the callee: the caller-owned borrow it receives, with
// its own borrow and lifetime identity, proven by the caller unless the
// referent is Arena-backed, in which case it is dynamic-epoch.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — § 59 "Reference parameters"
//   - rules/memory/borrowing.md — § 11 "Reference values and reborrowing"
func (a *Analyzer) recordReferenceParameterFacts(param FunctionParameter) {
	// An expanded `...ref Types` position is an ordinary reference parameter of
	// its specialization (semantic_ir.md § 27A); a homogeneous variadic is not.
	typePack := param.Type.Element != nil && param.Type.Element.Kind == GenericTypePackType
	// A StringView parameter is a caller-owned shared borrow (MD-126).
	if a.summaryPass || param.Variadic && !typePack || (!param.Ref && !param.MutableRef && param.Type.Kind != ReferenceType && param.Type.Kind != StringViewType) {
		return
	}
	place, ok := a.resolvePlace(&ast.Identifier{Token: param.Token, Value: param.Name})
	if !ok {
		return
	}
	place.RootKind = PlaceRootParameter
	if param.Type.Kind == ReferenceType && param.Type.Element != nil {
		place.Type = *param.Type.Element
	}
	mutable := param.MutableRef || param.Type.Kind == ReferenceType && param.Type.ReferenceMutable
	if a.referenceParameterFacts == nil {
		a.referenceParameterFacts = map[sourceTokenKey]ReferenceFacts{}
	}
	a.referenceParameterFacts[sourceTokenLocation(param.Token)] = a.referenceFactsForPlace(place, mutable, param.Token)
}

// recordForeignReferenceParameterFacts publishes the same call-bounded borrow
// facts for the `ref T` and `ref mut T` parameters of an extern declaration,
// which has no body scope of its own.
// Rules: rules/platform/ffi.md — § 12; rules/memory/borrowing.md — § 11.
func (a *Analyzer) recordForeignReferenceParameterFacts(function Function) {
	outer := a.symbols
	a.symbols = outer.child()
	defer func() { a.symbols = outer }()
	for _, param := range function.Parameters {
		a.symbols.set(param.Name, Symbol{Name: param.Name, Type: param.Type, Token: param.Token, Storage: StorageOriginAutomatic, Local: true, Parameter: true})
		a.recordReferenceParameterFacts(param)
	}
}

// ReferenceParameterFactsOf returns the callee-side reference facts of a
// ref or ref mut parameter.
func (a *Analyzer) ReferenceParameterFactsOf(param FunctionParameter) (ReferenceFacts, bool) {
	if a == nil {
		return ReferenceFacts{}, false
	}
	facts, ok := a.referenceParameterFacts[sourceTokenLocation(param.Token)]
	return cloneReferenceFacts(facts), ok
}

// recordReferenceValidationEffect adds the InvalidReferenceGeneration panic
// effect of a use that Semantic IR validates at run time: a read, write,
// equality or reborrow of a dynamic-epoch reference. Proven references,
// borrow creation, borrow end and passing a reference add no effect, and the
// validation itself neither allocates nor blocks. A later, more specific use
// of the same node replaces the earlier effect.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — P15-48 effects and @noPanic
//   - rules/memory/reference_model.md — § 45 (stale reference use)
//   - rules/errors/panic.md — § 21 "@noPanic"
func (a *Analyzer) recordReferenceValidationEffect(use ResolvedReferenceUse) {
	if a.summaryPass || use.Source.Line <= 0 {
		return
	}
	a.callGraph.removeEffect(a.currentCallable, EffectMayPanicInvalidReference, use.Source)
	if use.Facts.Validity != ReferenceValidityDynamicEpoch || !a.callGraphPathReachable {
		return
	}
	switch use.Kind {
	case ReferenceUseRead, ReferenceUseWrite, ReferenceUseEquality, ReferenceUseReborrow:
	default:
		return
	}
	a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicInvalidReference, Source: use.Source, PanicReasonIDs: []diagnostics.PanicReasonID{diagnostics.PanicReasonInvalidReferenceGeneration}})
}

// uniformReferenceJoin reports a joined holder whose alternatives share one
// provenance and include no Arena-backed origin, so its facts stay checkable.
func (a *Analyzer) uniformReferenceJoin(typ Type, origins []Place) bool {
	for _, alternative := range typ.ReferenceOriginAlternatives {
		if alternative.Storage == StorageOriginArena {
			return false
		}
	}
	if len(origins) < 2 {
		return false
	}
	provenance := referenceProvenance(origins[0])
	for _, origin := range origins[1:] {
		if referenceProvenance(origin) != provenance || provenance == ReferenceProvenanceUnknown {
			return false
		}
	}
	return true
}

// provenReferenceJoin reports a joined holder whose alternatives are all
// known, non-Arena origins (each proven by its own provenance), so the join
// keeps every alternative instead of degrading to unknown (package15 § 20).
func (a *Analyzer) provenReferenceJoin(typ Type, origins []Place) bool {
	for _, alternative := range typ.ReferenceOriginAlternatives {
		if alternative.Storage == StorageOriginArena {
			return false
		}
	}
	if len(origins) < 2 {
		return false
	}
	for _, origin := range origins {
		switch referenceProvenance(origin) {
		case ReferenceProvenanceUnknown, ReferenceProvenanceArena:
			return false
		}
		if origin.AmbiguousProvenance {
			return false
		}
	}
	return true
}

// recordContainedRead publishes the facts of a reference, slice or view read
// out of an aggregate by a field or element path: the contained origin Sema
// tracked for that path, or, for an aggregate parameter or receiver, the
// caller's borrow (package15 § 101; lifetime_analysis.md § 11).
func (a *Analyzer) recordContainedRead(expr ast.Expression, place Place, typ Type) {
	if a.summaryPass {
		return
	}
	origin, ok := a.referencePlaceOrigin(expr)
	if ok && typ.Kind == ReferenceType && typ.Element != nil && typ.Element.Kind != SliceType {
		origin.Type = *typ.Element
		for index := range origin.AlternativeOrigins {
			origin.AlternativeOrigins[index].Type = *typ.Element
		}
	}
	if !ok {
		if place.RootKind != PlaceRootParameter && place.RootKind != PlaceRootReceiver {
			return
		}
		origin = place
	}
	if a.resolvedContainedReads == nil {
		a.resolvedContainedReads = map[ast.Expression]ReferenceFacts{}
	}
	a.resolvedContainedReads[expr] = a.referenceFactsWithoutIdentity(origin, typ.ReferenceMutable, expressionToken(expr))
}

// ResolvedContainedReadOf returns the facts of a reference, slice or view
// read out of an aggregate path.
func (a *Analyzer) ResolvedContainedReadOf(expr ast.Expression) (ReferenceFacts, bool) {
	if a == nil || expr == nil {
		return ReferenceFacts{}, false
	}
	facts, ok := a.resolvedContainedReads[expr]
	return cloneReferenceFacts(facts), ok
}

// allocateHolderReadIdentities gives each holder and contained read its borrow
// and lifetime identity after analysis, in source order, so these reads never
// renumber the identities of other facts.
func (a *Analyzer) allocateHolderReadIdentities() {
	type site struct {
		token lexer.Token
		set   func(ReferenceFacts)
		facts ReferenceFacts
	}
	var sites []site
	for identifier, facts := range a.resolvedHolderReads {
		identifier := identifier
		sites = append(sites, site{identifier.Token, func(f ReferenceFacts) { a.resolvedHolderReads[identifier] = f }, facts})
	}
	for expr, facts := range a.resolvedContainedReads {
		expr := expr
		sites = append(sites, site{expressionToken(expr), func(f ReferenceFacts) { a.resolvedContainedReads[expr] = f }, facts})
	}
	sort.SliceStable(sites, func(i, j int) bool { return tokenBefore(sites[i].token, sites[j].token) })
	for _, entry := range sites {
		key := referenceSiteKey(entry.token)
		entry.facts.Borrow = a.placeIdentities.borrow("borrow:" + key)
		entry.facts.Lifetime = a.placeIdentities.lifetime("lifetime:" + key)
		entry.set(entry.facts)
	}
}

// dynamicArrayBackingDomainOf returns the backing InvalidationDomainID of
// the owning T[] whose element or slice a Place reaches: the longest prefix
// of the Place that is a published dynamic-array owner, followed by an index
// or slice projection. It allocates no identity (zero when none applies).
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 47, 77, 100-101.
func (a *Analyzer) dynamicArrayBackingDomainOf(place Place) InvalidationDomainID {
	for _, name := range []func(Place) (string, bool){dynamicArrayBackingKey, dynamicArrayAccessKey} {
		if domain := a.publishedArrayDomainOf(place, name); domain != 0 {
			return domain
		}
	}
	return 0
}

// WholeSliceDomainOf returns the backing domain of the slice over every element
// of the owning T[] at place, the one `ref owner[..]` depends on. The borrow of
// the owner itself names no element and therefore no backing.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 47, 77.
func (a *Analyzer) WholeSliceDomainOf(place Place) InvalidationDomainID {
	place.Projections = append(append([]PlaceProjection(nil), place.Projections...), PlaceProjection{Kind: PlaceSlice})
	return a.dynamicArrayBackingDomainOf(place)
}

// publishedArrayDomainOf finds the longest strict prefix of a Place that an
// element or slice step follows and whose owner published a domain under the
// given naming.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 24, 47, 77, 100-101.
func (a *Analyzer) publishedArrayDomainOf(place Place, name func(Place) (string, bool)) InvalidationDomainID {
	for length := len(place.Projections) - 1; length >= 0; length-- {
		next := place.Projections[length].Kind
		if next != PlaceIndex && next != PlaceSlice {
			continue
		}
		prefix := place
		prefix.Projections = place.Projections[:length]
		key, known := name(prefix)
		if !known {
			continue
		}
		if domain, ok := a.placeIdentities.knownInvalidationDomain(key); ok {
			return domain
		}
	}
	return 0
}

// typeContainsDynamicArray reports an owning T[] in a type or any stored
// field, payload or element of it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 102-104.
func typeContainsDynamicArray(typ Type, visiting map[string]bool) bool {
	if _, dynamic := ResolveDynamicArrayPlan(typ); dynamic {
		return true
	}
	key := canonicalTypeIdentity(typ)
	if visiting[key] {
		return false
	}
	visiting[key] = true
	for _, field := range typ.Fields {
		if typeContainsDynamicArray(field.Type, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && typeContainsDynamicArray(*variant.Payload, visiting) {
			return true
		}
		for _, field := range variant.PayloadFields {
			if typeContainsDynamicArray(field.Type, visiting) {
				return true
			}
		}
	}
	for _, argument := range typ.TypeArgs {
		if typeContainsDynamicArray(argument, visiting) {
			return true
		}
	}
	return typ.Element != nil && typ.Kind != ReferenceType && typeContainsDynamicArray(*typ.Element, visiting)
}
