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
	if operand, projected := a.projectedArena(expr); projected {
		return operand.lent && operand.domain == domain
	}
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

// receivedArenaReceiver reports a by-value Arena binding whose domain this
// function did not create and that no reference parameter supplies: a call
// result or a moved parameter, which owns its domain (arena.md § 43), or a
// local alias of such an Arena or of one held in a field or element.
// Rules: rules/memory/arena.md — §§ 4.2, 43-46.
func (a *Analyzer) receivedArenaReceiver(expr ast.Expression, domain string) bool {
	if operand, projected := a.projectedArena(expr); projected {
		_, created := a.arenaCreations[domain]
		return !created && !operand.lent && operand.domain == domain
	}
	identifier, named := expr.(*ast.Identifier)
	if !named || domain == "" {
		return false
	}
	if _, created := a.arenaCreations[domain]; created {
		return false
	}
	symbol, found := a.symbols.lookup(identifier.Value)
	if found && isArenaReferenceType(symbol.Type) {
		// A local alias reaches the same value as the Place it borrows.
		origin, known := a.referencePlaceOrigin(identifier)
		operand, bound := a.boundArena(identifier)
		return known && !origin.AmbiguousProvenance && bound && operand.domain == domain
	}
	return found && symbol.Type.Kind != ReferenceType && symbol.Type.Name == "Arena" && symbol.Type.ArenaDomainID == domain
}

// ReceivedArenaProvider is the reclamation provider a received Arena may
// return backing through: the system heap of the plan where owned backing
// exists, otherwise absent (only empty defaults can be received there).
// Rules: rules/memory/arena.md — §§ 12(9), 131(7); target_profiles.md — § 41A.
func (a *Analyzer) ReceivedArenaProvider() string {
	if provider := a.ownedArenaProvider(); provider != "" {
		return provider
	}
	return "absent"
}
