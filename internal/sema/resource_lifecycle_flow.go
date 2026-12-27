package sema

import (
	"sec/internal/diagnostics"
	"strings"

	"sec/internal/lexer"
)

// resourceLifecycleState separates executed lifecycle resolution from a proof
// that the registered invocation cleanup will resolve it at ordinary exit.
// A future guarantee never releases a current borrow or consumes a join now.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29.
type resourceLifecycleState struct {
	Binding   lexer.Token
	Current   bool
	CurrentAt lexer.Token
	AtExit    bool
	ExitAt    lexer.Token
}
type resourceLifecycleStates map[string]resourceLifecycleState

// resolvedResourceLifecycle records an executed Close/join or a carrier proven
// to own no child. Execution discharges both present and exit obligations.
// Rules: rules/control-flow/defer.md — §§9,25; rules/concurrency/tasks.md — §§4,17.
func resolvedResourceLifecycle(token lexer.Token) resourceLifecycleState {
	return resourceLifecycleState{Current: true, CurrentAt: token, AtExit: true, ExitAt: token}
}

// resolveResourceLifecycle associates an executed lifecycle action with the
// exact visible binding, so a body-local shadow cannot discharge an outer owner.
// Rules: rules/control-flow/defer.md — §§9,29; rules/memory/ownership.md — §§20–21.
func (a *Analyzer) resolveResourceLifecycle(name string, token lexer.Token) {
	state := resolvedResourceLifecycle(token)
	if symbol, ok := a.symbols.lookup(name); ok {
		state.Binding = symbol.Token
	}
	a.closedResources[name] = state
}

// copyResourceLifecycleStates detaches both independent flow dimensions.
// Rules: rules/memory/ownership.md — §§20–21.
func copyResourceLifecycleStates(in resourceLifecycleStates) resourceLifecycleStates {
	out := make(resourceLifecycleStates, len(in))
	for name, state := range in {
		out[name] = state
	}
	return out
}

// registerDeferredResourceLifecycles retains only an executed resolution proved
// on every continuing body path for an outer binding. This is future cleanup
// accounting; ordinary execution state and current child retention stay intact.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29.
func (a *Analyzer) registerDeferredResourceLifecycles(before resourceLifecycleStates) {
	for name, state := range a.closedResources {
		outer, ok := a.deferOuterSymbols.lookup(name)
		current, visible := a.symbols.lookup(name)
		if !ok || !visible || current.Token != outer.Token || state.Binding != outer.Token || !state.Current {
			continue
		}
		previous := before[name]
		if previous.AtExit {
			continue
		}
		previous.AtExit, previous.ExitAt, previous.Binding = true, state.CurrentAt, outer.Token
		before[name] = previous
	}
}

// checkUnclosedResourceAtScopeExit reports a still-owned resource lacking an exit-resolution guarantee, once per binding.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func (a *Analyzer) checkUnclosedResourceAtScopeExit(name string) {
	symbol, ok := a.symbols.lookup(name)
	if !ok || !isCloseTrackedResourceType(symbol.Type) {
		return
	}
	if _, moved := a.availabilityStates[name]; moved {
		return
	}
	if a.closedResources[name].AtExit {
		return
	}
	for _, previous := range a.errors {
		if previous.ID == diagnostics.ResourceOpenAtScopeExit && previous.File == symbol.Token.File && previous.Line == symbol.Token.Line && previous.Column == symbol.Token.Column {
			return
		}
	}
	resource := closeTrackedResourceName(symbol.Type)
	a.reportResourceOpenAtScopeExit(symbol.Token, resource, name)
}

// isCloseTrackedResourceType recognizes the existing io File/Directory cleanup obligations.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func isCloseTrackedResourceType(typ Type) bool {
	typ = dereferenceType(typ)
	if typ.Kind != StructType {
		return false
	}
	baseName := visibilityBaseName(typ.Name)
	if baseName != "File" && baseName != "Directory" {
		return false
	}
	return typ.Module == "io" || typ.Name == "io."+baseName
}

// closeTrackedResourceName chooses the resource noun for a lifecycle diagnostic.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func closeTrackedResourceName(typ Type) string {
	if visibilityBaseName(dereferenceType(typ).Name) == "Directory" {
		return "directory"
	}
	return "file"
}

// markClosedResourceCall records a validated immediate Close in the current body state.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func (a *Analyzer) markClosedResourceCall(function Function, receiver methodReceiverInfo, isMethodCall bool, token lexer.Token) {
	if !isMethodCall || !strings.HasSuffix(function.Name, ".Close") {
		return
	}
	if receiver.Symbol == nil || !isCloseTrackedResourceType(receiver.Symbol.Type) {
		return
	}
	if !isCloseTrackedResourceType(receiver.Type) && !isCloseTrackedResourceName(function.ImplTarget) {
		return
	}
	a.recordDeferredResourceSite(receiver.Symbol.Name, "close", closeTrackedResourceName(receiver.Symbol.Type), token)
	a.resolveResourceLifecycle(receiver.Symbol.Name, token)
}

// isCloseTrackedResourceName recognizes the existing nominal io Close implementation targets.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func isCloseTrackedResourceName(name string) bool {
	baseName := visibilityBaseName(name)
	if baseName != "File" && baseName != "Directory" {
		return false
	}
	return name == baseName || name == "io."+baseName
}

// mergeContinuingClosedResources joins lifecycle facts from continuing predecessors only.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func mergeContinuingClosedResources(before resourceLifecycleStates, branches ...branchAnalysis) resourceLifecycleStates {
	states := make([]resourceLifecycleStates, 0, len(branches))
	for _, branch := range branches {
		if branch.continues {
			states = append(states, branch.closedResources)
		}
	}
	if len(states) == 0 {
		return copyResourceLifecycleStates(before)
	}
	return intersectResourceLifecycleStates(states...)
}

// intersectResourceLifecycleStates meets executed resolution and guaranteed exit resolution independently.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func intersectResourceLifecycleStates(states ...resourceLifecycleStates) resourceLifecycleStates {
	if len(states) == 0 {
		return resourceLifecycleStates{}
	}
	intersection := copyResourceLifecycleStates(states[0])
	for name, joined := range intersection {
		for _, state := range states[1:] {
			other := state[name]
			if joined.Binding != other.Binding {
				joined.Current, joined.AtExit = false, false
			}
			joined.Current = joined.Current && other.Current
			joined.AtExit = joined.AtExit && other.AtExit
		}
		if !joined.Current {
			joined.CurrentAt = lexer.Token{}
		}
		if !joined.AtExit {
			joined.ExitAt = lexer.Token{}
		}
		if !joined.Current && !joined.AtExit {
			delete(intersection, name)
		} else {
			intersection[name] = joined
		}
	}
	return intersection
}

// loopBackedgeClosedResourceState includes the zero-iteration entry and every continuing loop edge.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func loopBackedgeClosedResourceState(entry, loop resourceLifecycleStates, frame loopBreakFrame, bodyFallsThrough bool) resourceLifecycleStates {
	states := []resourceLifecycleStates{entry}
	if bodyFallsThrough {
		states = append(states, loop)
	}
	for _, edge := range frame.continues {
		states = append(states, edge.closedResources)
	}
	return intersectResourceLifecycleStates(states...)
}

// mergeLoopClosedResourceState meets exit obligations on the loop's reachable exits.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func mergeLoopClosedResourceState(entry, loop resourceLifecycleStates, frame loopBreakFrame, bodyFallsThrough, conditionAlwaysTrue bool) resourceLifecycleStates {
	breaks := make([]resourceLifecycleStates, 0, len(frame.breaks))
	for _, edge := range frame.breaks {
		breaks = append(breaks, edge.closedResources)
	}
	if conditionAlwaysTrue {
		if len(breaks) == 0 {
			return copyResourceLifecycleStates(entry)
		}
		return intersectResourceLifecycleStates(breaks...)
	}
	states := []resourceLifecycleStates{entry}
	if bodyFallsThrough {
		states = append(states, loop)
	}
	for _, edge := range frame.continues {
		states = append(states, edge.closedResources)
	}
	states = append(states, breaks...)
	return intersectResourceLifecycleStates(states...)
}

// resourceLifecycleStatesEqual compares both lifecycle dimensions and binding identity for loop convergence.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–25,29;
// rules/memory/ownership.md — §§20–21.
func resourceLifecycleStatesEqual(left, right resourceLifecycleStates) bool {
	if len(left) != len(right) {
		return false
	}
	for name, state := range left {
		if other, ok := right[name]; !ok || state.Current != other.Current || state.AtExit != other.AtExit || state.Binding != other.Binding {
			return false
		}
	}
	return true
}
