package sema

import (
	"maps"
	"slices"

	"sec/internal/ast"
)

// joinResultTryReferenceOrigins retains every continuing reference origin of
// a Result recovery. The carrier's success type has its own origin even though
// the Result expression itself is not a direct reference. Handler-local Places
// were saved while their scope was active; terminating handlers add no origin.
// This does not certify that mixed validity is representable by one IR policy.
// Rules: rules/errors/errorhandling.md §§15–16,21–22;
// rules/memory/lifetime_analysis.md §11; rules/memory/arena.md §§18,38,44;
// rules/mlir/packages/sec-mlir-dialect_package15.md §§101–103.
func (a *Analyzer) joinResultTryReferenceOrigins(expr *ast.TryExpression, success Type, plan ResolvedTryPlan) Type {
	if !typeCarriesReferenceOrigin(success) || a.statementTries[expr] {
		return success
	}
	stored, kept := a.storedSuccessOrigin(expr)
	if kept && len(stored.Arena) != 0 {
		success = withArenaOrigins(success, stored)
	}
	types := []Type{success}
	origin := localReferenceOrigin{Name: success.ReferenceOriginName, Token: success.ReferenceOriginToken,
		Local: success.ReferenceOriginLocal, MatchScoped: success.ReferenceOriginMatchScoped, Mutable: success.ReferenceMutable}
	known := success.ReferenceOriginName != ""
	if saved, ok := a.knownReturnedReferenceOrigin(expr.Expression); ok {
		origin, known = successChannelOrigin(saved), true
	}
	if kept {
		origin, known = stored, true
	}
	origins := []localReferenceOrigin{origin}
	missing := !known
	recovered := false
	for _, handler := range plan.Handlers {
		if handler.Flow != TryHandlerProducesValue {
			continue
		}
		source := expr.Handlers[handler.SourceIndex]
		value := source.Body
		if source.BlockBody != nil {
			value, _ = tryHandlerBlockValue(source.BlockBody)
		}
		typ, typed := a.expressionTypes[value]
		if !typed || !typeCarriesReferenceOrigin(typ) {
			missing = true
			continue
		}
		recovered = true
		types = append(types, typ)
		saved, ok := a.expressionReferenceOrigins[value]
		missing = missing || !ok
		if ok {
			origins = append(origins, saved)
		}
	}
	if !recovered {
		return a.trySuccessWithOrigin(expr, success)
	}
	joined := joinedReferenceOrigin(types...)
	a.expressionReferenceOrigins[expr] = mergeLocalReferenceOrigins(origins, missing)
	return joined
}

// uniformArenaOriginJoin recognizes alternatives with the same validity
// dependency, even if they were created at different source/borrow sites.
// Tokens and source storage identities are retained; they are not epochs.
// Mixed storage, domains or generations never acquire this certificate.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md §§26,102;
// rules/memory/arena.md §§18,38; rules/memory/lifetime_analysis.md §11.
func uniformArenaOriginJoin(origins []ReferenceOriginAlternative) (string, int, bool) {
	if len(origins) == 0 || origins[0].Storage != StorageOriginArena || origins[0].Name == "" {
		return "", 0, false
	}
	first := origins[0]
	for _, origin := range origins[1:] {
		if origin.Storage != StorageOriginArena || origin.Name != first.Name || origin.Generation != first.Generation {
			return "", 0, false
		}
	}
	return first.Name, first.Generation, true
}

// storedSuccessOrigin selects what the success value of a protected value that
// is kept in a binding, a field or an element refers to.
// Rules: rules/memory/lifetime_analysis.md — §§ 11.2, 14.7(2); rules/memory/arena.md — §§ 38, 44.
func (a *Analyzer) storedSuccessOrigin(expr *ast.TryExpression) (localReferenceOrigin, bool) {
	if _, call := expr.Expression.(*ast.CallExpression); call {
		return localReferenceOrigin{}, false
	}
	path := ".Ok"
	if protected := a.expressionTypes[expr.Expression]; protected.Kind == UnionType {
		path = ".Some"
	}
	return a.payloadOrigin(expr.Expression, path)
}

// trySuccessWithOrigin gives the value a try unwraps the origins the protected
// call's result carries, so that the value borrows exactly what a direct
// reference result of the same call would. A reference into an Arena already
// carries its Arena dependencies in its type.
// Rules: rules/memory/lifetime_analysis.md — §§ 14.7, 28; rules/memory/borrowing.md — § 15.3;
// rules/errors/errorhandling.md — §§ 9, 21.1.
func (a *Analyzer) trySuccessWithOrigin(expr *ast.TryExpression, success Type) Type {
	if !typeCarriesReferenceOrigin(success) {
		return success
	}
	saved, known := a.storedSuccessOrigin(expr)
	if known && len(saved.Arena) != 0 {
		success = withArenaOrigins(success, saved)
	}
	if !known {
		saved, known = a.expressionReferenceOrigins[expr.Expression]
	}
	if !known || len(saved.Arena) != 0 || saved.ArenaMixed {
		return success
	}
	origin := successChannelOrigin(saved)
	origin.Mutable = success.ReferenceMutable
	if len(localOriginPlaces(origin)) == 0 && !origin.Unknown {
		return success
	}
	a.expressionReferenceOrigins[expr] = origin
	return a.referenceTypeWithOriginFromExpression(success, expr)
}

// successChannelOrigin selects what the success value of a Result or an Option
// refers to from the origins of the whole value. An origin recorded for the
// whole value, without its channel, covers the success value as well.
// Rules: rules/memory/lifetime_analysis.md — §§ 11.2, 14.7(2).
func successChannelOrigin(origin localReferenceOrigin) localReferenceOrigin {
	if len(origin.Contained) == 0 {
		return cloneLocalReferenceOrigin(origin)
	}
	var channel []localReferenceOrigin
	if len(localOriginPlaces(origin)) != 0 {
		whole := cloneLocalReferenceOrigin(origin)
		whole.Contained = nil
		channel = append(channel, whole)
	}
	for _, path := range slices.Sorted(maps.Keys(origin.Contained)) {
		if path == ".Ok" || path == ".Some" {
			channel = append(channel, origin.Contained[path])
		}
	}
	if len(channel) == 0 {
		return localReferenceOrigin{}
	}
	return mergeLocalReferenceOrigins(channel, false)
}
