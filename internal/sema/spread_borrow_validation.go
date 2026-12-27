package sema

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// spreadElement is the expression that stands for one expanded slot. An element
// that can hold a borrow is named as `source[index]`, so its origin, its escapes
// and its call borrow are those of the same element written out; a negative
// index names an element of a source whose length is unknown. Any other element
// is a plain copy and stands for its source. The source itself is analyzed once,
// by the caller.
// Rules: rules/declarations/spread.md §§3,4,4.3; rules/memory/lifetime_analysis.md §§14,28;
// rules/memory/borrowing.md §§12–14.
func (a *Analyzer) spreadElement(spread *ast.SpreadExpression, element Type, index int64) ast.Expression {
	if !spreadElementNeedsProvenance(element, map[string]bool{}) {
		return a.spreadSource(spread)
	}
	if element.Kind == ReferenceType {
		element = a.referenceTypeWithOriginFromExpression(element, spread.Value)
	}
	source := a.spreadSource(spread)
	at := expressionToken(spread.Value)
	if index < 0 {
		selected := &ast.IndexExpression{Token: at, Left: source, Index: &ast.Identifier{Token: at, Value: "$element"}}
		a.expressionTypes[selected] = element
		return &ast.SpreadExpression{Token: spread.Token, Value: selected}
	}
	selected := indexedPlace(source, big.NewInt(index), at)
	a.expressionTypes[selected] = element
	return selected
}

// recordSpreadReferent gives a fixed array spread through a reference the
// expression `*source`, which reads the array once. A source that is a Place is
// analyzed as that read; a computed reference already was.
// Rules: rules/declarations/spread.md §§3,4; rules/memory/references.md § 3.
func (a *Analyzer) recordSpreadReferent(spread *ast.SpreadExpression, array Type) {
	delete(a.spreadReferents, spread)
	if typ, known := a.expressionTypes[spread.Value]; !known || typ.Kind != ReferenceType {
		return
	}
	at := expressionToken(spread.Value)
	at.Lexeme = "*"
	referent := &ast.PrefixExpression{Token: at, Operator: "*", Right: spread.Value}
	if _, stored := a.resolvePlace(spread.Value); stored {
		if typ, _ := a.inferExpression(referent); typ.Kind == InvalidType {
			return
		}
	}
	a.expressionTypes[referent] = array
	a.spreadReferents[spread] = referent
}

// spreadSource is the expression whose value a spread expands.
// Rules: rules/declarations/spread.md §3.
func (a *Analyzer) spreadSource(spread *ast.SpreadExpression) ast.Expression {
	if referent, known := a.spreadReferents[spread]; known {
		return referent
	}
	return spread.Value
}

// validatePreparedSpreadBorrow checks each source read once against earlier
// call reservations. Prepared copies do not borrow their array, but reading
// that array must not overlap an already prepared exclusive argument. A
// reference parameter takes an element only when the element is a reference:
// spread never borrows an element that the call does not write as a borrow.
// Rules: rules/declarations/spread.md §§3,4.2–4.4;
// rules/memory/borrowing.md §15.4(1–5).
func (a *Analyzer) validatePreparedSpreadBorrow(plan *ResolvedCallArgumentPlan, index int, parameter FunctionParameter, reservations []borrowRecord, read, blocked map[int]bool, at lexer.Token) bool {
	if plan == nil || index >= len(plan.Expanded) || plan.Expanded[index].Source < 0 || plan.Expanded[index].Source >= len(plan.Sources) {
		a.reportCapabilityUnavailable(at, "Pass the arguments separately until their spread preparation facts are available.", "spread argument has no resolved per-element preparation")
		return false
	}
	sourceIndex := plan.Expanded[index].Source
	source := plan.Sources[sourceIndex].Expression
	if blocked[sourceIndex] {
		return false
	}
	container, known := a.ResolvedTypeOf(source)
	container = dereferenceType(container)
	if mutable, borrowed := callParameterBorrowMode(parameter); known && borrowed && container.Element != nil && !typeCarriesReferenceOrigin(*container.Element) {
		blocked[sourceIndex] = true
		borrow := "ref"
		if mutable {
			borrow = "ref mut"
		}
		a.addErrorAtTokenWithMetadata(at, diagnostics.BorrowExplicitRefRequired,
			"A spread copies elements and never borrows them. Write the borrowed elements as separate arguments, such as `"+source.String()+"[0]`.",
			"cannot spread %s into parameter %s; its %s argument must be written as a separate argument", typeDisplayName(container), parameter.Name, borrow)
		return false
	}
	if read[sourceIndex] {
		return true
	}
	read[sourceIndex] = true
	if !a.validatePreparedSpreadSourceRead(source, index, reservations, at) {
		blocked[sourceIndex] = true
		return false
	}
	return true
}

// validatePreparedSpreadSourceRead checks source evaluation even when a spread
// supplies no expanded slots. A computed source is evaluated like any other
// argument: its accesses end before the call, unless they relocate or end what
// an earlier argument refers to.
// Rules: rules/declarations/spread.md §§3,4.1; rules/memory/borrowing.md §15.4.
func (a *Analyzer) validatePreparedSpreadSourceRead(source ast.Expression, index int, reservations []borrowRecord, at lexer.Token) bool {
	// Existing references name the referent, not the local holder. The same
	// canonical query handles owned values and flow-joined source origins.
	if !a.checkArgumentEvaluation(source, index, reservations) {
		return false
	}
	place, reusable := a.callArgumentBorrowPlace(source)
	if !reusable {
		return true
	}
	for _, reservation := range reservations {
		if reservation.Kind != mutableBorrow || !borrowRecordMayOverlap(place, reservation) {
			continue
		}
		a.addBorrowAuthorityConflict(place, at, reservation, diagnostics.BorrowOwnerReadConflict,
			"spread argument reads %s while mutable borrow prepared for argument %d remains active",
			place.String(), callReservationArgumentIndex(reservation))
		return false
	}
	return true
}

// spreadElementNeedsProvenance identifies stored references and callable
// environments: an element that holds one is analyzed under its own index
// instead of its whole source.
// Rules: rules/declarations/spread.md §4.2; lambda-functions.md §§20,27;
// rules/memory/lifetime_analysis.md §28.
func spreadElementNeedsProvenance(typ Type, visiting map[string]bool) bool {
	if typ.Kind == FunctionType || typ.Kind == GenericType || typeContainsReference(typ, map[string]bool{}) {
		return true
	}
	key := canonicalTypeIdentity(typ)
	if visiting[key] {
		return false
	}
	visiting[key] = true
	defer delete(visiting, key)
	if typ.Element != nil && spreadElementNeedsProvenance(*typ.Element, visiting) {
		return true
	}
	for _, field := range typ.Fields {
		if spreadElementNeedsProvenance(field.Type, visiting) {
			return true
		}
	}
	for _, argument := range typ.TypeArgs {
		if spreadElementNeedsProvenance(argument, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && spreadElementNeedsProvenance(*variant.Payload, visiting) {
			return true
		}
		for _, field := range variant.PayloadFields {
			if spreadElementNeedsProvenance(field.Type, visiting) {
				return true
			}
		}
	}
	return false
}
