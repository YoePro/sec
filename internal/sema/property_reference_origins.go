package sema

import "sec/internal/ast"

// A getter whose result carries a reference has a returned-origin summary like
// any instance method, so a read of the property borrows what the getter's
// reference depends on and nothing the getter alone owns can escape through it.
//
// Rules:
//   - rules/declarations/properties.md — §§ 4, 8, 14
//   - rules/memory/lifetime_analysis.md — § 28
//   - rules/memory/borrowing.md — §§ 5.2, 15.3

// referenceGetter pairs a getter's declaration with its shared callable.
type referenceGetter struct {
	target      Type
	declaration *ast.PropertyDeclaration
	property    Property
}

// referenceGetters lists the source getters whose result carries a reference,
// in declaration order.
// Rules: rules/declarations/properties.md — § 4; rules/memory/lifetime_analysis.md — § 28.2.
func (a *Analyzer) referenceGetters(program *ast.Program) []referenceGetter {
	var getters []referenceGetter
	for _, statement := range program.Statements {
		impl, ok := statement.(*ast.ImplStatement)
		if !ok || impl.Target == nil {
			continue
		}
		target, known := a.types[impl.Target.Name]
		if !known {
			continue
		}
		for _, member := range impl.Members {
			declaration, isProperty := member.(*ast.PropertyDeclaration)
			if !isProperty || declaration.Getter == nil || declaration.Name == nil {
				continue
			}
			property, found := lookupPropertyByToken(target, declaration.Name.Value, declaration.Name.Token)
			if found && property.GetterCallable != nil && mayHoldBorrow(property.Type) {
				getters = append(getters, referenceGetter{target: target, declaration: declaration, property: property})
			}
		}
	}
	return getters
}

// getterSummaries copies the current summaries for round comparison.
// Rules: rules/compiler/compiler_analysis.md — § 14(2).
func getterSummaries(getters []referenceGetter) []Function {
	out := make([]Function, len(getters))
	for index, getter := range getters {
		out[index] = *getter.property.GetterCallable
		out[index].ReturnOrigin = cloneLocalReferenceOrigin(out[index].ReturnOrigin)
	}
	return out
}

// finishGetterSummaries makes every unresolved equation an explicit Unknown;
// widen discards all of them when the analysis budget is exhausted.
// Rules: rules/memory/lifetime_analysis.md — § 28.3; rules/compiler/compiler_analysis.md — § 15(3)-(5).
func finishGetterSummaries(getters []referenceGetter, widen bool) {
	for _, getter := range getters {
		if callable := getter.property.GetterCallable; widen || !callable.HasReturnOrigin {
			callable.HasReturnOrigin = true
			callable.ReturnOrigin = localReferenceOrigin{Unknown: true, Ambiguous: true}
		}
	}
}

// setGetterReferenceSummary stores what the analyzed getter body returned.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) setGetterReferenceSummary(target Type, name string) {
	property, ok := lookupProperty(target, name)
	if !ok || property.GetterCallable == nil || !mayHoldBorrow(property.Type) {
		return
	}
	callable := property.GetterCallable
	callable.ReturnOrigin = a.widenGrowingSummary(callable.Token, callable.ReturnOrigin, callable.HasReturnOrigin, cloneLocalReferenceOrigin(a.currentFunctionSummary))
	callable.HasReturnOrigin = a.hasCurrentFunctionSummary
}

// recordPropertyReferenceOrigin instantiates the getter's summary over the
// receiver of a property read, and publishes the caller-side facts of a direct
// reference result.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/borrowing.md — § 15.3.
func (a *Analyzer) recordPropertyReferenceOrigin(expr ast.Expression, property Property) {
	if !mayHoldBorrow(property.Type) || property.GetterCallable == nil {
		return
	}
	delete(a.expressionReferenceOrigins, expr)
	delete(a.referenceSummaryPending, expr)
	delete(a.resolvedPropertyReferences, expr)
	callable := property.GetterCallable
	if !callable.HasReturnOrigin {
		if a.summaryPass && callable.Token.Line > 0 {
			a.referenceSummaryPending[expr] = true
		}
		return
	}
	var receiver ast.Expression
	if !property.Static {
		receiver = &ast.Identifier{Token: expressionToken(expr), Value: "self"}
		if member, ok := expr.(*ast.MemberExpression); ok {
			receiver = member.Object
		}
	}
	origin := a.instantiateFunctionReturnOrigin(callable.ReturnOrigin, nil, receiver, expr)
	a.expressionReferenceOrigins[expr] = origin
	if a.summaryPass || origin.Unknown || property.Type.Kind != ReferenceType && property.Type.Kind != StringViewType {
		return
	}
	place, ok := placeFromReferenceOrigin(origin, "")
	if !ok {
		return
	}
	if a.resolvedPropertyReferences == nil {
		a.resolvedPropertyReferences = map[ast.Expression]ReferenceFacts{}
	}
	a.resolvedPropertyReferences[expr] = a.referenceFactsForPlace(place, property.Type.ReferenceMutable, expressionToken(expr))
}

// ResolvedPropertyReferenceOf returns the caller-side facts of the direct
// reference a property read yields; false when its origin is unknown.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/declarations/properties.md — § 15.
func (a *Analyzer) ResolvedPropertyReferenceOf(expr ast.Expression) (ReferenceFacts, bool) {
	if a == nil {
		return ReferenceFacts{}, false
	}
	facts, ok := a.resolvedPropertyReferences[expr]
	return cloneReferenceFacts(facts), ok
}
