package secmlir

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/ir/semantic"
)

// interfaceSchema is the first Sec MLIR schema with borrowed interface views
// and their dispatch tables (SEC-MLIR-P29, dialect v24).
const interfaceSchema = 24

// RequiredSchema is the schema a module is emitted with: the given one, or
// the later one its interface views, function values, C enums, returned references
// from a holder or pointers to a type that holds the same pointer need.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v24.md — § 1;
// rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 1.
func RequiredSchema(module *semantic.Module, base uint32) uint32 {
	if usesCallables(module) || usesForeignEnums(module) || usesForeignUnions(module) || usesForeignDataFacts(module) || returnsHeldReference(module) || movesHeldSlice(module) || takesSequencePointer(module) || usesLongDouble(module) || len(selfPointerTypes(module)) != 0 {
		return max(base, callableSchema)
	}
	if module != nil && len(module.Interfaces) != 0 {
		return max(base, interfaceSchema)
	}
	return base
}

// usesLongDouble reports a module with a C long double that no Sec float has.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1, 17.
func usesLongDouble(module *semantic.Module) bool {
	return module != nil && slices.ContainsFunc(module.Types.All(), func(typ semantic.Type) bool {
		return typ.Kind == semantic.TypeFloat && typ.BitWidth > 64
	})
}

// takesSequencePointer reports a module that reads `.Ptr` of a dynamic
// array or a slice.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1, 16.
func takesSequencePointer(module *semantic.Module) bool {
	if module == nil {
		return false
	}
	var takes func(blocks []*semantic.Block) bool
	takes = func(blocks []*semantic.Block) bool {
		return slices.ContainsFunc(blocks, func(block *semantic.Block) bool {
			return slices.ContainsFunc(block.Operations, func(operation semantic.Operation) bool {
				return operation.Kind == semantic.OpDynamicArrayDataPointer || operation.Kind == semantic.OpSliceDataPointer || operation.Region != nil && takes(operation.Region.Blocks)
			})
		})
	}
	return slices.ContainsFunc(module.Functions, func(function *semantic.Function) bool { return takes(function.Blocks) })
}

// usesForeignEnums reports a module with an open C enum.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1, 10.
func usesForeignEnums(module *semantic.Module) bool {
	return module != nil && slices.ContainsFunc(module.Enums, func(definition semantic.EnumDefinition) bool { return definition.ForeignABI != "" })
}

// returnsHeldReference reports a module with a function that returns a
// reference, slice or view stored behind one of its return origins.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1, 13.
func returnsHeldReference(module *semantic.Module) bool {
	return module != nil && slices.ContainsFunc(module.Functions, func(function *semantic.Function) bool {
		return slices.ContainsFunc(function.ReturnOrigins, func(origin semantic.ReturnOrigin) bool {
			return slices.ContainsFunc(origin.Path, func(step semantic.ReturnOriginStep) bool { return step.Kind == semantic.ReturnOriginDeref })
		})
	})
}

// movesHeldSlice reports a module that moves a mutable slice out of the
// aggregate that holds it.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1, 14.
func movesHeldSlice(module *semantic.Module) bool {
	if module == nil {
		return false
	}
	var moves func(blocks []*semantic.Block) bool
	moves = func(blocks []*semantic.Block) bool {
		held := map[semantic.ValueID]bool{}
		return slices.ContainsFunc(blocks, func(block *semantic.Block) bool {
			for _, operation := range block.Operations {
				switch {
				case operation.Kind == semantic.OpPlaceRead && operation.PlaceReadMode == semantic.PlaceReadHolder && len(operation.Results) == 1:
					held[operation.Results[0].ID] = true
				case operation.Kind == semantic.OpSliceMoveMutable && len(operation.Operands) == 1 && held[operation.Operands[0]]:
					return true
				}
				if operation.Region != nil && moves(operation.Region.Blocks) {
					return true
				}
			}
			return false
		})
	}
	return slices.ContainsFunc(module.Functions, func(function *semantic.Function) bool { return moves(function.Blocks) })
}

// usesForeignUnions reports a module with a C union.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1, 11.
func usesForeignUnions(module *semantic.Module) bool {
	return module != nil && slices.ContainsFunc(module.Structs, func(definition semantic.StructDefinition) bool { return definition.Overlapping })
}

// usesForeignDataFacts reports a module with C data that needs a c_data fact of
// a layout record, for bitfields or a flexible array, or an incomplete C struct.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — §§ 1, 15.
func usesForeignDataFacts(module *semantic.Module) bool {
	return module != nil && slices.ContainsFunc(module.Structs, func(definition semantic.StructDefinition) bool {
		return definition.Incomplete || foreignDataText(definition) != ""
	})
}

// emitIncompleteForeignTypes names the incomplete C structs of the module.
// Their type has no fields, like that of a complete struct without any.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 15;
// rules/platform/ffi.md — §§ 17, 50.
func (e *emitter) emitIncompleteForeignTypes() {
	var identities []string
	for _, definition := range e.module.Structs {
		if definition.Incomplete && e.schemaVersion >= callableSchema {
			identities = append(identities, mlirString(string(definition.SymbolID)))
		}
	}
	if len(identities) != 0 {
		slices.Sort(identities)
		fmt.Fprintf(&e.out, "sec.incomplete_types = [%s], ", strings.Join(identities, ", "))
	}
}

// foreignDataText writes the c_data facts of a C struct or union, or nothing
// for a type without them.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 15;
// rules/platform/ffi.md — §§ 20, 22, 50.
func foreignDataText(definition semantic.StructDefinition) string {
	var facts []string
	if len(definition.Bitfields) != 0 {
		entries := make([]string, len(definition.Bitfields))
		for index, field := range definition.Bitfields {
			entries[index] = fmt.Sprintf("{field = %d : i64, first_bit = %d : i64, storage = %d : i64, width = %d : i64}", field.Field, field.FirstBit, field.Storage, field.Width)
		}
		facts = append(facts, "bitfields = ["+strings.Join(entries, ", ")+"]")
	}
	for _, field := range definition.Fields {
		if field.Flexible {
			facts = append(facts, fmt.Sprintf("flexible = %d : i64", field.ID))
		}
	}
	if len(facts) == 0 {
		return ""
	}
	return "{" + strings.Join(facts, ", ") + "}"
}

// emitForeignUnionConstruct writes a C union built from one of its members.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 11;
// rules/platform/ffi.md — § 18.
func (e *emitter) emitForeignUnionConstruct(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 1 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.foreign_union.construct\"(%s) <{field = %d : i32}> : (", valueName(operation.Operands[0]), operation.StructField)
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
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
