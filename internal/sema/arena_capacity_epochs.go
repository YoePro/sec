package sema

import (
	"math/big"

	"sec/internal/lexer"
)

// arenaPayloadWitness is a payload lower bound with distinct contributing
// source sites, including alternative contributors at a branch. Repeated
// execution changes bytes, not the number of source sites.
// Rules: rules/memory/arena.md — §§84,114A(3),(8).
type arenaPayloadWitness struct {
	bytes *big.Int
	sites []lexer.Token
}

// arenaPayloadWindows retains the prefix before the first Reset, suffix after
// the last Reset and largest epoch window as conservative lower bounds.
// reset means a path may Reset. Without Reset all three coincide.
// Values are immutable so nested loop composition cannot alias stored evidence.
// Rules: rules/memory/arena.md — §§40,84(1)–(3),114A(3).
type arenaPayloadWindows struct {
	first, last, peak arenaPayloadWitness
	reset             bool
}

// emptyArenaPayloadWindows is the identity for an executed empty sequence.
// Rules: rules/memory/arena.md — §84.
func emptyArenaPayloadWindows() arenaPayloadWindows {
	zero := arenaPayloadWitness{bytes: new(big.Int)}
	return arenaPayloadWindows{first: zero, last: zero, peak: zero}
}

// addArenaPayloadWitnesses adds payload lower bounds and unions source witnesses in
// execution order without expanding them once per loop iteration.
// Rules: rules/memory/arena.md — §§84(1),114A(8).
func addArenaPayloadWitnesses(left, right arenaPayloadWitness) arenaPayloadWitness {
	result := arenaPayloadWitness{bytes: new(big.Int).Add(left.bytes, right.bytes)}
	seen := make(map[lexer.Token]bool, len(left.sites)+len(right.sites))
	for _, sites := range [][]lexer.Token{left.sites, right.sites} {
		for _, site := range sites {
			if !seen[site] {
				result.sites = append(result.sites, site)
				seen[site] = true
			}
		}
	}
	return result
}

// maxArenaPayloadWitness preserves a composed epoch lower bound rather
// than combining mutually separated peaks or choosing a reservation upper bound.
// Rules: rules/memory/arena.md — §§84(3),114A(3).
func maxArenaPayloadWitness(left, right arenaPayloadWitness) arenaPayloadWitness {
	if right.bytes.Cmp(left.bytes) > 0 {
		return right
	}
	return left
}

// joinArenaPayloadWindows composes success sequences. Only the left suffix and
// right prefix can share an epoch across their boundary.
// Rules: rules/memory/arena.md — §§40,84(1)–(3),114A(3).
func joinArenaPayloadWindows(left, right arenaPayloadWindows) arenaPayloadWindows {
	bridge := addArenaPayloadWitnesses(left.last, right.first)
	result := arenaPayloadWindows{first: left.first, last: right.last,
		peak:  maxArenaPayloadWitness(maxArenaPayloadWitness(left.peak, right.peak), bridge),
		reset: left.reset || right.reset}
	if !left.reset {
		result.first = bridge
	}
	if !right.reset {
		result.last = addArenaPayloadWitnesses(left.last, right.last)
	}
	return result
}

// repeatArenaPayloadWindows bounds a fixed-trip loop without iteration
// expansion. Reset-free loops accumulate; with Reset only adjacent iterations'
// suffix/prefix share an epoch. Arbitrary precision avoids target/host overflow.
// Rules: rules/memory/arena.md — §84(1)–(3), §114A(3);
// rules/control-flow/flowcontrol_for.md — ranges.
func repeatArenaPayloadWindows(body arenaPayloadWindows, count *big.Int) arenaPayloadWindows {
	if count.Sign() == 0 {
		return emptyArenaPayloadWindows()
	}
	if !body.reset {
		total := arenaPayloadWitness{bytes: new(big.Int).Mul(body.last.bytes, count), sites: body.last.sites}
		return arenaPayloadWindows{first: total, last: total, peak: total}
	}
	if count.Cmp(big.NewInt(1)) > 0 {
		body.peak = maxArenaPayloadWitness(body.peak, addArenaPayloadWitnesses(body.last, body.first))
	}
	return body
}
