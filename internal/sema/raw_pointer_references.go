package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// MD-070 RawPtr-to-safe-reference conversions. `RawPtr[T].AsRef` and
// `RawPtr[T].AsRefMut` are the only spellings that form a safe reference
// from a raw pointer; both are unsafe compiler-known properties of RawPtr[T]
// alone, add no lifetime syntax, and never convert implicitly. The result is
// an ordinary Sec reference: copying, reborrowing, escape analysis and borrow
// ends follow the usual rules. Obligations Sema cannot prove remain the
// caller's unsafe responsibility; obligations Sema can disprove, such as a
// proven-null pointer, are compile-time errors even inside `unsafe`.
//
// Rules:
//   - rules/memory/raw_pointers.md — § 18A "Forming safe references" (MD-070)
//   - rules/compiler/compiler_known_members.md — "RawPtr[T] compiler-known members"

// inferRawPointerReferenceConversion types `pointer.AsRef` and
// `pointer.AsRefMut`.
// Rules: rules/memory/raw_pointers.md — §§18(2–5),18A,34.
func (a *Analyzer) inferRawPointerReferenceConversion(member *ast.MemberExpression, pointer Type) (Type, expressionValue, bool) {
	if !a.summaryPass {
		delete(a.rawReferenceConversions, member)
	}
	invalid := expressionValue{Display: member.String()}
	operation := "RawPtr." + member.Property.Value
	mutable := member.Property.Value == "AsRefMut"
	if !a.authorizeUnsafe(UnsafeRawToSafeReference, operation, member.Property.Token, nil, rawPointerObligations(pointer, member.Property.Value)) {
		reference := "ref T"
		if mutable {
			reference = "ref mut T"
		}
		a.reportRawPointerUnsafe(member.Property.Token, pointer, member.Property.Value,
			"%s requires unsafe because it asserts that the raw pointer is a valid %s for the reference's whole live range", operation, reference)
		return Type{Kind: InvalidType}, invalid, true
	}
	element := compilerKnownRawPointerElement(pointer)
	if element.Kind == InvalidType || element.Kind == VoidType {
		a.reportInvalidRawPointerOperation(member.Property.Token, rawPointerTypedHelp, "RawPtr[void].%s cannot form a safe reference; interpret the pointer as a concrete RawPtr[T] first", member.Property.Value)
		return Type{Kind: InvalidType}, invalid, true
	}
	if a.rejectProvenNullDereference(member, member.Property.Value) {
		return Type{Kind: InvalidType}, invalid, true
	}
	if a.rejectKnownRawOriginConflict(member, mutable) {
		return Type{Kind: InvalidType}, invalid, true
	}
	if a.rejectMisalignedRawAddress(member, element) {
		return Type{Kind: InvalidType}, invalid, true
	}
	if origin, known := a.knownRawPointerOrigin(member.Object); known && mutable && !origin.Mutable && a.checkBorrowCreationPlace(origin, true, member.Property.Token) {
		return Type{Kind: InvalidType}, invalid, true
	}
	result := Type{Name: referenceTypeName(element, mutable), Kind: ReferenceType, Element: &element, ReferenceMutable: mutable}
	a.recordRawReferenceOrigin(member, mutable, &result)
	a.recordRawReferenceConversion(member, pointer, result)
	return result, invalid, true
}

// formedFromRawPointer reports `pointer.AsRef`, `pointer.AsRefMut`, a holder of
// such a reference or a borrow taken through one.
// Rules: rules/memory/raw_pointers.md — § 18A(5)-(6).
func (a *Analyzer) formedFromRawPointer(value ast.Expression) bool {
	switch value := value.(type) {
	case *ast.MemberExpression:
		_, formed := a.rawReferenceConversions[value]
		return formed
	case *ast.Identifier:
		source, known := a.symbols.lookup(value.Value)
		return known && source.RawReference
	}
	// `ref editor.Field` narrows a raw-formed reference and keeps its contract.
	return a.resolvedReferencePlans[value].Facts.ProofProvenance == ReferenceProofUnsafeContract
}

// recordRawPointerOriginBinding remembers the Place an immutable RawPtr[T]
// binding takes its address from (`place.Ptr`, `r.Ptr` or `(*r).Ptr`; the
// latter two address the referent), including immutable pointer copy chains.
// Copying the address preserves provenance but does not retain the owner or
// grant safe-reference authority.
// Rules: rules/memory/raw_pointers.md §§5.1,23(2,5–7),24(3–7),32(3);
// rules/corrections/applied/md070-rawptr-safe-reference-conversions-correction-20261021.md §4(2),§5(3).
func (a *Analyzer) recordRawPointerOriginBinding(name string, value ast.Expression) {
	defer a.recordRawPointerBindingFact(name)
	a.recordRawPointerKnowledgeBinding(name, value)
	symbol, ok := a.symbols.lookup(name)
	if ok && symbol.Type.Kind == ReferenceType && a.formedFromRawPointer(value) {
		symbol.RawReference = true
		a.symbols.set(name, symbol)
	}
}

// rejectKnownRawOriginConflict applies MD-070 § 5(3) where Sema knows the
// pointer's origin: forming `ref mut T` while any live borrow overlaps the
// origin, or `ref T` while a mutable one does, is a proven authority
// conflict, and an origin whose owner no longer holds a value is a proven
// dangling address. Raw reads/writes obey the same availability and live-borrow
// obligations, without forming a safe reference or extending storage lifetime.
// Rules: rules/memory/raw_pointers.md — §§11–13,17(3–5),18(5),23(4),24(7),34;
// rules/corrections/applied/md070-rawptr-safe-reference-conversions-correction-20261021.md — §5(3).
func (a *Analyzer) rejectKnownRawOriginConflict(member *ast.MemberExpression, mutable bool) bool {
	if a.rejectKnownRawAddressConflict(member) {
		return true
	}
	origin, known := a.knownRawPointerOrigin(member.Object)
	if !known {
		return false
	}
	if invalidatedAt, _, _, unavailable := a.unavailablePlace(origin); unavailable {
		access := "form a reference to"
		switch member.Property.Value {
		case "Read", "VolatileRead":
			access = "read from"
		case "Write", "VolatileWrite":
			access = "write to"
		}
		a.reportRawPointerProvenInvalid(member.Property.Token, invalidatedAt, diagnostics.RawPointerDanglingOrigin, "originating value became unavailable here",
			"Keep the originating storage live and owned for the complete access or reference lifetime, or obtain a new pointer from valid storage. Adding unsafe cannot restore a moved or destroyed value, and a raw pointer does not retain its owner.",
			"RawPtr.%s through %s would %s %s, which no longer holds a value; unsafe does not make a known dangling address valid", member.Property.Value, member.Object.String(), access, origin.String())
		return true
	}
	action := "form a shared reference through RawPtr.AsRef to"
	if member.Property.Value == "Read" || member.Property.Value == "VolatileRead" {
		action = "read through RawPtr." + member.Property.Value + " from"
	}
	if mutable {
		action = "form a mutable reference through RawPtr.AsRefMut to"
		if member.Property.Value == "Write" || member.Property.Value == "VolatileWrite" {
			action = "write through RawPtr." + member.Property.Value + " to"
		}
		return a.checkBorrowedMutationPlaceForAction(origin, member.Property.Token, action)
	}
	return a.checkBorrowedReadPlaceForAction(origin, member.Property.Token, action)
}
