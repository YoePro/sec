package semantic

import (
	"strings"
	"testing"
)

const appendTransactionSource = `module main

fn Source() Result[uint, CollectionError] {
    let mut outer: int[][]
    let mut inner: int[]
    try inner.Append(1)
    try outer.Append(<-inner)
    return Ok(outer.Len)
}

fn Temporary() Result[void, CollectionError] {
    let mut outer: int[][]
    try outer.Append([])
    return Ok()
}

fn main() int {
    return 0
}
`

// appendBlocks returns, per function, the block holding the prepared append
// of an owned element.
func ownedAppendBlock(t *testing.T, fn *Function) *Block {
	t.Helper()
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpDynamicArrayAppendPrepared && len(block.Operations) > 1 && block.Operations[0].Kind != OpDynamicArrayAppendPrepared {
				return block
			}
		}
	}
	return nil
}

// MD-135 non-trivial Append in Semantic IR: the <- source is moved and its
// cleanup cancelled only at the start of the ensured-capacity block, right
// before append-prepared, so the failure edge still owns and cleans it; a
// fresh temporary is accepted on success and destroyed on the failure edge
// (T01-T04, T15-T16, T54-T56).
// Rules: rules/collections/collections.md — § 6.7A(3)-(4); rules/compiler/semantic_ir.md — § 127(MD-135).
func TestNonTrivialAppendTransactionSemanticIR(t *testing.T) {
	module, err := hostedModule(t, appendTransactionSource, 18)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	for _, fn := range module.Functions {
		switch fn.Name {
		case "Source":
			block := ownedAppendBlock(t, fn)
			if block == nil || block.Operations[0].Kind != OpOwnMoveFromPlace || block.Operations[1].Kind != OpCleanupCancel || block.Operations[2].Kind != OpDynamicArrayAppendPrepared {
				t.Fatalf("source move must commit right before append-prepared:\n%s", Format(module))
			}
			moves := 0
			for _, other := range fn.Blocks {
				for _, op := range other.Operations {
					if op.Kind == OpOwnMoveFromPlace {
						moves++
					}
				}
			}
			if moves != 1 {
				t.Fatalf("the source must be moved exactly once, on the commit edge:\n%s", Format(module))
			}
		case "Temporary":
			text := Format(module)
			if !strings.Contains(text, "dynamic-array.append-prepared") {
				t.Fatalf("temporary Append must lower:\n%s", text)
			}
			destroyed := false
			for _, block := range fn.Blocks {
				for index, op := range block.Operations {
					if op.Kind == OpEnumConstant && index > 0 && strings.HasPrefix(string(block.Operations[index-1].Kind), "own.destroy") {
						destroyed = true
					}
				}
			}
			if !destroyed {
				t.Fatalf("an unaccepted temporary must be destroyed on the failure edge:\n%s", text)
			}
		}
	}
}

// The verifier rejects an IR path that consumes the reusable source before
// the fallible growth: moving the source and cancelling its cleanup ahead of
// the backing test leaves the failure edge with a consumed source (T60).
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — Amendment MD-135; rules/collections/collections.md — § 6.7A(7).
func TestNonTrivialAppendVerifierRejectsEarlyConsumption(t *testing.T) {
	module, err := hostedModule(t, appendTransactionSource, 18)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range module.Functions {
		if fn.Name != "Source" {
			continue
		}
		block := ownedAppendBlock(t, fn)
		commit := append([]Operation(nil), block.Operations[:2]...)
		owner := block.Operations[2].Operands[0]
		block.Operations = block.Operations[2:]
		for _, candidate := range fn.Blocks {
			for index, op := range candidate.Operations {
				if op.Kind == OpDynamicArrayHasBacking && op.Operands[0] == owner {
					rest := append(append([]Operation(nil), commit...), candidate.Operations[index:]...)
					candidate.Operations = append(candidate.Operations[:index], rest...)
					if err := Verify(module); err == nil || !strings.Contains(err.Error(), "consumed in") || !strings.Contains(err.Error(), "(MD-135)") {
						t.Fatalf("consuming the source before fallible growth must be rejected, got %v", err)
					}
					return
				}
			}
		}
	}
	t.Fatal("no backing test found")
}
