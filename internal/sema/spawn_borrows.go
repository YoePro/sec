// Borrowed inputs of a spawned task or thread (spawn.md §§ 12–13).
// Rules: rules/concurrency/spawn.md — §§ 10(8), 12(1)–(4), 13(1)–(5);
// rules/memory/borrowing.md — §§ 4, 6.
package sema

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// spawnBorrowHolder is the synthetic borrow holder of one spawn expression
// until a handle binding takes its borrows over. It is no source name, so
// reference-holder liveness never ends it.
// Rules: rules/concurrency/spawn.md — §§ 12(2), 13(3).
func spawnBorrowHolder(expr *ast.SpawnExpression) string {
	return fmt.Sprintf("spawn@%d:%d", expr.Token.Line, expr.Token.Column)
}

// recordSpawnBorrows registers the borrows a spawned child keeps until it
// completes: `ref`/`ref mut` arguments, existing reference arguments, borrowed
// values inside aggregate arguments, a borrowing method receiver and
// `capture(ref ...)` captures. They are ordinary borrow records, so owner
// writes, moves and conflicting borrows are rejected while they are active.
// Rules: rules/concurrency/spawn.md — §§ 12(1)–(3), 13(1)–(3), 13(5).
func (a *Analyzer) recordSpawnBorrows(expr *ast.SpawnExpression) {
	if expr == nil || expr.Value == nil || a.spawnArena == nil || a.summaryPass {
		return
	}
	holder := spawnBorrowHolder(expr)
	switch child := expr.Value.(type) {
	case *ast.CallExpression:
		if call, ok := a.resolvedCalls[child]; ok && !call.Function.Static {
			if member, isMember := child.Callee.(*ast.MemberExpression); isMember {
				if _, moved := a.receiverMoves[child]; !moved {
					a.registerSpawnInputBorrow(holder, member.Object, call.Function.ReceiverMutable, child.Token)
				}
			}
		}
		for _, argument := range child.Arguments {
			switch argument := argument.(type) {
			case *ast.RefExpression:
				a.registerBorrow(holder, argument)
			case *ast.Identifier:
				a.copySpawnReferenceBorrows(holder, argument)
			default:
				if _, move := explicitMoveArgument(argument); !move {
					a.bindBorrowHoldersFromExpression(argument, holder)
				}
			}
		}
	case *ast.LambdaExpression:
		a.registerLambdaBorrowCaptures(holder, child)
	}
	if !a.holdsBorrows(holder) {
		return
	}
	a.spawnArena.pending = append(a.spawnArena.pending, expr)
}

// registerSpawnInputBorrow borrows a receiver Place for the child, or copies
// the borrows of a reference receiver.
// Rules: rules/concurrency/spawn.md — §§ 12(2), 13(3).
func (a *Analyzer) registerSpawnInputBorrow(holder string, object ast.Expression, mutable bool, token lexer.Token) {
	if identifier, ok := object.(*ast.Identifier); ok {
		if symbol, bound := a.symbols.lookup(identifier.Value); bound && symbol.Type.Kind == ReferenceType {
			a.copySpawnReferenceBorrows(holder, identifier)
			return
		}
	}
	place, ok := a.resolvePlace(object)
	if !ok {
		return
	}
	kind := sharedBorrow
	if mutable {
		kind = mutableBorrow
	}
	for _, alternative := range placeOriginAlternatives(place) {
		a.borrows[alternative.Root] = append(a.borrows[alternative.Root], borrowRecord{Root: alternative.Root, Place: alternative, Holder: holder, Kind: kind, Token: token})
	}
}

// copySpawnReferenceBorrows gives the child its own copy of the borrows a
// reference argument holds: the source reference stays usable, and its own
// liveness no longer bounds the child's use.
// Rules: rules/concurrency/spawn.md — §§ 12(2), 13(3).
func (a *Analyzer) copySpawnReferenceBorrows(holder string, identifier *ast.Identifier) {
	symbol, ok := a.symbols.lookup(identifier.Value)
	if !ok || !typeCarriesReferenceOrigin(symbol.Type) {
		return
	}
	for root, records := range a.borrows {
		for _, record := range records {
			if record.Holder == identifier.Value {
				record.Holder, record.Token = holder, identifier.Token
				a.borrows[root] = append(a.borrows[root], record)
			}
		}
	}
}

// holdsBorrows reports a borrow record granted to holder.
// Rules: rules/memory/borrowing.md — § 6.
func (a *Analyzer) holdsBorrows(holder string) bool {
	for _, records := range a.borrows {
		for _, record := range records {
			if record.Holder == holder {
				return true
			}
		}
	}
	return false
}

// bindSpawnBorrows hands the borrows of `let h := [try] spawn ...` to the
// handle binding, whose definite await or join ends them.
// Rules: rules/concurrency/spawn.md — §§ 12(2), 13(3).
func (a *Analyzer) bindSpawnBorrows(holder string, spawn *ast.SpawnExpression) {
	if a.spawnArena == nil || holder == "" {
		return
	}
	synthetic := spawnBorrowHolder(spawn)
	if !a.holdsBorrows(synthetic) {
		return
	}
	a.transferBorrowHolder(synthetic, holder)
	a.spawnArena.handles[holder] = true
	a.spawnArena.bound[spawn] = true
}

// endSpawnHandleBorrows ends a handle's borrows at await or join: completion
// is established, so the child no longer uses them (§ 12(2)).
// Rules: rules/concurrency/spawn.md — §§ 12(2), 13(3); rules/concurrency/await.md — § 2.
func (a *Analyzer) endSpawnHandleBorrows(value ast.Expression) {
	identifier, ok := value.(*ast.Identifier)
	if !ok || a.spawnArena == nil || !a.spawnArena.handles[identifier.Value] {
		return
	}
	a.endBorrowsHeldBy(identifier.Value)
}

// rejectSpawnHandleEscape rejects moving or returning a handle whose child
// still borrows caller storage: the child could outlive the borrowed owner,
// and only an await or join in this function proves completion (§ 12(1)).
// Rules: rules/concurrency/spawn.md — §§ 12(1), 13(3).
func (a *Analyzer) rejectSpawnHandleEscape(name string, token lexer.Token) {
	if a.spawnArena == nil || !a.spawnArena.handles[name] || a.spawnArena.completions[token] {
		return
	}
	for _, records := range a.borrows {
		for _, record := range records {
			if record.Holder != name {
				continue
			}
			a.addErrorAtTokenWithMetadataAndPrevious(token, record.Token, diagnostics.BorrowEscape,
				"The spawned execution may use "+record.Place.String()+" until it completes. Await or join "+name+" in this function before it leaves the binding.",
				"cannot move %s while its spawned execution borrows %s", name, record.Place.String())
			return
		}
	}
}

// checkUnboundSpawnBorrows rejects a borrowing spawn whose handle is neither
// bound by `let` nor matched in place when its statement ends: a returned or
// passed handle could let the child outlive the borrowed storage. A matched
// spawn keeps its borrows for the rest of the function (conservative).
// Rules: rules/concurrency/spawn.md — §§ 12(1), 13(3).
func (a *Analyzer) checkUnboundSpawnBorrows(stmt ast.Statement, first int) {
	if a.spawnArena == nil || len(a.spawnArena.pending) <= first {
		return
	}
	pending := a.spawnArena.pending[first:]
	a.spawnArena.pending = a.spawnArena.pending[:first]
	matched := map[*ast.SpawnExpression]bool{}
	_ = walk.Inspect(stmt, func(node any) error {
		if match, ok := node.(*ast.MatchExpression); ok {
			if spawn := unwrapSpawn(match.Subject); spawn != nil {
				matched[spawn] = true
			}
		}
		return nil
	})
	for _, spawn := range pending {
		if a.spawnArena.bound[spawn] || matched[spawn] {
			continue
		}
		a.addErrorAtTokenWithMetadata(spawn.Token, diagnostics.BorrowEscape,
			"Bind the handle with `let` and await or join it in this function, so the borrowed storage outlives the child.",
			"spawned execution borrows caller storage but its handle leaves this function unawaited")
	}
}

// unwrapSpawn returns the spawn of `spawn ...` or `try spawn ...`.
// Rules: rules/concurrency/spawn.md — §§ 12(2), 13(3).
func unwrapSpawn(value ast.Expression) *ast.SpawnExpression {
	if try, ok := value.(*ast.TryExpression); ok {
		value = try.Expression
	}
	spawn, _ := value.(*ast.SpawnExpression)
	return spawn
}

// spawnHandleHolder reports a borrow holder that is a spawned execution.
// Rules: rules/concurrency/spawn.md — §§ 12(2), 13(3).
func (a *Analyzer) spawnHandleHolder(holder string) bool {
	if a.spawnArena == nil {
		return false
	}
	if a.spawnArena.handles[holder] {
		return true
	}
	return len(holder) > 6 && holder[:6] == "spawn@"
}
