package sema

import (
	"slices"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// RuntimeOwnershipOperation names an operation whose outcome depends on
// whether a Place still holds its value.
type RuntimeOwnershipOperation string

const (
	RuntimeOwnershipTest        RuntimeOwnershipOperation = "availability-test"
	RuntimeOwnershipDiscard     RuntimeOwnershipOperation = "discard"
	RuntimeOwnershipReplacement RuntimeOwnershipOperation = "replacement"
	RuntimeOwnershipScopeExit   RuntimeOwnershipOperation = "scope-exit"
)

// RuntimeOwnershipRequirement is one operation that control flow alone does not
// decide: the paths that reach it disagree on whether Place holds a value.
type RuntimeOwnershipRequirement struct {
	Operation RuntimeOwnershipOperation
	Source    lexer.Token
	Place     Place
	// Exit is the kind of a scope-exit requirement and empty otherwise.
	Exit CleanupExitKind
}

// exitOwnerKey identifies one owner or stored field at one exit.
type exitOwnerKey struct {
	exit    cleanupExitKey
	binding BindingID
	place   string
}

// exitOwner is one requirement of an exit. A try exists as an exit only if its
// resolved kind propagates, which the whole analysis decides.
type exitOwner struct {
	requirement RuntimeOwnershipRequirement
	try         *ast.TryExpression
	settled     bool // see unavailablePlaceState.Settled
}

// recordExitOwners retains the owners of the exited scopes that only some of
// the paths reaching the exit still hold. A loop visits an exit more than once,
// so the visits accumulate.
// Rules: rules/memory/ownership.md — § 21.3; rules/memory/destruction.md — §§ 6.2, 13.3.
func (a *Analyzer) recordExitOwners(key cleanupExitKey, token lexer.Token, exited []CleanupScopeID, try *ast.TryExpression) {
	record := func(place Place, settled bool) {
		if a.runtimeOwnershipExits == nil {
			a.runtimeOwnershipExits = map[exitOwnerKey]exitOwner{}
		}
		binding := a.bindingIDs[sourceTokenLocation(place.RootToken)]
		a.runtimeOwnershipExits[exitOwnerKey{exit: key, binding: binding, place: place.String()}] = exitOwner{try: try, settled: settled,
			requirement: RuntimeOwnershipRequirement{Operation: RuntimeOwnershipScopeExit, Source: token, Place: cloneSlicePlanPlace(place), Exit: key.Kind}}
	}
	for moved := range a.availabilityStates {
		if !isConditionallyUnavailable(a.availabilityStates[moved]) || a.containerEnded(moved) {
			continue
		}
		place, owned := a.exitingOwner(placeKeyRoot(moved), exited)
		if !owned {
			continue
		}
		for _, end := range a.availabilityEnds[a.bindingIDs[sourceTokenLocation(place.RootToken)]] {
			if end.Place.String() == moved {
				place = end.Place
			}
		}
		if mayRequireDestruction(dereferenceType(place.Type)) {
			record(place, a.availabilityStates[moved].Settled)
		}
	}
	// A union declared empty owns a value only where one was assigned.
	for binding, declared := range a.ownedCleanupEmptyDeclarations {
		place, owned := a.exitingOwner(declared.Place.Root, exited)
		if !owned || a.assigned[declared.Place.Root] || a.bindingIDs[sourceTokenLocation(place.RootToken)] != binding {
			continue
		}
		for _, assignment := range a.ownedCleanupAssignments {
			if assignment.Registration.Binding == binding {
				record(place, false)
				break
			}
		}
	}
}

// exitingOwner resolves a visible binding whose cleanup one of the scopes runs.
// Rules: rules/memory/destruction.md — § 6.
func (a *Analyzer) exitingOwner(name string, exited []CleanupScopeID) (Place, bool) {
	place, ok := a.rootPlace(name)
	if !ok {
		return Place{}, false
	}
	binding := a.bindingIDs[sourceTokenLocation(place.RootToken)]
	if scope, pack := a.ownedPackScopes[binding]; pack {
		return place, slices.Contains(exited, scope)
	}
	registration, ok := a.ownedCleanupRegistrationForBinding(binding)
	return place, ok && slices.Contains(exited, registration.Scope)
}

// containerEnded reports a Place whose container holds nothing on any path, as
// after a discard of what a partial move left.
// Rules: rules/memory/ownership.md — § 5; rules/control-flow/discard.md — § 26(4).
func (a *Analyzer) containerEnded(key string) bool {
	for moved := range a.availabilityStates {
		if strings.HasPrefix(key, moved+".") && !isConditionallyUnavailable(a.availabilityStates[moved]) {
			return true
		}
	}
	return false
}

// placeKeyRoot is the binding name a Place key starts with.
// Rules: rules/memory/ownership.md — § 4.
func placeKeyRoot(key string) string {
	if end := strings.IndexAny(key, ".["); end >= 0 {
		return key[:end]
	}
	return key
}

// RuntimeOwnershipRequirements lists, in source order, every operation that
// needs ownership state at run time: an undecided availability test, and a
// discard, replacement or scope exit that must end a value only where one is
// still held. An operation control flow decides, or one on a value whose end
// runs no code, needs none. The program need not contain `is available`.
// Rules: rules/memory/ownership.md — §§ 21.3, 22, 35(67)–(70).
func (a *Analyzer) RuntimeOwnershipRequirements() []RuntimeOwnershipRequirement {
	if a == nil {
		return nil
	}
	var out []RuntimeOwnershipRequirement
	add := func(operation RuntimeOwnershipOperation, source lexer.Token, place Place) {
		out = append(out, RuntimeOwnershipRequirement{Operation: operation, Source: source, Place: cloneSlicePlanPlace(place)})
	}
	for test, fact := range a.resolvedAvailabilityTests {
		if !fact.StaticallyKnown {
			add(RuntimeOwnershipTest, test.Token, fact.Place)
		}
	}
	for _, plan := range a.discardConvergence {
		conditional := plan.Consumption == DiscardConsumeIfAvailable || plan.MovedConditional
		if conditional && !a.settledByVariant(plan.Place, plan.Settled) && mayRequireDestruction(dereferenceType(plan.Place.Type)) {
			add(RuntimeOwnershipDiscard, plan.Source, plan.Place)
		}
	}
	for stmt, plan := range a.ownedCleanupAssignments {
		if plan.Previous == CleanupPreviousConditional || plan.MovedConditional {
			add(RuntimeOwnershipReplacement, stmt.Token, plan.Registration.Place)
		}
	}
	for stmt, place := range a.runtimeFieldReplacements {
		if mayRequireDestruction(dereferenceType(place.Type)) {
			add(RuntimeOwnershipReplacement, stmt.Token, place)
		}
	}
	for _, exit := range a.runtimeOwnershipExits {
		if a.settledByVariant(exit.requirement.Place, exit.settled) {
			continue
		}
		if exit.try == nil || a.tryLeavesScopes(exit.try, a.cleanupFlow.trySites[exit.try]) {
			add(RuntimeOwnershipScopeExit, exit.requirement.Source, exit.requirement.Place)
			out[len(out)-1].Exit = exit.requirement.Exit
		}
	}
	sort.Slice(out, func(i, j int) bool {
		left, right := out[i], out[j]
		if left.Source != right.Source {
			return tokenBefore(left.Source, right.Source)
		}
		if left.Operation != right.Operation {
			return left.Operation < right.Operation
		}
		if left.Exit != right.Exit {
			return left.Exit < right.Exit
		}
		return left.Place.String() < right.Place.String()
	})
	return out
}

// AvailabilityEndsAffecting lists, in source order, the moves, discards and
// releases that may take the value out of Place, a part of it or what holds it.
// Rules: rules/memory/ownership.md — §§ 5, 21.3, 34.
func (a *Analyzer) AvailabilityEndsAffecting(place Place) []AvailabilityEnd {
	if a == nil {
		return nil
	}
	var out []AvailabilityEnd
	key := place.String()
	for _, end := range a.availabilityEnds[a.bindingIDs[sourceTokenLocation(place.RootToken)]] {
		ended := end.Place.String()
		if ended == key || strings.HasPrefix(key, ended+".") || strings.HasPrefix(ended, key+".") {
			out = append(out, end)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return tokenBefore(out[i].Token, out[j].Token) })
	return out
}

// assignmentsOfOwner lists, in source order, the assignments that give an owner
// declared empty its value.
// Rules: rules/memory/ownership.md — §§ 6, 34.
func (a *Analyzer) assignmentsOfOwner(binding BindingID) []lexer.Token {
	var out []lexer.Token
	for stmt, plan := range a.ownedCleanupAssignments {
		if plan.Registration.Binding == binding {
			out = append(out, stmt.Token)
		}
	}
	sort.Slice(out, func(i, j int) bool { return tokenBefore(out[i], out[j]) })
	return out
}
