package semantic

import (
	"strings"
	"testing"
)

// `Capacity` observes the owner, and `Reserve`/`WithCapacity` run the growth
// protocol of Append for a count known only at run time, without appending.
// The verifier rejects a growth step for another count than the one tested.
//
// Rules:
//   - rules/collections/collections.md — §§ 13.4, 13.12, 16
//   - rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 25–31, 58–67
func TestListReservationSemanticIR(t *testing.T) {
	const source = `module main

fn Reserved(n: uint) Result[uint, CollectionError] {
    let mut values: list[int]
    try values.Reserve(n)
    return Ok(values.Capacity)
}

fn Created(n: uint) Result[list[int], CollectionError] {
    return list[int].WithCapacity(n)
}

fn main() int {
    return 0
}
`
	module, err := hostedModule(t, source, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for want, count := range map[string]int{
		"dynamic-array.grow-backing": 4, "dynamic-array.has-capacity": 2, "dynamic-array.capacity ": 1, "append-prepared": 0,
	} {
		if strings.Count(text, want) != count {
			t.Errorf("%q occurs %d times, want %d in:\n%s", want, strings.Count(text, want), count, text)
		}
	}

	// Ask the growth step for something else than what was tested.
	corrupted := false
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for index := range block.Operations {
				op := &block.Operations[index]
				if op.Kind == OpDynamicArrayHasCapacity && !corrupted && len(op.Operands) == 2 {
					op.Operands = op.Operands[:1]
					corrupted = true
				}
			}
		}
	}
	if !corrupted {
		t.Fatal("no run-time capacity test found")
	}
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "count") {
		t.Fatalf("a capacity test without a count was accepted: %v", err)
	}
}
