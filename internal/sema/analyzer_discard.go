package sema

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// DiscardSourceState is what a `discard name` finds on the executing path: discard
// converges a Place to unavailable, so the second discard is a legal no-op.
// Rules: rules/control-flow/discard.md — §§5,7; rules/memory/destruction.md — §12.
type DiscardSourceState string

const (
	DiscardSourceAvailable   DiscardSourceState = "available"
	DiscardSourceUnavailable DiscardSourceState = "unavailable"
	DiscardSourceConditional DiscardSourceState = "conditional"
)

// ResolvedDiscardSourceStateOf returns the state of a discarded whole binding
// or stored field, projected from the canonical convergence plan.
// Rules: rules/control-flow/discard.md §§5,35–36; destruction.md §12.
func (a *Analyzer) ResolvedDiscardSourceStateOf(stmt *ast.DiscardStatement) (DiscardSourceState, bool) {
	plan, ok := a.ResolvedDiscardConvergenceOf(stmt)
	return plan.Before, ok
}

// analyzeDiscardStatement validates and commits explicit terminal ownership.
//
// Rules:
//   - rules/control-flow/discard.md — §§3, 5, 7, 9, 26, 35
//   - rules/memory/ownership.md — §23
//   - rules/memory/destruction.md — §6.1(3), §12 (cleanup cancellation)
func (a *Analyzer) analyzeDiscardStatement(stmt *ast.DiscardStatement) {
	errorsAtEntry := len(a.errors)
	defer func() {
		if !a.summaryPass && len(a.errors) != errorsAtEntry {
			delete(a.discardConvergence, stmt)
		}
	}()
	if stmt.Value == nil {
		a.reportDiscardWithoutValue(stmt.Token, "discard requires expression")
		return
	}
	if ident, ok := stmt.Value.(*ast.Identifier); ok && ident.Value == "_" {
		a.reportDiscardWithoutValue(ident.Token, "discard requires named value")
		return
	}
	if _, ok := stmt.Value.(*ast.SpawnExpression); ok {
		typ, _ := a.inferExpression(stmt.Value)
		if typ.Kind != InvalidType {
			a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.NonDiscardableValue,
				"Handle creation failure with try or match, then resolve or transfer the successful owner. Discard does not resolve its lifecycle obligation.",
				"cannot discard spawn result because successful creation would abandon %s", typeDisplayName(typ))
		}
		return
	}

	// rules/control-flow/discard.md section 5 and destruction.md section 12:
	// discard is an ownership-state convergence operation, not an ordinary
	// read. Resolve an already unavailable Place without calling
	// inferExpression, which would incorrectly report use-after-move/discard.
	// Legality and outstanding borrow/defer obligations are still checked
	// before accepting the no-op or conditionally required destruction.
	if place, ok := a.resolvePlace(stmt.Value); ok {
		// MD-130: discarding static storage or an owned projection is never
		// valid; report the discard before any read of the operand.
		if a.rejectStaticStorageConsumption(place, expressionToken(stmt.Value), "discard") {
			return
		}
		if a.rejectOrdinaryMethodWholeSelfConsumption(place, expressionToken(stmt.Value)) {
			return
		}
		// A moved active payload was all a union held, so a union whose payload
		// moved on some path is conditional as a whole (destruction.md § 12.3).
		endedAt, movedKey, partial, unavailable := a.unavailablePlace(place)
		if unavailable && partial && !strings.HasPrefix(movedKey, place.String()+".<") {
			a.discardIncompleteOwner(stmt, place)
			return
		}
		if unavailable {
			if !a.validateExplicitDiscardValue(stmt.Value, place.Type, expressionToken(stmt.Value)) {
				return
			}
			if a.checkBorrowedMovePlaceForAction(place, expressionToken(stmt.Value), "discard") {
				return
			}
			// Preserve the resolved type and definition facts normally recorded by
			// expression inference so CLI and LSP consumers observe the same valid
			// operand even though availability checking is intentionally skipped.
			a.expressionTypes[stmt.Value] = place.Type
			a.recordDiscardedPlaceFacts(stmt.Value)
			a.recordRedundantDiscard(stmt, place, movedKey, endedAt)
			state, settled := DiscardSourceUnavailable, a.holdsNothingOnAnyPath(place)
			if isConditionallyUnavailable(a.availabilityStates[movedKey]) {
				a.recordDeferPlace(place, expressionToken(stmt.Value))
				priorReasons := a.availabilityStates[movedKey].Reasons
				priorOrigins := append([]AvailabilityOrigin(nil), a.availabilityStates[movedKey].Origins...)
				if len(priorOrigins) == 0 {
					priorOrigins = []AvailabilityOrigin{{Source: endedAt, Reason: priorReasons}}
				}
				a.recordOwnedCleanupCancellation(place, expressionToken(stmt.Value), "discarded")
				state = DiscardSourceConditional
				// Every outgoing path is now unavailable (destruction.md § 35.5(3)).
				a.markPlaceUnavailable(place, expressionToken(stmt.Value), "discarded")
				// ownership.md §§5-6: convergence changes certainty, not the
				// cause on a path that already ended ownership. Cleanup itself
				// is still a discard action only on the remaining owned paths.
				ended := unavailableState(joinAvailabilityReasons([]string{priorReasons, "discarded"}), expressionToken(stmt.Value))
				ended.Origins = canonicalAvailabilityOrigins(append(priorOrigins, AvailabilityOrigin{Source: expressionToken(stmt.Value), Reason: "discarded"}))
				a.availabilityStates[place.String()] = ended
			}
			a.recordDiscardConvergence(stmt, place, state)
			if plan, recorded := a.discardConvergence[stmt]; recorded && settled {
				plan.Settled = true
				a.discardConvergence[stmt] = plan
			}
			return
		}
	}

	errorsBefore := len(a.errors)
	valueType, _ := a.inferExpression(stmt.Value)
	if valueType.Kind == InvalidType || len(a.errors) != errorsBefore {
		return
	}
	if !a.validateExplicitDiscardValue(stmt.Value, valueType, expressionToken(stmt.Value)) {
		return
	}
	if len(a.errors) == errorsBefore {
		a.recordExplicitDiscardAdvisory(stmt, valueType)
	}
	if place, resolved := a.resolvePlace(stmt.Value); resolved &&
		(a.rejectCustomFreeFieldDiscard(place, expressionToken(stmt.Value)) || a.rejectBorrowedPartDiscard(stmt.Value, place)) {
		return
	}
	// A directly owned struct field is an independently tracked Place. Discard
	// consumes that field even when its type is copyable.
	//
	// Rules:
	//   - rules/control-flow/discard.md — §§3, 7, 26, 35
	//   - rules/memory/ownership.md — §23
	if member, ok := stmt.Value.(*ast.MemberExpression); ok {
		if place, resolved := a.resolvePlace(member); resolved && place.PartialMoveSafe &&
			len(place.Projections) > 0 && place.Projections[len(place.Projections)-1].Kind == PlaceField {
			if a.checkBorrowedMovePlaceForAction(place, expressionToken(stmt.Value), "discard") {
				return
			}
			if a.endArenaAt(stmt.Value, arenaEndDiscard, expressionToken(stmt.Value)) {
				return
			}
			a.markPlaceUnavailable(place, expressionToken(stmt.Value), "discarded")
			a.recordDiscardConvergence(stmt, place, DiscardSourceAvailable)
			return
		}
	}

	ident, ok := stmt.Value.(*ast.Identifier)
	if !ok {
		// rules/control-flow/discard.md, aggregate temporary discard;
		// correction19.md requires construction-time moves to be committed before
		// the resulting temporary is destroyed. Calls retain their parameter-mode
		// ownership handling because markMoveSource deliberately does not descend
		// into call expressions.
		a.markMoveSource(stmt.Value)
		a.noteDestroyedTemporary(stmt.Value)
		a.endTemporaryArenaBacking(stmt.Value)
		return
	}
	symbol, exists := a.symbols.lookup(ident.Value)
	if !exists {
		return
	}
	place, placeOK := a.rootPlace(ident.Value)
	if member, implicit := a.implicitMemberPlace(ident); implicit && !TriviallyDestructible(member.Type) {
		place = member
		if a.rejectCustomFreePartialMove(place, ident.Token) {
			return
		}
	}
	if placeOK && a.checkBorrowedMovePlaceForAction(place, ident.Token, "discard") {
		return
	}
	if a.endArenaOwner(ident.Value, arenaEndDiscard, ident.Token) {
		return
	}
	key := ident.Value
	if placeOK {
		key = place.String()
	}
	a.availabilityStates[key] = unavailableState("discarded", ident.Token)
	a.receiverFieldTypes[sourceTokenLocation(ident.Token)] = place.Type
	if placeOK {
		a.recordOwnedCleanupCancellation(place, ident.Token, "discarded")
		a.noteAvailabilityEnd(place, ident.Token)
		a.recordDiscardConvergence(stmt, place, DiscardSourceAvailable)
	}
	delete(a.constInts, ident.Value)
	a.endBorrowsHeldBy(ident.Value)
	if symbol.Type.Kind == ReferenceType {
		delete(a.localRefContainers, ident.Value)
	}
}

// discardIncompleteOwner ends an owner some of whose fields already ended: the
// fields it still owns are destroyed once and the rest are skipped, exactly as
// its ordinary cleanup would do.
// Rules: rules/control-flow/discard.md — §§ 5(5), 18, 26(1), 26(4); rules/memory/destruction.md — § 12.
func (a *Analyzer) discardIncompleteOwner(stmt *ast.DiscardStatement, place Place) {
	token := expressionToken(stmt.Value)
	if !a.validateExplicitDiscardValue(stmt.Value, place.Type, token) || a.checkBorrowedMovePlaceForAction(place, token, "discard") {
		return
	}
	a.expressionTypes[stmt.Value] = place.Type
	a.recordDiscardedPlaceFacts(stmt.Value)
	moved, conditional := a.movedFieldPaths(place)
	a.recordDeferPlace(place, token)
	a.recordOwnedCleanupCancellation(place, token, "discarded")
	a.markPlaceUnavailable(place, token, "discarded")
	a.recordIncompleteDiscard(stmt, place, moved, conditional)
}

// rejectBorrowedPartDiscard keeps discard from destroying a part its operand
// does not own on its own: a field reached through a reference and an element
// of an array, whose owner would destroy the part again.
// Rules: rules/control-flow/discard.md — §§ 26(2), 26(5)-(6); rules/memory/ownership.md — § 23.
func (a *Analyzer) rejectBorrowedPartDiscard(value ast.Expression, place Place) bool {
	if len(place.Projections) == 0 || place.PartialMoveSafe || TriviallyDestructible(place.Type) {
		return false
	}
	help := "Discard the whole owner, or let the owner destroy the field at the end of its scope; a reference grants access, not ownership."
	for _, projection := range place.Projections {
		switch projection.Kind {
		case PlaceIndex:
			help = "Remove the element with the collection's own operation, or discard the whole collection; an array always holds every element."
		case PlaceProperty:
			return false
		}
	}
	a.addErrorAtTokenWithMetadata(expressionToken(value), diagnostics.NonDiscardableValue, help,
		"cannot discard %s: its owner still holds it", value.String())
	return true
}

// recordDiscardedPlaceFacts publishes the binding and stored-field facts of an
// unavailable discarded Place, whose inference is skipped, so lowering can name
// the field Place it ends.
func (a *Analyzer) recordDiscardedPlaceFacts(expr ast.Expression) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if symbol, exists := a.symbols.lookup(expr.Value); exists {
			a.bindDefinition(expr.Token, symbol.Token)
		}
	case *ast.MemberExpression:
		a.recordDiscardedPlaceFacts(expr.Object)
		object, ok := a.resolvePlace(expr.Object)
		if !ok || expr.Property == nil {
			return
		}
		for fieldID, field := range object.Type.Fields {
			if field.Name == expr.Property.Value {
				a.resolvedStructMemberPlans[expr] = ResolvedStructMemberPlan{
					Kind: MemberStoredField, OwnerType: object.Type, MemberType: field.Type,
					FieldID: uint32(fieldID), FieldName: field.Name, Tags: cloneStructTags(field.Tags),
					Action: resolvedStructCopyAction(field.Type),
				}
				a.expressionTypes[expr] = field.Type
				return
			}
		}
	}
}

// validateExplicitDiscardValue implements the value-sensitive part of explicit
// discard from rules/control-flow/discard.md section 5 and
// rules/memory/destruction.md section 12. It keeps discardability independent
// from current availability: an unavailable lifecycle handle does not become
// discardable merely because consuming it would perform no second destruction.
func (a *Analyzer) validateExplicitDiscardValue(expr ast.Expression, valueType Type, token lexer.Token) bool {
	if isTaskType(valueType) || isThreadType(valueType) {
		a.reportUnresolvedLifecycleDiscard(token, valueType)
		return false
	}
	if a.discardableValue(expr, valueType) {
		return true
	}
	a.addErrorAtTokenWithMetadata(
		token,
		diagnostics.NonDiscardableValue,
		"handle the value and resolve every contained task or thread lifecycle",
		"cannot discard %s because it may contain an unresolved lifecycle handle",
		a.nonDiscardableSubject(valueType),
	)
	return false
}
