package sema

import (
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// destroyedValue is an owned value whose destructor runs where no cleanup
// registration covers it: a temporary, a replaced or removed value, a discard.
type destroyedValue struct {
	source lexer.Token
	typ    Type
}

// cleanupOwner is a registered owner of one cleanup scope.
type cleanupOwner struct {
	binding BindingID
	place   Place
}

// noteDestroyed records that the destructor of a value of type typ may run at
// source in the current callable. What it does counts for the guarantees of
// that callable. A loop visits a site more than once; it is kept once.
// Rules: rules/memory/destruction.md — §§ 7-9; rules/foundations/attributes.md —
// @noAlloc, @noPanic, @noBlock verification.
func (a *Analyzer) noteDestroyed(typ Type, source lexer.Token) {
	if a.summaryPass || !a.callGraphPathReachable || typ.Kind == InvalidType || typ.Kind == ReferenceType || !mayRequireDestruction(typ) {
		return
	}
	flow := &a.cleanupFlow
	if flow.destroyed == nil {
		flow.destroyed = map[CallableID][]destroyedValue{}
	}
	for _, known := range flow.destroyed[a.currentCallable] {
		if known.source == source && sameConcreteType(known.typ, typ) {
			return
		}
	}
	flow.destroyed[a.currentCallable] = append(flow.destroyed[a.currentCallable], destroyedValue{source: source, typ: typ})
}

// noteDestroyedTemporary records the end of a produced value that expr only
// lends, observes or drops. An existing Place keeps its own registration.
// Rules: rules/memory/destruction.md — § 8(7); rules/memory/borrowing.md — § 5.4.
func (a *Analyzer) noteDestroyedTemporary(expr ast.Expression) {
	typ, known := a.expressionTypes[expr]
	if !known || a.summaryPass || !mayRequireDestruction(typ) {
		return
	}
	if _, placed := a.resolvePlace(expr); placed {
		return
	}
	a.noteDestroyed(typ, expressionToken(expr))
}

// noteObservedTemporaries records the produced operands an expression reads
// without taking them: the base of a path and the sides of an operator.
// Rules: rules/memory/destruction.md — § 8(7).
func (a *Analyzer) noteObservedTemporaries(expr ast.Expression) {
	switch expr := expr.(type) {
	case *ast.MemberExpression:
		a.noteDestroyedTemporary(expr.Object)
	case *ast.IndexExpression:
		a.noteDestroyedTemporary(expr.Left)
	case *ast.SliceExpression:
		a.noteDestroyedTemporary(expr.Left)
	case *ast.InfixExpression:
		a.noteDestroyedTemporary(expr.Left)
		a.noteDestroyedTemporary(expr.Right)
	case *ast.StateTestExpression:
		a.noteDestroyedTemporary(expr.Subject)
	case *ast.OptionBindingTestExpression:
		a.noteDestroyedTemporary(expr.Subject)
	}
}

// noteReplacedValue records the value an assignment ends. Nothing ends where
// the target holds nothing on every path, and a setter ends its own values;
// the decimal Scale setter, which the compiler knows, ends none.
// Rules: rules/memory/copy_move.md — § 12; rules/memory/destruction.md — § 13.
func (a *Analyzer) noteReplacedValue(stmt *ast.AssignmentStatement) {
	if stmt.Operator != "=" && stmt.Operator != "<-" {
		return
	}
	if _, property := a.resolvedPropertyAccesses[stmt.Target]; property || a.decimalScaleWrites[stmt] {
		return
	}
	place, placed := a.resolvePlace(stmt.Target)
	if !placed {
		a.noteDestroyed(a.expressionTypes[stmt.Target], stmt.Token)
		return
	}
	if assigned, tracked := a.assigned[place.Root]; tracked && !assigned && len(place.Projections) == 0 {
		if _, empty := a.ownedCleanupEmptyDeclarations[a.bindingIDs[sourceTokenLocation(place.RootToken)]]; !empty {
			return
		}
	}
	for _, key := range []string{place.String(), initializerFieldKey(strings.TrimPrefix(place.String(), "self."))} {
		if state, ended := a.availabilityStates[key]; ended && !isConditionallyUnavailable(state) && !a.unavailableAtLoopEntry[key] {
			return
		}
	}
	a.noteDestroyed(place.Type, stmt.Token)
}

// noteUnboundPayload records what an arm leaves of a produced match subject:
// all of it, unless the arm takes the payload or its variant has none.
// Rules: rules/control-flow/flowcontrol_match.md — §§ 12-13, 18.
func (a *Analyzer) noteUnboundPayload(subject ast.Expression, subjectType Type, info matchPatternInfo, source lexer.Token) {
	if _, placed := a.resolvePlace(subject); placed || movesMatchBinding(resolvedMatchBindingAction(info)) {
		return
	}
	switch state := matchArmTopState(subjectType, info); {
	case state == "None":
		return
	case (state == "Some" || state == "Ok") && len(subjectType.TypeArgs) > 0:
		a.noteDestroyed(subjectType.TypeArgs[0], source)
		return
	case state == "Err" && len(subjectType.TypeArgs) > 1:
		a.noteDestroyed(subjectType.TypeArgs[1], source)
		return
	}
	for _, variant := range subjectType.UnionVariants {
		if info.Variant == variant.Name && variant.Payload == nil && len(variant.PayloadFields) == 0 {
			return
		}
	}
	a.noteDestroyed(subjectType, source)
}

// noteCleanupOwner indexes a registered owner under the scope that ends it.
// Rules: rules/memory/destruction.md — § 6.
func (a *Analyzer) noteCleanupOwner(registration ResolvedOwnedCleanupRegistration) {
	flow := &a.cleanupFlow
	if flow.owners == nil {
		flow.owners = map[CleanupScopeID][]cleanupOwner{}
	}
	for _, owner := range flow.owners[registration.Scope] {
		if owner.binding == registration.Binding {
			return
		}
	}
	flow.owners[registration.Scope] = append(flow.owners[registration.Scope], cleanupOwner{binding: registration.Binding, place: registration.Place})
}

// noteOwnersLeft records the owners of the exited scopes that this exit may
// still end: all but those whose whole value is gone on every path to it.
// Rules: rules/memory/destruction.md — §§ 6.1(3), 6.2; rules/memory/ownership.md — § 20.
func (a *Analyzer) noteOwnersLeft(exited []CleanupScopeID, try *ast.TryExpression) {
	flow := &a.cleanupFlow
	for _, scope := range exited {
		for _, owner := range flow.owners[scope] {
			if a.ownsInitializerField(owner.binding) {
				continue
			}
			if place, visible := a.rootPlace(owner.place.Root); visible && a.bindingIDs[sourceTokenLocation(place.RootToken)] == owner.binding {
				if state, ended := a.availabilityStates[place.String()]; ended && !isConditionallyUnavailable(state) {
					continue
				}
			}
			flow.leave(owner.binding, try)
		}
	}
}

// leave records an exit that may end the owner; a try counts if it propagates.
// Rules: rules/memory/destruction.md — § 6.2.
func (flow *cleanupFlowState) leave(owner BindingID, try *ast.TryExpression) {
	if flow.left == nil {
		flow.left = map[BindingID][]*ast.TryExpression{}
	}
	flow.left[owner] = append(flow.left[owner], try)
}

// ownsInitializerField reports the separate owner of a field an init builds.
// Rules: rules/memory/destruction.md — § 14.3.
func (a *Analyzer) ownsInitializerField(owner BindingID) bool {
	return a.currentInitializer != nil && slices.ContainsFunc(a.currentInitializer.fields, func(field ResolvedInitializerField) bool {
		return field.Owned && field.Binding == owner
	})
}

// noteInitializerFieldsLeft records the fields a failing init ends: those it
// may have set. A successful init gives every field to the instance.
// Rules: rules/declarations/impl.md — § 18; rules/memory/destruction.md — §§ 14.1-14.3.
func (a *Analyzer) noteInitializerFieldsLeft(try *ast.TryExpression) {
	if a.currentInitializer == nil || a.summaryPass || a.inLambda || a.inDeferBlock {
		return
	}
	for _, field := range a.currentInitializer.fields {
		if !field.Owned {
			continue
		}
		if state, unset := a.availabilityStates[initializerFieldKey(field.Name)]; unset && !isConditionallyUnavailable(state) {
			continue
		}
		a.cleanupFlow.leave(field.Binding, try)
	}
}

// noteClosureEnvironment records the values a closure takes over: they end
// with the closure, in the callable that creates it unless it returns the
// closure directly.
// Rules: rules/declarations/lambda-functions.md — §§ 18, 23; rules/memory/destruction.md — § 9.
func (a *Analyzer) noteClosureEnvironment(lambda *ast.LambdaExpression) {
	if a.returnedLambda == lambda {
		return
	}
	for _, capture := range a.resolvedLambdaCaptures[lambda] {
		if capture.Transfer == CaptureTransferMove {
			a.noteDestroyed(capture.CapturedType, capture.Source)
		}
	}
}

// ownerNeverLeft reports a registered owner no exit ends: every path has given
// its value away before it leaves the scope.
// Rules: rules/memory/destruction.md — § 6.1(3).
func (a *Analyzer) ownerNeverLeft(registration ResolvedCleanupRegistrationSite) bool {
	flow := a.cleanupFlow
	indexed := false
	for _, owner := range flow.owners[registration.Scope] {
		indexed = indexed || owner.binding == registration.Binding
	}
	if !indexed {
		return false
	}
	for _, try := range flow.left[registration.Binding] {
		if try == nil || a.tryLeavesScopes(try, flow.trySites[try]) {
			return false
		}
	}
	return true
}

// destroyedValueSites are the destructions of an invocation outside its
// registrations, in the form the effect linking reads.
// Rules: rules/memory/destruction.md — §§ 7-9.
func (a *Analyzer) destroyedValueSites(invocation CallableID) []ResolvedCleanupRegistrationSite {
	var sites []ResolvedCleanupRegistrationSite
	for _, value := range a.cleanupFlow.destroyed[invocation] {
		sites = append(sites, ResolvedCleanupRegistrationSite{Kind: CleanupRegisterOwned, Source: value.source,
			Place: Place{Type: value.typ}, Destruction: ResolveDestructionPlans(value.typ)})
	}
	return sites
}
