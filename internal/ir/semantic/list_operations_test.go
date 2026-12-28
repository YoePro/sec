package semantic

import (
	"strings"
	"testing"
)

const listOperationsSource = `module main

fn Put(values: ref mut list[int], index: int, value: int) Result[bool, CollectionError] {
    return values.Insert(index, value)
}

fn Drop(values: ref mut list[int], value: int) bool {
    return values.Remove(value)
}

fn Find(values: ref list[int], value: int) Option[uint] {
    return values.IndexOf(value)
}

fn main() int {
    return 0
}
`

// Insert appends once and then moves the new element to its position; Remove
// searches and extracts one element. The move needs its bounds guard.
//
// Rules:
//   - rules/collections/collections.md — §§ 6.7A(6), 13.7–13.10
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v14.md — § 13F
func TestListOperationsSemanticIR(t *testing.T) {
	module, err := hostedModule(t, listOperationsSource, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for want, count := range map[string]int{"dynamic-array.append-prepared": 1, "dynamic-array.move-last": 1, "dynamic-array.remove-at": 1} {
		if strings.Count(text, want) != count {
			t.Errorf("%q occurs %d times, want %d in:\n%s", want, strings.Count(text, want), count, text)
		}
	}
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for index := range block.Operations {
				if op := &block.Operations[index]; op.Kind == OpDynamicArrayMoveLast {
					op.ArrayGuard = 0
				}
			}
		}
	}
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "move-last requires its runtime index-in-bounds guard") {
		t.Fatalf("an unguarded move was accepted: %v", err)
	}
}
