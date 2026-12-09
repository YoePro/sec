package semantic

import (
	"strings"
	"testing"
)

// A fixed-array default keeps the compact array.default only when the
// element default follows from its representation; a range-constrained
// named element, an enum (its marked default member) and a struct reaching
// either build the resolved element default once and fill it, so no later
// stage substitutes a zero. The verifier rejects array.default for such an
// element.
//
// Rules:
//   - rules/types/default_values.md — §§ 5, 32
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 25–27
func TestArrayDefaultRepresentation(t *testing.T) {
	module, err := analyzedModule(t, `module main

type Small int range 1..9

enum State {
    Connecting
    Connected
    Disconnected default
}

type Pair struct {
    a: Small,
    b: int,
}

type Plain struct {
    a: int,
    b: bool,
}

fn F() int {
    let mut small: Small[3]
    let mut states: State[2]
    discard states
    let mut pairs: Pair[2]
    let mut ints: int[4]
    let mut plain: Plain[2]
    let mut grid: int[2][2]
    return int(small[0]) + pairs[0].b + ints[0] + plain[0].a + grid[0][0]
}
`, 17)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	fills, defaults := map[string]int{}, map[string]int{}
	var fn *Function
	for _, candidate := range module.Functions {
		if candidate.Name == "F" {
			fn = candidate
		}
	}
	values := functionValues(fn)
	producer := map[ValueID]Operation{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				producer[result.ID] = op
			}
		}
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			typ, _ := module.Types.Lookup(op.ArrayElementType)
			name := typ.Name
			switch op.Kind {
			case OpArrayFill:
				fills[name]++
				if name == "main::Small" || typ.Identity == "main::Small" {
					if element := producer[op.Operands[0]]; element.Kind != OpConstInt || element.Integer.Int64() != 1 {
						t.Fatalf("Small[3] fills %v, want 1", element)
					}
				}
				_ = values
			case OpArrayDefault:
				defaults[name]++
			}
		}
	}
	text := Format(module)
	if len(fills) != 3 || strings.Count(text, "array.default") != 3 {
		t.Fatalf("fills=%v defaults=%v:\n%s", fills, defaults, text)
	}
	// Disconnected is the third declared case (#2) and the marked default.
	if !strings.Contains(text, "enum.constant case=#2") {
		t.Fatalf("enum element default is not its declared default member:\n%s", text)
	}

	// array.default may not stand for an element default its type does not
	// record.
	for _, block := range fn.Blocks {
		for index, op := range block.Operations {
			if op.Kind == OpArrayFill {
				block.Operations[index] = Operation{Kind: OpArrayDefault, Results: op.Results, ArrayElementType: op.ArrayElementType, ArrayLength: op.ArrayLength, Location: op.Location}
				if err := Verify(module); err == nil || !strings.Contains(err.Error(), "not implied by its representation") {
					t.Fatalf("verify = %v, want the representation rejection", err)
				}
				return
			}
		}
	}
}
