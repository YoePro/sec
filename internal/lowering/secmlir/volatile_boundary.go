package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// rejectUnverifiedVolatilePlans keeps effectful physical reads/writes from
// becoming ordinary load/store or ownership operations. No output is published
// until a verified region/access plan and semantics-preserving lowering exist.
// Rules: rules/platform/volatile.md §§9–12; rules/memory/copy_move.md §19;
// rules/compiler/semantic_ir.md §§47,85.
func rejectUnverifiedVolatilePlans(module *semantic.Module) error {
	var inspect func([]*semantic.Block, semantic.FunctionID) error
	inspect = func(blocks []*semantic.Block, function semantic.FunctionID) error {
		for _, block := range blocks {
			for _, op := range block.Operations {
				if (op.Kind == semantic.OpVolatileRead || op.Kind == semantic.OpVolatileWrite) && !hasVolatilePlan(op) {
					return &UnsupportedLoweringError{Feature: string(op.Kind) + " needs a verified physical volatile access plan", Function: function}
				}
				if op.Region != nil {
					if err := inspect(op.Region.Blocks, function); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	for _, function := range module.Functions {
		if err := inspect(function.Blocks, function.ID); err != nil {
			return err
		}
	}
	return nil
}

// hasVolatilePlan reports a volatile access with one exact machine access.
// Rules: rules/platform/volatile.md §§14–15,42.
func hasVolatilePlan(op semantic.Operation) bool {
	return op.Volatile != nil && op.Volatile.PhysicalPlan == semantic.VolatilePlanSingleAccess && op.Volatile.AccessBytes > 0
}

// emitVolatileAccess prints sec.volatile.read or sec.volatile.write with the
// exact width of its only machine access.
// Rules: rules/platform/volatile.md §§14–15,20–25,41.
func (e *emitter) emitVolatileAccess(function *semantic.Function, op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if !hasVolatilePlan(op) {
		return &UnsupportedLoweringError{Feature: string(op.Kind) + " needs a verified physical volatile access plan", Function: function.ID}
	}
	if len(op.Results) > 0 {
		if err := e.emitResults(op); err != nil {
			return err
		}
	}
	operands := make([]string, len(op.Operands))
	for i, operand := range op.Operands {
		operands[i] = valueName(operand)
	}
	fmt.Fprintf(&e.out, "\"sec.%s\"(%s) {access_bytes = %d : i32} ", op.Kind, strings.Join(operands, ", "), op.Volatile.AccessBytes)
	return e.finishTypedOperation(op, values)
}
