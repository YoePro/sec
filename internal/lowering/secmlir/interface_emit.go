package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// interfaceSchema is the first Sec MLIR schema with borrowed interface views
// and their dispatch tables (SEC-MLIR-P29, dialect v24).
const interfaceSchema = 24

// RequiredSchema is the schema a module is emitted with: the given one, or
// the later one its interface views need.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v24.md — § 1.
func RequiredSchema(module *semantic.Module, base uint32) uint32 {
	if module != nil && len(module.Interfaces) != 0 {
		return max(base, interfaceSchema)
	}
	return base
}

// interfaceTableSymbol names one dispatch table of the module.
// Rules: sec_mlir_dialect_v24.md — § 4.
func interfaceTableSymbol(id semantic.InterfaceTableID) string {
	return fmt.Sprintf("sec_interface_table_%d", id)
}

// symbolList spells function symbols as an array of symbol references.
// Rules: sec_mlir_dialect_v24.md — §§ 3–4.
func (e *emitter) symbolList(functions []semantic.FunctionID) string {
	names := make([]string, len(functions))
	for index, function := range functions {
		names[index] = "@" + e.functions[function]
	}
	return "[" + strings.Join(names, ", ") + "]"
}

// emitInterfaces writes the dispatch shape of every interface of the module
// and the table of every conformance a view was made from.
// Rules: rules/declarations/interfaces.md — § 7.2(3)–(7);
// rules/mlir/dialect-versions/sec_mlir_dialect_v24.md — §§ 3–4.
func (e *emitter) emitInterfaces() error {
	for _, definition := range e.module.Interfaces {
		iface, err := e.typeText(definition.TypeID)
		if err != nil {
			return err
		}
		names, slots := make([]string, len(definition.Slots)), make([]semantic.FunctionID, len(definition.Slots))
		for index, slot := range definition.Slots {
			names[index], slots[index] = mlirString(string(slot.Kind)+" "+slot.Name), slot.Callee
		}
		parents := make([]string, len(definition.Parents))
		for index, parent := range definition.Parents {
			if parents[index], err = e.typeText(parent); err != nil {
				return err
			}
		}
		fmt.Fprintf(&e.out, "  \"sec.interface.definition\"() <{interface = %s, slots = %s, slot_names = [%s], parents = [%s]}> : () -> ()\n",
			iface, e.symbolList(slots), strings.Join(names, ", "), strings.Join(parents, ", "))
	}
	for _, table := range e.module.InterfaceTables {
		concrete, err := e.typeText(table.Concrete)
		if err != nil {
			return err
		}
		iface, err := e.typeText(table.Interface)
		if err != nil {
			return err
		}
		parents := make([]string, len(table.Parents))
		for index, parent := range table.Parents {
			parents[index] = "@" + interfaceTableSymbol(parent)
		}
		fmt.Fprintf(&e.out, "  \"sec.interface.table\"() <{sym_name = %s, concrete = %s, interface = %s, slots = %s, parents = [%s]}> {sym_visibility = \"private\"} : () -> ()\n",
			mlirString(interfaceTableSymbol(table.ID)), concrete, iface, e.symbolList(table.Slots), strings.Join(parents, ", "))
	}
	return nil
}

// emitInterfaceSlotAttribute marks the declaration a call through a view
// names with its interface and slot.
// Rules: rules/declarations/interfaces.md — § 7.2(6); sec_mlir_dialect_v24.md — § 3.
func (e *emitter) emitInterfaceSlotAttribute(function *semantic.Function) error {
	if function.InterfaceSlot == nil {
		return nil
	}
	iface, err := e.typeText(function.InterfaceSlot.Interface)
	if err != nil {
		return err
	}
	fmt.Fprintf(&e.out, ", sec.interface_slot = {interface = %s, slot = %d : i32}", iface, function.InterfaceSlot.Slot)
	return nil
}

// emitInterfaceReference writes the operation that makes a view, or one that
// turns it into a view of an inherited interface.
// Rules: rules/declarations/interfaces.md — § 7.2(1)–(2), (7);
// sec_mlir_dialect_v24.md — §§ 5–6.
func (e *emitter) emitInterfaceReference(function *semantic.Function, operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if e.schemaVersion < interfaceSchema {
		return &UnsupportedLoweringError{Feature: fmt.Sprintf("interface views before schema %d", interfaceSchema), Function: function.ID, SchemaVersion: e.schemaVersion}
	}
	if operation.Reference == nil {
		return fmt.Errorf("%s requires reference metadata", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	selected := "table = @" + interfaceTableSymbol(operation.InterfaceTable)
	if operation.Kind == semantic.OpInterfaceUpcast {
		path := make([]string, len(operation.InterfacePath))
		for index, parent := range operation.InterfacePath {
			path[index] = fmt.Sprint(parent)
		}
		selected = "path = array<i32: " + strings.Join(path, ", ") + ">"
	}
	fmt.Fprintf(&e.out, "\"sec.%s\"(%s) <{%s, %s}> ", operation.Kind, valueName(operation.Operands[0]), referenceProperties(operation.Reference, true), selected)
	if extras := referenceExtras(operation.Reference, "sec."); len(extras) > 0 {
		fmt.Fprintf(&e.out, "{%s} ", strings.Join(extras, ", "))
	}
	return e.finishTypedOperation(operation, values)
}
