package semantic

import (
	"fmt"
	"strings"
	"testing"
)

// A failure-set try over a call chain whose intermediate Result receivers
// carry an owned Ok value lowers each receiver as a full-expression
// temporary: every failure edge destroys exactly the temporaries created
// before it, youngest first, the shared propagation target destroys none, and
// the success path ends them with the full expression. A handled chain whose
// receiver temporaries would cross the handler join stays behind the
// existing P17-40 temporary boundary.
//
// Rules:
//   - rules/errors/errorhandling.md — § 11 "Compiler-internal failure sets"
//   - rules/memory/destruction.md — § 8(3), (7)
func TestTryChainOwnedIntermediateReceiver(t *testing.T) {
	prelude := `module main

type Step struct {
    value: int,
}

impl Step {
    free {
    }

    fn Next() Result[Step, IndexError] {
        if self.value > 5 {
            return Err(IndexError.OutOfBounds)
        }
        return Ok(Step { value: self.value + 1 })
    }

    fn Value() Result[int, IndexError] {
        return Ok(self.value)
    }
}

fn Start(value: int) Result[Step, IndexError] {
    if value < 0 {
        return Err(IndexError.OutOfBounds)
    }
    return Ok(Step { value: value })
}

`
	module, err := analyzedModule(t, prelude+`fn Chain(value: int) Result[int, IndexError] {
    let result := try Start(value).Next().Value()
    return Ok(result)
}
`, 17)
	if err != nil {
		t.Fatalf("owned intermediate receivers did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v", err)
	}
	var chain *Function
	for _, fn := range module.Functions {
		if fn.Name == "Chain" {
			chain = fn
		}
	}
	if chain == nil {
		t.Fatal("Chain not lowered")
	}
	// Destructions per block that ends in a branch to the failure target or
	// in the success return.
	destroys := []int{}
	for _, block := range chain.Blocks {
		count := 0
		for _, op := range block.Operations {
			if op.Kind == OpOwnDestroyValue && op.Ownership != nil && op.Ownership.Cause == "temporary-end" {
				count++
			}
		}
		last := block.Operations[len(block.Operations)-1]
		if last.Kind == OpBranch && len(block.Parameters) == 0 || last.Kind == OpReturn && len(block.Parameters) == 0 {
			destroys = append(destroys, count)
		}
	}
	// Start fails (0), Next fails (1), Value fails (2), success (2); the
	// shared target block has a parameter and destroys nothing.
	if got := fmt.Sprint(destroys); got != "[0 1 2 2]" {
		t.Fatalf("temporary destructions per edge = %v, want [0 1 2 2]:\n%s", destroys, Format(module))
	}

	_, err = analyzedModule(t, prelude+`fn Recovered(value: int) int {
    return try Start(value).Next().Value() {
        Err(_) => -1
    }
}
`, 17)
	if err == nil || !strings.Contains(err.Error(), "P17-40") {
		t.Fatalf("handled owned chain = %v, want the P17-40 temporary boundary", err)
	}
}
