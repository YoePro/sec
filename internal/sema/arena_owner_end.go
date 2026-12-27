package sema

import (
	"cmp"
	"slices"
	"strconv"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// The ways an Arena owner ends other than by Release. They are the reasons of
// an ArenaInvalidation, never Arena operations of their own.
const (
	arenaEndDiscard ArenaEffectKind = "discard"
	arenaEndReplace ArenaEffectKind = "replacement"
	arenaEndConsume ArenaEffectKind = "consuming call"
	arenaEndScope   ArenaEffectKind = "scope end"
)

// endArenaOwner ends the domain of the Arena that name owns: discarding it,
// replacing it or handing it to a call destroys its storage as Release does,
// so nothing may still refer to that storage. It reports a live dependency.
// A callee may keep the Arena; no summary proves it, so the domain ends here.
// Rules: rules/memory/arena.md — §§ 4.2(5), 8, 36(1)-(2), 38, 44;
// rules/memory/lifetime_analysis.md — §§ 8.1(2), 9.3(1), 18.1(1).
func (a *Analyzer) endArenaOwner(name string, kind ArenaEffectKind, token lexer.Token) bool {
	if _, unavailable := a.availabilityStates[name]; unavailable || !a.assigned[name] {
		return false
	}
	domains := a.ownedArenaDomains(name)
	for _, domain := range domains {
		if !a.summaryPass && a.checkArenaInvalidationDependencies(string(kind), domain, name, token) {
			return true
		}
	}
	for _, domain := range domains {
		a.advanceArenaEpoch(domain)
		a.noteArenaInvalidation(kind, domain, token)
	}
	return false
}

// advanceArenaEpoch ends the current epoch of domain and of every domain a
// binding of it may own instead after a conditional replacement.
// Rules: rules/memory/arena.md — §§ 4.2(3), 4.5, 38(1)-(3).
func (a *Analyzer) advanceArenaEpoch(domain string) {
	a.noteCallableArenaReset()
	a.endArenaEpoch(domain)
}

// endArenaEpoch is advanceArenaEpoch for an Arena that ends with its scope.
// Rules: rules/memory/arena.md — §§ 4.2(3), 4.5, 38(1)-(3).
func (a *Analyzer) endArenaEpoch(domain string) {
	for _, joined := range a.joinedArenaDomains(domain) {
		a.arenaGenerations[joined]++
	}
}

// joinedArenaDomains lists domain first, then the domains joined to it.
// Rules: rules/memory/arena.md — § 4.2(1)-(3).
func (a *Analyzer) joinedArenaDomains(domain string) []string {
	domains := []string{domain}
	for index := 0; index < len(domains); index++ {
		for _, joined := range a.arenaDomainJoins[domains[index]] {
			if !slices.Contains(domains, joined) {
				domains = append(domains, joined)
			}
		}
	}
	return domains
}

// replaceArenaOwner binds a replaced Arena binding to the domain of its new
// value. In a nested block the binding owns either domain afterwards, so both
// stay joined.
// Rules: rules/memory/arena.md — §§ 4.2(3), 38; rules/memory/lifetime_analysis.md — § 11.3.
func (a *Analyzer) replaceArenaOwner(target *ast.Identifier, value ast.Expression) {
	before, known := a.symbols.lookup(target.Value)
	if !known {
		return
	}
	a.endArenaOwner(target.Value, arenaEndReplace, target.Token)
	if before.Type.Name != "Arena" {
		a.holdMovedArenas(target.Value, value, before.ScopeDepth >= a.scopeDepth)
		return
	}
	a.bindArenaDomainFromExpression(target.Value, value)
	after, _ := a.symbols.lookup(target.Value)
	previous, next := before.Type.ArenaDomainID, after.Type.ArenaDomainID
	if previous == "" || next == "" || previous == next || before.ScopeDepth >= a.scopeDepth || slices.Contains(a.arenaDomainJoins[previous], next) {
		return
	}
	if a.arenaDomainJoins == nil {
		a.arenaDomainJoins = map[string][]string{}
	}
	a.arenaDomainJoins[previous] = append(a.arenaDomainJoins[previous], next)
}

// endScopedArenas ends the Arenas whose owner goes out of scope with a nested
// block. A reference that outlives the block is stale from here on.
// Rules: rules/memory/arena.md — §§ 4.2(5), 8, 44; rules/memory/lifetime_analysis.md — §§ 8.1(2), 18.1(1).
func (a *Analyzer) endScopedArenas(declaredBefore map[string]bool) {
	for name, symbol := range a.symbols.all() {
		if declaredBefore[name] {
			continue
		}
		if _, moved := a.availabilityStates[name]; moved {
			continue
		}
		for _, domain := range a.ownedArenaDomains(name) {
			a.endArenaEpoch(domain)
			a.noteArenaInvalidation(arenaEndScope, domain, symbol.Token)
		}
	}
}

// heldArenaOrigins lists the Arena storage the environment of a closure refers
// to. Reading an aggregate may select a part, which has a check of its own.
// Rules: rules/memory/arena.md — §§ 38, 44(1); rules/declarations/lambda-functions.md — §§ 23-24.
func (a *Analyzer) heldArenaOrigins(symbol Symbol) []ReferenceOriginAlternative {
	if symbol.Type.Kind != FunctionType {
		return nil
	}
	var origins []ReferenceOriginAlternative
	for _, origin := range heldOrigins(a.localRefContainers[symbol.Name].Contained) {
		origins = append(origins, origin.Arena...)
	}
	return origins
}

// ownedArenaDomains lists the domains whose storage ends with the value of
// name: its own when it is an Arena, else those of the Arenas inside it.
// Rules: rules/memory/arena.md — §§ 4.2(3), 8(3).
func (a *Analyzer) ownedArenaDomains(name string) []string {
	var domains []string
	for _, owned := range a.ownedArenas(name) {
		domains = append(domains, owned.domain)
	}
	return domains
}

// ownedArenas lists the Arenas a binding owns with their paths below it.
// Rules: rules/memory/arena.md — §§ 4.2(3), 8(3).
func (a *Analyzer) ownedArenas(name string) []heldArena {
	symbol, known := a.symbols.lookup(name)
	if !known || symbol.Type.Kind == ReferenceType {
		return nil
	}
	if symbol.Type.Name != "Arena" {
		return a.heldArenas[name]
	}
	if symbol.Type.ArenaDomainID == "" {
		return nil
	}
	return []heldArena{{domain: symbol.Type.ArenaDomainID}}
}

// movedArenas lists the Arenas that value moves out of named owners, with
// their paths below the value.
// Rules: rules/memory/arena.md — §§ 4.2(3), 8.
func (a *Analyzer) movedArenas(value ast.Expression) []heldArena {
	var arenas []heldArena
	below := func(path string, part ast.Expression) {
		for _, moved := range a.movedArenas(part) {
			arenas = append(arenas, heldArena{path: path + moved.path, domain: moved.domain})
		}
	}
	switch value := value.(type) {
	case *ast.Identifier:
		if _, implicit := a.implicitMemberPlace(value); !implicit {
			return a.ownedArenas(value.Value)
		}
		return a.partArenas(value)
	case *ast.MemberExpression, *ast.IndexExpression:
		return a.partArenas(value)
	case *ast.PrefixExpression:
		if value.Operator == "<-" {
			return a.movedArenas(value.Right)
		}
	case *ast.OkExpression:
		return a.movedArenas(value.Value)
	case *ast.StructLiteral:
		for _, field := range value.Fields {
			if field != nil && field.Name != nil {
				below("."+field.Name.Value, field.Value)
			}
		}
	case *ast.ArrayLiteral:
		for index, element := range value.Elements {
			below("["+strconv.Itoa(index)+"]", element)
		}
	case *ast.CallExpression:
		if a.constructsVariant(value) {
			for _, argument := range value.Arguments {
				below("", argument)
			}
		}
	}
	return arenas
}

// partArenas lists the Arenas of a field or element that a move takes.
// Rules: rules/memory/arena.md — § 4.2(3).
func (a *Analyzer) partArenas(value ast.Expression) []heldArena {
	place, resolved := a.resolvePlace(value)
	if !resolved || place.Type.Kind == ReferenceType {
		return nil
	}
	if place.Type.Name == "Arena" {
		return []heldArena{{domain: a.heldArenaDomain(place)}}
	}
	inside, _ := a.arenasBelow(place.Root, arenaPlacePath(place))
	return inside
}

// constructsVariant reports a call that builds an Option or union value around
// its arguments.
// Rules: rules/types/unions.md — § 5; rules/types/option.md — § 2.
func (a *Analyzer) constructsVariant(call *ast.CallExpression) bool {
	name := ""
	switch callee := call.Callee.(type) {
	case *ast.Identifier:
		name = callee.Value
	case *ast.MemberExpression:
		if callee.Property != nil {
			name = callee.Property.Value
		}
	}
	_, variant := lookupUnionVariant(a.expressionTypes[call], name)
	return variant || name == "Some"
}

// holdMovedArenas makes holder the owner of the Arenas value moves into it.
// Rules: rules/memory/arena.md — §§ 4.2(3), 8.
func (a *Analyzer) holdMovedArenas(holder string, value ast.Expression, replaces bool) {
	symbol, known := a.symbols.lookup(holder)
	if !known || symbol.Type.Name == "Arena" {
		return
	}
	moved := slices.Clone(a.movedArenas(value))
	if replaces {
		delete(a.heldArenas, holder)
	}
	for _, arena := range moved {
		a.holdArena(holder, arena)
	}
}

// checkStaleContents rejects passing a whole value that holds a reference into
// Arena storage whose epoch or domain has ended.
// Rules: rules/memory/arena.md — §§ 38(1)-(4), 44(1); rules/memory/borrowing.md — § 15.4.
func (a *Analyzer) checkStaleContents(value ast.Expression) bool {
	value = explicitMoveSource(value)
	if reference, lends := value.(*ast.RefExpression); lends {
		value = reference.Value
	}
	typ, known := a.expressionTypes[value]
	if !known || typeCarriesReferenceOrigin(typ) || !mayHoldBorrow(typ) {
		return false
	}
	for _, held := range heldOrigins(a.containedReferenceOrigins(value)) {
		for _, origin := range held.Arena {
			if a.arenaGenerationCurrent(origin.Name, origin.Generation) {
				continue
			}
			a.reportArenaUseAfterInvalidation(Symbol{Name: value.String()}, origin.Name, cmp.Or(origin.DisplayName, origin.Name), origin.Token, origin.Generation, expressionToken(value))
			return true
		}
	}
	return false
}
