package semantic

import (
	"fmt"
	"math/big"
)

// verifyConstantIndexProofs checks the one bounds proof the verifier can
// establish locally: a fixed-array element operation that claims a constant
// proof must index with a const.int that lies in 0 <= index < N. A runtime
// index relabelled as proven-safe (an unchecked index) is rejected. Range,
// branch, contract and analysis proofs depend on facts outside the operation
// and keep their Sema provenance.
//
// Rules:
//   - rules/compiler/semantic_ir.md — § 126.17 (MD-124 verifier obligations)
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 46, 54
func verifyConstantIndexProofs(types *TypeTable, fn *Function, values map[ValueID]Value) error {
	constants := map[ValueID]*big.Int{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpConstInt && len(op.Results) == 1 && op.Integer != nil {
				constants[op.Results[0].ID] = op.Integer
			}
		}
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind != OpArrayReplace && op.Kind != OpArrayExtract || op.ArrayCheckKind != ArrayIndexProvenSafe || op.ArrayProofKind != ArrayIndexProofConstant || len(op.Operands) < 2 {
				continue
			}
			index, constant := constants[op.Operands[1]]
			if !constant {
				return fmt.Errorf("^%d %s claims a constant bounds proof for a non-constant index", block.ID, op.Kind)
			}
			array, ok := types.Lookup(values[op.Operands[0]].Type)
			if !ok || array.Kind != TypeArray {
				continue
			}
			length, ok := new(big.Int).SetString(array.Length, 10)
			if !ok {
				continue
			}
			if index.Sign() < 0 || index.Cmp(length) >= 0 {
				return fmt.Errorf("^%d %s claims a constant bounds proof for index %s outside 0..%s", block.ID, op.Kind, index, length)
			}
		}
	}
	return nil
}
