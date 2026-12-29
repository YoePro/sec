package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// recordCallableEnvironmentEscape publishes the allocation of a callable value
// that may carry a capturing environment and escapes the frame holding that
// environment at sink: a return, or a store or collection insertion into a
// place that outlives the frame. The may-allocate effect sits at the escape
// point in the current callable and uses the ambient allocation context. A
// value proven to carry no environment never allocates.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§ 24, 25 (owner decision 2026-12-08)
//   - rules/memory/allocation.md — § 18(2a)
//   - rules/analysis/closure_analysis.md — § 15(5a)
func (a *Analyzer) recordCallableEnvironmentEscape(value ast.Expression, sink lexer.Token) {
	if a == nil || value == nil || a.summaryPass {
		return
	}
	typ, typed := a.expressionTypes[value]
	if !typed || !typeContainsFunction(typ, map[string]bool{}) || !a.mayCarryCallableEnvironment(value) {
		return
	}
	a.recordArenaEffect(ArenaEffectClosureEnvironment, "", "", sink, true)
}

// mayCarryCallableEnvironment reports that value may hold a capturing closure
// environment. A lambda without captures, a named function value and a binding
// whose flow-sensitive callable identity has no environment are proven free;
// a literal or Ok/Some/Err wrapper is checked element by element; any other
// value of a type containing a function type may carry one.
// Rules: rules/analysis/closure_analysis.md — "Callable target sets", "Soundness of target sets".
func (a *Analyzer) mayCarryCallableEnvironment(value ast.Expression) bool {
	switch value := value.(type) {
	case *ast.LambdaExpression:
		return len(value.Captures) > 0
	case *ast.Identifier:
		if identity, known := a.resolvedCallableIdentities[value]; known {
			return identity.HasEnvironment
		}
		if symbol, ok := a.symbols.lookup(value.Value); ok {
			if identity, known := a.effectiveCallableIdentity(value.Value, symbol); known {
				return identity.HasEnvironment
			}
		} else if value.Value == "None" {
			return false // the empty Option holds no value
		}
	case *ast.StructLiteral:
		for _, field := range value.Fields {
			if a.mayCarryValue(field.Value) {
				return true
			}
		}
		return false
	case *ast.ArrayLiteral:
		for _, element := range value.Elements {
			if a.mayCarryValue(element) {
				return true
			}
		}
		return false
	case *ast.CallExpression:
		if name, ok := value.Callee.(*ast.Identifier); ok && (name.Value == "Ok" || name.Value == "Some" || name.Value == "Err") && len(value.Arguments) == 1 {
			return a.mayCarryValue(value.Arguments[0])
		}
		if _, named := a.ResolvedNamedConversionOf(value); named {
			return a.mayCarryValue(value.Arguments[0]) // the same value under another name
		}
	}
	if identity, known := a.resolvedCallableIdentities[value]; known {
		return identity.HasEnvironment
	}
	return true
}

// mayCarryValue is mayCarryCallableEnvironment for a nested element, which
// needs a function type of its own to carry an environment.
// Rules: rules/analysis/closure_analysis.md — "Callable target sets".
func (a *Analyzer) mayCarryValue(value ast.Expression) bool {
	if typ, typed := a.expressionTypes[value]; typed && !typeContainsFunction(typ, map[string]bool{}) {
		return false
	}
	return a.mayCarryCallableEnvironment(value)
}

// placeOutlivesFrame reports that an assignment or insertion target outlives
// the current frame: it is a static or other non-local holder, or it is
// reached through a reference that does not point into local storage. A local
// binding and fields or elements of a local value do not.
// Rules: rules/declarations/lambda-functions.md — § 24; rules/analysis/escape_analysis.md — § 39.
func (a *Analyzer) placeOutlivesFrame(target ast.Expression) bool {
	if dereference, ok := dereferenceExpression(target); ok {
		target = dereference.Right
		root, rooted := borrowRootName(target)
		if !rooted {
			return true
		}
		symbol, ok := a.symbols.lookup(root)
		return !ok || !symbol.Local || !symbol.Type.ReferenceOriginLocal
	}
	root, rooted := borrowRootName(target)
	if !rooted {
		return true
	}
	symbol, ok := a.symbols.lookup(root)
	if !ok || !symbol.Local {
		return true
	}
	if _, identifier := target.(*ast.Identifier); identifier {
		return false
	}
	return symbol.Type.Kind == ReferenceType && !symbol.Type.ReferenceOriginLocal
}

// receiverOutlivesFrame is placeOutlivesFrame for the receiver of a
// collection insertion: the collection is the place, so a receiver binding
// that is itself a reference into non-local storage outlives the frame.
// Rules: rules/declarations/lambda-functions.md — § 25; rules/memory/allocation.md — § 18(2a).
func (a *Analyzer) receiverOutlivesFrame(receiver ast.Expression) bool {
	if name, ok := receiver.(*ast.Identifier); ok {
		if symbol, found := a.symbols.lookup(name.Value); found && symbol.Local && symbol.Type.Kind == ReferenceType {
			return !symbol.Type.ReferenceOriginLocal
		}
	}
	return a.placeOutlivesFrame(receiver)
}

// typeContainsFunction reports a function type anywhere in typ: directly, or
// in an element, field, type argument or union payload.
// Rules: rules/declarations/lambda-functions.md — § 25.
func typeContainsFunction(typ Type, visiting map[string]bool) bool {
	if typ.Kind == FunctionType {
		return true
	}
	identity := typeDeclarationIdentity(typ)
	if identity != "" && visiting[identity] {
		return false
	}
	if identity != "" {
		visiting[identity] = true
		defer delete(visiting, identity)
	}
	if typ.Element != nil && typeContainsFunction(*typ.Element, visiting) {
		return true
	}
	for _, field := range typ.Fields {
		if typeContainsFunction(field.Type, visiting) {
			return true
		}
	}
	for _, arg := range typ.TypeArgs {
		if typeContainsFunction(arg, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && typeContainsFunction(*variant.Payload, visiting) {
			return true
		}
	}
	return false
}

// returnsCapturedReference accepts a lambda returning a reference, or a value
// holding references, that it captured by value and that refers only to storage
// outside the lambda. The closure itself holds those borrows, so every caller
// is checked against them; storage of the environment or of the call is not
// accepted here.
// Rules: rules/declarations/lambda-functions.md — §§ 23-24, 26; rules/memory/lifetime_analysis.md — §§ 14.7, 28.
func (a *Analyzer) returnsCapturedReference(expr ast.Expression) bool {
	identifier, named := expr.(*ast.Identifier)
	lambda := a.currentLambdaNode
	if !named || lambda == nil {
		return false
	}
	captured := false
	for _, capture := range lambda.Captures {
		captured = captured || capture.Name != nil && capture.Name.Value == identifier.Value && !capture.IsBorrow()
	}
	if !captured {
		return false
	}
	origins := heldOrigins(a.containedReferenceOrigins(identifier))
	if origin, direct := a.directReferenceOrigin(identifier); direct {
		origins = append(origins, origin)
	}
	for _, origin := range origins {
		places := localOriginPlaces(origin)
		if origin.Unknown || origin.MatchScoped || len(places) == 0 {
			return false
		}
		for _, place := range places {
			if place.RootToken.File != lambda.Token.File || !tokenBefore(place.RootToken, lambda.Token) {
				return false
			}
		}
	}
	return len(origins) != 0
}
