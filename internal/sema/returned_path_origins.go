package sema

import (
	"math/big"

	"sec/internal/ast"
)

// returnedPathOrigin is the origin of a Place reached through a reference that
// a call or a getter returned and no binding names (`Pick(b).items[0]`): what
// that reference depends on, narrowed by the path. A stored reference on the way
// keeps its own recorded origin, or stops the path when none is known.
// Rules: rules/memory/borrowing.md — §§ 5.3, 15.3;
// rules/memory/reference_model.md — § 14; rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) returnedPathOrigin(expr ast.Expression) (localReferenceOrigin, bool) {
	switch expr := expr.(type) {
	case *ast.CallExpression, *ast.TryExpression:
		origin, ok := a.expressionReferenceOrigins[expr]
		if !ok || origin.Unknown || a.expressionTypes[expr].Kind != ReferenceType {
			return localReferenceOrigin{}, false
		}
		return cloneLocalReferenceOrigin(origin), true
	case *ast.Identifier:
		return a.returnedPropertyOrigin(expr)
	case *ast.PrefixExpression:
		if dereference, ok := dereferenceExpression(expr); ok {
			return a.returnedPathOrigin(dereference.Right)
		}
	case *ast.SliceExpression:
		return a.returnedPathOrigin(expr.Left)
	case *ast.MemberExpression:
		if expr.Property == nil {
			return localReferenceOrigin{}, false
		}
		if a.propertyReadValue(expr) {
			return a.returnedPropertyOrigin(expr)
		}
		return a.returnedPathStep(expr, expr.Object, PlaceProjection{Kind: PlaceField, Name: expr.Property.Value, Overlapping: a.overlappingReceiver(expr.Object), Token: expr.Property.Token})
	case *ast.IndexExpression:
		index := PlaceProjection{Kind: PlaceIndex, DynamicIndex: true, Token: expr.Token}
		if constant, known := a.integerConstantValue(expr.Index); known {
			index.DynamicIndex, index.ConstantIndex = false, new(big.Int).Set(constant)
		}
		return a.returnedPathStep(expr, expr.Left, index)
	}
	return localReferenceOrigin{}, false
}

// returnedPropertyOrigin is the origin of the reference a getter returned.
// Rules: rules/declarations/properties.md — § 4; rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) returnedPropertyOrigin(expr ast.Expression) (localReferenceOrigin, bool) {
	origin, ok := a.expressionReferenceOrigins[expr]
	if !ok || origin.Unknown || !a.propertyReadValue(expr) || a.resolvedPropertyAccesses[expr].PropertyType.Kind != ReferenceType {
		return localReferenceOrigin{}, false
	}
	return cloneLocalReferenceOrigin(origin), true
}

// returnedPathStep narrows the origin of base by one field or element.
// Rules: rules/memory/reference_model.md — § 14; rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) returnedPathStep(expr, base ast.Expression, step PlaceProjection) (localReferenceOrigin, bool) {
	if typeCarriesReferenceOrigin(a.expressionTypes[expr]) {
		// The step reads a stored reference; the storage behind it is not
		// part of the referent the call returned.
		return localReferenceOrigin{}, false
	}
	origin, ok := a.returnedPathOrigin(base)
	if !ok {
		return localReferenceOrigin{}, false
	}
	var places []Place
	for _, place := range localOriginPlaces(origin) {
		narrowed := appendPlaceProjection(clonePlace(place), step)
		narrowed.Type = a.expressionTypes[expr]
		places = append(places, narrowed)
	}
	origin.Contained = nil
	return localOriginWithPlaces(origin, places), true
}

// borrowedPlace resolves the storage a `ref` expression borrows, including a
// path below a returned reference.
// Rules: rules/memory/borrowing.md — §§ 5.3, 15.3.
func (a *Analyzer) borrowedPlace(value ast.Expression) (Place, bool) {
	if place, ok := a.resolvePlace(value); ok {
		return place, true
	}
	origin, ok := a.returnedPathOrigin(value)
	if !ok {
		return Place{}, false
	}
	return placeFromReferenceOrigin(origin, "")
}
