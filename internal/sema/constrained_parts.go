package sema

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// constrainedPart names the constrained value around a part and the first of
// its contracts that a change of the part can break.
// Rules: rules/types/contracts.md — §§ 17.1(2), 17.2(1).
type constrainedPart struct {
	Container Type
	Contract  Contract
}

// contractChange says what an operation may do to a value with contracts.
type contractChange struct {
	// Values: elements, fields or payloads get other values. Grows and Shrinks:
	// the number of elements changes. Reorders: the same elements lie elsewhere.
	Values, Grows, Shrinks, Reorders bool
}

// contractChangedBy is the first effective contract of typ whose truth a change
// may alter. A contract that compares whole values sees every change; the
// length contracts only see the number of elements.
// Rules: rules/types/contracts.md — §§ 7, 9(4), 9(8), 17.1(2), 17.2(2).
func contractChangedBy(typ Type, change contractChange) (Contract, bool) {
	for _, contract := range typ.Contracts {
		affected := true
		switch contract := contract.(type) {
		case LengthContract:
			switch contract.Name {
			case "minLen", "minByteLen":
				affected = change.Shrinks
			case "maxLen", "maxByteLen":
				affected = change.Grows
			default:
				affected = change.Grows || change.Shrinks
			}
		case MarkerContract:
			switch contract.Name {
			case "notEmpty":
				affected = change.Shrinks
			case "unique":
				affected = change.Values || change.Grows
			}
		}
		if affected && change != (contractChange{}) {
			return contract, true
		}
	}
	return nil, false
}

// constrainedAround finds the constrained value a write below place could make
// invalid: the innermost one that stores the part itself. Storage behind a
// reference, slice or view belongs to no value that merely holds it.
// Rules: rules/types/contracts.md — §§ 17.1(2), 17.2(1)-(3).
func (a *Analyzer) constrainedAround(place Place) (constrainedPart, bool) {
	symbol, known := a.symbols.lookup(place.Root)
	if !known {
		return constrainedPart{}, false
	}
	typ := symbol.Type
	var found constrainedPart
	enclosed := false
	for index := 0; index < len(place.Projections); index++ {
		projection := place.Projections[index]
		for typ.Kind == ReferenceType && typ.Element != nil {
			typ, found, enclosed = *typ.Element, constrainedPart{}, false
		}
		if projection.Kind == PlaceDereference {
			continue
		}
		if typ.Kind == SliceType || typ.Kind == StringViewType {
			found, enclosed = constrainedPart{}, false
		}
		if contract, affected := contractChangedBy(typ, contractChange{Values: true}); affected && !enclosed {
			found, enclosed = constrainedPart{Container: typ, Contract: contract}, true
		}
		part, ok := partType(typ, projection)
		if !ok {
			// The path goes on through storage without a known type; what
			// encloses it so far still does.
			return found, enclosed
		}
		typ = part
	}
	return found, enclosed
}

// partType is the type one projection of a value of type typ leads to. A slice
// keeps the sequence, so that the next index finds its elements.
// Rules: rules/types/contracts.md — § 17.1(2).
func partType(typ Type, projection PlaceProjection) (Type, bool) {
	switch projection.Kind {
	case PlaceIndex:
		if typ.Element != nil {
			return *typ.Element, true
		}
	case PlaceSlice:
		typ.Contracts = nil
		return typ, true
	case PlaceField:
		for _, field := range typ.Fields {
			if field.Name == projection.Name {
				return field.Type, true
			}
		}
	case PlaceUnionPayload:
		for _, variant := range typ.UnionVariants {
			if variant.Name != projection.Name {
				continue
			}
			if variant.Payload != nil {
				return *variant.Payload, true
			}
			// Named payload fields are reached by a field projection.
			return Type{Kind: StructType, Fields: variant.PayloadFields}, true
		}
	}
	return Type{}, false
}

// rejectConstrainedPartAccess reports mutable access to a part of a constrained
// value that could break a contract the access knows nothing about.
// Rules: rules/types/contracts.md — § 17.2; rules/memory/borrowing.md — § 38.
func (a *Analyzer) rejectConstrainedPartAccess(place Place, token lexer.Token, action string) bool {
	for _, candidate := range placeOriginAlternatives(place) {
		if part, enclosed := a.constrainedAround(candidate); enclosed {
			a.reportConstrainedPartAccess(part, token, action+" "+candidate.String())
			return true
		}
	}
	return false
}

// rejectConstrainedElements reports mutable access to every element of place.
// Rules: rules/types/contracts.md — § 17.2(3).
func (a *Analyzer) rejectConstrainedElements(place Place, token lexer.Token, action string) bool {
	return a.rejectConstrainedPartAccess(appendPlaceProjection(place, PlaceProjection{Kind: PlaceIndex, DynamicIndex: true, Token: token}), token, action)
}

// reportConstrainedPartAccess names the contract a mutable access could break and
// the two ways that keep it.
// Rules: rules/types/contracts.md — §§ 17.2(1)-(2); rules/memory/borrowing.md — § 38.
func (a *Analyzer) reportConstrainedPartAccess(part constrainedPart, token lexer.Token, access string) {
	name := typeDisplayName(part.Container)
	a.addErrorAtTokenWithMetadataAndPrevious(token, contractSource(part.Contract), diagnostics.ConstrainedPartMutation,
		fmt.Sprintf("The access does not know the contract of %s and could leave a value that breaks it. Assign the part directly, which is checked, or work through a `ref mut %s` of the whole value.", name, name),
		"cannot %s: it could break the contract %s of %s", access, describeContract(part.Contract), name)
}

// memberChange is what a compiler-known member does to its receiver; an unknown
// mutating member may do anything.
// Rules: rules/types/contracts.md — § 17.2(4); rules/collections/collections.md — § 27.
func memberChange(member CompilerKnownMember) contractChange {
	switch member.Name {
	case "Reserve":
		return contractChange{}
	case "Append":
		return contractChange{Values: true, Grows: true}
	case "Clear", "Pop", "Remove", "RemoveAt", "RemoveRange":
		return contractChange{Shrinks: true}
	case "Reverse", "Sort", "SortBy":
		return contractChange{Reorders: true}
	case "Fill":
		return contractChange{Values: true}
	}
	return contractChange{Values: true, Grows: true, Shrinks: true, Reorders: true}
}

// rejectContractBypass reports a compiler-known mutating member whose effect a
// contract of the receiver, or of a value around it, cannot be checked against:
// the operation has no way to report the failure, so the type does not have it.
// Rules: rules/types/contracts.md — § 17.2(4).
func (a *Analyzer) rejectContractBypass(receiverType Type, place Place, placed bool, member CompilerKnownMember, token lexer.Token) bool {
	change := memberChange(member)
	if change == (contractChange{}) {
		return false
	}
	owner := dereferenceType(receiverType)
	if contract, affected := contractChangedBy(owner, change); affected {
		name := typeDisplayName(owner)
		a.addErrorAtTokenWithMetadataAndPrevious(token, contractSource(contract), diagnostics.ConstrainedPartMutation,
			fmt.Sprintf("%s cannot report a broken contract, so %s does not have it. Build the new value from an unconstrained one and convert it with `try %s(value)`.", member.Name, name, name),
			"%s is not available on %s: it could break the contract %s", member.Name, name, describeContract(contract))
		return true
	}
	return placed && a.rejectConstrainedPartAccess(place, token, "call "+member.Name+" on")
}
