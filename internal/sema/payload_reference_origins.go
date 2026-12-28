package sema

import (
	"maps"
	"slices"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// A payload taken out of an Option, a Result or a union keeps every reference
// it carries: the binding, or the value of a try, borrows what the complete
// value borrowed.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.1(7), 12-14
//   - rules/memory/lifetime_analysis.md — §§ 11, 14
//   - rules/control-flow/flowcontrol_match.md — "Payload bindings"

// payloadOrigin selects what the payload at path (".Some", ".Pair.Left") of
// the value of expr refers to.
// Rules: rules/memory/borrowing.md — §§ 12-14; rules/memory/lifetime_analysis.md — § 14.
func (a *Analyzer) payloadOrigin(expr ast.Expression, path string) (localReferenceOrigin, bool) {
	contents := a.containedReferenceOrigins(expr)
	if len(contents) == 0 {
		// The value of a callee without a known body names its origins as a whole.
		origin, known := a.expressionReferenceOrigins[expr]
		return cloneLocalReferenceOrigin(origin), known && len(localOriginPlaces(origin)) != 0
	}
	return selectContents(contents, path)
}

// selectContents picks what lies at path, and below it, of an aggregate with
// contents. An unknown index joins every element.
// Rules: rules/memory/borrowing.md — §§ 12-14; rules/memory/lifetime_analysis.md — § 14.
func selectContents(contents map[string]localReferenceOrigin, path string) (localReferenceOrigin, bool) {
	var direct []localReferenceOrigin
	below := map[string]localReferenceOrigin{}
	for _, key := range slices.Sorted(maps.Keys(contents)) {
		if containedPathMatches(path, key) {
			direct = append(direct, contents[key])
			continue
		}
		for split := 0; split < len(key); split++ {
			if key[split] != '.' && key[split] != '[' || !containedPathMatches(path, key[:split]) {
				continue
			}
			part := contents[key]
			if earlier, kept := below[key[split:]]; kept {
				part = mergeLocalReferenceOrigins([]localReferenceOrigin{earlier, part}, false)
			}
			below[key[split:]] = cloneLocalReferenceOrigin(part)
			break
		}
	}
	origin := localReferenceOrigin{}
	if len(direct) != 0 {
		origin = mergeLocalReferenceOrigins(direct, false)
	}
	if len(below) != 0 {
		origin.Contained = below
		if len(direct) == 0 {
			recomputeContainedOriginSummary(&origin)
		}
	}
	return origin, len(direct) != 0 || len(below) != 0
}

// bindPayloadReferences makes the bindings of a match arm, or of
// `if … is Some(x)`, holders of the references their payloads carry.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), 12-14;
// rules/control-flow/flowcontrol_match.md — "Payload bindings".
func (a *Analyzer) bindPayloadReferences(info matchPatternInfo) {
	if info.Subject == nil || info.PayloadVariant == "" {
		return
	}
	if !info.PayloadBorrow {
		a.bindPayloadCallables(info.BindingName, info.Subject, "."+info.PayloadVariant)
	}
	for _, field := range info.FieldBindings {
		if !field.Borrow {
			a.bindPayloadCallables(field.Name, info.Subject, "."+info.PayloadVariant+"."+field.Field)
		}
	}
	bind := func(name, path string, typ Type, payload Place, token lexer.Token) {
		if name == "" || !mayHoldBorrow(typ) {
			return
		}
		origin, known := a.payloadOrigin(info.Subject, path)
		if known {
			a.bindArenaEpochs(name, origin)
		}
		if _, tracked := a.localRefContainers[name]; tracked && typeCarriesReferenceOrigin(typ) {
			return
		}
		if !known && (payload.RootKind == PlaceRootParameter || payload.RootKind == PlaceRootReceiver || payload.RootKind == PlaceRootDeref) {
			// The caller owns what a payload of its value refers to.
			origin.Contained = map[string]localReferenceOrigin{}
			payload.Type = typ
			a.parameterFieldOrigins(payload, "", origin.Contained)
			known = len(origin.Contained) != 0
			if typ.Kind == StringViewType || typ.Kind == ReferenceType && typ.Element != nil {
				// The payload is the reference: a range or a reborrow through
				// the binding names the caller's storage, not the binding.
				origin, known = parameterReferenceOrigin(payload), true
			}
		}
		if !known {
			return
		}
		a.localRefContainers[name] = origin
		a.registerBorrowFromReturnedOrigin(name, origin, token)
	}
	if !info.PayloadBorrow {
		if subject, named := info.Subject.(*ast.Identifier); named && info.PayloadMoves {
			a.endBorrowsHeldBy(subject.Value)
		}
		bind(info.BindingName, "."+info.PayloadVariant, info.BindingType, info.PayloadPlace, info.PayloadToken)
	}
	for _, field := range info.FieldBindings {
		if !field.Borrow {
			bind(field.Name, "."+info.PayloadVariant+"."+field.Field, field.Type, field.Place, info.PayloadToken)
		}
	}
}

// bindArenaEpochs lets a binding taken out of a larger value depend on the
// epochs of the Arenas its reference was stored with.
// Rules: rules/memory/arena.md — §§ 38(1)-(4), 44(1); rules/memory/lifetime_analysis.md — § 14.
func (a *Analyzer) bindArenaEpochs(name string, origin localReferenceOrigin) {
	symbol, known := a.symbols.lookup(name)
	if !known || len(origin.Arena) == 0 || !typeCarriesReferenceOrigin(symbol.Type) {
		return
	}
	symbol.Type = withArenaOrigins(symbol.Type, origin)
	a.symbols.set(name, symbol)
}

// recordTryAggregateOrigin gives the aggregate a try unwraps the references
// of the protected value's success payload and of every handler value.
// Rules: rules/memory/lifetime_analysis.md — §§ 11, 14.7;
// rules/errors/errorhandling.md — §§ 9, 21-22.
func (a *Analyzer) recordTryAggregateOrigin(expr *ast.TryExpression, success Type) {
	a.recordTryCallables(expr, success)
	if a.statementTries[expr] || typeCarriesReferenceOrigin(success) || !mayHoldBorrow(success) {
		return
	}
	delete(a.expressionReferenceOrigins, expr)
	var origins []localReferenceOrigin
	path := ".Ok"
	switch protected := a.expressionTypes[expr.Expression]; {
	case protected.Kind == UnionType && protected.Name == "Option":
		path = ".Some"
	case protected.Kind != ResultType:
		path = ""
	}
	if origin, known := a.payloadOrigin(expr.Expression, path); known {
		origins = append(origins, origin)
	}
	for _, handler := range a.resolvedTryPlans[expr].Handlers {
		if handler.Flow != TryHandlerProducesValue {
			continue
		}
		source := expr.Handlers[handler.SourceIndex]
		value := source.Body
		if source.BlockBody != nil {
			value, _ = tryHandlerBlockValue(source.BlockBody)
		}
		if origin, known := a.payloadOrigin(value, ""); known {
			origins = append(origins, origin)
		}
	}
	if len(origins) == 0 {
		return
	}
	a.expressionReferenceOrigins[expr] = mergeLocalReferenceOrigins(origins, false)
}

// recordArmValueOrigin keeps what the value an arm yields refers to while
// the bindings of the arm are in scope.
// Rules: rules/memory/lifetime_analysis.md — § 11; rules/control-flow/flowcontrol_match.md — § 21.
func (a *Analyzer) recordArmValueOrigin(arm *ast.MatchArm, value ast.Expression, typ Type) {
	a.recordArmCallables(arm, value, typ)
	delete(a.matchArmOrigins, arm)
	if !mayHoldBorrow(typ) {
		return
	}
	origin, known := a.payloadOrigin(value, "")
	if typeCarriesReferenceOrigin(typ) {
		origin, known = a.directReferenceOrigin(value)
	}
	if known {
		if a.matchArmOrigins == nil {
			a.matchArmOrigins = map[*ast.MatchArm]localReferenceOrigin{}
		}
		a.matchArmOrigins[arm] = origin
	}
}

// recordMatchValueOrigin joins what the values of the arms refer to.
// Rules: rules/memory/lifetime_analysis.md — § 11; rules/control-flow/flowcontrol_match.md — § 21.
func (a *Analyzer) recordMatchValueOrigin(expr *ast.MatchExpression, result Type) {
	a.recordMatchCallables(expr, result)
	delete(a.expressionReferenceOrigins, expr)
	if !mayHoldBorrow(result) {
		return
	}
	var origins []localReferenceOrigin
	for _, arm := range expr.Arms {
		if origin, known := a.matchArmOrigins[arm]; known {
			origins = append(origins, origin)
		}
	}
	if len(origins) != 0 {
		a.expressionReferenceOrigins[expr] = mergeLocalReferenceOrigins(origins, false)
	}
}

// bindElementReferences makes the by-value bindings of a for loop holders of
// the references their elements carry.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), 12-14;
// rules/control-flow/flowcontrol_for.md — § 5.
func (a *Analyzer) bindElementReferences(stmt *ast.ForStatement) {
	for _, binding := range stmt.Bindings {
		symbol, known := a.symbols.lookup(binding.Name)
		if binding.Discard || binding.Mode != ast.ForBindingValue || !known || !mayHoldBorrow(symbol.Type) {
			continue
		}
		if typ := a.expressionTypes[stmt.Iterable]; typ.Kind == ArrayType && arrayShapeOf(typ) == ArrayShapeFixed {
			a.bindPayloadCallables(binding.Name, stmt.Iterable, "[*]")
		}
		if origin, held := a.payloadOrigin(stmt.Iterable, "[*]"); held {
			a.bindArenaEpochs(binding.Name, origin)
			a.localRefContainers[binding.Name] = origin
			a.registerBorrowFromReturnedOrigin(binding.Name, origin, binding.Token)
		}
	}
}
