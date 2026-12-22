package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// emitRawPointerCompare prints sec.raw_ptr.cmp with its eq/ne predicate.
// Rules: rules/memory/raw_pointers.md — § 16.
func (e *emitter) emitRawPointerCompare(op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(op.Operands) != 2 {
		return fmt.Errorf("invalid %s", op.Kind)
	}
	if err := e.emitResults(op); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.raw_ptr.cmp\"(%s, %s) {predicate = %s} ", valueName(op.Operands[0]), valueName(op.Operands[1]), mlirString(string(op.IntegerCompare)))
	return e.finishTypedOperation(op, values)
}

// rawAccessMnemonics names the schema-20 typed raw-pointer operations.
var rawAccessMnemonics = map[semantic.OpKind]string{
	semantic.OpRawPointerRead:       "sec.raw_ptr.read",
	semantic.OpRawPointerWrite:      "sec.raw_ptr.write",
	semantic.OpRawPointerOffset:     "sec.raw_ptr.offset",
	semantic.OpRawPointerAddBytes:   "sec.raw_ptr.add_bytes",
	semantic.OpRawPointerDifference: "sec.raw_ptr.difference",
	semantic.OpRawPointerFromUint:   "sec.raw_ptr.from_uint",
	semantic.OpRawPointerNull:       "sec.raw_ptr.null",
	semantic.OpRawPointerFromPlace:  "sec.raw_ptr.from_place",
	semantic.OpRawPointerField:      "sec.raw_ptr.field",
	semantic.OpRawPointerElement:    "sec.raw_ptr.element",
}

// emitRawPointerAccess prints one typed raw-pointer operation with its
// operands in source evaluation order; a write has no result.
// Rules: rules/memory/raw_pointers.md — §§ 9, 11-12, 14, 32(4).
func (e *emitter) emitRawPointerAccess(op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	mnemonic := rawAccessMnemonics[op.Kind]
	if mnemonic == "" {
		return fmt.Errorf("invalid %s", op.Kind)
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
	fmt.Fprintf(&e.out, "\"%s\"(%s) ", mnemonic, strings.Join(operands, ", "))
	if op.Kind == semantic.OpRawPointerField {
		// The declaration-order field identity, as sec.struct.extract.
		fmt.Fprintf(&e.out, "{field = %d : i32} ", op.StructField)
	}
	return e.finishTypedOperation(op, values)
}

// emitStorageAddress spells `.Ptr` of a scalar local as sec.storage.address
// on its storage (schema 20).
// Rules: rules/memory/raw_pointers.md — §§ 17(7)-(9), 32-33.
func (e *emitter) emitStorageAddress(op semantic.Operation, storages map[semantic.StorageID]semantic.Storage) error {
	storage, ok := storages[op.Storage]
	if !ok || len(op.Results) != 1 {
		return fmt.Errorf("invalid storage.address")
	}
	element, err := e.typeText(storage.Type)
	if err != nil {
		return err
	}
	result, err := e.typeText(op.Results[0].Type)
	if err != nil {
		return err
	}
	if err := e.emitResults(op); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.storage.address\"(%s) : (!sec.storage<%s>) -> %s", storageName(storage.ID), element, result)
	return nil
}
