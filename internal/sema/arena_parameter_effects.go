package sema

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// isArenaReferenceType reports a ref or ref mut Arena type.
func isArenaReferenceType(typ Type) bool {
	return typ.Kind == ReferenceType && typ.Element != nil && typ.Element.Name == "Arena"
}

func arenaReferenceParameterIndexes(function Function) []int {
	var indexes []int
	for index, parameter := range function.Parameters {
		if isArenaReferenceType(parameter.Type) || (parameter.Ref || parameter.MutableRef) && parameter.Type.Name == "Arena" {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

// mutableArenaParameterIndexes lists the Arena parameters a callee without an
// analyzed body has the access to Reset. Nothing proves that it does not.
// Rules: rules/memory/arena.md — §§ 44(1–2), 132(7); rules/analysis/closure_analysis.md — "Soundness of target sets".
func mutableArenaParameterIndexes(function Function) []int {
	var indexes []int
	for index := range function.Parameters {
		if LendsMutableArena(function, index) {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

// LendsMutableArena reports a parameter that lends the callee an Arena with
// the access to Reset it. ArenaParameterResets lists the ones it may Reset.
// Rules: rules/memory/arena.md — §§ 44(1–2), 68(3)–(4).
func LendsMutableArena(function Function, index int) bool {
	parameter := function.Parameters[index]
	return isArenaReferenceType(parameter.Type) && parameter.Type.ReferenceMutable || parameter.MutableRef && parameter.Type.Name == "Arena"
}

// functionValueArenaResets completes the signature of a call through a
// function value with the Arena parameters its target may Reset: the summary
// of the one named function the value is known to hold, else every mutable one.
// Rules: rules/memory/arena.md — §§ 44(1–2), 132(7); rules/analysis/closure_analysis.md — "Exact target sets".
func (a *Analyzer) functionValueArenaResets(call *ast.CallExpression, function Function) Function {
	function.Name = call.Callee.String()
	function.ArenaParameterResets = mutableArenaParameterIndexes(function)
	if len(function.ArenaParameterResets) == 0 {
		return function
	}
	identity, known := a.callableIdentityForExpression(call.Callee)
	if !known || identity.NamedTarget == "" {
		return function
	}
	for _, overloads := range a.functions {
		for _, candidate := range overloads {
			if callableID(candidate) == identity.NamedTarget {
				function.ArenaParameterResets = candidate.ArenaParameterResets
				return function
			}
		}
	}
	return function
}

func hasArenaReferenceParameter(function Function) bool {
	return len(arenaReferenceParameterIndexes(function)) > 0
}

func sortedArenaParameterResets(resets map[int]bool) []int {
	if len(resets) == 0 {
		return nil
	}
	indexes := make([]int, 0, len(resets))
	for index := range resets {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	return indexes
}

func equalIntSlices(left, right []int) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// recordArenaParameterReset notes that the current function resets the Arena
// behind one of its own Arena reference parameters by domain identity, even
// after the reference holder moves. Names alone cannot prove this relationship.
// A reset through a reference of unknown origin, such as one read back from a
// field, may reach any of them. A lambda resets the parameter it captured.
// Rules: rules/memory/arena.md — §§4.2,44,68(3)-(4); rules/memory/reference_model.md — § 45(6).
func (a *Analyzer) recordArenaParameterReset(name string) {
	if a.currentArenaParameterResets == nil {
		return
	}
	symbol, ok := a.symbols.lookup(name)
	if !ok {
		return
	}
	for index, parameter := range a.currentFunctionMetadata.Parameters {
		if isArenaReferenceType(parameter.Type) && symbol.Type.ArenaDomainID == a.newArenaDomainID(parameter.Token, "parameter") {
			a.currentArenaParameterResets[index] = true
			return
		}
	}
	if !a.inLambda {
		a.recordUnresolvedArenaReset()
	}
}

// recordUnresolvedArenaReset notes a reset through an Arena reference whose
// origin is not known: every mutable Arena parameter may be the one it reaches.
// Rules: rules/memory/arena.md — § 44; rules/compiler/compiler_analysis.md — § 14.
func (a *Analyzer) recordUnresolvedArenaReset() {
	if a.currentArenaParameterResets == nil {
		return
	}
	for _, index := range mutableArenaParameterIndexes(a.currentFunctionMetadata) {
		a.currentArenaParameterResets[index] = true
	}
}

// applyCalleeArenaParameterResets applies a validated call's Arena
// parameter summary to the caller: every argument bound to a parameter the
// callee may Reset passes the same Reset/Release dependency check as an
// explicit Reset and then advances its Arena's epoch, so storage allocated
// from that Arena before the call is stale afterwards. A forwarded caller
// parameter makes the caller reset that parameter too. Arguments whose Arena
// is not a visible binding (for example a field) are not resolved here.
//
// Rules:
//   - rules/memory/arena.md — §§36(1–4), 44(1–2), 68(3)–(4)
//   - rules/compiler/compiler_analysis.md — §14 summaries; rules/memory/lifetime_analysis.md — §28 "Separate compilation and summaries"
//   - rules/memory/reference_model.md — § 45(6)
func (a *Analyzer) applyCalleeArenaParameterResets(callee Function, receiver ast.Expression, args []ast.Expression, preparedSpreadValues []bool) bool {
	if len(callee.ArenaParameterResets) == 0 {
		return true
	}
	for _, index := range callee.ArenaParameterResets {
		if index >= len(args) || index < len(preparedSpreadValues) && preparedSpreadValues[index] {
			continue
		}
		argument := explicitMoveSource(args[index])
		// An explicit `ref mut arena` borrow passes the same Arena as the
		// implicit reference form (arena.md § 68(3)).
		if reference, borrowed := argument.(*ast.RefExpression); borrowed && reference.Mutable {
			argument = reference.Value
		}
		arena, ok := argument.(*ast.Identifier)
		if !ok {
			if typ, known := a.expressionTypes[argument]; !known || isArenaReferenceType(typ) {
				a.recordUnresolvedArenaReset()
			}
			continue
		}
		domain, owner, _ := a.argumentArenaDomain(arena)
		if symbol, bound := a.symbols.lookup(arena.Value); bound && isArenaReferenceType(symbol.Type) && owner == arena.Value {
			a.recordArenaParameterReset(arena.Value)
		}
		if domain == "" {
			continue
		}
		if !a.summaryPass {
			before := len(a.errors)
			if a.checkArenaInvalidationDependencies("Reset", domain, owner, expressionToken(args[index])) {
				if len(a.errors) > before {
					diagnostic := &a.errors[len(a.errors)-1]
					diagnostic.Message = strings.Replace(diagnostic.Message, "cannot call Arena.Reset on "+owner,
						"cannot pass arena "+owner+" to "+callee.Name+", which may Reset it,", 1)
				}
				return false
			}
			if a.rejectArgumentIntoResetArena(callee, receiver, args, index, domain, owner) {
				return false
			}
		}
		a.arenaGenerations[domain]++
	}
	return true
}

// argumentArenaDomain resolves the ArenaDomain a named argument lends or owns,
// with its owner and whether storage allocated from it is local. The domain is
// empty for a name that is no Arena.
// Rules: rules/memory/arena.md — §§4.2(1–5), 68(3)–(4).
func (a *Analyzer) argumentArenaDomain(arena *ast.Identifier) (string, string, bool) {
	symbol, ok := a.symbols.lookup(arena.Value)
	if !ok {
		return "", "", false
	}
	if isArenaReferenceType(symbol.Type) {
		return a.referencedArenaDomain(arena, symbol)
	}
	if symbol.Type.Name != "Arena" {
		return "", "", false
	}
	if symbol.Type.ArenaDomainID == "" {
		symbol.Type.ArenaDomainID = a.newArenaDomainID(symbol.Token, "owner")
		a.symbols.set(arena.Value, symbol)
	}
	return symbol.Type.ArenaDomainID, arena.Value, symbol.Local
}

// rejectArgumentIntoResetArena rejects a call that passes an Arena the callee
// may Reset together with another argument, or a receiver, that refers to
// storage of the same Arena: the reference would be stale inside the callee,
// where no caller check can see it. A callee that only allocates more from the
// Arena is not in ArenaParameterResets and never reaches this check.
//
// Rules:
//   - rules/memory/reference_model.md — § 45(6)
//   - rules/memory/arena.md — §§ 36(1–4), 44(1–2)
func (a *Analyzer) rejectArgumentIntoResetArena(callee Function, receiver ast.Expression, args []ast.Expression, arenaIndex int, domain, owner string) bool {
	candidates := append([]ast.Expression{receiver}, args...)
	for position, candidate := range candidates {
		if candidate == nil || position == arenaIndex+1 {
			continue
		}
		if position > 0 {
			parameter, known := functionParameterForArgument(callee, position-1)
			if known && !parameter.Ref && !parameter.MutableRef && !typeContainsReference(parameter.Type, map[string]bool{}) && !typeCarriesReferenceOrigin(parameter.Type) {
				continue
			}
		}
		candidate = explicitMoveSource(candidate)
		origin, refers := a.currentArenaOrigin(candidate, domain)
		if !refers {
			continue
		}
		err := arenaInvalidationDependencyDiagnostic("Reset", owner, candidate.String(), expressionToken(args[arenaIndex]), expressionToken(candidate))
		err.Message = fmt.Sprintf("cannot pass arena %s to %s, which may Reset it, together with %s, which refers to storage of that arena", owner, callee.Name, candidate.String())
		err.Help = fmt.Sprintf("Reset invalidates the current allocation epoch, so %s could be stale inside %s. Pass a copied value instead of the reference, reset the arena in a separate call after the last use of %s, or let %s only allocate from the arena.", candidate.String(), callee.Name, candidate.String(), callee.Name)
		err.RelatedLabel = "refers to storage of arena " + owner
		if origin.Line != 0 {
			err.Related = []RelatedLocation{arenaRetentionLocation(origin, "allocated from arena "+owner+" here")}
		}
		a.appendError(err)
		return true
	}
	return false
}

// currentArenaOrigin reports whether an expression refers to storage of the
// Arena domain in its current epoch, directly or through a reference held in a
// field or element, and where that reference originates.
// Rules: rules/memory/arena.md — §§ 36, 44; rules/memory/lifetime_analysis.md — Control-flow joins.
func (a *Analyzer) currentArenaOrigin(expr ast.Expression, domain string) (lexer.Token, bool) {
	current := func(origin ReferenceOriginAlternative) bool {
		return origin.Storage == StorageOriginArena && origin.Name == domain && a.arenaGenerationCurrent(domain, origin.Generation)
	}
	if reference, borrowed := expr.(*ast.RefExpression); borrowed {
		expr = reference.Value
	}
	if dereference, prefixed := expr.(*ast.PrefixExpression); prefixed && dereference.Operator == "*" {
		expr = dereference.Right
	}
	held := localReferenceOrigin{Contained: a.containedReferenceOrigins(expr)}
	if root, ok := borrowRootName(expr); ok {
		if symbol, known := a.symbols.lookup(root); known && typeCarriesReferenceOrigin(symbol.Type) {
			for _, origin := range referenceOriginAlternatives(symbol.Type) {
				if current(origin) {
					return origin.Token, true
				}
			}
		}
		if container, known := a.localRefContainers[root]; known {
			held = container
		}
	}
	name, token, _, storage, generation := a.referenceOriginForExpression(expr)
	if current(ReferenceOriginAlternative{Name: name, Storage: storage, Generation: generation}) {
		return token, true
	}
	return a.heldArenaOrigin(held, current)
}

// heldArenaOrigin finds the first reference held below an aggregate root that
// current accepts, in canonical access-path order.
// Rules: rules/memory/reference_model.md — § 45(6); rules/memory/arena.md — § 36.
func (a *Analyzer) heldArenaOrigin(held localReferenceOrigin, current func(ReferenceOriginAlternative) bool) (lexer.Token, bool) {
	for _, dependency := range append(held.Arena, a.returnedReferenceDependencies(held)...) {
		if current(dependency) {
			return dependency.Token, true
		}
	}
	paths := make([]string, 0, len(held.Contained))
	for path := range held.Contained {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if token, found := a.heldArenaOrigin(held.Contained[path], current); found {
			return token, true
		}
	}
	return lexer.Token{}, false
}
