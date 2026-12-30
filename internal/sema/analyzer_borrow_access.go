package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// checkBorrowedRead rejects conflicting owner access using canonical Place overlap.
// Rules: rules/memory/borrowing.md — §§4(1–3),6(1–7),22,32(7–8).
func (a *Analyzer) checkBorrowedRead(name string, token lexer.Token) bool {
	place, ok := a.rootPlace(name)
	if !ok {
		return false
	}
	return a.checkBorrowedReadPlace(place, token)
}

// checkBorrowedReadPlace rejects conflicting owner access using canonical Place overlap.
// Rules: rules/memory/borrowing.md — §§4(1–3),6(1–7),22,32(7–8).
func (a *Analyzer) checkBorrowedReadPlace(place Place, token lexer.Token) bool {
	return a.checkBorrowedReadPlaceForAction(place, token, "read")
}

// checkBorrowedReadPlaceForAction applies the shared-access check of
// checkBorrowedReadPlace to another operation that needs shared authority.
func (a *Analyzer) checkBorrowedReadPlaceForAction(place Place, token lexer.Token, action string) bool {
	for _, candidate := range placeOriginAlternatives(place) {
		for _, record := range a.borrows[candidate.Root] {
			if record.Kind != mutableBorrow || record.Holder == candidate.Root || a.grantingBorrowAncestor(candidate, record) || !borrowRecordMayOverlap(candidate, record) {
				continue
			}
			if record.LoopCarried {
				a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowOwnerReadConflict, "cannot %s %s because it may remain mutably borrowed from a previous loop iteration", action, place.String())
				return true
			}
			a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowOwnerReadConflict, "cannot %s %s while it is mutably borrowed", action, place.String())
			return true
		}
	}
	return false
}

// checkBorrowedMutation rejects conflicting owner access using canonical Place overlap.
// Rules: rules/memory/borrowing.md — §§4(1–3),6(1–7),22,32(7–8).
func (a *Analyzer) checkBorrowedMutation(name string, token lexer.Token) bool {
	// A bare member name of the enclosing type is storage below self.
	place, ok := a.implicitMemberPlace(&ast.Identifier{Token: token, Value: name})
	if !ok {
		place, ok = a.rootPlace(name)
	}
	if !ok {
		return false
	}
	return a.checkBorrowedMutationPlace(place, token)
}

// checkBorrowedMutationPlace rejects conflicting owner access using canonical Place overlap.
// Rules: rules/memory/borrowing.md — §§4(1–3),6(1–7),22,32(7–8).
func (a *Analyzer) checkBorrowedMutationPlace(place Place, token lexer.Token) bool {
	return a.checkBorrowedMutationPlaceForAction(place, token, "assign to")
}

// checkBorrowedMutationPlaceForAction checks the same canonical live-borrow
// authority for assignment and storage-invalidating collection operations.
// Rules: rules/memory/borrowing.md — §§6,8.1,12,14.5;
// rules/collections/collections.md — §§6.5,19.
func (a *Analyzer) checkBorrowedMutationPlaceForAction(place Place, token lexer.Token, action string) bool {
	a.recordStaticWrite(place, token)
	a.noteExclusiveAccess(place, token)
	for _, candidate := range placeOriginAlternatives(place) {
		for _, record := range a.borrows[candidate.Root] {
			if isDeferredUseKind(record.Kind) {
				continue
			}
			if exclusive, ending := a.endsBeforeStore[record.Holder]; ending && !record.LoopCarried && (exclusive || record.Kind == sharedBorrow) {
				continue
			}
			if a.grantingBorrowAncestor(candidate, record) {
				continue
			}
			if !borrowRecordMayOverlap(candidate, record) {
				continue
			}
			if record.LoopCarried {
				a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowMutationConflict, "cannot %s %s because it may remain borrowed from a previous loop iteration", action, place.String())
				return true
			}
			if record.Kind == mutableBorrow {
				a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowMutationConflict, "cannot %s %s while it is mutably borrowed", action, place.String())
				return true
			}
			a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowMutationConflict, "cannot %s %s while it is shared borrowed", action, place.String())
			return true
		}
	}
	for _, candidate := range placeOriginAlternatives(place) {
		if symbol, exists := a.symbols.lookup(candidate.Root); exists {
			if _, creation := creationOwnerType(symbol.Type); creation {
				// A write through an alias can replace an Err-only carrier.
				// Rules: rules/memory/ownership.md §§20–21.
				delete(a.closedResources, candidate.Root)
			}
		}
	}
	return false
}

// checkBorrowedMove rejects conflicting owner access using canonical Place overlap.
// Rules: rules/memory/borrowing.md — §§4(1–3),6(1–7),22,32(7–8).
func (a *Analyzer) checkBorrowedMove(name string, token lexer.Token) bool {
	place, ok := a.rootPlace(name)
	if !ok {
		return false
	}
	return a.checkBorrowedMovePlace(place, token)
}

// checkBorrowedMovePlace rejects conflicting owner access using canonical Place overlap.
// Rules: rules/memory/borrowing.md — §§4(1–3),6(1–7),22,32(7–8).
func (a *Analyzer) checkBorrowedMovePlace(place Place, token lexer.Token) bool {
	return a.checkBorrowedMovePlaceForAction(place, token, "move")
}

// checkBorrowedMovePlaceForAction validates ownership-invalidating move or
// discard against deferred Place dependencies and ordinary live borrows.
//
// Rules:
//   - rules/memory/borrowing.md — §21 "Defer and delayed use", §22 "Moves, discard, replacement, and destruction"
func (a *Analyzer) checkBorrowedMovePlaceForAction(place Place, token lexer.Token, action string) bool {
	if a.rejectStaticStorageConsumption(place, token, action) {
		return true
	}
	if a.checkDeferredUsePlace(place, token, action) {
		return true
	}
	a.noteStorageAccess(place, token, true)
	for _, candidate := range placeOriginAlternatives(place) {
		for _, record := range a.borrows[candidate.Root] {
			if isDeferredUseKind(record.Kind) {
				continue
			}
			if a.grantingBorrowAncestor(candidate, record) {
				continue
			}
			if !borrowRecordMayOverlap(candidate, record) {
				continue
			}
			if record.LoopCarried {
				a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowOwnershipEndConflict, "cannot %s %s because it may remain borrowed from a previous loop iteration", action, place.String())
				return true
			}
			a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowOwnershipEndConflict, "cannot %s %s while it is borrowed", action, place.String())
			return true
		}
	}
	return false
}

// rejectStaticStorageConsumption enforces MD-130: static storage holds a
// valid value for its whole active lifetime, so no ordinary move, consuming
// operation or discard may empty a static Place or an owned projection of it,
// whatever its copyability, mutability, synchronization or later
// reinitialization. Copies, borrows and replacement of a mutable static
// destination stay legal. A property or a dereference is not the static
// Place itself and keeps its own contract (§ 5A(4)). One diagnostic per
// source occurrence.
// Rules: rules/declarations/static.md — § 5A; rules/memory/ownership.md — § 23.5;
// rules/memory/copy_move.md — §§ 9.2(5), 9.4(3), 9.5.
func (a *Analyzer) rejectStaticStorageConsumption(place Place, token lexer.Token, action string) bool {
	if place.RootKind != PlaceRootStatic {
		return false
	}
	for _, projection := range place.Projections {
		if projection.Kind == PlaceProperty || projection.Kind == PlaceDereference {
			return false
		}
	}
	key := sourceTokenLocation(token)
	if a.staticConsumptionReported == nil {
		a.staticConsumptionReported = map[sourceTokenKey]bool{}
	}
	if a.summaryPass || a.staticConsumptionReported[key] {
		return true
	}
	a.staticConsumptionReported[key] = true
	message := "cannot move an owned value out of static storage %s"
	switch action {
	case "discard":
		message = "cannot discard the value of static storage %s"
	case "consume":
		message = "cannot consume the value of static storage %s"
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.StaticStorageConsumption,
		"Static storage must contain a valid value throughout its active lifetime. Borrow the value, copy it if its type permits copying, or replace the value of mutable static storage (`Global <- replacement`).",
		message, place.String())
	return true
}
