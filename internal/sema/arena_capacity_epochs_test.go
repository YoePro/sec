package sema

import (
	"math/big"
	"testing"

	"sec/internal/lexer"
)

// TestArenaPayloadEpochComposition compares symbolic exact-loop composition
// with direct execution of every short allocation/Reset sequence, including
// nested repeats and empty loops. The oracle counts epoch bytes directly.
// Rules: rules/memory/arena.md — §84(1)–(3), §114A(3).
func TestArenaPayloadEpochComposition(t *testing.T) {
	for length := 0; length <= 5; length++ {
		combinations := 1
		for i := 0; i < length; i++ {
			combinations *= 3
		}
		for code := 0; code < combinations; code++ {
			operations := make([]int64, length)
			summary := emptyArenaPayloadWindows()
			digits := code
			for i := range operations {
				operation := int64(digits % 3)
				digits /= 3
				operations[i] = operation
				item := emptyArenaPayloadWindows()
				if operation == 0 {
					item.reset = true
				} else {
					witness := arenaPayloadWitness{bytes: big.NewInt(operation), sites: []lexer.Token{{Line: i + 1}}}
					item.first, item.last, item.peak = witness, witness, witness
				}
				summary = joinArenaPayloadWindows(summary, item)
			}
			for repetitions := int64(0); repetitions <= 4; repetitions++ {
				repeated := repeatArenaPayloadWindows(summary, big.NewInt(repetitions))
				// Prefix/suffix prove composition both before and after the
				// loop. These external allocations must survive empty loops.
				surrounding := emptyArenaPayloadWindows()
				before := arenaPayloadWitness{bytes: big.NewInt(5)}
				surrounding.first, surrounding.last, surrounding.peak = before, before, before
				combined := joinArenaPayloadWindows(surrounding, repeated)
				after := arenaPayloadWitness{bytes: big.NewInt(7)}
				tail := arenaPayloadWindows{first: after, last: after, peak: after}
				combined = joinArenaPayloadWindows(combined, tail)
				var used, peak int64 = 5, 5
				for iteration := int64(0); iteration < repetitions; iteration++ {
					for _, operation := range operations {
						if operation == 0 {
							used = 0
						} else {
							used += operation
							if used > peak {
								peak = used
							}
						}
					}
				}
				used += 7
				if used > peak {
					peak = used
				}
				if combined.peak.bytes.Int64() != peak || combined.last.bytes.Int64() != used {
					t.Fatalf("operations=%v count=%d: peak=%s suffix=%s, want %d/%d", operations, repetitions, combined.peak.bytes, combined.last.bytes, peak, used)
				}
				nested := repeatArenaPayloadWindows(repeated, big.NewInt(3))
				flat := repeatArenaPayloadWindows(summary, big.NewInt(repetitions*3))
				if nested.first.bytes.Cmp(flat.first.bytes) != 0 || nested.last.bytes.Cmp(flat.last.bytes) != 0 || nested.peak.bytes.Cmp(flat.peak.bytes) != 0 || nested.reset != flat.reset {
					t.Fatalf("nested repetition differs for %v count=%d", operations, repetitions)
				}
			}
		}
	}
}
