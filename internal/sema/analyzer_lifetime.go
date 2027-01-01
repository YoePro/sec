package sema

import (
	"fmt"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// isSelfMemberProjection recognizes a projected Place rooted at implicit self
// without requiring body-analysis symbols to have been installed yet.
//
// Rules:
//   - rules/memory/ownership.md — §8 "Field mutability and receiver authority"
//   - rules/memory/copy_move.md — §18 "Methods and self"
func isSelfMemberProjection(expression ast.Expression) bool {
	switch expression := expression.(type) {
	case *ast.MemberExpression:
		return expressionUsesSelf(expression.Object)
	case *ast.IndexExpression:
		return isSelfMemberProjection(expression.Left)
	default:
		return false
	}
}

// rejectOrdinaryMethodWholeSelfConsumption prevents a normal instance method
// from ending ownership of its complete receiver. Projected members remain
// governed by partial-move, receiver-authority, and borrow validation.
//
// Rules:
//   - rules/memory/ownership.md — §9 "Methods and self"
//   - rules/memory/copy_move.md — §18 "Methods and self"
//   - rules/declarations/functions.md — §22 "Instance methods"
//   - rules/concurrency/mutex.md — §§33(4),36(1–2): protected methods cannot consume complete T
func (a *Analyzer) rejectOrdinaryMethodWholeSelfConsumption(place Place, token lexer.Token) bool {
	if a.rejectFreeWholeSelfConsumption(place, token) {
		return true
	}
	if a.currentFunctionMetadata.ImplTarget == "" || a.currentFunctionMetadata.Static || a.currentFunctionMetadata.Initializer ||
		place.Root != "self" || len(place.Projections) != 0 {
		return false
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.OrdinaryConsumingReceiver, "An ordinary method only borrows self: move out an owned member with `<-self.member`, or let destruction (`free`) end the whole value.", "ordinary method cannot consume complete self; consume an owned member or use destruction")
	return true
}

// validateNamedOwnershipSource enforces explicit ownership syntax and source
// Place legality before an initialization, assignment, call, payload, or
// terminal return can commit a transfer.
//
// Rules:
//   - rules/memory/ownership.md — §§10–14 "Explicit move syntax" and call transfer
//   - rules/memory/copy_move.md — §§5–9 copy and move boundaries
//   - rules/declarations/functions.md — §22 "Instance methods"
func (a *Analyzer) validateNamedOwnershipSource(mode ast.OwnershipMode, value ast.Expression, token lexer.Token, declaration bool, inferredDeclaration bool, site TransferSiteKind) bool {
	if a.rejectDereferenceMove(mode, value) {
		return false
	}
	place, ok := a.resolvePlace(value)
	if !ok {
		if mode == ast.OwnershipMove {
			a.reportInvalidExplicitMove(token, moveNeedsPlaceHelp, "explicit move requires a reusable source place")
			return false
		}
		return true
	}
	if mode == ast.OwnershipMove && a.rejectOrdinaryMethodWholeSelfConsumption(place, token) {
		return false
	}
	if mode == ast.OwnershipMove && a.rejectPhysicalStorageMove(place, token) {
		return false
	}
	// MD-130: no explicit move may empty static storage or its projection;
	// the more specific volatile/MMIO diagnostic above takes precedence.
	if mode == ast.OwnershipMove && a.rejectStaticStorageConsumption(place, token, "move") {
		return false
	}
	// A heterogeneous owned element may be copied when each specialization
	// supplies a copyable one, which checkTypePackByValueLoops proves per call.
	if a.variadicPackElementExpression(value) && (mode == ast.OwnershipMove || requiresOwnershipTransfer(place.Type) && !isOwnedTypePackElement(place.Type)) {
		// rules/declarations/functions.md section 34: no direct or partial
		// move may extract an element from the invocation-lifetime pack.
		a.reportInvalidExplicitMove(expressionToken(value), moveOutOfPackHelp, "cannot move element out of variadic parameter pack")
		return false
	}
	if a.variadicPackElementExpression(value) && isOwnedTypePackElement(place.Type) {
		return true
	}
	if _, _, _, unavailable := a.unavailablePlace(place); unavailable {
		// inferExpression has already emitted the primary use-after-move error;
		// do not apply ownership again and overwrite the original move site.
		return false
	}
	if mode == ast.OwnershipMove {
		if !place.Addressable {
			a.reportInvalidExplicitMove(token, moveNeedsPlaceHelp, "explicit move requires an addressable source place")
			return false
		}
		if _, isIndex := value.(*ast.IndexExpression); isIndex {
			help, problem := moveIndexedExtractedHelp, "an element cannot be moved out by indexing"
			if container, known := a.expressionTypes[value.(*ast.IndexExpression).Left]; known && arrayShapeOf(dereferenceType(container)) == ArrayShapeFixed && dereferenceType(container).Kind == ArrayType {
				help, problem = moveFixedElementHelp, "one element cannot be moved out of a fixed array"
			}
			a.reportInvalidExplicitMove(token, help, "%s", problem)
			return false
		}
		if a.rejectCustomFreePartialMove(place, expressionToken(value)) {
			return false
		}
		if len(place.Projections) > 0 && !place.PartialMoveSafe {
			a.reportInvalidExplicitMove(token, moveNeedsTrackedHelp, "partial move requires independently tracked local struct storage")
			return false
		}
		if a.checkBorrowedMovePlace(place, expressionToken(value)) {
			return false
		}
		a.recordTransferPlan(value, place, site, TransferMove)
		return true
	}
	classification := CopyClassificationOf(place.Type)
	if classification == CopyTrivial {
		a.recordTransferPlan(value, place, site, TransferCopyTrivial)
		return true
	}
	moveSyntax := "<-"
	if declaration && inferredDeclaration {
		moveSyntax = ":<-"
	}
	help := "use `destination <- source` to transfer ownership"
	if declaration {
		help = "use `let destination :<- source` to transfer ownership"
	}
	if placeHasRuntimeIndex(place) {
		// package18 § 43, package14: no runtime-indexed partial move exists,
		// so `<-` is not a remedy here; borrowing the element is.
		a.addErrorAtTokenWithMetadata(
			expressionToken(value),
			diagnostics.ImplicitMoveDisallowed,
			"Moving one element out by a runtime index is not part of Sec 0.1. Borrow it with `ref "+value.String()+"` (or `ref mut`), or move the whole containing value.",
			"cannot copy non-copyable element %s out of a runtime index",
			place.String(),
		)
		return false
	}
	switch classification {
	case CopyNonCopyable:
		if variadicPackValue(place.Type) {
			// functions.md § 32: a pack has no owner to transfer it from.
			a.reportEscapeExpressionDiagnostic(value, lexer.Token{}, diagnostics.EscapeVariadicPack, "variadic parameter pack cannot escape this call")
			return false
		}
		a.addErrorAtTokenWithMetadata(
			expressionToken(value),
			diagnostics.ImplicitMoveDisallowed,
			help,
			"%s value %s cannot be copied because %s; use explicit move syntax %s",
			typeDisplayName(place.Type),
			place.String(),
			nonCopyableCause(place.Type),
			moveSyntax,
		)
		return false
	case CopyConditional:
		a.addErrorAtTokenWithMetadata(
			expressionToken(value),
			diagnostics.ImplicitMoveDisallowed,
			help,
			"cannot copy value %s because generic copyability has not been proven; use explicit move syntax %s",
			place.String(),
			moveSyntax,
		)
		return false
	}
	a.addErrorAtTokenWithMetadata(
		expressionToken(value),
		diagnostics.ImplicitMoveDisallowed,
		help,
		"cannot copy move-only value %s%s; use explicit move syntax %s",
		place.String(),
		customFreeMoveOnlyCause(place.Type),
		moveSyntax,
	)
	return false
}

// rejectPhysicalStorageMove keeps ownership transfer distinct from an
// observable read of addressed volatile/MMIO storage. Reading such a Place
// produces an ordinary local snapshot, but the physical Place itself is not a
// reusable Sec-owned value that can be consumed with :<- or <-.
//
// Rules:
//   - rules/memory/copy_move.md — §19.1 "Volatile is storage semantics" and §19.2 "Volatile storage is not a movable owner"
//   - rules/memory/ownership.md — §30 "Hardware, fixed-address storage, and FFI"
//   - rules/platform/volatile.md — physical storage access and diagnostics
func (a *Analyzer) rejectPhysicalStorageMove(place Place, token lexer.Token) bool {
	symbol, ok := a.symbols.lookup(place.Root)
	if !ok || !symbol.Volatile && !symbol.Addressed {
		return false
	}
	a.addErrorAtToken(
		token,
		"cannot move ownership out of volatile/MMIO storage %s; read it into a local snapshot first",
		place.String(),
	)
	return true
}

// checkBorrowCreation resolves explicit ref/ref mut syntax to a reusable Place
// before availability, addressability, authority, and active-borrow checks.
// Invocation-lifetime variadic packs and temporary expressions cannot expose
// independently observable references.
//
// Rules:
//   - rules/memory/borrowing.md — §5.1 "Explicit borrow syntax"
//   - rules/memory/borrowing.md — §5.2 "Addressable Place requirement"
//   - rules/declarations/functions.md — §32 variadic pack lifetime
func (a *Analyzer) checkBorrowCreation(expr ast.Expression, mutable bool, token lexer.Token) bool {
	if identifier, ok := expr.(*ast.Identifier); ok && a.variadicPackSymbol(identifier.Value) {
		a.addErrorAtToken(token, "variadic parameter pack cannot expose references")
		return true
	}
	place, ok := a.resolvePlace(expr)
	if !ok {
		switch expr.(type) {
		case *ast.Identifier, *ast.MemberExpression, *ast.IndexExpression, *ast.SliceExpression:
			return false
		default:
			a.addErrorAtTokenWithMetadata(token, diagnostics.BorrowNonAddressable, "This expression computes a value but has no independently addressable storage to borrow; only stored Places may be borrowed, subject to their authority and lifetime rules. If a copy is appropriate, store the result in a local variable and borrow that local: the reference then points to the local copy, not to the original property's underlying storage. Otherwise borrow an accessible stored field, or use a property that explicitly returns a reference with a valid lifetime contract.", "cannot borrow temporary expression; a reusable place is required")
			a.explainError(diagnostics.BorrowNonAddressable, token, diagnosticStep{expressionToken(expr), "this value is a temporary"})
			return true
		}
	}
	return a.checkBorrowCreationPlace(place, mutable, token)
}

// checkBorrowCreationPlace enforces source availability separately from
// mutable authority and compatibility with active borrows. Available disjoint
// sub-Places remain borrowable from a partially available aggregate, while a
// whole, unavailable, uninitialized, or conditionally available Place does not.
//
// Rules:
//   - rules/memory/borrowing.md — §5.3 "Source validity"
//   - rules/memory/borrowing.md — §6 "Availability and borrowing are separate"
//   - rules/memory/borrowing.md — §7 "Mutability authority"
//   - rules/memory/ownership.md — §5 "Availability model"
//   - rules/memory/ownership.md — §§20–21 lifecycle facts end with new mutation authority
func (a *Analyzer) checkBorrowCreationPlace(place Place, mutable bool, token lexer.Token) bool {
	if mutable {
		a.recordStaticWrite(place, token)
		a.noteExclusiveAccess(place, token)
	}
	if place.AmbiguousProvenance {
		a.addErrorAtTokenWithMetadata(token, diagnostics.BorrowProvenanceUnknown, "The compiler cannot prove which storage this reference borrows on the current control-flow paths. Restructure the branches so the referent is known before creating another borrow.", "cannot borrow through reference with unknown control-flow provenance")
		return true
	}
	if !place.Addressable {
		a.addErrorAtTokenWithMetadata(token, diagnostics.BorrowNonAddressable, "This expression computes a value but has no independently addressable storage to borrow; only stored Places may be borrowed, subject to their authority and lifetime rules. If a copy is appropriate, store the result in a local variable and borrow that local: the reference then points to the local copy, not to the original property's underlying storage. Otherwise borrow an accessible stored field, or use a property that explicitly returns a reference with a valid lifetime contract.", "cannot borrow non-addressable place %s", place.String())
		return true
	}
	if a.checkPlaceAvailableForBorrow(place, token) {
		return true
	}
	if mutable && !place.Mutable {
		if holder, held := a.symbols.lookup(place.Root); held && len(place.Projections) == 0 && holder.Type.Kind == ReferenceType && !holder.Type.ReferenceMutable {
			// MD-061: `ref mut r` over a shared reference holder would
			// elevate authority, which a reborrow never does.
			a.addErrorAtTokenWithMetadata(token, diagnostics.BorrowMutableAuthority, "A reborrow keeps or narrows the holder's authority: reborrow a shared reference with `ref "+place.Root+"`, or obtain a mutable reference from the owner.", "cannot reborrow shared reference %s as ref mut: a shared reference never grants mutation authority", place.Root)
			a.explainAuthority(diagnostics.BorrowMutableAuthority, token, &ast.Identifier{Token: place.RootToken, Value: place.Root})
			return true
		}
		if len(place.Projections) == 0 {
			a.addErrorAtTokenWithMetadata(token, diagnostics.BorrowMutableAuthority, "A mutable borrow requires mutable authority over its referent. Use a shared borrow for read-only access, or make the owning binding mutable when mutation is intended.", "cannot create mutable reference to immutable variable %s", place.Root)
			a.explainAuthority(diagnostics.BorrowMutableAuthority, token, &ast.Identifier{Token: place.RootToken, Value: place.Root})
		} else {
			a.addErrorAtTokenWithMetadata(token, diagnostics.BorrowMutableAuthority, "A mutable borrow requires mutable authority over the complete access path. Use a shared borrow or obtain a mutable reference from the owner; an immutable reference does not grant mutation authority.", "cannot create mutable reference to immutable place %s", place.String())
			a.explainAuthority(diagnostics.BorrowMutableAuthority, token, &ast.Identifier{Token: place.RootToken, Value: place.Root})
		}
		return true
	}
	if mutable && a.rejectConstrainedPartAccess(place, token, "create mutable reference to") {
		return true
	}
	for _, candidate := range placeOriginAlternatives(place) {
		if candidate.Root == "" {
			continue
		}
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
			if !mutable && record.Kind == sharedBorrow {
				continue
			}
			if mutable {
				if record.LoopCarried {
					a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowMutableConflict, "cannot create mutable reference to %s because an overlapping borrow may remain active from a previous loop iteration", place.String())
					return true
				}
				a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowMutableConflict, "cannot create mutable reference to %s while it is already borrowed", place.String())
				return true
			}
			if record.LoopCarried {
				a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowSharedConflict, "cannot create shared reference to %s because an overlapping mutable borrow may remain active from a previous loop iteration", place.String())
				return true
			}
			a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowSharedConflict, "cannot create shared reference to %s while it is mutably borrowed", place.String())
			return true
		}
	}
	if mutable {
		for _, alternative := range placeOriginAlternatives(place) {
			if symbol, exists := a.symbols.lookup(alternative.Root); exists {
				if _, creation := creationOwnerType(symbol.Type); creation {
					// New mutation authority may install a new successful owner.
					// Rules: ownership.md §§20–21; borrowing.md §6.
					delete(a.closedResources, alternative.Root)
				}
			}
		}
	}
	return false
}

// checkPlaceAvailableForBorrow diagnoses ownership-state failures at borrow
// creation without treating availability as proof that no conflicting borrow
// exists. It preserves the earlier ownership operation as diagnostic context.
//
// Rules:
//   - rules/memory/borrowing.md — §5.3(1–3) source validity
//   - rules/memory/borrowing.md — §6(1–7) availability versus authority
//   - rules/memory/ownership.md — §5.2–5.6 availability states
//   - rules/control-flow/discard.md — §§5, 19, 37
//   - rules/tooling/diagnostics.md — §25
func (a *Analyzer) checkPlaceAvailableForBorrow(place Place, token lexer.Token) bool {
	if handled, invalid := a.checkBorrowThroughTransferredParameter(place, token); handled {
		return invalid
	}
	if assigned, tracked := a.assigned[place.Root]; tracked && !assigned {
		a.reportUnassignedUse(token, place.Root, nil, "cannot borrow uninitialized place %s", place.String())
		return true
	}
	movedAt, movedKey, partial, unavailable := a.unavailablePlace(place)
	if !unavailable {
		return false
	}
	if isConditionallyUnavailable(a.availabilityStates[movedKey]) {
		a.reportConditionallyUnavailablePlace(place, movedKey, token, movedAt, true)
		return true
	}
	if partial {
		a.reportPartiallyUnavailablePlace(place, movedKey, token, movedAt, true)
		return true
	}
	if a.loopBackedgePlaces[movedKey] {
		a.addUnavailableOwnershipDiagnostic(place, movedKey, token, movedAt, diagnostics.ConditionallyUnavailableUse,
			"reinitialize "+movedKey+" before the next iteration, or move it out only after the loop",
			"cannot borrow place %s because it may be unavailable on a later loop iteration", place.String())
		return true
	}
	reason := a.availabilityStates[movedKey].Reasons
	help := "borrow " + place.String() + " before that operation, or reinitialize a mutable binding before borrowing it again"
	if isMultipleAvailabilityReason(reason) {
		a.addUnavailableOwnershipDiagnostic(place, movedKey, token, movedAt, diagnostics.UseAfterMove, help,
			"cannot borrow unavailable place %s; on every possible execution path it was %s", place.String(), availabilityReasonPhrase(reason))
		return true
	}
	switch reason {
	case "discarded":
		a.addUnavailableOwnershipDiagnostic(place, movedKey, token, movedAt, diagnostics.UseAfterDiscard,
			"reinitialize a mutable Place before borrowing it, or keep the value until the borrow",
			"cannot borrow unavailable place %s; it was discarded here", place.String())
	case "detached":
		a.addUnavailableOwnershipDiagnostic(place, movedKey, token, movedAt, diagnostics.UseAfterMove, help, "cannot borrow unavailable place %s; it was detached here", place.String())
	case "released":
		a.addUnavailableOwnershipDiagnostic(place, movedKey, token, movedAt, diagnostics.UseAfterMove, help, "cannot borrow unavailable place %s; it was released here", place.String())
	case "consumed by call":
		a.addUnavailableOwnershipDiagnostic(place, movedKey, token, movedAt, diagnostics.UseAfterMove, help, "cannot borrow unavailable place %s; it was consumed by call here", place.String())
	default:
		a.addUnavailableOwnershipDiagnostic(place, movedKey, token, movedAt, diagnostics.UseAfterMove, help, "cannot borrow unavailable place %s; it was moved here", place.String())
	}
	return true
}

// markExplicitMoveSource commits one already validated explicit Place move and
// ends borrows held by a wholly moved non-reference root.
//
// Rules:
//   - rules/memory/ownership.md — §10 "Explicit move syntax"
//   - rules/memory/borrowing.md — move/borrow exclusion
func (a *Analyzer) markExplicitMoveSource(expr ast.Expression) bool {
	place, ok := a.resolvePlace(expr)
	if !ok || a.rejectOrdinaryMethodWholeSelfConsumption(place, expressionToken(expr)) || a.rejectCustomFreePartialMove(place, expressionToken(expr)) {
		return false
	}
	if a.checkBorrowedMovePlace(place, expressionToken(expr)) {
		return false
	}
	if len(place.Projections) == 0 && a.rejectBorrowedArenaMove(place.Root, expressionToken(expr)) {
		return false
	}
	a.markPlaceUnavailable(place, expressionToken(expr), "moved")
	if len(place.Projections) == 0 && place.Type.Kind != ReferenceType {
		a.keepMovedBorrows(place.Root)
		a.endBorrowsHeldBy(place.Root)
	}
	a.recordMoveSource(expr)
	return true
}

// inferCallArgumentExpression admits the ownership marker only at the direct
// argument boundary. Transfer is validated after overload selection and is not
// committed until every argument required for outer-call entry is ready.
//
// Rules:
//   - rules/memory/ownership.md — §§10.4 and 13–14
//   - rules/memory/copy_move.md — §§7–8
func (a *Analyzer) inferCallArgumentExpression(arg ast.Expression) (Type, expressionValue) {
	move, explicit := explicitMoveArgument(arg)
	if !explicit {
		if expected, ok := a.expectedExpressionTypes[arg]; ok && (a.isContextualOptionArgument(arg) || isEmptyArrayLiteral(arg) || isContextualSetLiteral(arg)) {
			return a.inferExpressionWithExpected(arg, expected)
		}
		return a.inferExpression(arg)
	}
	typ, value := a.inferExpression(move.Right)
	if typ.Kind != InvalidType {
		a.expressionTypes[arg] = typ
	}
	return typ, value
}

// explicitMoveArgument recognizes the direct call-boundary `<-source` form.
//
// Rules:
//   - rules/memory/copy_move.md — §8.2 "Consuming parameters"
func explicitMoveArgument(expr ast.Expression) (*ast.PrefixExpression, bool) {
	move, ok := expr.(*ast.PrefixExpression)
	return move, ok && move.Operator == "<-" && move.Right != nil
}

// explicitMoveSource unwraps a validated direct call-boundary move marker.
//
// Rules:
//   - rules/memory/copy_move.md — §8.2 "Consuming parameters"
func explicitMoveSource(expr ast.Expression) ast.Expression {
	if move, ok := explicitMoveArgument(expr); ok {
		return move.Right
	}
	return expr
}

// validateCallArgumentBorrows models selected reference parameters as
// call-bounded reservations spanning the complete invocation. It checks each
// argument left-to-right against active lexical borrows and earlier argument
// reservations without committing those temporary reservations to later code.
//
// Rules:
//   - rules/memory/borrowing.md — §15.2 "Call-site borrow creation"
//   - rules/memory/borrowing.md — §15.3 "Reborrowed arguments"
//   - rules/memory/borrowing.md — §15.4(1–5) argument order and overlap
//   - rules/declarations/functions.md — §38A(4)(3),(5) pack-position call borrows
func (a *Analyzer) validateCallArgumentBorrows(function Function, sourceArgs []ast.Expression, preparedSpreadValues []bool, calls ...*ast.CallExpression) bool {
	reservations := []borrowRecord{}
	valid := true
	var prepared *ResolvedCallArgumentPlan
	if len(calls) != 0 && calls[0] != nil {
		prepared = a.resolvedSpreadArguments(calls[0], function)
	}
	readPrepared := map[int]bool{}
	blockedPrepared := map[int]bool{}
	// Empty spreads have no parameter slot, but their source evaluation still
	// takes place between the surrounding arguments in original source order.
	emptySources := map[int]bool{}
	if prepared != nil {
		for i, source := range prepared.Sources {
			emptySources[i] = source.Spread
		}
		for _, slot := range prepared.Expanded {
			delete(emptySources, slot.Source)
		}
	}
	checkEmptyBefore := func(limit int) {
		for i := 0; i < limit; i++ {
			if !emptySources[i] || readPrepared[i] {
				continue
			}
			readPrepared[i] = true
			source := prepared.Sources[i].Expression
			if !a.validatePreparedSpreadSourceRead(source, i, reservations, expressionToken(source)) {
				valid = false
			}
		}
	}
	for sourceIndex, arg := range sourceArgs {
		if prepared != nil && sourceIndex < len(prepared.Expanded) {
			checkEmptyBefore(prepared.Expanded[sourceIndex].Source)
		}
		parameter, ok := functionParameterForArgument(function, sourceIndex)
		if !ok {
			return false
		}
		if sourceIndex < len(preparedSpreadValues) && preparedSpreadValues[sourceIndex] {
			if !a.validatePreparedSpreadBorrow(prepared, sourceIndex, parameter, reservations, readPrepared, blockedPrepared, expressionToken(arg)) {
				valid = false
				continue
			}
			if arg == prepared.Sources[prepared.Expanded[sourceIndex].Source].Expression {
				// A plain copy keeps no dependency on its source.
				continue
			}
		}

		if a.checkStaleContents(arg) {
			valid = false
			continue
		}
		mutable, borrowed := callParameterBorrowMode(parameter)
		// A spread source was evaluated before its first element.
		expanded := sourceIndex < len(preparedSpreadValues) && preparedSpreadValues[sourceIndex]
		if borrowed {
			a.recordTypePackIndexBorrow(arg)
		}
		if !borrowed {
			// A borrowing closure argument holds its capture borrows for the
			// whole invocation, like a reference argument (borrowing.md
			// § 15.4; lambda-functions.md §§ 20, 23).
			if lambda, isLambda := a.convertedOperand(arg).(*ast.LambdaExpression); isLambda {
				if !a.reserveLambdaArgumentCaptures(lambda, sourceIndex, &reservations) {
					valid = false
				}
				continue
			}
			if !expanded && !a.checkArgumentEvaluation(arg, sourceIndex, reservations) || !a.reserveCarriedReferences(arg, sourceIndex, &reservations) {
				valid = false
				continue
			}
			place, reusable := a.resolvePlace(arg)
			if !reusable {
				continue
			}
			for _, reservation := range reservations {
				if reservation.Kind != mutableBorrow || !borrowRecordMayOverlap(place, reservation) {
					continue
				}
				a.addBorrowAuthorityConflict(place, expressionToken(arg), reservation, diagnostics.BorrowOwnerReadConflict,
					"argument %d reads %s while mutable borrow prepared for argument %d remains active",
					sourceIndex+1, place.String(), callReservationArgumentIndex(reservation),
				)
				valid = false
				break
			}
			continue
		}

		place, reusable := a.callArgumentBorrowPlace(arg)
		if !reusable {
			if !expanded && !a.checkArgumentEvaluation(arg, sourceIndex, reservations) {
				valid = false
			}
			continue
		}
		if a.checkBorrowCreationPlace(place, mutable, expressionToken(arg)) {
			valid = false
			continue
		}
		conflict := false
		for _, reservation := range reservations {
			if !borrowRecordMayOverlap(place, reservation) || !mutable && reservation.Kind == sharedBorrow {
				continue
			}
			conflictID := diagnostics.BorrowSharedConflict
			if mutable {
				conflictID = diagnostics.BorrowMutableConflict
			}
			a.addBorrowAuthorityConflict(place, expressionToken(arg), reservation, conflictID,
				"argument %d overlaps %s borrow prepared for argument %d",
				sourceIndex+1, reservation.Kind, callReservationArgumentIndex(reservation),
			)
			valid = false
			conflict = true
			break
		}
		if conflict {
			continue
		}
		if !expanded && !a.checkArgumentEvaluation(arg, sourceIndex, reservations) {
			valid = false
			continue
		}
		kind := sharedBorrow
		if mutable {
			kind = mutableBorrow
		}
		for _, alternative := range placeOriginAlternatives(place) {
			reservations = append(reservations, borrowRecord{
				Root: alternative.Root, Place: alternative, Holder: fmt.Sprintf("$call-argument:%d", sourceIndex+1),
				Kind: kind, Token: expressionToken(arg),
			})
		}
	}
	if prepared != nil {
		checkEmptyBefore(len(prepared.Sources))
	}
	if valid && len(calls) != 0 {
		valid = a.checkCallReceiver(function, calls[0], sourceArgs, reservations)
	}
	return valid
}

// reserveLambdaArgumentCaptures checks the `ref`/`ref mut` captures of a
// closure argument against earlier argument reservations and reserves them for
// the rest of the call, so a later argument cannot read or borrow storage the
// closure holds mutably (or mutate what it holds shared).
// Rules: rules/memory/borrowing.md — § 15.4(1)–(5); rules/declarations/lambda-functions.md — §§ 20, 23.
func (a *Analyzer) reserveLambdaArgumentCaptures(lambda *ast.LambdaExpression, sourceIndex int, reservations *[]borrowRecord) bool {
	valid := true
	for _, capture := range a.lambdaBorrowCaptures[lambda] {
		conflict := false
		for _, reservation := range *reservations {
			if !borrowRecordMayOverlap(capture.Place, reservation) || !capture.Mutable && reservation.Kind == sharedBorrow {
				continue
			}
			conflictID := diagnostics.BorrowSharedConflict
			if capture.Mutable {
				conflictID = diagnostics.BorrowMutableConflict
			}
			a.addBorrowAuthorityConflict(capture.Place, capture.Token, reservation, conflictID,
				"argument %d captures %s while %s borrow prepared for argument %d remains active",
				sourceIndex+1, capture.Place.String(), reservation.Kind, callReservationArgumentIndex(reservation))
			valid, conflict = false, true
			break
		}
		if conflict {
			continue
		}
		kind := sharedBorrow
		if capture.Mutable {
			kind = mutableBorrow
		}
		for _, alternative := range placeOriginAlternatives(capture.Place) {
			*reservations = append(*reservations, borrowRecord{
				Root: alternative.Root, Place: alternative, Holder: fmt.Sprintf("$call-argument:%d", sourceIndex+1),
				Kind: kind, Token: capture.Token,
			})
		}
	}
	return valid
}

// callParameterBorrowMode derives the call-bounded authority requested by the
// selected source-level reference parameter form.
//
// Rules:
//   - rules/memory/borrowing.md — §15.1–15.3 parameter and reborrow modes
func callParameterBorrowMode(parameter FunctionParameter) (mutable bool, borrowed bool) {
	if parameter.MutableRef || parameter.Type.Kind == ReferenceType && parameter.Type.ReferenceMutable {
		return true, true
	}
	if parameter.Ref || parameter.Type.Kind == ReferenceType {
		return false, true
	}
	return false, false
}

// callArgumentBorrowPlace resolves an existing reference argument through its
// canonical referent provenance and an owned argument directly to its Place.
//
// Rules:
//   - rules/memory/borrowing.md — §12 Place identity and overlap
//   - rules/memory/borrowing.md — §15.2–15.3 call borrows and reborrows
func (a *Analyzer) callArgumentBorrowPlace(argument ast.Expression) (Place, bool) {
	if reference, ok := argument.(*ast.RefExpression); ok {
		// `ref mut p[a..b]` keeps the holder p that grants the reborrow.
		if place, borrowed := a.borrowedPlace(reference.Value); borrowed {
			return place, true
		}
	}
	if origin, ok := a.referencePlaceOrigin(argument); ok {
		return origin, true
	}
	return a.resolvePlace(argument)
}

// callReservationArgumentIndex recovers the earlier source argument index for
// deterministic overlap diagnostics; it has no runtime representation.
//
// Rules:
//   - rules/memory/borrowing.md — §15.4 argument order and borrow commit
func callReservationArgumentIndex(record borrowRecord) int {
	const prefix = "$call-argument:"
	if !strings.HasPrefix(record.Holder, prefix) {
		return 0
	}
	index, err := strconv.Atoi(strings.TrimPrefix(record.Holder, prefix))
	if err != nil {
		return 0
	}
	return index
}

// markMovedCallArguments commits validated argument transfers only after every
// outer-call argument is ready. Borrowed and prepared spread values do not
// consume their source Places.
//
// Rules:
//   - rules/memory/copy_move.md — §§8.2–8.3
//   - rules/declarations/functions.md — §§9 and 13
//   - rules/declarations/spread.md — consuming destinations
//   - rules/concurrency/mutex.md — §§42–43,46 (mutable calls weaken resource identity proofs)
func (a *Analyzer) markMovedCallArguments(function Function, sourceArgs []ast.Expression, preparedSpreadValues []bool, isMethodCall bool) {
	for sourceIndex, arg := range sourceArgs {
		param, parameterOK := functionParameterForArgument(function, sourceIndex)
		if !parameterOK {
			return
		}
		preparedSpread := sourceIndex < len(preparedSpreadValues) && preparedSpreadValues[sourceIndex]
		if param.MutableRef || (param.Type.Kind == ReferenceType && param.Type.ReferenceMutable) {
			a.invalidateMutexAcquisitionsForWrite(arg)
			target := arg
			if ref, ok := target.(*ast.RefExpression); ok {
				target = ref.Value
			}
			if place, placed := a.resolvePlace(target); placed {
				a.noteLambdaEnvironmentWrite(place, expressionToken(arg))
			}
		}
		if param.Ref || param.MutableRef || param.Type.Kind == ReferenceType {
			continue
		}
		if preparedSpread {
			continue
		}
		source := explicitMoveSource(arg)
		_, explicit := explicitMoveArgument(arg)
		if a.endArenaAt(source, arenaEndConsume, expressionToken(source)) {
			continue
		}
		if param.Consuming || explicit {
			if a.markExplicitMoveSource(source) {
				if ident, ok := source.(*ast.Identifier); ok {
					a.renameAvailabilityEnd(ident.Value, "consumed by call")
					a.endBorrowsHeldBy(ident.Value)
				}
			}
			continue
		}
		if a.markMoveSource(source) {
			if ident, ok := source.(*ast.Identifier); ok {
				a.endBorrowsHeldBy(ident.Value)
			}
		}
	}
}

// validateLambdaCaptureOwnership enforces the revision-2 distinction between
// plain copy capture and explicit consuming capture before the lambda receives
// its distinct environment binding. A successful move immediately updates the
// outer Place; inferLambdaExpression analyzes the environment binding with an
// isolated availability map.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§15–17 "Capture forms"
//   - rules/memory/copy_move.md — §11 "Closure captures"
//   - rules/memory/ownership.md — §16 "Closure captures"
func (a *Analyzer) validateLambdaCaptureOwnership(expr *ast.LambdaExpression) {
	delete(a.lambdaBorrowCaptures, expr)
	seen := map[string]bool{}
	for _, capture := range expr.Captures {
		if capture.Name == nil || seen[capture.Name.Value] {
			continue
		}
		seen[capture.Name.Value] = true

		symbol, exists := a.symbols.lookup(capture.Name.Value)
		if !exists || !symbol.Local || !a.assigned[capture.Name.Value] {
			// Capture resolution owns the primary undefined, non-local, and
			// unassigned diagnostics.
			continue
		}
		place, ok := a.resolvePlace(capture.Name)
		if !ok || a.checkPlaceAvailableForRead(place, capture.Name.Token) {
			continue
		}
		a.recordDeferCapture(capture.Name.Value, symbol, capture.Name.Token)

		if capture.IsBorrow() {
			if borrowed, valid := a.validateLambdaBorrowCapture(capture, symbol); valid {
				a.lambdaBorrowCaptures[expr] = append(a.lambdaBorrowCaptures[expr], lambdaBorrowCapture{
					Name: capture.Name.Value, Place: clonePlace(borrowed),
					Mutable: capture.Mode == ast.LambdaCaptureMutableBorrow, Token: capture.Token,
				})
				// The body is a function of its own: the borrow taken at the
				// capture reaches it as a reference argument.
				a.recordReferencePlan(capture.Name, borrowed, capture.Mode == ast.LambdaCaptureMutableBorrow, false, capture.Token)
			}
			continue
		}
		if capture.Mode == ast.LambdaCaptureMove {
			if a.validateNamedOwnershipSource(ast.OwnershipMove, capture.Name, capture.Token, false, false, TransferSiteCapture) {
				a.markExplicitMoveSource(capture.Name)
			}
			continue
		}

		classification := CopyClassificationOf(symbol.Type)
		if classification == CopyTrivial {
			// A plain capture copies into its environment slot (P17-13).
			a.recordAcceptedCopy(capture.Name, place, TransferSiteCapture)
			continue
		}
		help := fmt.Sprintf("use `capture(<-%s)` to transfer ownership or capture a reference", capture.Name.Value)
		switch classification {
		case CopyNonCopyable:
			a.addErrorAtTokenWithMetadata(
				capture.Name.Token,
				diagnostics.ImplicitMoveDisallowed,
				help,
				"cannot copy-capture %s because %s; plain capture never consumes its source",
				capture.Name.Value,
				nonCopyableCause(symbol.Type),
			)
		case CopyConditional:
			a.addErrorAtTokenWithMetadata(
				capture.Name.Token,
				diagnostics.ImplicitMoveDisallowed,
				help,
				"cannot copy-capture %s because generic copyability has not been proven; plain capture never consumes its source",
				capture.Name.Value,
			)
		default:
			a.addErrorAtTokenWithMetadata(
				capture.Name.Token,
				diagnostics.ImplicitMoveDisallowed,
				help,
				"cannot copy-capture move-only value %s; plain capture never consumes its source",
				capture.Name.Value,
			)
		}
	}
}

// placeHasRuntimeIndex reports a Place projected through an index whose value
// is not a compile-time constant.
func placeHasRuntimeIndex(place Place) bool {
	for _, projection := range place.Projections {
		if projection.Kind == PlaceIndex && projection.ConstantIndex == nil {
			return true
		}
	}
	return false
}
