package secmlir

import (
	"fmt"

	"sec/internal/ir/semantic"
)

// atomicSchema is the first schema with atomic objects and fences.
const atomicSchema = 20

// emitAtomicOperation prints one sec.atomic operation with its source orders.
// The capability evidence was discharged before emission started.
// Rules: rules/concurrency/atomics.md — § 47; rules/compiler/semantic_ir.md — §§ 123-123A;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — § 16.
func (e *emitter) emitAtomicOperation(op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if e.schemaVersion < atomicSchema {
		return &UnsupportedLoweringError{Feature: string(op.Kind) + fmt.Sprintf(" requires schema %d", atomicSchema), SchemaVersion: e.schemaVersion}
	}
	mnemonic, attributes := "", ""
	switch op.Kind {
	case semantic.OpAtomicFence:
		mnemonic, attributes = "fence", "{order = "+mlirString(op.AtomicOrder)+"} "
	case semantic.OpAtomicNew:
		mnemonic = "new"
	case semantic.OpAtomicLoad:
		mnemonic, attributes = "load", "{order = "+mlirString(op.Atomic.Order)+"} "
	case semantic.OpAtomicStore:
		mnemonic, attributes = "store", "{order = "+mlirString(op.Atomic.Order)+"} "
	case semantic.OpAtomicReadModifyWrite:
		mnemonic, attributes = "rmw", "{access = "+mlirString(op.Atomic.Operation)+", order = "+mlirString(op.Atomic.Order)+"} "
	case semantic.OpAtomicCompareExchange:
		mnemonic, attributes = "compare_exchange", "{success_order = "+mlirString(op.Atomic.Order)+", failure_order = "+mlirString(op.Atomic.FailureOrder)+"} "
	default:
		return fmt.Errorf("unknown atomic operation %s", op.Kind)
	}
	if len(op.Results) != 0 {
		if err := e.emitResults(op); err != nil {
			return err
		}
	}
	fmt.Fprintf(&e.out, "\"sec.atomic.%s\"(", mnemonic)
	for index, operand := range op.Operands {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(valueName(operand))
	}
	e.out.WriteString(") " + attributes)
	return e.finishTypedOperation(op, values)
}
