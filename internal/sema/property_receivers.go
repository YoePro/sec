package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// validatePropertyReadReceiver applies the inferred getter capability to the
// actual receiver before publishing an accessor call. It borrows the stored
// fields its body can touch, or the whole receiver; returned-reference
// dependencies require their own summaries.
// Rules: rules/declarations/properties.md — §§4,8,14;
// rules/memory/borrowing.md — §§5.4,6–8;
// rules/memory/ownership.md — §8.
func (a *Analyzer) validatePropertyReadReceiver(expr ast.Expression, property Property) bool {
	if property.Static || property.GetterCallable == nil {
		return true
	}
	var receiver ast.Expression
	if member, ok := expr.(*ast.MemberExpression); ok {
		receiver = member.Object
	} else {
		receiver = &ast.Identifier{Token: expressionToken(expr), Value: "self"}
	}
	mutable := property.GetterCallable.ReceiverMutable
	place, placed := a.resolvePlace(receiver)
	if placed && place.Type.Kind == ReferenceType && place.Type.Element != nil {
		place = a.canonicalDereferencePlace(receiver, place, place.Type)
	}
	// rules/concurrency/mutex.md §34: acquisition exclusivity does not
	// grant mutable authority to an immutable guard or shared guard borrow.
	if mutable && !(placed && place.Mutable) && !a.freshTemporaryBorrowSource(receiver) {
		a.addErrorAtTokenWithMetadataAndPrevious(expressionToken(expr), property.Token, diagnostics.PropertyReceiverMutable,
			"This getter mutates or mutably borrows its receiver. Use writable storage or ref mut access; a shared reference cannot grant mutable authority.",
			"property getter %s requires a mutable receiver", property.Name)
		return false
	}
	if placed {
		place = appendPlaceProjection(place, PlaceProjection{Kind: PlaceProperty, Name: property.Name, Overlapping: dereferenceType(place.Type).ForeignUnion, touched: property.GetterCallable.footprint, Token: expressionToken(expr)})
		if mutable {
			if a.rejectConstrainedPartAccess(place, expressionToken(expr), "invoke mutating property getter on") ||
				a.checkBorrowedMutationPlaceForAction(place, expressionToken(expr), "invoke mutating property getter on") {
				return false
			}
		} else if a.checkBorrowedReadPlaceForAction(place, expressionToken(expr), "invoke property getter on") {
			return false
		}
	}
	a.recordReceiverReferencePlan(*property.GetterCallable, receiver)
	if mutable {
		a.invalidateMutexAcquisitionsForWrite(receiver)
		if placed {
			a.noteLambdaEnvironmentWrite(place, expressionToken(receiver))
		}
	}
	return true
}
