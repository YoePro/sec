package secmlir

import (
	"fmt"

	"sec/internal/ir/semantic"
)

// emitContractCheck lowers a Semantic IR contract.check whose predicate is
// already expanded with ordinary operations: the check result is the
// expansion result, carried into a block parameter by cf.br so the
// following cond_br reads it. Schema 18's sec.contract.check is not
// installed yet (package22.md § 24), so no Sec dialect op is emitted.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 18, 23-24.
func (e *emitter) emitContractCheck(operation semantic.Operation) error {
	if len(operation.Operands) != 2 || len(operation.Results) != 1 || operation.ContractCheck == nil {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	id := operation.Results[0].ID
	fmt.Fprintf(&e.out, "cf.br ^contract_check_%d(%s : i1) ", id, valueName(operation.Operands[1]))
	e.emitOperationAttributes(operation, true)
	e.emitLocation(operation.Location)
	fmt.Fprintf(&e.out, "\n  ^contract_check_%d(%s: i1):\n", id, valueName(id))
	return nil
}
