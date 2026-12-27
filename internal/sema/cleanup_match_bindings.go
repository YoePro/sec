package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// ownedCleanupMatchBinding is the registration of a by-value payload binding
// that needs destruction. It lives in a scope of its own around the arm, so
// locals of the arm body are destroyed first and the binding ends with the arm.
// Rules: rules/control-flow/flowcontrol_match.md — §§ 12–13, 18;
// rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 63, 111.
func (a *Analyzer) enterOwnedMatchBinding(arm *ast.MatchArm, info matchPatternInfo) func() {
	if place, ok := a.rootPlace(info.BindingName); ok && arm.Guard != nil && info.BindingName != "" {
		if a.matchGuardPlaces == nil {
			a.matchGuardPlaces = map[*ast.MatchArm]Place{}
		}
		a.matchGuardPlaces[arm] = cloneSlicePlanPlace(place)
	}
	if info.BindingName == "" || !mayRequireDestruction(info.BindingType) || !movesMatchBinding(resolvedMatchBindingAction(info)) {
		return func() {}
	}
	if a.matchArmScopes == nil {
		a.matchArmScopes = map[*ast.MatchArm]*ast.BlockStatement{}
	}
	block := a.matchArmScopes[arm]
	if block == nil {
		block = &ast.BlockStatement{Token: arm.Token}
		a.matchArmScopes[arm] = block
	}
	registration, leave, ok := a.enterOwnedBindingScope(block, info.PayloadToken, info.BindingName, info.BindingType, func() bool { return a.matchArmContinues(arm) })
	if !ok {
		return func() {}
	}
	if a.ownedCleanupMatchBindings == nil {
		a.ownedCleanupMatchBindings = map[*ast.MatchArm]ResolvedOwnedCleanupRegistration{}
	}
	a.ownedCleanupMatchBindings[arm] = registration
	return leave
}

// enterOwnedBindingScope opens the cleanup scope of a pattern binding that owns
// a value needing destruction and registers the binding in it. The returned
// function records the scope's fallthrough exit when the body continues and
// closes the scope.
func (a *Analyzer) enterOwnedBindingScope(block *ast.BlockStatement, bindingToken lexer.Token, name string, typ Type, continues func() bool) (ResolvedOwnedCleanupRegistration, func(), bool) {
	binding := a.bindingIDs[sourceTokenLocation(bindingToken)]
	place, ok := a.rootPlace(name)
	if binding == 0 || !ok {
		return ResolvedOwnedCleanupRegistration{}, nil, false
	}
	previous := a.currentCleanupScope
	id := a.cleanupIdentities.scope(previous, block.Token)
	if a.cleanupScopes == nil {
		a.cleanupScopes = map[*ast.BlockStatement]CleanupScopeID{}
	}
	a.cleanupScopes[block] = id
	a.currentCleanupScope = id
	a.recordCleanupScope(id, previous, block)
	registration := ResolvedOwnedCleanupRegistration{
		Action: a.cleanupIdentities.owned(binding, bindingToken),
		Scope:  id, Invocation: a.currentCallable,
		Binding: binding, Place: cloneSlicePlanPlace(place),
		Activation:  CleanupAfterInitialization,
		Destruction: ResolveDestructionPlans(typ),
	}
	a.noteCleanupOwner(registration)
	return registration, func() {
		if continues() {
			a.recordCleanupExit(CleanupExitFallthrough, block.Token, id, []CleanupScopeID{id}, false, nil, "")
		}
		a.currentCleanupScope = previous
	}, true
}

// enterOwnedHandlerBinding registers a try handler's binding of the whole error
// or of an error variant's payload when it owns a value needing destruction,
// like a match payload binding (errorhandling.md § 20).
func (a *Analyzer) enterOwnedHandlerBinding(handler *ast.TryHandler, name string, typ Type, bindingToken lexer.Token) func() {
	// A guard sees the binding before the handler takes it; the binding's
	// Place is the identity of that candidate view (errorhandling.md § 19).
	if place, ok := a.rootPlace(name); ok && handler.Guard != nil && name != "" && name != "_" {
		if a.tryGuardPlaces == nil {
			a.tryGuardPlaces = map[*ast.TryHandler]Place{}
		}
		a.tryGuardPlaces[handler] = cloneSlicePlanPlace(place)
	}
	if name == "" || name == "_" || !mayRequireDestruction(typ) || CopyClassificationOf(typ) == CopyTrivial {
		return func() {}
	}
	if a.handlerScopes == nil {
		a.handlerScopes = map[*ast.TryHandler]*ast.BlockStatement{}
	}
	block := a.handlerScopes[handler]
	if block == nil {
		block = &ast.BlockStatement{Token: handler.Token}
		a.handlerScopes[handler] = block
	}
	registration, leave, ok := a.enterOwnedBindingScope(block, bindingToken, name, typ, func() bool { return a.tryHandlerContinues(handler) })
	if !ok {
		return func() {}
	}
	if a.ownedCleanupHandlerBindings == nil {
		a.ownedCleanupHandlerBindings = map[*ast.TryHandler]ResolvedOwnedCleanupRegistration{}
	}
	a.ownedCleanupHandlerBindings[handler] = registration
	return leave
}

// tryHandlerContinues reports a handler body control can fall out of.
func (a *Analyzer) tryHandlerContinues(handler *ast.TryHandler) bool {
	switch {
	case handler.ReturnBody != nil:
		return false
	case handler.BlockBody != nil:
		return a.blockCanFallThrough(handler.BlockBody)
	case handler.Body != nil:
		typ, ok := a.ResolvedTypeOf(handler.Body)
		return !ok || typ.Kind != NeverType
	}
	return true
}

// ResolvedOwnedCleanupHandlerBindingOf reads the obligation a try handler's
// owned binding establishes, detached from analysis state.
func (a *Analyzer) ResolvedOwnedCleanupHandlerBindingOf(handler *ast.TryHandler) (ResolvedOwnedCleanupRegistration, bool) {
	if a == nil {
		return ResolvedOwnedCleanupRegistration{}, false
	}
	registration, ok := a.ownedCleanupHandlerBindings[handler]
	if !ok {
		return ResolvedOwnedCleanupRegistration{}, false
	}
	return cloneOwnedCleanupRegistration(registration), true
}

// matchArmContinues consumes the completed arm-flow fact before owned binding
// cleanup leaves the arm. Missing flow remains conservative during recovery.
// Rules: rules/control-flow/flowcontrol_match.md — §§18,23;
// rules/memory/destruction.md — §6.1.
func (a *Analyzer) matchArmContinues(arm *ast.MatchArm) bool {
	return a.matchArmFlows[arm].CanContinue()
}

// ResolvedMatchGuardPlaceOf reads the Place of the binding a guarded arm's guard
// names, whose identity the guard's view of the payload carries.
func (a *Analyzer) ResolvedMatchGuardPlaceOf(arm *ast.MatchArm) (Place, bool) {
	if a == nil {
		return Place{}, false
	}
	place, ok := a.matchGuardPlaces[arm]
	if !ok {
		return Place{}, false
	}
	return cloneSlicePlanPlace(place), true
}

// ResolvedOwnedCleanupOptionBindingOf reads the obligation an `if x is Some(y)`
// binding establishes; the consequence is analyzed as a match arm.
func (a *Analyzer) ResolvedOwnedCleanupOptionBindingOf(stmt *ast.IfStatement) (ResolvedOwnedCleanupRegistration, bool) {
	if a == nil || a.optionBindingArms[stmt] == nil {
		return ResolvedOwnedCleanupRegistration{}, false
	}
	return a.ResolvedOwnedCleanupMatchBindingOf(a.optionBindingArms[stmt])
}

// ResolvedOwnedCleanupMatchBindingOf reads the obligation an arm's moved payload
// binding establishes, detached from analysis state.
func (a *Analyzer) ResolvedOwnedCleanupMatchBindingOf(arm *ast.MatchArm) (ResolvedOwnedCleanupRegistration, bool) {
	if a == nil {
		return ResolvedOwnedCleanupRegistration{}, false
	}
	registration, ok := a.ownedCleanupMatchBindings[arm]
	if !ok {
		return ResolvedOwnedCleanupRegistration{}, false
	}
	return cloneOwnedCleanupRegistration(registration), true
}

// recordMatchSubjectPlace gives a fresh owned match subject the identity of a
// compiler-materialized temporary Place, which lowering may hold it in while
// its arms test and take its payload through Places (destruction.md § 8(8)).
//
// A subject an arm borrows a payload from needs that Place even when it is
// trivially destructible (owner decision 2026-11-07).
func (a *Analyzer) recordMatchSubjectPlace(expr *ast.MatchExpression, plan ResolvedMatchPlan) {
	if !constructedMatchSubject(expr.Subject) || TriviallyDestructible(plan.SubjectType) && !matchPlanBorrowsPayload(plan) {
		return
	}
	if a.matchSubjectPlaces == nil {
		a.matchSubjectPlaces = map[*ast.MatchExpression]Place{}
	}
	if _, recorded := a.matchSubjectPlaces[expr]; !recorded {
		a.matchSubjectPlaces[expr] = a.temporaryPlace(expr.Subject, plan.SubjectType, true)
	}
}

// ResolvedMatchSubjectPlaceOf reads the temporary Place of a fresh owned match
// subject without allocating anything.
func (a *Analyzer) ResolvedMatchSubjectPlaceOf(expr *ast.MatchExpression) (Place, bool) {
	if a == nil {
		return Place{}, false
	}
	place, ok := a.matchSubjectPlaces[expr]
	if !ok {
		return Place{}, false
	}
	return cloneSlicePlanPlace(place), true
}

// matchPlanBorrowsPayload reports an arm that binds its payload, or one of its
// payload fields, with `ref` or `ref mut`.
func matchPlanBorrowsPayload(plan ResolvedMatchPlan) bool {
	for _, arm := range plan.Arms {
		if arm.BindingAction == MatchBindingBorrowShared || arm.BindingAction == MatchBindingBorrowMutable {
			return true
		}
		for _, field := range arm.FieldBindings {
			if field.Action == MatchBindingBorrowShared || field.Action == MatchBindingBorrowMutable {
				return true
			}
		}
	}
	return false
}

// ResolvedTryGuardPlaceOf reads the Place of the binding a guarded try
// handler's guard names, like ResolvedMatchGuardPlaceOf for a match arm.
func (a *Analyzer) ResolvedTryGuardPlaceOf(handler *ast.TryHandler) (Place, bool) {
	if a == nil {
		return Place{}, false
	}
	place, ok := a.tryGuardPlaces[handler]
	if !ok {
		return Place{}, false
	}
	return cloneSlicePlanPlace(place), true
}

// enterOwnedLoopBinding registers the value an Iterator[T] loop yields when it
// owns something needing destruction. Its scope lies around the body, so every
// iteration destroys the body's locals first and then the yielded value, on
// fallthrough, continue, break and return alike.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 11, 37;
// rules/memory/destruction.md — §§ 6-8.
func (a *Analyzer) enterOwnedLoopBinding(stmt *ast.ForStatement) func() {
	plan, ok := a.resolvedForIterations[stmt]
	if !ok || plan.Binding != ForIteratorOwnedValueBinding || len(stmt.Bindings) != 1 || !mayRequireDestruction(plan.ElementType) {
		return func() {}
	}
	if a.loopBindingScopes == nil {
		a.loopBindingScopes = map[*ast.ForStatement]*ast.BlockStatement{}
		a.ownedCleanupLoopBindings = map[*ast.ForStatement]ResolvedOwnedCleanupRegistration{}
	}
	binding := stmt.Bindings[0]
	block := a.loopBindingScopes[stmt]
	if block == nil {
		block = &ast.BlockStatement{Token: binding.Token}
		a.loopBindingScopes[stmt] = block
	}
	registration, leave, ok := a.enterOwnedBindingScope(block, binding.Token, binding.Name, plan.ElementType, func() bool { return a.blockCanFallThrough(stmt.Body) })
	if !ok {
		return func() {}
	}
	a.ownedCleanupLoopBindings[stmt] = registration
	return leave
}

// ResolvedOwnedCleanupLoopBindingOf reads the obligation an Iterator[T] loop's
// yielded value establishes in each iteration, detached from analysis state.
// Rules: rules/control-flow/flowcontrol_for.md — § 37.
func (a *Analyzer) ResolvedOwnedCleanupLoopBindingOf(stmt *ast.ForStatement) (ResolvedOwnedCleanupRegistration, bool) {
	if a == nil {
		return ResolvedOwnedCleanupRegistration{}, false
	}
	registration, ok := a.ownedCleanupLoopBindings[stmt]
	if !ok {
		return ResolvedOwnedCleanupRegistration{}, false
	}
	return cloneOwnedCleanupRegistration(registration), true
}
