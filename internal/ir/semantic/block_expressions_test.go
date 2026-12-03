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
// continuing edge without a result (B57), a result destroyed before its edge
// (B58), a foreign edge into the merge block and a record without result
// edges.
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

}

// A failure propagated through the block result is a result edge, never a
// callable return: bodyless Result and Option try, a fallible assignment and
// a try-handler return each branch to the block's merge block, an owned
// local of the block is cleaned (error-propagation scope exit) before the
// failure edge, and the function keeps exactly its own returns.
//
// Rules:
//   - rules/errors/errorhandling.md — § 12 amendment (block expressions)
//   - rules/foundations/grammar.md — § 67A(5)–(6)
//   - rules/compiler/semantic_ir.md — "Amendment block expressions"
func TestBlockExpressionFailureEdges(t *testing.T) {
	module, err := analyzedModule(t, `module main

type ReadError enum error {
    Failed,
}

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn ReadValue() Result[int, ReadError] {
    return Ok(1)
}

fn Find() Option[int] {
    return Some(2)
}

fn ResultChannel() Result[int, ReadError] {
    let r: Result[int, ReadError] := {
        let value := try ReadValue()
        return Ok(value + 1)
    }
    return r
}

fn OptionChannel() Option[int] {
    let found: Option[int] := {
        let value := try Find()
        return Some(value)
    }
    return found
}

fn OwnedLocal(input: int) Result[int, ReadError] {
    let r: Result[int, ReadError] := {
        let token := Token { id: input }
        let value := try ReadValue()
        return Ok(value + token.id)
    }
    return r
}

type MultiError enum error {
    First,
    Second,
}

fn ReadMulti() Result[int, MultiError] {
    return Ok(1)
}

fn ResidualLater(flag: bool) Result[int, MultiError] {
    let r := {
        let value := try ReadMulti() {
            Err(MultiError.First) => 0
        }
        if flag {
            return ReadMulti()
        }
        return Ok(value)
    }
    return r
}

fn HandlerReturn() int {
    let x := {
        let value := try ReadValue() {
            Err(e) => {
                discard e
                return 0
            }
        }
        return value
    }
    return x
}
`, 17)
	if err != nil {
		t.Fatalf("block failure edges did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v\n%s", err, Format(module))
	}
	for _, fn := range module.Functions {
		if len(fn.BlockExpressions) == 0 {
			continue
		}
		returns, edges, cleanedFailure := 0, 0, false
		for _, block := range fn.Blocks {
			for index, op := range block.Operations {
				switch {
				case op.Kind == OpReturn:
					returns++
				case op.BlockExpressionID != 0:
					edges++
					if index > 0 && block.Operations[index-1].Kind == OpCleanupRunScope && block.Operations[index-1].Cleanup.Exit == "error-propagation" {
						cleanedFailure = true
					}
				}
			}
		}
		if returns != 1 {
			t.Fatalf("%s: %d callable returns, want only the function's own:\n%s", fn.Name, returns, Format(module))
		}
		want := 2
		if fn.Name == "ResidualLater" {
			want = 3
		}
		if edges != want {
			t.Fatalf("%s: %d result edges, want %d:\n%s", fn.Name, edges, want, Format(module))
		}
		if fn.Name == "OwnedLocal" && !cleanedFailure {
			t.Fatalf("OwnedLocal: failure edge does not follow the block's cleanup:\n%s", Format(module))
		}
	}
}

// An owned block result transfers out exactly once: a returned owned local is
// moved and its registration cancelled before the block cleanup, fresh
// results branch directly, the owned merge parameter is then owned by the
// binding, moved into a call or explicitly discarded, and the module
// verifies.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(6)
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — § 6(2), § 8(4)
func TestBlockExpressionOwnedResults(t *testing.T) {
	module, err := analyzedModule(t, `module main

type Token struct {
    id: int,
}

impl Token {
    free {
    }
}

fn Sink(-> t: Token) void {
    discard t
}

fn Local(input: int) int {
    let t := {
        let tok := Token { id: input }
        return tok
    }
    return t.id
}

fn Fresh(input: int) int {
    let t := {
        if input > 0 {
            return Token { id: input }
        }
        return Token { id: 0 }
    }
    return t.id
}

fn Moved(input: int) void {
    Sink({
        return Token { id: input }
    })
}

fn Discarded(input: int) void {
    discard {
        return Token { id: input }
    }
}
`, 17)
	if err != nil {
		t.Fatalf("owned block results did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v", err)
	}
	for _, fn := range module.Functions {
		if len(fn.BlockExpressions) == 0 {
			continue
		}
		merge := fn.BlockExpressions[0].MergeBlock
		for _, block := range fn.Blocks {
			if block.ID == merge && (len(block.Parameters) != 1 || block.Parameters[0].Ownership != OwnershipOwned) {
				t.Fatalf("%s: merge parameter is not owned: %+v", fn.Name, block.Parameters)
			}
		}
	}
	printed := Format(module)
	local := printed[strings.Index(printed, "Local("):strings.Index(printed, "Fresh(")]
	move, cancel, cleanup, edge := strings.Index(local, "own.move"), strings.Index(local, "cleanup.cancel"), strings.Index(local, "cleanup.run-scope"), strings.Index(local, "[block-result=@1]")
	if move < 0 || cancel < move || cleanup < cancel || edge < cleanup {
		t.Fatalf("returned owned local is not moved and cancelled before the block cleanup and edge:\n%s", local)
	}
	if !strings.Contains(printed, "call.direct \"main::Sink(main::Token)\"(%1[move])") || !strings.Contains(printed, "own.discard %1") {
		t.Fatalf("owned merge parameter is not moved into the call or discarded:\n%s", printed)
	}
}

// A defer registered inside a block expression is function-scoped like one in
// any statement block (defer.md: it runs when the invocation exits): the
// block's result edge runs only its scope cleanup, which never executes
// defers (dialect v13 § 20), and the function exit runs it.
//
// Rules:
//   - rules/control-flow/defer.md — invocation-exit execution
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — § 6(2)
func TestBlockExpressionDeferOrdering(t *testing.T) {
	module, err := analyzedModule(t, `module main

fn Log(x: int) void {
    discard x
}

fn F(input: int) int {
    let r := {
        defer {
            Log(1)
        }
        return input + 1
    }
    Log(2)
    return r
}
`, 17)
	if err != nil {
		t.Fatalf("defer in a block expression did not lower: %v", err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("verify: %v", err)
	}
	registered, edgeRunsFunction, functionExit := false, false, false
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			hasEdge := false
			for _, op := range block.Operations {
				hasEdge = hasEdge || op.BlockExpressionID != 0
			}
			for _, op := range block.Operations {
				switch op.Kind {
				case OpCleanupDeferRegister:
					registered = true
				case OpCleanupRunFunction:
					functionExit = true
					edgeRunsFunction = edgeRunsFunction || hasEdge
				}
			}
		}
	}
	if !registered || !functionExit || edgeRunsFunction {
		t.Fatalf("defer is not registered in the block and run at function exit only:\n%s", Format(module))
	}
}
