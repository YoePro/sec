package semantic

import "math/big"

// infallibleSuccessors maps the result a branch tests to the only successor it
// can take: the checks of a compiler-made loop progression (Operation.Infallible),
// and false failure flags derived from represented constant divisors whose magnitude exceeds one. Such remainders cannot divide by zero
// or overflow (the signed minimum/-1 case). Ordinary checked-op guards remain
// mandatory; this proof only refines no-panic reachability, without trusting
// Sema flags or changing any operation's semantics.
// Rules: rules/foundations/operators.md — integer remainder;
// rules/control-flow/flowcontrol_for.md — § 29; rules/errors/panic.md — §21; rules/mlir/packages/sec-mlir-dialect_package22.md — §22.
func infallibleSuccessors(fn *Function) map[ValueID]int {
	constants := map[ValueID]*big.Int{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpConstInt && len(op.Results) == 1 && op.Integer != nil {
				constants[op.Results[0].ID] = op.Integer
			}
		}
	}
	taken := map[ValueID]int{}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			switch {
			case op.Infallible && len(op.Results) == 1:
				taken[op.Results[0].ID] = 0
			case op.Infallible && len(op.Results) == 3:
				taken[op.Results[1].ID] = 1
			}
			if op.Kind != OpIntBinaryChecked || op.IntegerBinary != IntegerCheckedRemainder || len(op.Operands) != 2 || len(op.Results) != 3 {
				continue
			}
			divisor := constants[op.Operands[1]]
			if divisor != nil && new(big.Int).Abs(divisor).Cmp(big.NewInt(1)) > 0 {
				taken[op.Results[1].ID] = 1
			}
		}
	}
	return taken
}
