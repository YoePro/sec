package sema

import (
	"slices"
	"strconv"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// heldArena is one Arena inside an aggregate binding: its access path below
// the binding and the domain it owns.
// Rules: rules/memory/arena.md — §§ 4.2(3), 8.
type heldArena struct{ path, domain string }

// arenaOperand is the Arena an operation or an argument names, resolved to the
// domain it owns or refers to.
// Rules: rules/memory/arena.md — §§ 4.2, 44, 68(3)-(4).
type arenaOperand struct {
	domain, owner string
	// local reports storage that ends with the current function.
	local bool
	// lent reports an Arena another binding owns, so it cannot be released here.
	lent bool
	// root spells the parameter or receiver that holds the Arena, "" when the
	// function itself owns it and "?" when its owner is not known.
	root string
	// place is the Place of an Arena that is a field or element.
	place    Place
	writable bool
}

// unknownArenaRoot is the root of an Arena whose owner is not known.
const unknownArenaRoot = "?"

// isArenaOperation lists the member names an Arena resolves itself, so that no
// other member call resolves its receiver as an Arena Place.
// Rules: rules/memory/arena.md — §§ 5, 35, 43, 133.
func isArenaOperation(name string) bool {
	switch name {
	case "New", "Alloc", "Reset", "Release", "PrepareOwner", "AbandonPrepared", "NewOwner":
		return true
	}
	return false
}

// projectedArena resolves an Arena that is a field, an element or a reference
// stored in one. A plain binding is not projected; its symbol carries the domain.
// Rules: rules/memory/arena.md — §§ 4.2(1)-(5), 8, 44, 68(3)-(4);
// rules/memory/borrowing.md — §§ 14.4-14.5.
func (a *Analyzer) projectedArena(object ast.Expression) (arenaOperand, bool) {
	if name, named := object.(*ast.Identifier); named {
		if _, implicit := a.implicitMemberPlace(name); !implicit {
			return arenaOperand{}, false
		}
	}
	place, resolved := a.resolvePlace(object)
	if !resolved {
		return arenaOperand{}, false
	}
	if isArenaReferenceType(place.Type) {
		return a.storedArenaReference(object, place), true
	}
	if place.Type.Name != "Arena" || place.Type.Kind == ReferenceType {
		return arenaOperand{}, false
	}
	return a.arenaAtPlace(place, object.String()), true
}

// arenaAtPlace resolves the domain of an Arena at a Place below a binding.
// Rules: rules/memory/arena.md — §§ 4.2(1)-(5), 8.
func (a *Analyzer) arenaAtPlace(place Place, display string) arenaOperand {
	symbol, _ := a.symbols.lookup(place.Root)
	operand := arenaOperand{owner: display, place: place, writable: place.Mutable,
		local: symbol.Local && symbol.Type.Kind != ReferenceType && place.Root != "self",
		lent:  symbol.Type.Kind == ReferenceType || place.ReferenceHolder != "" || place.RootKind == PlaceRootDeref}
	if root, formal := a.formalRoot(place.Root); formal && !operand.local || formal && place.Root == "self" {
		operand.root = root + arenaPlacePath(place)
	}
	var domains []string
	for _, origin := range placeOriginAlternatives(place) {
		domains = append(domains, a.heldArenaDomain(origin))
	}
	operand.domain = domains[0]
	for _, other := range domains[1:] {
		a.joinArenaDomains(operand.domain, other)
	}
	return operand
}

// storedArenaReference resolves a reference to an Arena read from a field or
// element: the Arena it was made from when that is known, else a domain of its
// own whose Reset may reach any Arena the caller lends.
// Rules: rules/memory/arena.md — §§ 4.2, 44, 68(3)-(4); rules/memory/borrowing.md — §§ 12-14.
func (a *Analyzer) storedArenaReference(object ast.Expression, holder Place) arenaOperand {
	writable := holder.Type.ReferenceMutable
	if origin, known := a.containedOriginForAccess(object); known && !origin.Unknown && !origin.Ambiguous {
		if places := localOriginPlaces(origin); len(places) == 1 {
			place := places[0]
			if len(place.Projections) == 0 {
				if operand, whole := a.boundArena(&ast.Identifier{Token: place.RootToken, Value: place.Root}); whole {
					operand.writable, operand.lent = writable, true
					return operand
				}
			} else if place.Type.Name == "Arena" {
				operand := a.arenaAtPlace(place, object.String())
				operand.writable, operand.lent, operand.local = writable, true, operand.local && place.RootKind != PlaceRootDeref
				if root, formal := a.formalRoot(place.Root); formal {
					operand.root = root + arenaPlacePath(place)
				}
				return operand
			}
		}
	}
	operand := a.arenaAtPlace(holder, object.String())
	operand.writable, operand.lent, operand.local, operand.root = writable, true, false, unknownArenaRoot
	return operand
}

// boundArena resolves the Arena a binding owns or refers to.
// Rules: rules/memory/arena.md — §§ 4.2(1)-(5), 68(3)-(4).
func (a *Analyzer) boundArena(name *ast.Identifier) (arenaOperand, bool) {
	symbol, bound := a.symbols.lookup(name.Value)
	if !bound {
		return arenaOperand{}, false
	}
	if isArenaReferenceType(symbol.Type) {
		if place, known := a.referencePlaceOrigin(name); known && !place.AmbiguousProvenance && len(place.AlternativeOrigins) == 0 &&
			len(place.Projections) != 0 && place.Type.Name == "Arena" && place.RootKind != PlaceRootDeref {
			operand := a.arenaAtPlace(place, arenaPlaceDisplay(place))
			operand.writable, operand.lent = symbol.Type.ReferenceMutable, true
			return operand, true
		}
		domain, owner, local := a.referencedArenaDomain(name, symbol)
		return arenaOperand{domain: domain, owner: owner, local: local, lent: true, writable: symbol.Type.ReferenceMutable}, true
	}
	if symbol.Type.Name != "Arena" {
		return arenaOperand{}, false
	}
	if symbol.Type.ArenaDomainID == "" {
		symbol.Type.ArenaDomainID = a.newArenaDomainID(symbol.Token, "owner")
		a.symbols.set(name.Value, symbol)
	}
	return arenaOperand{domain: symbol.Type.ArenaDomainID, owner: name.Value, local: symbol.Local, writable: symbol.Mutable}, true
}

// arenaOperandOf resolves the Arena an expression names, lends or moves.
// Rules: rules/memory/arena.md — §§ 4.2(1)-(5), 44, 68(3)-(4).
func (a *Analyzer) arenaOperandOf(expr ast.Expression) (arenaOperand, bool) {
	expr = explicitMoveSource(expr)
	if reference, lends := expr.(*ast.RefExpression); lends {
		expr = reference.Value
	}
	if operand, projected := a.projectedArena(expr); projected {
		return operand, true
	}
	if name, named := expr.(*ast.Identifier); named {
		return a.boundArena(name)
	}
	return arenaOperand{}, false
}

// heldArenaDomain is the domain of the Arena at a Place below a binding. An
// Arena that was not moved in, such as one a parameter or a call result holds,
// receives a domain at its first use. An index that is not constant may select
// any element, so its domain is joined to those of the others.
// Rules: rules/memory/arena.md — §§ 4.2(1)-(5), 8.
func (a *Analyzer) heldArenaDomain(place Place) string {
	path := arenaPlacePath(place)
	var domains []string
	exact := false
	for _, held := range a.heldArenas[place.Root] {
		if held.path == path {
			domains, exact = slices.Insert(domains, 0, held.domain), true
		} else if containedPathMatches(path, held.path) {
			domains = append(domains, held.domain)
		}
	}
	if !exact {
		domains = slices.Insert(domains, 0, a.newArenaDomainIDWith(place.RootToken, "owner", path))
		a.holdArena(place.Root, heldArena{path: path, domain: domains[0]})
	}
	for _, other := range domains[1:] {
		a.joinArenaDomains(domains[0], other)
	}
	return domains[0]
}

// holdArena records an Arena below a binding.
// Rules: rules/memory/arena.md — § 4.2(3).
func (a *Analyzer) holdArena(binding string, held heldArena) {
	if a.heldArenas == nil {
		a.heldArenas = map[string][]heldArena{}
	}
	if !slices.Contains(a.heldArenas[binding], held) {
		a.heldArenas[binding] = append(slices.Clone(a.heldArenas[binding]), held)
	}
}

// keepArenas replaces the Arenas recorded below a binding.
// Rules: rules/memory/arena.md — § 4.2(3).
func (a *Analyzer) keepArenas(binding string, held []heldArena) {
	if len(held) == 0 {
		delete(a.heldArenas, binding)
		return
	}
	a.heldArenas[binding] = held
}

// joinArenaDomains relates two domains one operation may reach, so that ending
// an epoch of either ends it for both.
// Rules: rules/memory/arena.md — §§ 4.2(1)-(3), 38.
func (a *Analyzer) joinArenaDomains(left, right string) {
	if left == right || left == "" || right == "" {
		return
	}
	if a.arenaDomainJoins == nil {
		a.arenaDomainJoins = map[string][]string{}
	}
	for _, pair := range [][2]string{{left, right}, {right, left}} {
		if !slices.Contains(a.arenaDomainJoins[pair[0]], pair[1]) {
			a.arenaDomainJoins[pair[0]] = append(a.arenaDomainJoins[pair[0]], pair[1])
		}
	}
}

// arenaPlacePath spells the fields and elements a Place selects below its
// binding. A dereference and a payload selection add no step: the value below
// them is found under the path of the part that holds it.
// Rules: rules/memory/arena.md — § 4.2(3); rules/mlir/packages/sec-mlir-dialect_package15.md — § 13.
func arenaPlacePath(place Place) string {
	var path strings.Builder
	for _, projection := range place.Projections {
		switch projection.Kind {
		case PlaceField:
			path.WriteString("." + projection.Name)
		case PlaceIndex:
			if projection.DynamicIndex {
				path.WriteString("[*]")
			} else {
				path.WriteString("[" + placeConstantIndexValue(projection.ConstantIndex).String() + "]")
			}
		}
	}
	return path.String()
}

// arenaPlaceDisplay names an Arena at a Place the way source spells it.
// Rules: rules/tooling/diagnostics.md — mentor-quality source names.
func arenaPlaceDisplay(place Place) string {
	return place.Root + arenaPlacePath(place)
}

// endArenaAt ends the Arenas an aggregate part owns, as endArenaOwner does for
// a whole binding. It reports a live dependency.
// Rules: rules/memory/arena.md — §§ 4.2(5), 8, 36(1)-(2), 38, 44.
func (a *Analyzer) endArenaAt(expr ast.Expression, kind ArenaEffectKind, token lexer.Token) bool {
	if name, named := expr.(*ast.Identifier); named {
		if _, implicit := a.implicitMemberPlace(name); !implicit {
			return a.endArenaOwner(name.Value, kind, token)
		}
	}
	place, resolved := a.resolvePlace(expr)
	if !resolved || place.Type.Kind == ReferenceType {
		return false
	}
	if _, _, _, unavailable := a.unavailablePlace(place); unavailable {
		return false
	}
	if place.Type.Name == "Arena" {
		a.heldArenaDomain(place)
	}
	parts, _ := a.arenasBelow(place.Root, arenaPlacePath(place))
	for _, part := range parts {
		if !a.summaryPass && a.checkArenaInvalidationDependencies(string(kind), part.domain, expr.String(), token) {
			return true
		}
	}
	for _, part := range parts {
		a.advanceArenaEpoch(part.domain)
		a.noteArenaInvalidation(kind, part.domain, token)
	}
	return false
}

// arenasBelow splits the Arenas of a binding into those at or below path, with
// the path relative to it, and the others.
// Rules: rules/memory/arena.md — § 4.2(3).
func (a *Analyzer) arenasBelow(binding, path string) (inside, outside []heldArena) {
	for _, held := range a.heldArenas[binding] {
		relative, below := "", path == ""
		if below {
			relative = held.path
		}
		for split := len(held.path); split > 0 && !below; split-- {
			if (split == len(held.path) || held.path[split] == '.' || held.path[split] == '[') && containedPathMatches(path, held.path[:split]) {
				relative, below = held.path[split:], true
			}
		}
		if below {
			inside = append(inside, heldArena{path: relative, domain: held.domain})
		} else {
			outside = append(outside, held)
		}
	}
	return inside, outside
}

// storeArenas makes the binding below target own the Arenas value moves into
// a field or element. At the depth of the binding they replace what the part
// owned; in a nested block it may own either afterwards.
// Rules: rules/memory/arena.md — §§ 4.2(3), 8, 38.
func (a *Analyzer) storeArenas(target, value ast.Expression, token lexer.Token) {
	place, resolved := a.resolvePlace(target)
	if !resolved {
		return
	}
	a.endArenaAt(target, arenaEndReplace, token)
	path := arenaPlacePath(place)
	symbol, _ := a.symbols.lookup(place.Root)
	before, outside := a.arenasBelow(place.Root, path)
	if symbol.ScopeDepth >= a.scopeDepth && !strings.Contains(path, "[*]") {
		a.keepArenas(place.Root, outside)
		before = nil
	}
	for _, moved := range a.movedArenas(value) {
		a.holdArena(place.Root, heldArena{path: path + moved.path, domain: moved.domain})
		for _, earlier := range before {
			if earlier.path == moved.path {
				a.joinArenaDomains(earlier.domain, moved.domain)
			}
		}
	}
}

// leaveMovedArenas forgets the Arenas a move took out of a part of a binding,
// so that ending the rest does not end them. A move in a nested block keeps
// them: the other path still owns them.
// Rules: rules/memory/arena.md — §§ 4.2(3), 8.
func (a *Analyzer) leaveMovedArenas(value ast.Expression) {
	value = explicitMoveSource(value)
	if _, whole := value.(*ast.Identifier); whole {
		return
	}
	place, resolved := a.resolvePlace(value)
	if !resolved || place.Type.Kind == ReferenceType {
		return
	}
	if _, _, _, moved := a.unavailablePlace(place); !moved {
		return
	}
	if symbol, known := a.symbols.lookup(place.Root); known && symbol.ScopeDepth >= a.scopeDepth {
		_, rest := a.arenasBelow(place.Root, arenaPlacePath(place))
		a.keepArenas(place.Root, rest)
	}
}

// noteArenaPlaceReset records that the current function may Reset an Arena
// its caller owns inside an argument or the receiver.
// Rules: rules/memory/arena.md — §§ 44, 68(3)-(4); rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) noteArenaPlaceReset(root string) {
	if a.currentArenaPlaceResets == nil || root == "" {
		return
	}
	if root != unknownArenaRoot {
		a.currentArenaPlaceResets[root] = true
		return
	}
	a.recordUnresolvedArenaReset()
	for _, formal := range a.arenaHolderRoots(a.currentFunctionMetadata) {
		a.currentArenaPlaceResets[formal] = true
	}
}

// arenaHolderRoots lists the parameters, and the receiver, through which a
// function can Reset an Arena that is not itself the argument.
// Rules: rules/memory/arena.md — §§ 44(1)-(2), 132(7).
func (a *Analyzer) arenaHolderRoots(function Function) []string {
	var roots []string
	if function.ImplTarget != "" && !function.Static && function.ReceiverMutable && typeHoldsArena(a.types[function.ImplTarget], true, nil) {
		roots = append(roots, "$receiver")
	}
	for index, parameter := range function.Parameters {
		typ := parameter.Type
		mutable := parameter.MutableRef
		if typ.Kind == ReferenceType && typ.Element != nil {
			mutable, typ = mutable || typ.ReferenceMutable, *typ.Element
		}
		lends := mutable && typ.Name != "Arena" && (typ.Kind == InterfaceType || typeHoldsArena(typ, true, nil))
		if lends || typeHoldsArena(typ, false, nil) {
			roots = append(roots, "$param:"+strconv.Itoa(index))
		}
	}
	return roots
}

// typeHoldsArena reports a type with a mutable Arena reference in a part, or
// also an Arena itself when owned is set. A generic part may be either.
// Rules: rules/memory/arena.md — §§ 8, 44, 68.
func typeHoldsArena(typ Type, owned bool, visiting []string) bool {
	if typ.Kind == GenericType || typ.Kind == InterfaceType {
		return true
	}
	if isArenaReferenceType(typ) {
		return typ.ReferenceMutable && len(visiting) != 0
	}
	if typ.Name == "Arena" {
		return owned
	}
	if slices.Contains(visiting, typ.Name) {
		return false
	}
	visiting = append(slices.Clone(visiting), typ.Name)
	for _, field := range typ.Fields {
		if typeHoldsArena(field.Type, owned, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && typeHoldsArena(*variant.Payload, owned, visiting) {
			return true
		}
		for _, field := range variant.PayloadFields {
			if typeHoldsArena(field.Type, owned, visiting) {
				return true
			}
		}
	}
	for _, argument := range typ.TypeArgs {
		if typeHoldsArena(argument, owned, visiting) {
			return true
		}
	}
	return typ.Element != nil && typeHoldsArena(*typ.Element, owned, visiting)
}

// applyArenaPlaceResets ends, in the caller, the epoch of every Arena inside
// an argument or the receiver that the callee may Reset, after the same
// dependency check as an explicit Reset.
// Rules: rules/memory/arena.md — §§ 36(1)-(4), 44(1)-(2), 68(3)-(4);
// rules/memory/lifetime_analysis.md — § 28.
func (a *Analyzer) applyArenaPlaceResets(callee Function, receiver ast.Expression, args []ast.Expression) bool {
	for _, summary := range callee.ArenaPlaceResets {
		root, path := splitArenaRoot(summary)
		actual := receiver
		if index, isParameter := strings.CutPrefix(root, "$param:"); isParameter {
			actual = nil
			if position, err := strconv.Atoi(index); err == nil && position < len(args) {
				actual = explicitMoveSource(args[position])
			}
		}
		if actual == nil {
			continue
		}
		if !a.resetHeldArenas(callee.Name, actual, path) {
			return false
		}
	}
	return true
}

// splitArenaRoot separates the formal of a summary root from the path below it.
// Rules: rules/memory/lifetime_analysis.md — § 28.
func splitArenaRoot(summary string) (string, string) {
	if end := strings.IndexAny(summary, ".["); end >= 0 {
		return summary[:end], summary[end:]
	}
	return summary, ""
}

// resetHeldArenas applies one summarized Reset below an actual argument.
// Rules: rules/memory/arena.md — §§ 36, 44.
func (a *Analyzer) resetHeldArenas(callee string, actual ast.Expression, path string) bool {
	if reference, lends := actual.(*ast.RefExpression); lends {
		actual = reference.Value
	}
	place, resolved := a.resolvePlace(actual)
	if !resolved {
		return true
	}
	if place.Type.Kind == ReferenceType && place.Type.Element != nil {
		place = a.canonicalDereferencePlace(actual, place, place.Type)
	}
	path = arenaPlacePath(place) + path
	if root, formal := a.formalRoot(place.Root); formal {
		a.noteArenaPlaceReset(root + path)
	}
	inside, _ := a.arenasBelow(place.Root, path)
	for _, held := range inside {
		owner := place.Root + path + held.path
		if !a.summaryPass && a.checkCalleeArenaReset(callee, held.domain, owner, expressionToken(actual)) {
			return false
		}
		a.advanceArenaEpoch(held.domain)
	}
	return a.resetLentArenas(callee, place, path, expressionToken(actual))
}

// resetLentArenas applies a summarized Reset to the Arenas a stored reference
// in an argument lends the callee.
// Rules: rules/memory/arena.md — §§ 36, 44, 68(3)-(4); rules/memory/borrowing.md — §§ 12-14.
func (a *Analyzer) resetLentArenas(callee string, place Place, path string, token lexer.Token) bool {
	contents := a.localRefContainers[place.Root].Contained
	if path != "" {
		part, _ := selectContents(contents, path)
		contents = part.Contained
		if contents == nil {
			contents = map[string]localReferenceOrigin{"": part}
		}
	}
	return a.resetArenasIn(callee, contents, token)
}

// resetArenasIn applies a Reset to every Arena that contents borrow mutably.
// Rules: rules/memory/arena.md — §§ 36, 44, 68(3)-(4); rules/memory/borrowing.md — §§ 12-14.
func (a *Analyzer) resetArenasIn(callee string, contents map[string]localReferenceOrigin, token lexer.Token) bool {
	for _, origin := range contents {
		for _, lent := range localOriginPlaces(origin) {
			if lent.Type.Name != "Arena" || !origin.Mutable {
				continue
			}
			operand, known := arenaOperand{}, false
			if len(lent.Projections) == 0 {
				operand, known = a.boundArena(&ast.Identifier{Token: lent.RootToken, Value: lent.Root})
			} else {
				operand, known = a.arenaAtPlace(lent, arenaPlaceDisplay(lent)), true
			}
			if !known {
				continue
			}
			if !a.summaryPass && a.checkCalleeArenaReset(callee, operand.domain, operand.owner, token) {
				return false
			}
			a.noteArenaPlaceReset(operand.root)
			a.recordArenaParameterReset(lent.Root)
			a.advanceArenaEpoch(operand.domain)
		}
	}
	return true
}

// checkCalleeArenaReset reports a dependency that stays live across a call
// that may Reset its Arena.
// Rules: rules/memory/arena.md — §§ 36(1)-(4), 44(1)-(2), 119-120.
func (a *Analyzer) checkCalleeArenaReset(callee, domain, owner string, token lexer.Token) bool {
	before := len(a.errors)
	if !a.checkArenaInvalidationDependencies("Reset", domain, owner, token) {
		return false
	}
	if len(a.errors) > before {
		diagnostic := &a.errors[len(a.errors)-1]
		diagnostic.Message = strings.Replace(diagnostic.Message, "cannot call Arena.Reset on "+owner,
			"cannot pass arena "+owner+" to "+callee+", which may Reset it,", 1)
	}
	return true
}

// sortedArenaPlaceResets lists the summarized roots in canonical order.
// Rules: rules/compiler/compiler_analysis.md — § 14.
func sortedArenaPlaceResets(resets map[string]bool) []string {
	var roots []string
	for root := range resets {
		roots = append(roots, root)
	}
	slices.Sort(roots)
	return roots
}

// arenaReceiverToken is the source position of an Arena receiver: the name of
// a field, else the start of the expression.
// Rules: rules/tooling/lsp.md — "Hover"; rules/memory/arena.md — § 77.
func arenaReceiverToken(object ast.Expression) lexer.Token {
	if member, ok := object.(*ast.MemberExpression); ok && member.Property != nil {
		return member.Property.Token
	}
	return expressionToken(object)
}

// checkArenaReceiverBorrow rejects an operation that changes an Arena part
// while another reference to that part is live.
// Rules: rules/memory/borrowing.md — §§ 7, 14.4-14.5; rules/memory/arena.md — § 11.
func (a *Analyzer) checkArenaReceiverBorrow(member *ast.MemberExpression, place Place) bool {
	return a.checkBorrowedMutationPlaceForAction(place, member.Property.Token, member.Property.Value)
}

// rejectArenaElementRelease rejects ending one element of an array: the array
// would keep an empty element nothing tracks.
// Rules: rules/memory/copy_move.md — § 13; rules/memory/ownership.md — § 23.
func (a *Analyzer) rejectArenaElementRelease(place Place, receiver *ast.Identifier) bool {
	if len(place.Projections) == 0 || place.Projections[len(place.Projections)-1].Kind == PlaceField {
		return false
	}
	a.addErrorAtTokenWithMetadata(receiver.Token, diagnostics.BorrowOwnershipEndConflict,
		"Reset the element to reuse its storage, or end the whole array with discard.",
		"Arena.Release cannot consume element %s of its container", receiver.Value)
	return true
}
