package semantic

import (
	"fmt"
	"reflect"
)

// OpSelectDefaultCommit commits the sole candidate of a select containing only
// default. This restricted form has no prepared operands, ownership transfer,
// registration, synchronization edge, wait or current-execution cancellation
// point. The selected body follows through ordinary CFG and cleanup operations.
// Rules: rules/concurrency/select.md — §§4,33(1–4),35,38,44,55;
// rules/compiler/semantic_ir.md — §80(11–13).
const OpSelectDefaultCommit OpKind = "select.default-commit"

// VerifySelectDefaultCommit enforces the empty commit's restricted contract.
// Ordinary/timeout candidates cannot be encoded with this operation.
// Rules: rules/concurrency/select.md — §§7–9,33,35;
// rules/compiler/semantic_ir.md — §80(11–13).
func VerifySelectDefaultCommit(op Operation) error {
	return verifySelectImmediateCommit(op, OpSelectDefaultCommit)
}

// verifySelectImmediateCommit rejects payloads on a no-effect immediate commit.
// Rules: rules/concurrency/select.md — §§31,33,35,55;
// rules/compiler/semantic_ir.md — §80(11–13).
func verifySelectImmediateCommit(op Operation, kind OpKind) error {
	// This closed no-effect instruction carries only source provenance. Reject
	// even unrelated payloads: lowering must never silently erase an effect.
	if len(op.Operands) == 0 {
		op.Operands = nil
	}
	if len(op.Results) == 0 {
		op.Results = nil
	}
	if len(op.Successors) == 0 {
		op.Successors = nil
	}
	if !reflect.DeepEqual(op, Operation{Kind: kind, Location: op.Location}) {
		return fmt.Errorf("invalid %s: immediate commit carries only source provenance, with no operands, results, successors or effect payload", kind)
	}
	return nil
}
