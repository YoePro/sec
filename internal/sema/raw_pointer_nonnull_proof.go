package sema

import "sec/internal/ast"

// provenNonNullRawPointerBinding retains only immutable copied evidence or a
// dominating path test on a binding stable for the whole callable. Mutable,
// volatile and escaped bindings cannot retain a test across unknown writes.
// This discharges only non-nullness, never lifetime, alignment or authority.
// Rules: rules/platform/ffi.md — §11; rules/memory/raw_pointers.md — §§7,18A,32.
func (a *Analyzer) provenNonNullRawPointerBinding(name string) (Symbol, bool) {
	symbol, ok := a.symbols.lookup(name)
	if !ok || symbol.Volatile || !isNullablePointerType(dereferenceType(symbol.Type)) || symbol.RawPointerNull && !symbol.Mutable {
		return Symbol{}, false
	}
	if symbol.RawPointerNonNull && !symbol.Mutable {
		return symbol, true
	}
	if !a.currentStableBindings[name] {
		return Symbol{}, false
	}
	for _, active := range a.activeConditionFacts {
		if active.fact.Condition != nil && conditionProvesRawNullability(active.fact.Condition, name, active.fact.Kind != ConditionFactLogicalRHSFalse, false) {
			return symbol, true
		}
	}
	return Symbol{}, false
}

// ResolvedRawReferenceConversion records the independently established
// non-null proof at an accepted unsafe AsRef/AsRefMut property. A false flag
// leaves that obligation with the unsafe caller; a true one proves no other
// safe-reference obligations. The source pointer type remains nullable.
// Rules: rules/platform/ffi.md — §11; rules/memory/raw_pointers.md — §§18A,32(2–3).
type ResolvedRawReferenceConversion struct {
	Pointer, Reference Type
	NonNullProven      bool
	// Facts are the ordinary reference facts of the formed reference. Its
	// validity rests on the unsafe caller's contract, not on a compiler proof;
	// OriginPlaces names the originating Place when Sema knows it.
	Facts ReferenceFacts
}

// recordRawReferenceConversion snapshots the accepted conversion using only
// the current compiler path facts, without manufacturing complete validity.
// Rules: rules/memory/raw_pointers.md — §§18A,32(2–3); rules/platform/ffi.md — §11.
func (a *Analyzer) recordRawReferenceConversion(member *ast.MemberExpression, pointer, reference Type) {
	if a.summaryPass || a.iterationDependencyProbe || !a.callGraphPathReachable {
		return
	}
	proven := false
	if id, ok := member.Object.(*ast.Identifier); ok {
		_, proven = a.provenNonNullRawPointerBinding(id.Value)
	}
	a.rawReferenceConversions[member] = ResolvedRawReferenceConversion{semanticSnapshotType(pointer), semanticSnapshotType(reference), proven, a.rawReferenceFacts(member, reference)}
}

// rawReferenceFacts are the facts of a reference formed from a raw pointer:
// a new borrow and lifetime at the property, with validity asserted by the
// unsafe caller: valid storage at this one address for the whole live range,
// so the address is stable for it. A bare address never yields a static or
// unconstrained lifetime.
// Rules: rules/memory/raw_pointers.md — §§ 18(2)-(5), 18A(4)-(6).
func (a *Analyzer) rawReferenceFacts(member *ast.MemberExpression, reference Type) ReferenceFacts {
	key := referenceSiteKey(member.Property.Token)
	facts := ReferenceFacts{
		Kind: ReferenceSharedDirect, Referent: semanticSnapshotType(*reference.Element),
		MutableAuthority: reference.ReferenceMutable, AddressSpace: AddressSpaceOrdinary,
		Borrow: a.placeIdentities.borrow("borrow:" + key), Lifetime: a.placeIdentities.lifetime("lifetime:" + key),
		Validity: ReferenceValidityProven, ProofProvenance: ReferenceProofUnsafeContract,
		AddressStability: AddressStabilityStable, Provenance: ReferenceProvenanceRawPointer,
	}
	if reference.ReferenceMutable {
		facts.Kind = ReferenceMutableDirect
	}
	if ident, ok := member.Object.(*ast.Identifier); ok {
		if symbol, found := a.symbols.lookup(ident.Value); found && !symbol.Mutable && symbol.RawPointerOrigin != nil {
			// Only the unsafe caller ties the address to this Place, so it is
			// no proven origin storage.
			facts.OriginPlaces = []Place{clonePlace(*symbol.RawPointerOrigin)}
		}
	}
	return facts
}

// ResolvedRawReferenceConversionOf returns detached, occurrence-specific proof
// facts. Unknown or rejected properties have no successful conversion fact.
// Rules: rules/compiler/compiler_analysis.md — §18; rules/memory/raw_pointers.md — §32.
func (a *Analyzer) ResolvedRawReferenceConversionOf(member *ast.MemberExpression) (ResolvedRawReferenceConversion, bool) {
	if a == nil || member == nil {
		return ResolvedRawReferenceConversion{}, false
	}
	fact, ok := a.rawReferenceConversions[member]
	if !ok {
		return ResolvedRawReferenceConversion{}, false
	}
	fact.Pointer = semanticSnapshotType(fact.Pointer)
	fact.Reference = semanticSnapshotType(fact.Reference)
	fact.Facts = cloneReferenceFacts(fact.Facts)
	return fact, true
}
