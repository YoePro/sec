package sema

import (
	"math/big"
	"testing"
)

// TestArenaPayloadAlternativeAlgebra checks abstract branch composition against
// direct execution of every short pair of paths and every choice per iteration.
// Prefix/suffix/peak bounds must never exceed an actual path, including when
// only one alternative resets or successive iterations choose different arms.
// Rules: rules/memory/arena.md — §§40,83–84,114A(3).
func TestArenaPayloadAlternativeAlgebra(t *testing.T) {
	sequences := [][]int64{{}}
	for length := 1; length <= 3; length++ {
		combinations := 1
		for i := 0; i < length; i++ {
			combinations *= 3
		}
		for code := 0; code < combinations; code++ {
			digits := code
			sequence := make([]int64, length)
			for i := range sequence {
				sequence[i] = int64(digits % 3)
				digits /= 3
			}
			sequences = append(sequences, sequence)
		}
	}
	summarize := func(sequence []int64) arenaPayloadWindows {
		result := emptyArenaPayloadWindows()
		for _, value := range sequence {
			item := emptyArenaPayloadWindows()
			if value == 0 {
				item.reset = true
			} else {
				witness := arenaPayloadWitness{bytes: big.NewInt(value)}
				item.first, item.last, item.peak = witness, witness, witness
			}
			result = joinArenaPayloadWindows(result, item)
		}
		return result
	}
	for _, left := range sequences {
		for _, right := range sequences {
			alternative := alternativeArenaPayloadWindows(summarize(left), summarize(right))
			for count := 0; count <= 3; count++ {
				repeated := repeatArenaPayloadWindows(alternative, big.NewInt(int64(count)))
				bound := joinArenaPayloadWindows(joinArenaPayloadWindows(summarize([]int64{5}), repeated), summarize([]int64{7}))
				for choices := 0; choices < (1 << count); choices++ {
					current, first, peak := int64(5), int64(-1), int64(5)
					reset := false
					for iteration := 0; iteration < count; iteration++ {
						arm := left
						if choices&(1<<iteration) != 0 {
							arm = right
						}
						for _, value := range arm {
							if value == 0 {
								if !reset {
									first = current
								}
								reset = true
								current = 0
							} else {
								current += value
								if current > peak {
									peak = current
								}
							}
						}
					}
					current += 7
					if current > peak {
						peak = current
					}
					if !reset {
						first = current
					}
					if bound.first.bytes.Int64() > first || bound.last.bytes.Int64() > current || bound.peak.bytes.Int64() > peak || reset && !bound.reset {
						t.Fatalf("left=%v right=%v count=%d choices=%d: got %s/%s/%s reset=%v, actual %d/%d/%d reset=%v", left, right, count, choices, bound.first.bytes, bound.last.bytes, bound.peak.bytes, bound.reset, first, current, peak, reset)
					}
				}
			}
		}
	}
}
