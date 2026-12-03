package semantic

import (
	"strings"
	"testing"
)

// P18 § 69: growing existing backing relocates it, so a grow-backing with
// advance-epoch or replace-domain is valid only for Movable backing, while
// establishing the first backing moves no element and accepts any class.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 66–70
func TestDynamicArrayGrowthRelocationStability(t *testing.T) {
	source := `module main

fn Fill() Result[uint, CollectionError] {
    let mut values: int[]
    try values.Append(4)
    return Ok(values.Len)
}

fn main() int {
    return 0
}
`
	for _, check := range []struct {
		transition string
		reject     bool
	}{
		{"advance-epoch", true},
		{"replace-domain", true},
		{"establish-domain", false},
	} {
		module, err := hostedModule(t, source, 18)
		if err != nil {
			t.Fatal(err)
		}
		fn := loopFunction(t, module, "Fill")
		for _, block := range fn.Blocks {
			for index := range block.Operations {
				op := &block.Operations[index]
				if op.Kind != OpDynamicArrayGrowBacking {
					continue
				}
				backing := *op.Backing
				backing.Stability = "Stable"
				op.Backing = &backing
				op.Backing.Transition = check.transition
				err := verifyDynamicArrayStorageOperation(module.Types, *op, functionValues(fn))
				rejected := err != nil && strings.Contains(err.Error(), "only Movable backing may be relocated")
				if rejected != check.reject {
					t.Fatalf("%s with Stable backing: err = %v, want rejected=%v", check.transition, err, check.reject)
				}
			}
		}
	}
}

// functionValues maps every block parameter and operation result of fn.
func functionValues(fn *Function) map[ValueID]Value {
	values := map[ValueID]Value{}
	for _, block := range fn.Blocks {
		for _, parameter := range block.Parameters {
			values[parameter.ID] = parameter
		}
		for _, op := range block.Operations {
			for _, result := range op.Results {
				values[result.ID] = result
			}
		}
	}
	return values
}
