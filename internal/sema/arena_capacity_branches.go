package sema

import (
	"math/big"

	"sec/internal/ast"
)

// payloadBlock composes lower bounds only when every statement's success
// continuation is represented. An absent else is the executed empty sequence.
// Exits, handlers and unknown effects retain the existing unproven boundary.
// Rules: rules/memory/arena.md — §§83–84,89,114A(3),(5).
func (w *arenaPayloadWalker) payloadBlock(block *ast.BlockStatement, domain string, capacity *big.Int) (arenaPayloadWindows, bool) {
	result := emptyArenaPayloadWindows()
	if block == nil {
		return result, true
	}
	for _, statement := range block.Statements {
		next, known := w.boundedArenaPayloadStatement(statement, domain, capacity)
		if !known {
			return arenaPayloadWindows{}, false
		}
		result = joinArenaPayloadWindows(result, next)
	}
	return result, true
}

// alternativeArenaPayloadWindows takes componentwise minima: every successful
// alternative has at least that prefix, suffix and peak payload. A Reset on
// either path prevents assuming uninterrupted accumulation across the join.
// Sites retain all alternative contributors; bytes are never branch maxima or
// a reservation upper bound. These immutable lower bounds compose through the
// existing sequence and fixed-loop algebra without enumerating paths.
// Rules: rules/memory/arena.md — §§40,83–84,114A(2)–(5),(8).
func alternativeArenaPayloadWindows(left, right arenaPayloadWindows) arenaPayloadWindows {
	minimum := func(a, b arenaPayloadWitness) arenaPayloadWitness {
		result := addArenaPayloadWitnesses(a, b)
		result.bytes = new(big.Int).Set(a.bytes)
		if b.bytes.Cmp(a.bytes) < 0 {
			result.bytes.Set(b.bytes)
		}
		return result
	}
	return arenaPayloadWindows{first: minimum(left.first, right.first), last: minimum(left.last, right.last), peak: minimum(left.peak, right.peak), reset: left.reset || right.reset}
}
