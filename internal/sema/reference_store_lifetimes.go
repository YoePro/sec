package sema

import (
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// checkReferenceStoreLifetime rejects a store into externally reachable storage
// unless every retained origin is proven to cover the destination lifetime.
// Independent borrowed parameters supply no outlives relation merely because
// both are valid during this call. Unknown is a missing proof, not a dangling
// pointer claim. Existing local/match/free-specific diagnostics run first.
// Rules: rules/memory/references.md §§7(1)-(8),10(1)-(6);
// rules/memory/lifetime_analysis.md §§12.1,13.3,15.1,29.1-29.2;
// rules/analysis/escape_analysis.md §§6(6),10.2.
func (a *Analyzer) checkReferenceStoreLifetime(target, value ast.Expression) bool {
	if identifier, holder := target.(*ast.Identifier); holder {
		if symbol, known := a.symbols.lookup(identifier.Value); known && symbol.Local && symbol.Storage != StorageOriginStatic {
			return false
		}
	}
	destination, ok := a.resolvePlace(target)
	if !ok {
		return false
	}
	if !a.externallyReachable(destination) {
		return false
	}
	// Unrelated type mismatches keep the assignment validator's diagnostic.
	if !canInitialize(destination.Type, a.expressionTypes[value], value) {
		return false
	}
	return a.checkStoredReferences(target, value, destination)
}

// checkStoredReferences requires every reference value carries to cover the
// lifetime of the externally reachable destination that keeps it.
// Rules: rules/memory/references.md §§7(1)-(8),10(1)-(6);
// rules/memory/lifetime_analysis.md §§12.1,13.3,15.1,29.1-29.2.
func (a *Analyzer) checkStoredReferences(target, value ast.Expression, destination Place) bool {
	var origins []localReferenceOrigin
	if origin, known := a.directReferenceOrigin(value); known {
		origins = append(origins, origin)
	}
	children := a.containedReferenceOrigins(value)
	paths := make([]string, 0, len(children))
	for path := range children {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		origins = append(origins, children[path])
	}
	// Opaque direct references must not gain a proof from an empty origin set.
	typ := a.expressionTypes[value]
	empty := a.constructedVariantOf(value, typ) == "None"
	if plan, known := a.resolvedUnionConstructions[value]; known && plan.Kind == ResolvedUnionVariantEmpty {
		empty = true
	}
	if identifier, known := value.(*ast.Identifier); known && isOptionType(typ) {
		emptyValue, proven := a.knownVariantTest(identifier.Value, "None")
		empty = empty || (proven && emptyValue)
	}
	if len(origins) == 0 && !empty && typeContainsReference(typ, map[string]bool{}) {
		origins = append(origins, localReferenceOrigin{Unknown: true, Token: expressionToken(value)})
	}
	return a.checkStoredOrigins(target, value, origins, destination)
}

// checkStoredOrigins requires every origin to cover the lifetime of the
// externally reachable destination that keeps value.
// Rules: rules/memory/references.md §§7(1)-(8),10(1)-(6);
// rules/memory/lifetime_analysis.md §§12.1,13.3,15.1,29.1-29.2.
func (a *Analyzer) checkStoredOrigins(target, value ast.Expression, origins []localReferenceOrigin, destination Place) bool {
	for _, origin := range origins {
		if a.noteEnvironmentStore(origin, destination) {
			continue
		}
		sources := localOriginPlaces(origin)
		proven := !origin.Unknown && len(sources) > 0
		for _, source := range sources {
			for _, dest := range placeOriginAlternatives(destination) {
				proven = proven && (referenceStoreOutlives(source, dest) || a.constructedFromCaller(source, dest))
			}
		}
		if proven {
			continue
		}
		introduced := origin.Token
		if introduced.Line == 0 && len(sources) > 0 {
			introduced = sources[0].RootToken
		}
		if introduced.Line == 0 {
			introduced = expressionToken(value)
		}
		before := len(a.errors)
		a.reportEscapeAssignmentDiagnostic(target, value, introduced, diagnostics.EscapeOuterPlace,
			"cannot prove that reference stored in %s remains valid for the destination's lifetime; the source and destination have no proven outlives relationship", destination.String())
		if len(a.errors) > before {
			problem := &a.errors[len(a.errors)-1]
			problem.ProofState = diagnostics.ProofUnproven
			problem.Help = "Keep the reference in storage whose lifetime is proven to be covered by its referent, or store an owned value. Independent parameters and a reference field do not establish that relationship."
			problem.RelatedLabel = "source reference or carrier declared here"
			for i := range problem.EscapeCauses {
				problem.EscapeCauses[i].Incomplete = true
				for j := range problem.EscapeCauses[i].Steps {
					step := &problem.EscapeCauses[i].Steps[j]
					if step.Kind == "origin" {
						step.Message = "source reference validity is bounded by its storage and borrowing contract"
					}
				}
			}
		}
		return true
	}
	return false
}

// externallyReachable reports storage that outlives the current invocation.
// Rules: rules/memory/references.md §§7(1)-(8); rules/memory/lifetime_analysis.md §§12.1,13.3.
func (a *Analyzer) externallyReachable(destination Place) bool {
	for _, place := range placeOriginAlternatives(destination) {
		symbol, known := a.symbols.lookup(place.Root)
		if placeHasDereference(place) || place.RootKind == PlaceRootDeref || place.RootKind == PlaceRootReceiver || place.RootKind == PlaceRootStatic || (known && symbol.Parameter && typeCarriesReferenceOrigin(symbol.Type)) {
			return true
		}
	}
	return false
}

// referenceStoreOutlives accepts static origins or the same resolved storage
// authority. Owned field/index projections share their containing lifetime;
// dereferencing a reference field switches authority and cannot be erased by
// comparing root names. Dynamic or unresolved authority paths prove nothing.
// Rules: rules/memory/lifetime_analysis.md §§12.1,12.3,29.2;
// rules/memory/references.md §§7(1),10(6),12(2)-(7).
func referenceStoreOutlives(source, destination Place) bool {
	if source.AmbiguousProvenance || destination.AmbiguousProvenance {
		return false
	}
	if source.RootKind == PlaceRootStatic && !placeHasDereference(source) {
		return true
	}
	source = referenceStoreAuthority(source)
	destination = referenceStoreAuthority(destination)
	if source.RootID == 0 || destination.RootID == 0 {
		return false
	}
	if source.StorageIdentity != 0 && destination.StorageIdentity != 0 && source.StorageIdentity != destination.StorageIdentity {
		return false
	}
	for _, place := range []Place{source, destination} {
		for _, projection := range place.Projections {
			if projection.DynamicIndex || projection.Kind == PlaceProperty || projection.DynamicRange != 0 {
				return false
			}
		}
	}
	return samePlaceIdentity(source, destination)
}

// constructedFromCaller accepts a caller-owned referent stored in the instance
// an init builds: the instance reaches the caller as the result of the
// construction, whose summary keeps the borrow.
// Rules: rules/declarations/impl.md §§15-16; rules/memory/lifetime_analysis.md §§14.7,28.
func (a *Analyzer) constructedFromCaller(source, destination Place) bool {
	if !a.currentFunctionMetadata.Initializer || destination.Root != "self" || placeHasDereference(destination) || source.AmbiguousProvenance {
		return false
	}
	symbol, known := a.symbols.lookup(source.Root)
	return known && symbol.Parameter && (typeCarriesReferenceOrigin(symbol.Type) || placeHasDereference(source))
}

// referenceStoreAuthority retains the full path through the last reference
// boundary, so self.field and self.borrowed.field have distinct lifetime roots.
// The result is a detached view; source Place facts remain immutable.
// Rules: rules/memory/references.md §§6(1)-(3),12(2)-(7);
// rules/memory/lifetime_analysis.md §§12.1,29.2.
func referenceStoreAuthority(place Place) Place {
	last := -1
	for i, projection := range place.Projections {
		if projection.Kind == PlaceDereference {
			last = i
		}
	}
	place.Projections = place.Projections[:last+1]
	return place
}
