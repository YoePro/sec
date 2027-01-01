package sema

import (
	"fmt"
	"reflect"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// noteExclusiveAccess remembers that the expression at token changes, moves or
// exclusively borrows place, so a call can compare what evaluating a later
// argument does with the references it has already prepared.
// Rules: rules/memory/borrowing.md — § 15.4(1)-(2).
func (a *Analyzer) noteExclusiveAccess(place Place, token lexer.Token) {
	a.noteStorageAccess(place, token, false)
}

// noteStorageAccess records an exclusive access, or with ends one that leaves
// the storage without its value.
// Rules: rules/memory/borrowing.md — §§ 15.4(1)-(2), 22.
func (a *Analyzer) noteStorageAccess(place Place, token lexer.Token, ends bool) {
	key := sourceTokenLocation(token)
	if key.Line == 0 || place.Root == "" {
		return
	}
	if a.exclusiveAccesses == nil {
		a.exclusiveAccesses = map[sourceTokenKey][]evaluationAccess{}
	}
	for _, alternative := range placeOriginAlternatives(place) {
		known := false
		for index := range a.exclusiveAccesses[key] {
			access := &a.exclusiveAccesses[key][index]
			if access.ends == ends && samePlaceIdentity(access.place, alternative) {
				joinSymbolicPlaces(&access.place, alternative)
				known = true
				break
			}
		}
		if !known {
			a.exclusiveAccesses[key] = append(a.exclusiveAccesses[key], evaluationAccess{place: clonePlace(alternative), token: token, ends: ends})
		}
	}
}

// evaluationAccess is one exclusive access made while evaluating an argument.
type evaluationAccess struct {
	place Place
	token lexer.Token
	// ends marks a move or discard of the storage's value.
	ends bool
}

// exclusiveAccessesWithin lists, in source order, what evaluating expr changes,
// moves or borrows exclusively, in nested calls, handlers and blocks.
// Rules: rules/memory/borrowing.md — § 15.4(1)-(2).
func (a *Analyzer) exclusiveAccessesWithin(expr ast.Expression) []evaluationAccess {
	if len(a.exclusiveAccesses) == 0 || expr == nil {
		return nil
	}
	keys := map[sourceTokenKey]bool{}
	walkASTValue(reflect.ValueOf(expr), func(node any) {
		value := reflect.Indirect(reflect.ValueOf(node))
		if value.Kind() != reflect.Struct {
			return
		}
		for index := 0; index < value.NumField(); index++ {
			if value.Type().Field(index).Type != lexerTokenType {
				continue
			}
			keys[sourceTokenLocation(value.Field(index).Interface().(lexer.Token))] = true
		}
	})
	accesses := []evaluationAccess{}
	for key := range keys {
		accesses = append(accesses, a.exclusiveAccesses[key]...)
	}
	sort.SliceStable(accesses, func(i, j int) bool { return tokenBefore(accesses[i].token, accesses[j].token) })
	return accesses
}

// checkArgumentEvaluation rejects an argument whose evaluation can leave a
// reference an earlier argument prepared without its referent: growing,
// clearing or replacing what holds it, or moving it away. Every other access is
// complete before the call starts, so a prepared borrow does not prevent it.
// Rules: rules/memory/borrowing.md — § 15.4(1)-(2), (5), § 14.5(1).
func (a *Analyzer) checkArgumentEvaluation(arg ast.Expression, sourceIndex int, reservations []borrowRecord) bool {
	if len(reservations) == 0 {
		return true
	}
	for _, access := range a.exclusiveAccessesWithin(arg) {
		for _, reservation := range reservations {
			if !access.invalidates(reservation.Place) {
				continue
			}
			a.addBorrowAuthorityConflict(access.place, access.token, reservation, diagnostics.BorrowMutationConflict,
				"evaluating argument %d may relocate or end %s while the %s borrow prepared for argument %d remains active",
				sourceIndex+1, access.place.String(), reservation.Kind, callReservationArgumentIndex(reservation))
			return false
		}
	}
	return true
}

// reserveCarriedReferences reserves what the references inside a temporary
// aggregate argument refer to, like a reference argument of its own.
// Rules: rules/memory/borrowing.md — §§ 8.2, 15.4(3)-(4).
func (a *Analyzer) reserveCarriedReferences(arg ast.Expression, sourceIndex int, reservations *[]borrowRecord) bool {
	if typ, known := a.expressionTypes[arg]; !known || typeCarriesReferenceOrigin(typ) || !typeContainsReference(typ, map[string]bool{}) {
		return true
	}
	if _, stored := a.resolvePlace(explicitMoveSource(arg)); stored {
		// A named holder has borrow records of its own.
		return true
	}
	contained := a.containedReferenceOrigins(arg)
	paths := make([]string, 0, len(contained))
	for path := range contained {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	carried := []borrowRecord{}
	for _, path := range paths {
		kind := sharedBorrow
		if contained[path].Mutable {
			kind = mutableBorrow
		}
		for _, place := range localOriginPlaces(contained[path]) {
			for _, reservation := range *reservations {
				if !borrowRecordMayOverlap(place, reservation) || kind == sharedBorrow && reservation.Kind == sharedBorrow {
					continue
				}
				conflict := diagnostics.BorrowSharedConflict
				if kind == mutableBorrow {
					conflict = diagnostics.BorrowMutableConflict
				}
				a.addBorrowAuthorityConflict(place, expressionToken(arg), reservation, conflict,
					"argument %d carries a reference that overlaps %s borrow prepared for argument %d",
					sourceIndex+1, reservation.Kind, callReservationArgumentIndex(reservation))
				return false
			}
			carried = append(carried, borrowRecord{Root: place.Root, Place: place, Holder: fmt.Sprintf("$call-argument:%d", sourceIndex+1), Kind: kind, Token: expressionToken(arg)})
		}
	}
	*reservations = append(*reservations, carried...)
	return true
}

// checkCallReceiver compares the receiver of an instance call with the
// arguments. The receiver borrow starts with the call, after every argument is
// evaluated, so arguments may read or change the receiver, and it conflicts
// with a live borrow as any other access does; but the references they pass must not overlap an exclusive receiver, or be exclusive themselves.
// A receiver selected through an index or a payload is located before the
// arguments and must not be moved by them.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 14.5(1), 15.4(2)-(4)
//   - rules/declarations/impl.md — § 8
func (a *Analyzer) checkCallReceiver(function Function, call *ast.CallExpression, arguments []ast.Expression, reservations []borrowRecord) bool {
	if call == nil || !functionUsesReceiver(function) || function.Initializer {
		return true
	}
	var receiver ast.Expression
	token := call.Token
	switch callee := call.Callee.(type) {
	case *ast.MemberExpression:
		receiver = callee.Object
		if callee.Property != nil {
			token = callee.Property.Token
		}
	case *ast.Identifier:
		receiver, token = &ast.Identifier{Token: callee.Token, Value: "self"}, callee.Token
	default:
		return true
	}
	if a.checkStaleContents(receiver) {
		return false
	}
	place, placed := a.callArgumentBorrowPlace(receiver)
	if !placed {
		return true
	}
	if function.ReceiverMutable {
		action := "call the mutating method " + function.Name + " on"
		if a.rejectConstrainedPartAccess(place, token, action) || a.checkBorrowedMutationPlaceForAction(place, token, action) {
			return false
		}
	} else if a.checkBorrowedReadPlaceForAction(place, token, "call "+function.Name+" on") {
		return false
	}
	for _, reservation := range reservations {
		if !function.ReceiverMutable && reservation.Kind == sharedBorrow || !borrowRecordMayOverlap(place, reservation) {
			continue
		}
		conflict, access := diagnostics.BorrowSharedConflict, "borrows"
		if function.ReceiverMutable {
			conflict, access = diagnostics.BorrowMutableConflict, "exclusively borrows"
		}
		a.addBorrowAuthorityConflict(place, token, reservation, conflict,
			"calling %s %s its receiver %s, which overlaps the %s borrow prepared for argument %d",
			function.Name, access, place.String(), reservation.Kind, callReservationArgumentIndex(reservation))
		return false
	}
	for index, argument := range arguments {
		for _, access := range a.exclusiveAccessesWithin(argument) {
			if !access.invalidates(place) {
				continue
			}
			held := borrowRecord{Root: place.Root, Place: place, Kind: sharedBorrow, Token: expressionToken(receiver)}
			a.addBorrowAuthorityConflict(access.place, access.token, held, diagnostics.BorrowMutationConflict,
				"evaluating argument %d may relocate or end %s, which holds the receiver %s of the call", index+1, access.place.String(), place.String())
			return false
		}
	}
	return true
}

// invalidates reports an access after which a reference to held may have no
// referent: the storage was moved away, or it was changed as a whole and held
// lies inside it behind an index, a range or an active payload. The elements
// of a fixed array stay where they are.
// Rules: rules/memory/borrowing.md — §§ 14.5(1), 22.
func (access evaluationAccess) invalidates(held Place) bool {
	changed := access.place
	for _, candidate := range placeOriginAlternatives(held) {
		if !placesMayOverlap(changed, candidate) {
			continue
		}
		if access.ends {
			return true
		}
		if len(changed.Projections) >= len(candidate.Projections) {
			continue
		}
		for _, projection := range candidate.Projections[len(changed.Projections):] {
			if projection.Kind == PlaceIndex && projection.ArrayLength == nil || projection.Kind == PlaceSlice || projection.Kind == PlaceUnionPayload {
				return true
			}
		}
	}
	return false
}
