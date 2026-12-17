package semantic

import "math/big"

// infallibleRemainderFlags derives false failure flags from represented constant
// divisors whose magnitude exceeds one. Such remainders cannot divide by zero
// or overflow (the signed minimum/-1 case). Ordinary checked-op guards remain
// mandatory; this proof only refines no-panic reachability, without trusting
// Sema flags or changing any operation's semantics.
// Rules: rules/foundations/operators.md — integer remainder;
// rules/errors/panic.md — §21; rules/mlir/packages/sec-mlir-dialect_package22.md — §22.
func infallibleRemainderFlags(fn *Function) map[ValueID]bool {
	constants := map[ValueID]*big.Int{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpConstInt && len(op.Results) == 1 && op.Integer != nil {
				constants[op.Results[0].ID] = op.Integer
			}
		}
	}
	flags := map[ValueID]bool{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind != OpIntBinaryChecked || op.IntegerBinary != IntegerCheckedRemainder || len(op.Operands) != 2 || len(op.Results) != 3 {
				continue
			}
			divisor := constants[op.Operands[1]]
			if divisor != nil && new(big.Int).Abs(divisor).Cmp(big.NewInt(1)) > 0 {
				flags[op.Results[1].ID] = true
			}
		}
	}
	return flags
}
