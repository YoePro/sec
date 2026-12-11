package semantic

import (
	"testing"
)

// A signed untyped literal shaped to a contract-bearing named float is the
// shaped float literal followed by float.neg in the named type, exactly as
// for an unconstrained named float; Sema checked the value against the
// contracts at compile time, so no stale default-decimal operator survives.
// Rules: rules/types/types.md — "Context shaping"; rules/library/core-library.md — § 9.4(1).
func TestConstrainedFloatSignedLiteralKeepsNamedType(t *testing.T) {
	module, err := analyzedModule(t, `module main

type Offset float64 range -100..50

fn Id(value: Offset) Offset {
    return value
}

fn main() int {
    let value: Offset := -80.0
    discard Id(value)
    discard Id(-20.5)
    return 0
}
`, 21)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	negations := 0
	for _, fn := range module.Functions {
		if fn.Name != "main" {
			continue
		}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind == OpConstDecimal {
					t.Fatalf("signed float literal lowered as decimal: %+v", op)
				}
				if op.Kind == OpFloatNeg {
					negations++
				}
			}
		}
	}
	if negations != 2 {
		t.Fatalf("float.neg count = %d, want 2", negations)
	}
}
