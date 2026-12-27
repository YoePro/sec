package sema

import (
	"fmt"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// creationOwnerType follows nested Result success payloads to their lifecycle
// owner. The child result T remains opaque; creation wrappers never flatten T.
// Rules: rules/concurrency/tasks.md §4; rules/concurrency/threads.md §2;
// rules/control-flow/discard.md §§15–17,24.
func creationOwnerType(typ Type) (Type, bool) {
	for typ.Kind == ResultType && len(typ.TypeArgs) == 2 {
		typ = typ.TypeArgs[0]
		if isTaskType(typ) || isThreadType(typ) {
			return typ, true
		}
	}
	return Type{}, false
}

// creationLifecycleResolved uses canonical variant and Place facts. A conditional
// move is insufficient: another continuing path may still own a successful child.
// Rules: rules/memory/ownership.md §§5–6,20–21;
// rules/concurrency/tasks.md §4(4–6); rules/concurrency/threads.md §§2,34;
// rules/control-flow/discard.md §§16,24.
func (a *Analyzer) creationLifecycleResolved(name string) bool {
	if assigned, tracked := a.assigned[name]; tracked && !assigned {
		return true
	}
	if a.closedResources[name].Current {
		return true
	}
	if failure, known := a.knownVariantTest(name, "Err"); known && failure {
		return true
	}
	if a.provesResultProjectionSafe(&ast.Identifier{Value: name}, "Err") {
		return true
	}
	payload := Place{Root: name, Projections: []PlaceProjection{{Kind: PlaceUnionPayload, Name: "Ok"}}}
	_, key, partial, unavailable := a.unavailablePlace(payload)
	return unavailable && !partial && !isConditionallyUnavailable(a.availabilityStates[key])
}

// recordResolvedCreationLifecycles retains a discharged child obligation before
// path refinements leave scope. Existing lifecycle snapshots intersect these
// facts across continuing paths without marking an Err carrier as moved.
// Reinitialization or new mutable authority invalidates this fact.
// Rules: rules/memory/ownership.md §§20–21; rules/concurrency/tasks.md §§4–5;
// rules/concurrency/threads.md §§2,34.
func (a *Analyzer) recordResolvedCreationLifecycles() {
	for name, symbol := range a.symbols.all() {
		if _, creation := creationOwnerType(symbol.Type); symbol.Local && creation && a.creationLifecycleResolved(name) {
			a.resolveResourceLifecycle(name, symbol.Token)
		}
	}
}

// checkChildLifecyclesAtReturn checks child owners and close-tracked resources
// on invocation exit, after return ownership transfer. Registered cleanup
// discharges only the exit obligation, never current lifecycle state.
// Rules: rules/memory/ownership.md §17; rules/concurrency/tasks.md §30;
// rules/concurrency/threads.md §34; rules/control-flow/defer.md §§5–6,9,24–25.
func (a *Analyzer) checkChildLifecyclesAtReturn() {
	a.reportEmptyReceiverFields(a.emptyReceiverFields())
	names := []string{}
	for name, symbol := range a.symbols.all() {
		if symbol.Local && a.lifecycleOwnerInCurrentInvocation(symbol) && a.childLifecyclePending(symbol) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		a.checkUnresolvedTaskAtScopeExit(name)
	}
	// An early return does not execute registrations appearing later in source.
	// Rules: rules/control-flow/defer.md — §§5–6; destruction.md — §§4–5.
	resources := []string{}
	for name, symbol := range a.symbols.all() {
		if symbol.Local && a.lifecycleOwnerInCurrentInvocation(symbol) && symbol.Type.Kind != ReferenceType && isCloseTrackedResourceType(symbol.Type) {
			resources = append(resources, name)
		}
	}
	sort.Strings(resources)
	for _, name := range resources {
		a.checkUnclosedResourceAtScopeExit(name)
	}
}

// pendingChildLifecycles snapshots outstanding child owners before try handlers
// change success-path state. An unhandled failure exits with these obligations.
// Rules: rules/errors/errorhandling.md §§12.1,16; rules/memory/ownership.md §§17,20–21.
func (a *Analyzer) pendingChildLifecycles() []Symbol {
	var pending []Symbol
	for _, symbol := range a.symbols.all() {
		if symbol.Local && a.lifecycleOwnerInCurrentInvocation(symbol) && a.childLifecyclePending(symbol) {
			pending = append(pending, symbol)
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].Name < pending[j].Name })
	return pending
}

// reportUnresolvedCreation diagnoses a carrier without consuming it or inventing
// a success state; repeated exits share one primary diagnostic at its binding.
// Rules: rules/concurrency/tasks.md §30; rules/concurrency/threads.md §34;
// rules/tooling/diagnostics.md §§8–9,21.
func (a *Analyzer) reportUnresolvedCreation(symbol Symbol) {
	owner, _ := creationOwnerType(symbol.Type)
	kind := "task"
	if isThreadType(owner) {
		kind = "thread"
	}
	message := fmt.Sprintf("creation result %s may contain an owned %s unresolved at scope exit", symbol.Name, kind)
	for _, previous := range a.errors {
		if previous.ID == diagnostics.UnresolvedCreationLifecycle && previous.File == symbol.Token.File && previous.Line == symbol.Token.Line && previous.Column == symbol.Token.Column && previous.Message == message {
			return
		}
	}
	a.addErrorAtTokenWithMetadata(symbol.Token, diagnostics.UnresolvedCreationLifecycle,
		"Handle the Result with try or match, then join, await or legally transfer the successful owner; alternatively return or transfer the complete Result. Creation failure produces no child.", "%s", message)
}

// checkUnresolvedTaskAtScopeExit prevents a child owner or its creation Result
// from disappearing at a scope exit before join, await or legal transfer.
// Rules: rules/concurrency/tasks.md — §§4–5,30;
// rules/concurrency/threads.md — §§2,34; rules/control-flow/discard.md — §9.
func (a *Analyzer) checkUnresolvedTaskAtScopeExit(name string) {
	symbol, ok := a.symbols.lookup(name)
	if !ok || !a.childLifecyclePending(symbol) {
		return
	}
	a.reportUnresolvedChildLifecycle(symbol)
}

// childLifecyclePending uses existing ownership and join facts to recognize a
// live direct Task/Thread owner or an unresolved creation carrier.
// Rules: rules/concurrency/tasks.md §§4,7,17,22; rules/concurrency/threads.md §34.
func (a *Analyzer) childLifecyclePending(symbol Symbol) bool {
	name := symbol.Name
	if a.closedResources[name].AtExit {
		return false
	}
	if _, creation := creationOwnerType(symbol.Type); creation {
		return !a.creationLifecycleResolved(name)
	}
	if !isTaskType(symbol.Type) && !isThreadType(symbol.Type) {
		return false
	}
	if assigned, tracked := a.assigned[name]; tracked && !assigned {
		return false
	}
	if _, moved := a.availabilityStates[name]; moved {
		return false
	}
	return true
}

// reportUnresolvedChildLifecycle reports a retained pending-exit snapshot even
// if a different continuation has since resolved the owner. Repeated exit checks
// share one primary diagnostic per binding.
// Rules: rules/concurrency/tasks.md §§7,30; rules/concurrency/threads.md §34;
// rules/tooling/diagnostics.md §§8–9,21.
func (a *Analyzer) reportUnresolvedChildLifecycle(symbol Symbol) {
	if _, creation := creationOwnerType(symbol.Type); creation {
		a.reportUnresolvedCreation(symbol)
		return
	}
	kind := "task"
	if isThreadType(symbol.Type) {
		kind = "thread"
	}
	message := fmt.Sprintf("owned %s %s is unresolved at scope exit", kind, symbol.Name)
	for _, previous := range a.errors {
		if previous.ID == diagnostics.UnresolvedChildLifecycle && previous.File == symbol.Token.File && previous.Line == symbol.Token.Line && previous.Column == symbol.Token.Column && previous.Message == message {
			return
		}
	}
	a.addErrorAtTokenWithMetadata(symbol.Token, diagnostics.UnresolvedChildLifecycle,
		"Resolve the owning handle on every exit path: join, await, legally detach, or transfer ownership. A join on a different continuation does not resolve this path.", "%s", message)
}

// lifecycleOwnerInCurrentInvocation excludes captured outer owners when checking
// a deferred body's own normal exit. Their obligation belongs to the enclosing
// invocation, whose later registrations and continuation are not analyzed yet.
// Rules: rules/control-flow/defer.md — §§2,9,24–26.
func (a *Analyzer) lifecycleOwnerInCurrentInvocation(symbol Symbol) bool {
	if a.inDeferBlock && a.deferOuterSymbols != nil {
		outer, ok := a.deferOuterSymbols.lookup(symbol.Name)
		if ok && outer.Token == symbol.Token {
			return false
		}
	}
	return true
}
