package semantic

import (
	"strings"
	"testing"
)

// Block expressions lower to a local result continuation: each completing
// return branches to the block's merge block with one result argument (never
// an OpReturn), nested blocks have their own records, an unsafe block keeps
// its unsafe form, a break leaving the block stays a loop edge, the merge
// parameter is the value used by the continuation, and the module verifies.
//
// Rules:
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
//   - rules/foundations/grammar.md — § 67A(4)–(6)
func TestBlockExpressionLowering(t *testing.T) {
	module, err := analyzedModule(t, `module main

fn Calculate(input: int) int {
    let intermediate := {
        if input == 0 {
            return 1
        }
        return input * 2
    }
    return intermediate + 2
}

fn Nested(input: int) int {
    let outer := {
        let inner := { return input + 1 }
        return inner * 3
    }
    return outer
}

fn Unsafe(input: int) int {
    let value := unsafe {
        return input
    }
    return value
}

fn Search(limit: int) int {
    let mut i := 0
    while true {
        let step := {
            if i >= limit {
                break
            }
            return i + 1
        }
        i = step
    }
    return i
}
`, 17)
	if err != nil {
		t.Fatalf("block expressions did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v", err)
	}
	want := map[string]int{"Calculate": 1, "Nested": 2, "Unsafe": 1, "Search": 1}
	for _, fn := range module.Functions {
		records, expected := len(fn.BlockExpressions), want[fn.Name]
		if records != expected {
			t.Fatalf("%s: %d block expression records, want %d", fn.Name, records, expected)
		}
		resultEdges := 0
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.BlockExpressionID != 0 {
					resultEdges++
					if op.Kind != OpBranch || len(op.Successors) != 1 || len(op.Successors[0].Arguments) != 1 {
						t.Fatalf("%s: result edge %+v is not a one-argument branch", fn.Name, op)
					}
				}
			}
		}
		if expected > 0 && resultEdges < expected {
			t.Fatalf("%s: %d result edges for %d blocks", fn.Name, resultEdges, expected)
		}
		if fn.Name == "Unsafe" && !fn.BlockExpressions[0].Unsafe {
			t.Fatal("unsafe block expression lost its unsafe form")
		}
	}
	printed := Format(module)
	if !strings.Contains(printed, "block_expressions {") || !strings.Contains(printed, "[block-result=@1]") {
		t.Fatalf("printer omits block expression records:\n%s", printed)
	}

	// An owned local of the block is cleaned on the result edge before the
	// branch to the merge block (correction § 8(4)).
	owned, err := analyzedModule(t, `module main

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Owned(input: int) int {
    let value := {
        let token := Token { id: input }
        return token.id + 1
    }
    return value
}
`, 17)
	if err != nil {
		t.Fatalf("block expression with an owned local did not lower: %v", err)
	}
	if err := Verify(owned); err != nil {
		t.Fatalf("verify: %v", err)
	}
	cleanedBeforeEdge := false
	for _, fn := range owned.Functions {
		for _, block := range fn.Blocks {
			for index, op := range block.Operations {
				if op.BlockExpressionID != 0 && index > 0 && block.Operations[index-1].Kind == OpCleanupRunScope {
					cleanedBeforeEdge = true
				}
			}
		}
	}
	if !cleanedBeforeEdge {
		t.Fatalf("result edge does not follow the block's scope cleanup:\n%s", Format(owned))
	}
}

// The verifier rejects a block result lowered as a callable return (B56), a
// continuing edge without a result (B57), a foreign edge into the merge
// block and a record without result edges; try propagation through the
// block result is a named lowering boundary of this slice.
//
// Rules:
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — § 8(4), B56, B57
func TestBlockExpressionVerifier(t *testing.T) {
	source := `module main

fn F(input: int) int {
    let value := {
        if input > 0 {
            return input
        }
        return 0
    }
    return value
}
`
	resultEdge := func(t *testing.T, module *Module) (*Function, *Operation) {
		t.Helper()
		for _, fn := range module.Functions {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					if block.Operations[index].BlockExpressionID != 0 {
						return fn, &block.Operations[index]
					}
				}
			}
		}
		t.Fatal("no result edge")
		return nil, nil
	}
	for name, check := range map[string]struct {
		mutate func(fn *Function, op *Operation)
		want   string
	}{
		"callable return (B56)": {func(fn *Function, op *Operation) {
			op.Kind, op.Operands, op.Successors = OpReturn, op.Successors[0].Arguments, nil
		}, "lowered as return instead of a local branch"},
		"missing result (B57)": {func(fn *Function, op *Operation) {
			op.Successors[0].Arguments = nil
		}, "supplies 0 results, want 1"},
		"result destroyed before edge (B58)": {func(fn *Function, op *Operation) {
			for _, block := range fn.Blocks {
				last := len(block.Operations) - 1
				if last >= 0 && &block.Operations[last] == op {
					destroy := Operation{Kind: OpOwnDestroyValue, Operands: []ValueID{op.Successors[0].Arguments[0]}, Ownership: &OwnershipFacts{Cause: "scope-end"}}
					block.Operations = append(block.Operations[:last], destroy, block.Operations[last])
					return
				}
			}
		}, "destroyed by"},
		"foreign edge": {func(fn *Function, op *Operation) {
			op.BlockExpressionID = 0
		}, "without a result edge"},
		"no result edge": {func(fn *Function, op *Operation) {
			for _, block := range fn.Blocks {
				for index := range block.Operations {
					block.Operations[index].BlockExpressionID = 0
				}
			}
			fn.BlockExpressions = append(fn.BlockExpressions, BlockExpressionRecord{ID: 2, MergeBlock: fn.BlockExpressions[0].MergeBlock, ResultType: fn.BlockExpressions[0].ResultType})
		}, "block expression"},
	} {
		t.Run(name, func(t *testing.T) {
			module, err := analyzedModule(t, source, 17)
			if err != nil {
				t.Fatal(err)
			}
			fn, op := resultEdge(t, module)
			check.mutate(fn, op)
			err = Verify(module)
			if err == nil || !strings.Contains(err.Error(), check.want) {
				t.Fatalf("verify = %v, want %q", err, check.want)
			}
		})
	}

	_, err := analyzedModule(t, `module main

type ReadError enum error {
    Failed,
}

fn ReadValue() Result[int, ReadError] {
    return Ok(1)
}

fn F() Result[int, ReadError] {
    let r: Result[int, ReadError] := {
        let value := try ReadValue()
        return Ok(value)
    }
    return r
}
`, 17)
	if err == nil || !strings.Contains(err.Error(), "try propagation through a block expression result") {
		t.Fatalf("block try propagation boundary = %v", err)
	}
}
