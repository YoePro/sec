// Source-local Reset/Release diagnostics for represented validity-preserving
// dependencies. This owner does not expand dependency discovery or NLL.
// Rules: rules/memory/arena.md — §§36(1–4), 44(1–2), 119–120;
// rules/corrections/applied/correction28-20260823.md — "Bug 1" and "Bug 2".
package sema

import (
	"fmt"
	"sort"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// checkArenaInvalidationDependencies rejects an explicitly selected Reset or
// Release when a represented child Arena, current-epoch reference/slice has a
// dependent holder or deferred use. Stable declaration ordering picks one witness per
// operation rather than emitting duplicates for all aliases. Immediate locals
// still use the separate stale-use check; this is not a complete NLL proof.
// Rules: rules/memory/arena.md — §§36(1–4), 44(1–2), 119(1–3), 120(1);
// rules/memory/arena.md — §51(3–7) nested Arena backing dependencies;
// rules/tooling/diagnostics.md — §§9, 28;
// rules/corrections/applied/correction28-20260823.md — "Bug 1" and "Bug 2".
func (a *Analyzer) checkArenaInvalidationDependencies(operation, domain, owner string, token lexer.Token) bool {
	for _, joined := range a.joinedArenaDomains(domain) {
		if a.checkArenaDomainDependencies(operation, joined, owner, token) {
			return true
		}
	}
	return false
}

// checkArenaDomainDependencies is checkArenaInvalidationDependencies for one
// domain the owner may hold.
// Rules: rules/memory/arena.md — §§36(1–4), 44(1–2), 119(1–3), 120(1).
func (a *Analyzer) checkArenaDomainDependencies(operation, domain, owner string, token lexer.Token) bool {
	if dependency, ok := a.nestedArenaDependency(domain); ok {
		declaration := dependency.Token
		name := "temporary child Arena"
		if symbol, bound := a.symbols.lookup(dependency.Holder); bound {
			declaration = symbol.Token
			name = dependency.Holder
		}
		err := arenaInvalidationDependencyDiagnostic(operation, owner, name, token, declaration)
		err.Help += " Release the child Arena or end its owning scope first. Resetting the child does not end its backing dependency."
		err.Related = []RelatedLocation{arenaRetentionLocation(dependency.Token, "child Arena retains parent backing here")}
		a.appendError(err)
		return true
	}
	if retention, dependency, found := a.spawnArenaRetentionFor(domain); found {
		name := retention.Holder
		if name == "" {
			name = "spawned execution"
		}
		err := arenaInvalidationDependencyDiagnostic(operation, owner, name, token, retention.Spawn)
		err.Help += " A spawned task or thread may use " + dependency.Name + " until it completes; await or join its handle before the operation (a handle moved elsewhere or never bound keeps the dependency)."
		err.Related = []RelatedLocation{arenaRetentionLocation(dependency.Token, "spawned execution retains "+dependency.Name+" here")}
		a.appendError(err)
		return true
	}
	names := make([]string, 0, a.symbols.len())
	for name := range a.symbols.all() {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		left, right := a.symbols.get(names[i]).Token, a.symbols.get(names[j]).Token
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		if left.Column != right.Column {
			return left.Column < right.Column
		}
		return names[i] < names[j]
	})
	if name, declaration, proven, found := a.ownerCarrierDependency(domain, owner, names); found {
		err := arenaInvalidationDependencyDiagnostic(operation, owner, name, token, declaration)
		if proven {
			err.Help += " An Owner or PreparedOwner keeps its Arena storage valid until it is taken, committed, abandoned or destroyed; end it before the operation."
		} else {
			err.Help += " The compiler cannot prove that this Owner or PreparedOwner does not use storage of " + owner + "; end it before the operation or keep it from a separately proven Arena."
			err.ProofState = diagnostics.ProofUnproven
		}
		a.appendError(err)
		return true
	}
	for _, name := range names {
		symbol := a.symbols.get(name)
		if name == owner {
			continue
		}
		if _, unavailable := a.availabilityStates[name]; unavailable {
			continue
		}
		if retainers := a.arenaUsedAfterwards(symbol, domain); len(retainers) != 0 {
			err := arenaInvalidationDependencyDiagnostic(operation, owner, name, token, symbol.Token)
			err.Related = retainers
			a.appendError(err)
			return true
		}
		depends := false
		for _, origin := range referenceOriginAlternatives(symbol.Type) {
			if origin.Storage == StorageOriginArena && origin.Name == domain && a.arenaGenerationCurrent(domain, origin.Generation) {
				depends = true
				break
			}
		}
		if !typeCarriesReferenceOrigin(symbol.Type) || !depends {
			continue
		}
		retainers := a.arenaDependencyRetentionWitnesses(name, owner)
		if len(retainers) == 0 {
			continue
		}
		err := arenaInvalidationDependencyDiagnostic(operation, owner, name, token, symbol.Token)
		err.Related = retainers
		a.appendError(err)
		return true
	}
	return false
}

// arenaInvalidationDependencyDiagnostic distinguishes Reset's epoch
// invalidation from Release's terminal domain/owner operation. The occurrence
// is a proven represented dependency violation, not a capacity failure or an
// unproven analysis result. Every other operation ends the owner itself.
// Rules: rules/memory/arena.md — §§35–36, 43–44, 119(1–3), 120(1);
// rules/tooling/diagnostics.md — §§4(7), 5, 8–10;
// rules/compiler/compiler_analysis.md — §7(4), §58(3).
func arenaInvalidationDependencyDiagnostic(operation, owner, dependency string, source, declaration lexer.Token) Error {
	id := diagnostics.ArenaResetLiveDependency
	consequence := "Reset invalidates the current allocation epoch."
	if operation == "Release" {
		id = diagnostics.ArenaReleaseLiveDependency
		consequence = "Release ends the Arena domain and consumes its owner."
	}
	message := fmt.Sprintf("cannot call Arena.%s on %s while dependency %s remains live across the operation", operation, owner, dependency)
	switch ArenaEffectKind(operation) {
	case arenaEndDiscard, arenaEndReplace, arenaEndConsume:
		id = diagnostics.ArenaReleaseLiveDependency
		consequence = "It ends the Arena domain and its storage."
		message = fmt.Sprintf("the %s of arena %s ends its storage while dependency %s remains live", operation, owner, dependency)
	}
	endLine, endColumn := source.EndPosition()
	return Error{
		ID: id, Severity: diagnostics.SeverityError, ProofState: diagnostics.ProofInvalid,
		Message: message,
		Help:    consequence + " Complete deferred uses and end dependent borrows before the operation, or keep the Arena live until those uses finish.",
		File:    source.File, Line: source.Line, Column: source.Column, EndLine: endLine, EndColumn: endColumn,
		PreviousFile: declaration.File, PreviousLine: declaration.Line, PreviousColumn: declaration.Column,
		RelatedLabel: "live Arena dependency",
	}
}
