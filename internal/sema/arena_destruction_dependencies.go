// Values that still use Arena storage when they are destroyed, or when a
// registered defer runs.
// Rules: rules/memory/arena.md — §§ 36, 44; rules/memory/destruction.md — §§ 6, 15;
// rules/memory/lifetime_analysis.md — §§ 17-18.
package sema

import (
	"maps"
	"slices"
	"strings"

	"sec/internal/diagnostics"
)

// environmentFreed marks what a closure holds through a captured value whose
// destruction runs a custom free.
const environmentFreed = environmentHeld + "$free:"

// markFreedEnvironment marks everything in held.
// Rules: rules/declarations/lambda-functions.md — §§ 23-24; rules/memory/destruction.md — § 15.
func markFreedEnvironment(held map[string]localReferenceOrigin) map[string]localReferenceOrigin {
	marked := make(map[string]localReferenceOrigin, len(held))
	for path, origin := range held {
		if !strings.Contains(path, environmentFreed) {
			path = strings.Replace(path, environmentHeld, environmentFreed, 1)
		}
		marked[path] = origin
	}
	return marked
}

// freesHeldReferences reports whether destroying a value of typ that holds
// contents runs a custom free that may use what it refers to.
// Rules: rules/memory/destruction.md — §§ 6, 15; rules/memory/lifetime_analysis.md — § 18.1.
func freesHeldReferences(typ Type, contents map[string]localReferenceOrigin) bool {
	if len(nearestCustomFreeTypes(typ, map[string]bool{})) != 0 {
		return true
	}
	for path := range contents {
		if strings.Contains(path, environmentFreed) {
			return true
		}
	}
	return false
}

// arenaUsedAfterwards names what keeps current storage of domain in use though
// no later statement names it: a registered defer, or the custom free that
// runs when the binding is destroyed.
// Rules: rules/memory/arena.md — §§ 36(1)-(4), 44(1); rules/control-flow/defer.md — §§ 9-11;
// rules/memory/destruction.md — §§ 6, 15.
func (a *Analyzer) arenaUsedAfterwards(symbol Symbol, domain string) []RelatedLocation {
	if typeCarriesReferenceOrigin(symbol.Type) || !a.assigned[symbol.Name] {
		return nil
	}
	contents := a.localRefContainers[symbol.Name].Contained
	if !a.holdsCurrentArena(contents, domain) {
		return nil
	}
	var witnesses []RelatedLocation
	for _, record := range a.borrows[symbol.Name] {
		if isDeferredUseKind(record.Kind) {
			witnesses = append(witnesses, arenaRetentionLocation(record.Token, "deferred use keeps the Arena dependency live"))
		}
	}
	if freesHeldReferences(symbol.Type, contents) {
		witnesses = append(witnesses, arenaRetentionLocation(symbol.Token, "free of "+symbol.Name+" runs when it is destroyed and may use the Arena storage"))
	}
	return witnesses
}

// holdsCurrentArena reports a stored reference into the current epoch of domain.
// Rules: rules/memory/arena.md — §§ 38, 44(1).
func (a *Analyzer) holdsCurrentArena(contents map[string]localReferenceOrigin, domain string) bool {
	for _, held := range contents {
		if a.holdsCurrentArena(held.Contained, domain) || slices.ContainsFunc(held.Arena, func(origin ReferenceOriginAlternative) bool {
			return origin.Name == domain && a.arenaGenerationCurrent(domain, origin.Generation)
		}) {
			return true
		}
	}
	return false
}

// checkFreeOutlivesArena rejects a binding whose custom free runs after the
// Arena its value refers to has ended: values are destroyed in the reverse
// order of their declarations, so the later declared Arena ends first.
// Rules: rules/memory/destruction.md — §§ 5-6, 15; rules/memory/arena.md — §§ 8, 44(1);
// rules/memory/lifetime_analysis.md — § 18.1.
func (a *Analyzer) checkFreeOutlivesArena() {
	if a.summaryPass || a.inDeferBlock {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(a.localRefContainers)) {
		contents := a.localRefContainers[name].Contained
		if !holdsArena(contents) {
			continue
		}
		holder, known := a.symbols.lookup(name)
		if _, moved := a.availabilityStates[name]; moved || !known || !a.assigned[name] || holder.Type.Kind == ReferenceType || !freesHeldReferences(holder.Type, contents) {
			continue
		}
		for owner, symbol := range a.symbols.all() {
			if owner == name || !symbol.Local || !tokenBefore(holder.Token, symbol.Token) {
				continue
			}
			if _, moved := a.availabilityStates[owner]; moved {
				continue
			}
			for _, domain := range a.ownedArenaDomains(owner) {
				if a.holdsCurrentArena(contents, domain) {
					a.reportFreeOutlivesArena(holder, symbol)
				}
			}
		}
	}
}

// holdsArena reports a stored reference into any Arena.
// Rules: rules/memory/arena.md — § 44(1).
func holdsArena(contents map[string]localReferenceOrigin) bool {
	for _, held := range contents {
		if len(held.Arena) != 0 || holdsArena(held.Contained) {
			return true
		}
	}
	return false
}

// reportFreeOutlivesArena explains the destruction order of holder and owner.
// Rules: rules/tooling/diagnostics.md — §§ 8-9; rules/memory/destruction.md — §§ 5-6.
func (a *Analyzer) reportFreeOutlivesArena(holder, owner Symbol) {
	endLine, endColumn := holder.Token.EndPosition()
	a.appendError(Error{
		ID: diagnostics.ArenaReleaseLiveDependency, Severity: diagnostics.SeverityError, ProofState: diagnostics.ProofInvalid,
		Message: "free of " + holder.Name + " runs after arena " + owner.Name + " has ended, but " + holder.Name + " refers to its storage",
		Help:    "Values are destroyed in the reverse order of their declarations. Declare " + owner.Name + " before " + holder.Name + ", or discard " + holder.Name + " while " + owner.Name + " is alive.",
		File:    holder.Token.File, Line: holder.Token.Line, Column: holder.Token.Column, EndLine: endLine, EndColumn: endColumn,
		PreviousFile: owner.Token.File, PreviousLine: owner.Token.Line, PreviousColumn: owner.Token.Column,
		RelatedLabel: "the Arena is declared here and ends first",
	})
}
