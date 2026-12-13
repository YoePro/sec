package sema

import "sec/internal/ast"

// callerSuppliedArenaReceiver recognizes a whole Arena reference whose
// canonical referent origins all belong to an analyzed Arena-reference parameter
// and retain this domain. Moving a holder changes its binding, not its referent
// or its caller's backing policy. Local owner borrows and uncertain/projection
// origins cannot acquire caller-supplied authority by their spelling.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§10,106,113–115;
// rules/memory/copy_move.md — §§2(1)–(3),4.4(2);
// rules/memory/arena.md — §§4.2,68; rules/memory/reference_model.md — §8.
func (a *Analyzer) callerSuppliedArenaReceiver(expr ast.Expression, domain string) bool {
	identifier, named := expr.(*ast.Identifier)
	if !named || domain == "" {
		return false
	}
	symbol, found := a.symbols.lookup(identifier.Value)
	if !found || !isArenaReferenceType(symbol.Type) {
		return false
	}
	origin, known := a.referencePlaceOrigin(identifier)
	if !known || origin.AmbiguousProvenance {
		return false
	}
	origins := append([]Place{origin}, origin.AlternativeOrigins...)
	for _, place := range origins {
		if place.RootKind != PlaceRootParameter || len(place.Projections) != 0 {
			return false
		}
		parameter, found := a.bindingFacts[sourceTokenLocation(place.RootToken)]
		if !found || parameter.Kind != BindingParameter || !isArenaReferenceType(parameter.Type) || parameter.Type.ArenaDomainID != domain {
			return false
		}
	}
	return true
}
