// Package secmlir lowers verified Semantic IR to textual high-level Sec MLIR.
// This package deliberately has no access to AST, parser, lexer, or Sema data.
package secmlir

import (
	"crypto/sha256"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
)

const dialectSchemaVersion = 11

type emitter struct {
	schemaVersion uint32
	// exportSymbols marks a unit other modules link against (EmitOptions).
	exportSymbols bool
	// extraAttributes are dialect ownership attributes the next attribute
	// dictionary carries (dialect v13 §§ 26–27).
	extraAttributes []string
	module          *semantic.Module
	types           map[semantic.TypeID]string
	visiting        map[semantic.TypeID]bool
	functions       map[semantic.FunctionID]string
	plan            layout.ResolvedScalarPlan
	out             strings.Builder
	// layoutPlan, layoutRecords and layoutSites carry the schema-20 layout
	// table and the operations whose results receive a #sec.layout ref.
	layoutPlan    string
	layoutRecords map[semantic.LayoutRefID]bool
	layoutSites   []layoutSite
	// selfPointer and views carry the pointers whose pointee holds the same
	// pointer type, and the number of their typed views (self_pointers.go).
	selfPointer map[semantic.TypeID]bool
	views       uint32
}

// Emit verifies Semantic IR version 1 and emits deterministic Sec MLIR schema
// version 11. It preserves high-level fixed-array values, semantic Places and
// direct references, and performs no external tool invocation.
//
// Rules:
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v10.md — sections 1-23
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v11.md — sections 1-28
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 58-85
func Emit(module *semantic.Module, plan layout.ResolvedScalarPlan) ([]byte, error) {
	return EmitWithOptions(module, plan, EmitOptions{})
}

// validatePackage14ArrayBoundaries rejects representation requests that schema
// 10 deliberately leaves to later aggregate ABI and physical-layout packages.
// Verified Semantic IR may retain foreign functions and optional aggregate
// LayoutRef metadata, but neither is permission to select an array ABI/layout.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 81, 85, 103-104
func (e *emitter) validatePackage14ArrayBoundaries() error {
	for _, function := range e.module.Functions {
		if function == nil || !function.Extern {
			continue
		}
		if record, ok := e.module.CallABIOf(function.CallABI); ok && record.Resolved {
			// The selected C ABI has classified every value, arrays inside a
			// C struct included (rules/platform/ffi.md § 21).
			continue
		}
		if e.typeContainsFixedArray(function.ReturnType, map[semantic.TypeID]bool{}) {
			return &UnsupportedLoweringError{Feature: "foreign fixed-array ABI return", Function: function.ID}
		}
		for _, parameter := range function.Parameters {
			if e.typeContainsFixedArray(parameter.Value.Type, map[semantic.TypeID]bool{}) {
				return &UnsupportedLoweringError{Feature: "foreign fixed-array ABI parameter", Function: function.ID}
			}
		}
	}
	for _, definition := range e.module.Structs {
		if definition.LayoutRef != "" && e.typeContainsFixedArray(definition.TypeID, map[semantic.TypeID]bool{}) {
			return &UnsupportedLoweringError{Feature: "physical fixed-array layout request " + definition.LayoutRef}
		}
	}
	for _, definition := range e.module.Unions {
		if definition.LayoutRef != "" && e.typeContainsFixedArray(definition.TypeID, map[semantic.TypeID]bool{}) {
			return &UnsupportedLoweringError{Feature: "physical fixed-array layout request " + definition.LayoutRef}
		}
	}
	return nil
}

// typeContainsFixedArray follows semantic type identity and declaration-order
// aggregate metadata without computing size, alignment, stride, or ABI shape.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 6, 27, 85
func (e *emitter) typeContainsFixedArray(id semantic.TypeID, visiting map[semantic.TypeID]bool) bool {
	if id == 0 || visiting[id] {
		return false
	}
	visiting[id] = true
	defer delete(visiting, id)
	typ, ok := e.module.Types.Lookup(id)
	if !ok {
		return false
	}
	switch typ.Kind {
	case semantic.TypeArray:
		return true
	case semantic.TypeNamed:
		return e.typeContainsFixedArray(typ.Base, visiting)
	case semantic.TypeResult:
		return e.typeContainsFixedArray(typ.Success, visiting) || e.typeContainsFixedArray(typ.Error, visiting)
	case semantic.TypeStruct:
		if definition, found := e.structDefinition(id); found {
			for _, field := range definition.Fields {
				if e.typeContainsFixedArray(field.Type, visiting) {
					return true
				}
			}
		}
	case semantic.TypeUnion:
		if definition, found := e.unionDefinition(id); found {
			for _, variant := range definition.Variants {
				if e.typeContainsFixedArray(variant.Payload, visiting) {
					return true
				}
				for _, field := range variant.PayloadFields {
					if e.typeContainsFixedArray(field.Type, visiting) {
						return true
					}
				}
			}
		}
	}
	for _, argument := range typ.TypeArgs {
		if e.typeContainsFixedArray(argument, visiting) {
			return true
		}
	}
	return false
}

func (e *emitter) emitModule() error {
	e.out.WriteString("module attributes {")
	if err := e.emitRegisterTable(); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "sec.dialect_version = %d : i32, ", e.schemaVersion)
	e.emitDecimalFixedScaleTable()
	if err := e.emitNamedContractTable(); err != nil {
		return err
	}
	if err := e.emitLayoutTable(); err != nil {
		return err
	}
	e.emitIncompleteForeignTypes()
	if err := e.emitCallABITable(); err != nil {
		return err
	}
	if e.schemaVersion >= 13 {
		if err := e.emitDestructionPlanTable(); err != nil {
			return err
		}
	}
	fmt.Fprintf(&e.out, "sec.semantic_ir_version = %d : i32, ", semantic.Version)
	fmt.Fprintf(&e.out, "sec.module_id = %s, ", mlirString(e.module.Identity))
	fmt.Fprintf(&e.out, "sec.target_os = %s, sec.target_arch = %s, ", mlirString(e.plan.TargetOS), mlirString(e.plan.TargetArch))
	fmt.Fprintf(&e.out, "sec.target_triple = %s, sec.target_abi = %s, ", mlirString(e.plan.LLVMTriple), mlirString(e.plan.ABI))
	processor, err := processorModuleAttributes(e.plan.CPU)
	if err != nil {
		return err
	}
	e.out.WriteString(processor)
	fmt.Fprintf(&e.out, "sec.target_profile = %s, sec.target_endianness = %s, ", mlirString(e.plan.Profile), mlirString(string(e.plan.Endianness)))
	if e.plan.Ownership.Policy == layout.OwnershipBookkeepingForbidden {
		// The cleanup lowering then fails instead of keeping an ownership
		// flag (destruction.md § 11.2; sec_mlir_dialect_v25.md § 18).
		e.out.WriteString("sec.ownership_bookkeeping = \"forbidden\", ")
	}
	if e.plan.DataLayout != "" {
		// The verified target data layout: native tagged-union placement
		// uses the same facts as the canonical resolver (layout.md § 47.5).
		fmt.Fprintf(&e.out, "sec.target_data_layout = %s, ", mlirString(e.plan.DataLayout))
	}
	fmt.Fprintf(&e.out, "dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, %d>>, sec.source_files = [", e.plan.PointerWidthBits)
	for index, source := range e.module.SourceFiles {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(source))
	}
	e.out.WriteString("]} {\n")
	for _, binding := range e.module.HardwareBindings {
		if err := e.emitHardwareBinding(binding); err != nil {
			return err
		}
	}
	for _, static := range e.module.Statics {
		if err := e.emitStaticGlobal(static); err != nil {
			return err
		}
	}
	if err := e.emitInterfaces(); err != nil {
		return err
	}
	for _, function := range e.module.Functions {
		if err := e.emitFunction(function); err != nil {
			return err
		}
		if err := e.emitCallbackBridgeRecord(function); err != nil {
			return err
		}
	}
	e.out.WriteString("}\n")
	return e.applyLayoutSites()
}

func (e *emitter) emitFunction(function *semantic.Function) error {
	symbol := e.functions[function.ID]
	e.out.WriteString("  func.func ")
	if function.DefaultFactory || function.StaticTeardown || function.CallbackOf != "" || function.Extern || function.Imported || function.InterfaceSlot != nil || function.InterfaceAdapterOf != "" || function.InterfaceTextOf != 0 || function.CallableSlot != 0 || function.CallableAdapterOf != "" || e.exportSymbols && (function.Specialization != nil || function.TypePack != nil) {
		e.out.WriteString("private ")
	}
	fmt.Fprintf(&e.out, "@%s(", symbol)
	for index, parameter := range function.Parameters {
		if index > 0 {
			e.out.WriteString(", ")
		}
		typeText, err := e.typeText(parameter.Value.Type)
		if err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "%s: %s", valueName(parameter.Value.ID), typeText)
		var attributes []string
		if scalarKind, ok := e.scalarKind(parameter.Value.Type); ok {
			attributes = append(attributes, "sec.scalar_kind = "+mlirString(scalarKind))
		}
		if parameter.Reference != nil {
			if err := validateReferenceFacts(parameter.Reference, function.ID); err != nil {
				return err
			}
			attributes = append(attributes, referenceDictionary(parameter.Reference))
		}
		if parameter.HiddenAllocationContext {
			// P19 section 108: the marked compiler-hidden capability input.
			attributes = append(attributes, "sec.hidden_allocation_context = true")
		}
		if parameter.Consuming {
			attributes = append(attributes, "sec.consuming = true")
		}
		if len(attributes) != 0 {
			fmt.Fprintf(&e.out, " {%s}", strings.Join(attributes, ", "))
		}
	}
	e.out.WriteByte(')')
	if !e.isVoid(function.ReturnType) {
		returnType, err := e.typeText(function.ReturnType)
		if err != nil {
			return err
		}
		e.out.WriteString(" -> (")
		e.out.WriteString(returnType)
		if scalarKind, ok := e.scalarKind(function.ReturnType); ok {
			fmt.Fprintf(&e.out, " {sec.scalar_kind = %s}", mlirString(scalarKind))
		}
		e.out.WriteByte(')')
	}
	e.out.WriteString(" attributes {")
	fmt.Fprintf(&e.out, "sec.function_id = %s, sec.source_name = %s, sec.extern = %t, sec.unsafe = %t",
		mlirString(string(function.ID)), mlirString(function.Name), function.Extern, function.Unsafe)
	if function.DefaultFactory {
		e.out.WriteString(", sec.default_factory = true")
	}
	if function.StaticTeardown {
		e.out.WriteString(", sec.static_teardown = true")
	}
	if e.schemaVersion >= 15 {
		// P19 § 130: compile-time allocation summary metadata.
		if function.NoAlloc {
			e.out.WriteString(", sec.no_alloc = true")
		}
		if function.MayAllocate != "" {
			fmt.Fprintf(&e.out, ", sec.may_allocate = %s", mlirString(function.MayAllocate))
		}
		if function.RequiresAllocationContext {
			e.out.WriteString(", sec.requires_allocation_context = true")
		}
		if len(function.ArenaDemand) != 0 {
			e.out.WriteString(", sec.arena_demand_summary = " + arenaDemandAttribute(function.ArenaDemand))
		}
	}
	if origin := function.SpecializationOrigin; origin != nil && e.schemaVersion >= callABISchema {
		e.out.WriteString(", sec.specialization = " + specializationAttribute(origin))
	}
	if function.LinkName != "" {
		fmt.Fprintf(&e.out, ", sec.link_name = %s", mlirString(function.LinkName))
	}
	if function.ABI != "" {
		fmt.Fprintf(&e.out, ", sec.abi = %s", mlirString(function.ABI))
		if function.CVariadic {
			if e.schemaVersion < callABISchema {
				return fmt.Errorf("C variadic %s needs schema %d", function.ID, callABISchema)
			}
			e.out.WriteString(", sec.c_variadic = true")
		}
		if function.CPointerCallee {
			e.out.WriteString(", sec.c_pointer_callee = true")
		}
	}
	if reference := e.callABIReference(function.CallABI); reference != "" {
		e.out.WriteString(", " + reference)
	}
	if function.Imported {
		e.out.WriteString(", sec.imported = true")
	}
	if err := e.emitInterfaceSlotAttribute(function); err != nil {
		return err
	}
	e.emitCallableSlotAttribute(function)
	if len(function.Parameters) > 0 {
		e.out.WriteString(", sec.parameter_names = [")
		for index, parameter := range function.Parameters {
			if index > 0 {
				e.out.WriteString(", ")
			}
			e.out.WriteString(mlirString(parameter.Name))
		}
		e.out.WriteByte(']')
	}
	if len(function.ReturnOrigins) > 0 {
		fmt.Fprintf(&e.out, ", sec.return_origins = %s", returnOriginsText(function.ReturnOrigins))
	}
	if function.ReturnsArenaReference {
		e.out.WriteString(`, sec.result_validity = "dynamic-epoch"`)
	}
	if function.Test != nil {
		e.out.WriteString(", sec.test_entry = " + testEntryAttribute(function.Test))
	}
	if function.Subtest != nil {
		e.out.WriteString(", sec.subtest = " + subtestAttribute(function.Subtest))
	}
	e.out.WriteByte('}')
	if function.Extern || function.Imported || function.InterfaceSlot != nil || function.CallableSlot != 0 {
		e.emitLocation(function.Location)
		e.out.WriteByte('\n')
		return nil
	}
	e.out.WriteString(" {\n")
	values := collectValues(function)
	storages := map[semantic.StorageID]semantic.Storage{}
	for _, storage := range function.Storages {
		storages[storage.ID] = storage
	}
	entry, ordered, err := orderedBlocks(function)
	if err != nil {
		return err
	}
	if len(entry.Parameters) != 0 {
		return &UnsupportedLoweringError{Feature: "entry block parameters", Function: function.ID}
	}
	for blockIndex, block := range ordered {
		if blockIndex > 0 {
			fmt.Fprintf(&e.out, "  ^bb%d", block.ID)
			if len(block.Parameters) > 0 {
				e.out.WriteByte('(')
				for index, parameter := range block.Parameters {
					if index > 0 {
						e.out.WriteString(", ")
					}
					typeText, typeErr := e.typeText(parameter.Type)
					if typeErr != nil {
						return typeErr
					}
					fmt.Fprintf(&e.out, "%s: %s", valueName(parameter.ID), typeText)
				}
				e.out.WriteByte(')')
			}
			e.out.WriteString(":\n")
		}
		for _, operation := range block.Operations {
			viewed, results, err := e.viewSelfPointers(operation, values)
			if err != nil {
				return err
			}
			start := e.out.Len()
			if err := e.emitOperation(function, viewed, values, storages); err != nil {
				return err
			}
			e.noteLayoutSite(operation, start)
			e.out.WriteString(results)
		}
	}
	e.out.WriteString("  }")
	e.emitLocation(function.Location)
	e.out.WriteByte('\n')
	return nil
}

// emitOperation lowers a semantic operation on the single MLIR track. The
// immediate select commit is verified again before its no-effect erasure;
// the selected body retains ordinary CFG and cleanup lowering.
// Rules: rules/compiler/semantic_ir.md — §§20,80(11–13);
// rules/concurrency/select.md — §§31–33,35,56.
func (e *emitter) emitOperation(function *semantic.Function, operation semantic.Operation, values map[semantic.ValueID]semantic.Value, storages map[semantic.StorageID]semantic.Storage) error {
	if operation.Kind == semantic.OpSelectZeroTimeoutCommit {
		return semantic.VerifySelectZeroTimeoutCommit(operation)
	}
	if operation.Kind == semantic.OpSelectDefaultCommit {
		// select.md §§33,35 and semantic_ir.md §80(13): the sole default
		// commits immediately without registration, waiting or synchronization.
		// Its body is already ordinary CFG; the verified empty commit needs no MLIR op.
		return semantic.VerifySelectDefaultCommit(operation)
	}
	e.out.WriteString("    ")
	if facts := operation.FloatSemantics; facts.SourceType != 0 {
		// The fact names the float family; a named (possibly chained) float
		// keeps its identity in the operand type and reports its carrier (MD-150).
		source, ok := e.module.Types.Lookup(facts.SourceType)
		for depth := 0; ok && source.Kind == semantic.TypeNamed && depth < 64; depth++ {
			source, ok = e.module.Types.Lookup(source.Base)
		}
		e.extraAttributes = append(e.extraAttributes, "sec.float_source_scalar = "+mlirString(source.Name))
	}
	switch operation.Kind {
	case semantic.OpAtomicFence, semantic.OpAtomicNew, semantic.OpAtomicLoad, semantic.OpAtomicStore, semantic.OpAtomicReadModifyWrite, semantic.OpAtomicCompareExchange:
		return e.emitAtomicOperation(operation, values)
	case semantic.OpVolatileRead, semantic.OpVolatileWrite:
		return e.emitVolatileAccess(function, operation, values)
	case semantic.OpRegisterValueFitsBits, semantic.OpRegisterValueFromBits, semantic.OpRegisterValueToBits:
		return e.emitRegisterConversion(operation, values)
	case semantic.OpRegisterValueExtract, semantic.OpRegisterValueUpdate:
		return e.emitRegisterValue(operation, values)
	case semantic.OpIntBitExtract:
		return e.emitBitExtract(operation, values)
	case semantic.OpConstInt:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.const.int\"() <{value = %s}> : () -> ", mlirString(operation.Integer.String()))
		return e.finishResultOperation(operation)
	case semantic.OpUnitDimensionConstant, semantic.OpUnitDimensionCompare, semantic.OpUnitDimensionAxisCount, semantic.OpUnitDimensionIsDimensionless:
		return e.emitUnitDimensionOperation(operation, values)
	case semantic.OpConstBool:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.const.bool\"() <{value = %t}> : () -> ", *operation.Bool)
		return e.finishResultOperation(operation)
	case semantic.OpBoolNot:
		return e.emitBooleanNot(operation)
	case semantic.OpTestEvent:
		if err := e.emitTestEvent(operation, values); err != nil {
			return err
		}
	case semantic.OpConstFloat:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		if operation.Float != nil && operation.Float.Canonical {
			// The canonical binary payload rounded once by the frontend; the
			// lowering never reparses the lexeme (package20.md §§ 74, 76).
			if operation.Float.Format > 64 {
				// C long double: the pattern is wider than the bits attribute
				// (dialect v25 § 17).
				fmt.Fprintf(&e.out, "\"sec.const.float\"() <{lexeme = %s, wide_bits = %s}> ", mlirString(operation.FloatLexeme), mlirString("0x"+operation.Float.Hex()))
				e.emitOperationAttributes(operation, false)
				e.out.WriteString(" : () -> ")
				return e.finishResultOperation(operation)
			}
			fmt.Fprintf(&e.out, "\"sec.const.float\"() <{bits = %d : i64, lexeme = %s}> ", int64(operation.Float.Bits), mlirString(operation.FloatLexeme))
		} else {
			if e.schemaVersion >= 16 {
				// P20 § 74: schema 16 has no lexeme-only float constant.
				return &UnsupportedLoweringError{Feature: "float constant without canonical bits (schema 16)", Function: function.ID}
			}
			fmt.Fprintf(&e.out, "\"sec.const.float\"() <{lexeme = %s}> ", mlirString(operation.FloatLexeme))
		}
		e.emitOperationAttributes(operation, false)
		e.out.WriteString(" : () -> ")
		return e.finishResultOperation(operation)
	case semantic.OpConstDecimal:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.const.decimal\"() <{coefficient = %s, lexeme = %s, scale = %d : i32}> : () -> ",
			mlirString(operation.Decimal.Coefficient.String()), mlirString(operation.Decimal.Lexeme), operation.Decimal.Scale)
		return e.finishResultOperation(operation)
	case semantic.OpConstString:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.const.string\"() <{value = %s}> : () -> ", mlirString(operation.String))
		return e.finishResultOperation(operation)
	case semantic.OpStorageDeclare:
		storage, ok := storages[operation.Storage]
		if !ok {
			return fmt.Errorf("missing storage %d", operation.Storage)
		}
		elementType, err := e.typeText(storage.Type)
		if err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "%s = \"sec.storage.declare\"() {sec.mutable = %t, sec.source_name = %s, sec.storage_class = %s, sec.storage_id = %d : i32",
			storageName(storage.ID), storage.Mutable, mlirString(storage.Name), mlirString(string(storage.Class)), storage.ID)
		if scalarKind, ok := e.storageScalarKind(storage.Type); ok {
			fmt.Fprintf(&e.out, ", sec.scalar_kind = %s", mlirString(scalarKind))
		}
		if storage.AddressTaken {
			e.out.WriteString(", sec.address_taken = true")
		}
		if storage.DeferInstance {
			// Each declaration is an instance a loop defer keeps (defer.md § 13).
			e.out.WriteString(", sec.defer_instance = true")
		}
		if storage.Name == "" {
			// A compiler-materialized storage (MD-076 temporary) has no
			// source binding; its name is never fabricated (MD-084 § 5(4)).
			e.out.WriteString(", sec.synthesized = true")
		}
		fmt.Fprintf(&e.out, "} : () -> !sec.storage<%s>", elementType)
	case semantic.OpStorageInit, semantic.OpStorageStore:
		storage, ok := storages[operation.Storage]
		if !ok || len(operation.Operands) != 1 {
			return fmt.Errorf("invalid %s storage operands", operation.Kind)
		}
		elementType, err := e.typeText(storage.Type)
		if err != nil {
			return err
		}
		name := "sec.storage.init"
		if operation.Kind == semantic.OpStorageStore {
			name = "sec.storage.store"
		}
		fmt.Fprintf(&e.out, "\"%s\"(%s, %s) : (!sec.storage<%s>, %s) -> ()", name, storageName(storage.ID), valueName(operation.Operands[0]), elementType, elementType)
	case semantic.OpStorageInitEmpty, semantic.OpStorageIsEmpty:
		// The compiler-known empty union state exists from schema 13
		// (default_values.md § 33(4)–(5)).
		if e.schemaVersion < 13 {
			return &UnsupportedLoweringError{Feature: "empty union state requires schema 13"}
		}
		storage, ok := storages[operation.Storage]
		if !ok {
			return fmt.Errorf("missing storage %d", operation.Storage)
		}
		elementType, err := e.typeText(storage.Type)
		if err != nil {
			return err
		}
		if operation.Kind == semantic.OpStorageInitEmpty {
			fmt.Fprintf(&e.out, "\"sec.storage.init_empty\"(%s) : (!sec.storage<%s>) -> ()", storageName(storage.ID), elementType)
			break
		}
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.storage.is_empty\"(%s) : (!sec.storage<%s>) -> i1", storageName(storage.ID), elementType)
	case semantic.OpStorageLoad:
		storage, ok := storages[operation.Storage]
		if !ok {
			return fmt.Errorf("missing storage %d", operation.Storage)
		}
		if err := e.emitResult(operation); err != nil {
			return err
		}
		elementType, err := e.typeText(storage.Type)
		if err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.storage.load\"(%s) : (!sec.storage<%s>) -> %s", storageName(storage.ID), elementType, elementType)
	case semantic.OpDirectCall, semantic.OpForeignCall:
		if err := e.emitOptionalResult(operation); err != nil {
			return err
		}
		callName := "sec.call.direct"
		if operation.Kind == semantic.OpForeignCall {
			callName = "sec.call.foreign"
		}
		target, ok := e.functions[operation.Callee]
		if !ok {
			return fmt.Errorf("missing symbol for callee %s", operation.Callee)
		}
		fmt.Fprintf(&e.out, "\"%s\"(", callName)
		for index, operand := range operation.Operands {
			if index > 0 {
				e.out.WriteString(", ")
			}
			e.out.WriteString(valueName(operand))
		}
		fmt.Fprintf(&e.out, ") <{callee = @%s}> {sec.argument_actions = [", target)
		for index, action := range operation.ArgumentActions {
			if index > 0 {
				e.out.WriteString(", ")
			}
			e.out.WriteString(mlirString(string(action)))
		}
		e.out.WriteByte(']')
		if reference := e.callABIReference(operation.CallABI); reference != "" {
			e.out.WriteString(", " + reference)
		}
		if len(operation.PreservedArenas) != 0 {
			fmt.Fprintf(&e.out, ", sec.preserved_arenas = array<i32: %s>", strings.Trim(strings.ReplaceAll(fmt.Sprint(operation.PreservedArenas), " ", ", "), "[]"))
		}
		if action := e.sensitiveAction(operation.Results); action != "" {
			fmt.Fprintf(&e.out, ", sec.result_action = %s", mlirString(action))
		}
		if property := operation.Property; property != nil {
			// semantic_ir.md § 26: the accessor call keeps its property operation.
			fmt.Fprintf(&e.out, ", sec.property = {kind = %s, name = %s, owner = %s, static = %t}", mlirString(string(property.Kind)), mlirString(property.Name), mlirString(property.Owner), property.Static)
		}
		if operation.Reference != nil {
			if err := validateReferenceFacts(operation.Reference, function.ID); err != nil {
				return err
			}
			fmt.Fprintf(&e.out, ", %s", referenceDictionary(operation.Reference))
		}
		e.out.WriteString("} : (")
		if err := e.emitOperandTypes(operation.Operands, values); err != nil {
			return err
		}
		e.out.WriteString(") -> ")
		if err := e.emitResultTypes(operation.Results); err != nil {
			return err
		}
	case semantic.OpStaticLoad:
		if err := e.emitResults(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.static.load\"() <{global = @%s}> : () -> ", e.staticSymbol(operation.Static))
		if err := e.emitResultTypes(operation.Results); err != nil {
			return err
		}
	case semantic.OpStaticStore:
		fmt.Fprintf(&e.out, "\"sec.static.store\"(%s) <{global = @%s}> : (", valueName(operation.Operands[0]), e.staticSymbol(operation.Static))
		if err := e.emitOperandTypes(operation.Operands, values); err != nil {
			return err
		}
		e.out.WriteString(") -> ()")
	case semantic.OpPanic:
		// semantic_ir.md §§ 55–57: the reason and static message survive to
		// the endpoint; lowering traps (MD-101).
		fmt.Fprintf(&e.out, "\"sec.fail.panic\"() <{")
		if operation.PanicHasMessage {
			fmt.Fprintf(&e.out, "message = %s, ", mlirString(operation.PanicMessage))
		}
		fmt.Fprintf(&e.out, "reason = %s}> ", mlirString(operation.PanicReason))
		e.emitOperationAttributes(operation, false)
		e.out.WriteString(": () -> ()")
	case semantic.OpDiscardValue:
		// discard.md § 3: a trivially destructible value is consumed without
		// any machine instruction; destruction plans are not lowered yet.
		if !operation.DiscardTrivial {
			return &UnsupportedLoweringError{Feature: "discard of a value that needs destruction"}
		}
		return nil
	case semantic.OpUnreachable:
		fmt.Fprintf(&e.out, "\"sec.unreachable\"() <{reason = %s}> ", mlirString(operation.Reason))
		e.emitOperationAttributes(operation, true)
		e.out.WriteString(": () -> ()")
	case semantic.OpReturn:
		e.extraAttributes = nil
		if len(operation.Operands) == 1 {
			if action := e.sensitiveOperandAction(operation.Operands[0], values); action != "" {
				e.extraAttributes = []string{"sec.return_action = " + mlirString(action)}
			}
		}
		if len(e.extraAttributes) != 0 && operation.MatchID == 0 && operation.TryHandlerKind == "" {
			fmt.Fprintf(&e.out, "\"func.return\"(%s) {%s} : (", valueName(operation.Operands[0]), strings.Join(e.extraAttributes, ", "))
			e.extraAttributes = nil
			if err := e.emitOperandTypes(operation.Operands, values); err != nil {
				return err
			}
			e.out.WriteString(") -> ()")
			break
		}
		if operation.MatchID != 0 {
			e.out.WriteString("\"func.return\"(")
			if len(operation.Operands) == 1 {
				e.out.WriteString(valueName(operation.Operands[0]))
			}
			e.out.WriteString(") ")
			e.emitOperationAttributes(operation, false)
			e.out.WriteString(": (")
			if err := e.emitOperandTypes(operation.Operands, values); err != nil {
				return err
			}
			e.out.WriteString(") -> ()")
			break
		}
		if operation.TryHandlerKind != "" {
			e.out.WriteString("\"func.return\"(")
			if len(operation.Operands) == 1 {
				e.out.WriteString(valueName(operation.Operands[0]))
			}
			e.out.WriteString(") ")
			e.emitTryHandlerAttributes(operation)
			e.out.WriteString(": (")
			if err := e.emitOperandTypes(operation.Operands, values); err != nil {
				return err
			}
			e.out.WriteString(") -> ()")
			break
		}
		e.out.WriteString("return")
		if len(operation.Operands) == 1 {
			typeText, err := e.valueTypeText(operation.Operands[0], values)
			if err != nil {
				return err
			}
			fmt.Fprintf(&e.out, " %s : %s", valueName(operation.Operands[0]), typeText)
		}
	case semantic.OpBranch:
		if len(operation.Successors) != 1 {
			return fmt.Errorf("invalid branch successor count")
		}
		e.out.WriteString("cf.br ")
		if err := e.emitTarget(operation.Successors[0], values); err != nil {
			return err
		}
		e.out.WriteByte(' ')
		e.extraAttributes = e.successorActions(operation.Successors, values)
		e.emitOperationAttributes(operation, false)
	case semantic.OpCondBranch:
		if len(operation.Operands) != 1 || len(operation.Successors) != 2 {
			return fmt.Errorf("invalid conditional branch")
		}
		fmt.Fprintf(&e.out, "cf.cond_br %s, ", valueName(operation.Operands[0]))
		if err := e.emitTarget(operation.Successors[0], values); err != nil {
			return err
		}
		e.out.WriteString(", ")
		if err := e.emitTarget(operation.Successors[1], values); err != nil {
			return err
		}
		e.out.WriteByte(' ')
		e.extraAttributes = e.successorActions(operation.Successors, values)
		e.emitOperationAttributes(operation, false)
	case semantic.OpIntUnaryPlus:
		return e.emitSemanticIntegerOperation(operation, "sec.int.unary_plus", "", "", values)
	case semantic.OpIntNegChecked:
		return e.emitSemanticIntegerOperation(operation, "sec.int.neg_checked", "", "", values)
	case semantic.OpIntBitNot:
		return e.emitSemanticIntegerOperation(operation, "sec.int.bit_not", "", "", values)
	case semantic.OpCallableFunction, semantic.OpCallableClosure, semantic.OpCallableCapture, semantic.OpCallableStrengthen:
		return e.emitCallableValue(function.ID, operation, values)
	case semantic.OpCallbackAddress:
		return e.emitCallbackAddress(operation, values)
	case semantic.OpVarArgPromote:
		if err := e.emitResults(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.abi.vararg_promote\"(%s) <{ordinal = %d : i32, promotion = %s}> : (", valueName(operation.Operands[0]), operation.VarArg, mlirString(operation.Promotion))
		if err := e.emitOperandTypes(operation.Operands, values); err != nil {
			return err
		}
		e.out.WriteString(") -> ")
		if err := e.emitResultTypes(operation.Results); err != nil {
			return err
		}
		e.emitLocation(operation.Location)
		e.out.WriteByte('\n')
		return nil
	case semantic.OpNumericConvertExact:
		return e.emitSemanticIntegerOperation(operation, "sec.numeric.convert_exact", "", "", values)
	case semantic.OpNamedConvert:
		return e.emitNamedConvert(operation, values)
	case semantic.OpNamedConstructValidated:
		return e.emitValidatedNamed(operation, values)
	case semantic.OpContractCheck:
		return e.emitContractCheck(operation, values)
	case semantic.OpFloatToBool:
		return e.emitSemanticIntegerOperation(operation, "sec.float.to_bool", "", "", values)
	case semantic.OpIntBinaryChecked:
		return e.emitSemanticIntegerOperation(operation, "sec.int.binary_checked", "kind", string(operation.IntegerBinary), values)
	case semantic.OpDecimalBinaryChecked, semantic.OpDecimalNegChecked:
		return e.emitDecimalOperation(operation, values)
	case semantic.OpDecimalCompare:
		if operation.DecimalIntegerOperand != 0 {
			return e.emitDecimalIntegerCompare(operation, values)
		}
		return e.emitSemanticIntegerOperation(operation, "sec.decimal.cmp", "predicate", string(operation.IntegerCompare), values)
	case semantic.OpDecimalWiden:
		return e.emitSemanticIntegerOperation(operation, "sec.decimal.widen", "", "", values)
	case semantic.OpDecimalScale:
		return e.emitSemanticIntegerOperation(operation, "sec.decimal.scale", "", "", values)
	case semantic.OpDecimalRescale:
		return e.emitSemanticIntegerOperation(operation, "sec.decimal.rescale", "", "", values)
	case semantic.OpDecimalAbs:
		return e.emitSemanticIntegerOperation(operation, "sec.decimal.abs", "", "", values)
	case semantic.OpDecimalRoundTo:
		return e.emitSemanticIntegerOperation(operation, "sec.decimal.round_to", "mode", operation.RoundingMode, values)
	case semantic.OpDecimalIntegral:
		return e.emitSemanticIntegerOperation(operation, "sec.decimal.integral", "mode", operation.RoundingMode, values)
	case semantic.OpDecimalNormalize:
		return e.emitSemanticIntegerOperation(operation, "sec.decimal.normalize", "", "", values)
	case semantic.OpIntBitwise:
		return e.emitSemanticIntegerOperation(operation, "sec.int.bitwise", "kind", string(operation.IntegerBitwise), values)
	case semantic.OpIntShiftChecked:
		return e.emitSemanticIntegerOperation(operation, "sec.int.shift_checked", "kind", string(operation.IntegerShift), values)
	case semantic.OpIntCompare:
		return e.emitSemanticIntegerOperation(operation, "sec.int.cmp", "predicate", string(operation.IntegerCompare), values)
	case semantic.OpFloatNeg:
		return e.emitSemanticIntegerOperation(operation, "sec.float.neg", "", "", values)
	case semantic.OpFloatBinary:
		return e.emitSemanticIntegerOperation(operation, "sec.float.binary", "kind", string(operation.FloatBinary), values)
	case semantic.OpFloatCompare:
		return e.emitSemanticIntegerOperation(operation, "sec.float.cmp", "predicate", string(operation.IntegerCompare), values)
	case semantic.OpFloatClampChecked:
		return e.emitSemanticIntegerOperation(operation, "sec.float.clamp_checked", "", "", values)
	case semantic.OpClockReadUTC:
		return e.emitSemanticIntegerOperation(operation, "sec.clock.read_utc", "", "", values)
	case semantic.OpDecimalToInteger, semantic.OpDecimalToFloat, semantic.OpDecimalConvert:
		return e.emitCheckedNumericConversion(operation, values)
	case semantic.OpUnitConvert, semantic.OpUnitToInteger, semantic.OpUnitRound:
		return e.emitUnitConversion(operation, values)
	case semantic.OpNumericConvertChecked:
		if len(operation.ConversionFailures) != 0 {
			return e.emitCheckedNumericConversion(operation, values)
		}
		return e.emitSemanticIntegerOperation(operation, "sec.numeric.convert_checked", "failure", operation.ConversionFailure, values)
	case semantic.OpFloatAbs:
		return e.emitSemanticIntegerOperation(operation, "sec.float.abs", "", "", values)
	case semantic.OpFloatMinimum:
		return e.emitSemanticIntegerOperation(operation, "sec.float.minimum", "", "", values)
	case semantic.OpFloatMaximum:
		return e.emitSemanticIntegerOperation(operation, "sec.float.maximum", "", "", values)
	case semantic.OpFloatClassify:
		return e.emitSemanticIntegerOperation(operation, "sec.float.classify", "kind", operation.FloatCore, values)
	case semantic.OpFloatRound:
		return e.emitSemanticIntegerOperation(operation, "sec.float.round", "kind", operation.FloatCore, values)
	case semantic.OpFloatProperty:
		return e.emitSemanticIntegerOperation(operation, "sec.float.property", "kind", operation.FloatCore, values)
	case semantic.OpArithmeticFailure:
		if len(operation.Operands) != 1 {
			return fmt.Errorf("invalid arithmetic failure operand")
		}
		typeText, err := e.valueTypeText(operation.Operands[0], values)
		if err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.fail.arithmetic\"(%s) {sec.operator = %s} : (%s) -> ()", valueName(operation.Operands[0]), mlirString(operation.Operator), typeText)
	case semantic.OpArithmeticFailureReasonConstant:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.arithmetic_failure_reason.constant\"() <{value = %s}> : () -> ", mlirString(string(operation.FailureReason)))
		return e.finishResultOperation(operation)
	case semantic.OpArithmeticErrorFromReason:
		return e.emitUnarySemanticOperation(operation, "sec.arithmetic_error.from_reason", values)
	case semantic.OpResultOk:
		return e.emitResultConstructor(operation, "sec.result.ok", values)
	case semantic.OpResultErr:
		return e.emitResultConstructor(operation, "sec.result.err", values)
	case semantic.OpResultIsErr:
		return e.emitUnarySemanticOperation(operation, "sec.result.is_err", values)
	case semantic.OpResultUnwrapOk:
		return e.emitUnarySemanticOperation(operation, "sec.result.unwrap_ok", values)
	case semantic.OpResultUnwrapErr:
		return e.emitUnarySemanticOperation(operation, "sec.result.unwrap_err", values)
	case semantic.OpCoreErrorIsVariant:
		return e.emitCoreErrorIsVariant(operation, values)
	case semantic.OpEnumConstant:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.enum.constant\"() <{caseOrdinal = %d : i32}> ", operation.EnumCase)
		e.emitOperationAttributes(operation, false)
		e.out.WriteString(": () -> ")
		return e.finishResultOperation(operation)
	case semantic.OpEnumIsDeclared:
		// enum_type names the closed enum whose value classes are tested.
		enumType, err := e.typeText(operation.EnumType)
		if err != nil {
			return err
		}
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.enum.is_declared\"(%s) <{enum_type = %s}> ", valueName(operation.Operands[0]), enumType)
		return e.finishTypedOperation(operation, values)
	case semantic.OpEnumFromInteger:
		return e.emitUnarySemanticOperation(operation, "sec.enum.from_integer", values)
	case semantic.OpEnumToInteger:
		return e.emitUnarySemanticOperation(operation, "sec.enum.to_integer", values)
	case semantic.OpEnumFromString:
		if len(operation.ProvenStrings) != 0 && len(operation.Operands) == 1 && len(operation.Results) == 1 {
			if err := e.emitResult(operation); err != nil {
				return err
			}
			fmt.Fprintf(&e.out, "\"sec.enum.from_string\"(%s) <{proven = %s}> ", valueName(operation.Operands[0]), mlirStringList(operation.ProvenStrings))
			return e.finishTypedOperation(operation, values)
		}
		return e.emitUnarySemanticOperation(operation, "sec.enum.from_string", values)
	case semantic.OpEnumToString:
		return e.emitUnarySemanticOperation(operation, "sec.enum.to_string", values)
	case semantic.OpEnumCompare:
		return e.emitSemanticIntegerOperation(operation, "sec.enum.cmp", "predicate", string(operation.IntegerCompare), values)
	case semantic.OpUnionConstruct:
		return e.emitUnionConstruct(operation, values)
	case semantic.OpUnionIsVariant:
		return e.emitUnionUnary(operation, "sec.union.is_variant", values)
	case semantic.OpUnionUnwrapPayload:
		return e.emitUnionUnwrap(operation, "sec.union.unwrap_payload", values)
	case semantic.OpUnionUnwrapField:
		return e.emitUnionUnwrap(operation, "sec.union.unwrap_field", values)
	case semantic.OpStructConstruct:
		return e.emitStructConstruct(operation, values)
	case semantic.OpForeignUnionConstruct:
		return e.emitForeignUnionConstruct(operation, values)
	case semantic.OpStructSpreadFields:
		return e.emitStructSpreadFields(operation, values)
	case semantic.OpStructExtractField:
		return e.emitStructExtract(operation, values)
	case semantic.OpStructReplaceField:
		return e.emitStructReplaceField(operation, values)
	case semantic.OpArrayConstruct:
		return e.emitArrayConstruct(operation, values)
	case semantic.OpArrayFill:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.array.fill\"(%s) : (", valueName(operation.Operands[0]))
		if err := e.emitOperandTypes(operation.Operands, values); err != nil {
			return err
		}
		e.out.WriteString(") -> ")
		return e.finishResultOperation(operation)
	case semantic.OpArrayDefaultEach:
		if e.schemaVersion < 15 {
			return &UnsupportedLoweringError{Feature: "fresh Arena array defaults require schema 15"}
		}
		if err := e.emitResult(operation); err != nil {
			return err
		}
		fmt.Fprintf(&e.out, "\"sec.array.default_each\"() <{callee = @%s}> : () -> ", e.functions[operation.Callee])
		return e.finishResultOperation(operation)
	case semantic.OpArrayDefault:
		if err := e.emitResult(operation); err != nil {
			return err
		}
		if len(operation.Operands) == 1 {
			// The template form: the consumed element default every element
			// is constructed from (P14 § 25; P17 § 65).
			fmt.Fprintf(&e.out, "\"sec.array.default\"(%s) : (", valueName(operation.Operands[0]))
			if err := e.emitOperandTypes(operation.Operands, values); err != nil {
				return err
			}
			e.out.WriteString(") -> ")
			return e.finishResultOperation(operation)
		}
		e.out.WriteString("\"sec.array.default\"() : () -> ")
		return e.finishResultOperation(operation)
	case semantic.OpArrayLength:
		return e.emitUnarySemanticOperation(operation, "sec.array.len", values)
	case semantic.OpArrayIndexInBounds:
		return e.emitArrayIndexInBounds(operation, values)
	case semantic.OpArrayExtract:
		return e.emitArrayExtract(operation, values)
	case semantic.OpArrayReplace:
		return e.emitArrayReplace(operation, values)
	case semantic.OpBoundsFailure:
		fmt.Fprintf(&e.out, "\"sec.fail.bounds\"() {operation = %s} : () -> ()", mlirString(operation.ArrayOperation))
	case semantic.OpStringByteLength, semantic.OpStringEquals, semantic.OpStringCompare,
		semantic.OpStringStartsWith, semantic.OpStringEndsWith, semantic.OpStringContains,
		semantic.OpStringIndexOf, semantic.OpStringLastIndexOf, semantic.OpStringByteAt, semantic.OpStringDecodeNext,
		semantic.OpStringSubrangeUnchecked:
		return e.emitStringValue(operation, values)
	case semantic.OpInlineAsm:
		return e.emitInlineAsm(function, operation, values)
	case semantic.OpStringDataPointer:
		return e.emitUnarySemanticOperation(operation, "sec.string.data_ptr", values)
	case semantic.OpStorageAddress:
		if err := e.emitStorageAddress(operation, storages); err != nil {
			return err
		}
	case semantic.OpRawPointerToUint:
		return e.emitUnarySemanticOperation(operation, "sec.raw_ptr.to_uint", values)
	case semantic.OpRawPointerCompare:
		return e.emitRawPointerCompare(operation, values)
	case semantic.OpRawPointerRead, semantic.OpRawPointerWrite, semantic.OpRawPointerOffset,
		semantic.OpRawPointerAddBytes, semantic.OpRawPointerDifference, semantic.OpRawPointerFromUint, semantic.OpRawPointerNull,
		semantic.OpRawPointerFromPlace, semantic.OpRawPointerField, semantic.OpRawPointerElement:
		return e.emitRawPointerAccess(operation, values)
	case semantic.OpStringMaterialize:
		return e.emitStringMaterialize(function, operation, values)
	case semantic.OpStringRuneLength:
		if e.isStringValueOperand(operation, values) {
			return e.emitStringValue(operation, values)
		}
		return e.emitSlice(function, operation, values)
	case semantic.OpSliceRangeNormalize, semantic.OpSliceRangeCheck,
		semantic.OpSliceBorrowShared, semantic.OpSliceBorrowMutable,
		semantic.OpSliceReborrowShared, semantic.OpSliceReborrowMutable,
		semantic.OpSliceCopyShared, semantic.OpSliceMoveMutable,
		semantic.OpSliceLength, semantic.OpSliceDataPointer, semantic.OpSliceFill, semantic.OpSliceIndexInBounds, semantic.OpSliceElementPlace,
		semantic.OpStringViewBorrow, semantic.OpStringViewDecodeNext, semantic.OpStringViewByteLength, semantic.OpStringViewText:
		return e.emitSlice(function, operation, values)
	case semantic.OpPlaceValueRoot, semantic.OpPlaceStorageRoot, semantic.OpPlaceStaticRoot, semantic.OpPlaceField,
		semantic.OpPlaceArrayIndexInBounds, semantic.OpPlaceArrayElement, semantic.OpPlaceUnionPayload,
		semantic.OpReferenceDerefPlace, semantic.OpPlaceRead, semantic.OpPlaceWrite, semantic.OpReferenceBorrowShared,
		semantic.OpReferenceBorrowMutable, semantic.OpReferenceCopyShared, semantic.OpReferenceMove,
		semantic.OpReferenceReborrowShared, semantic.OpReferenceReborrowMutable, semantic.OpReferenceFromRaw, semantic.OpReferenceIsValid,
		semantic.OpInterfaceView, semantic.OpInterfaceUpcast,
		semantic.OpReferenceGenerationFailure, semantic.OpReferenceEndBorrow, semantic.OpReferenceCompare:
		return e.emitPlaceReference(function, operation, values, storages)
	case semantic.OpOwnCopy, semantic.OpOwnMove, semantic.OpOwnCopyFromPlace,
		semantic.OpOwnMoveFromPlace, semantic.OpOwnInitializePlace, semantic.OpOwnReplacePlace, semantic.OpOwnDiscard,
		semantic.OpOwnDestroyValue, semantic.OpOwnDestroyPlace, semantic.OpOwnIsAvailable,
		semantic.OpCleanupTrackOwned, semantic.OpCleanupCancel, semantic.OpCleanupRestore, semantic.OpCleanupDeferRegister,
		semantic.OpCleanupDeferYield, semantic.OpCleanupRunScope, semantic.OpCleanupRunFunction:
		return e.emitOwnership(function, operation, values, storages)
	case semantic.OpDynamicArrayEmpty, semantic.OpDynamicArrayAllocate, semantic.OpDynamicArrayLength,
		semantic.OpDynamicArrayHasBacking, semantic.OpDynamicArrayHasCapacity, semantic.OpDynamicArrayIndexInBounds,
		semantic.OpDynamicArrayElementPlace, semantic.OpDynamicArrayAppendPrepared, semantic.OpDynamicArrayAppendRangePrepared, semantic.OpDynamicArrayGrowBacking,
		semantic.OpDynamicArrayClear, semantic.OpDynamicArrayRemoveAt, semantic.OpDynamicArrayMoveLast, semantic.OpDynamicArrayPayloadSize, semantic.OpDynamicArrayCapacity, semantic.OpDynamicArrayDataPointer,
		semantic.OpStorageEstablishDomain, semantic.OpStorageAdvanceEpoch, semantic.OpStorageEndDomain, semantic.OpStorageReclaim:
		return e.emitDynamicArray(function, operation, values)
	case semantic.OpArenaCreateBorrowed, semantic.OpArenaCreateDefault, semantic.OpArenaCreateOwnedFixed, semantic.OpArenaCreateGrowable,
		semantic.OpArenaNew, semantic.OpArenaAlloc, semantic.OpArenaReset, semantic.OpArenaRelease, semantic.OpArenaDestroy, semantic.OpArenaHasResetHeadroom,
		semantic.OpAllocationContextFromArena, semantic.OpAllocationContextTarget, semantic.OpAllocationContextCompilerLocal, semantic.OpAllocationContextAbsent:
		return e.emitArena(function, operation, values)
	default:
		return &UnsupportedLoweringError{Feature: string(operation.Kind), Function: function.ID}
	}
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

// The fixed-array helpers below implement the schema-v10 operation mapping
// without expanding aggregate values or selecting physical array layout.
//
// Rules:
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v10.md — sections 2-13
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v10.md — sections 7-21
func (e *emitter) emitArrayConstruct(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if err := e.emitResult(operation); err != nil {
		return err
	}
	e.out.WriteString("\"sec.array.construct\"(")
	for index, operand := range operation.Operands {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(valueName(operand))
	}
	e.out.WriteString(") <{segment_actions = [")
	for index, action := range operation.ArrayActions {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(string(action)))
	}
	e.out.WriteString("], segment_kinds = [")
	for index, kind := range operation.ArraySegmentKinds {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(string(kind)))
	}
	e.out.WriteString("], segment_lengths = [")
	for index, length := range operation.ArraySegmentLengths {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(length))
	}
	e.out.WriteString("]}> : (")
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
}

func (e *emitter) emitArrayIndexInBounds(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if err := e.emitResult(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.array.index_in_bounds\"(%s, %s) <{index_signed = %t}> : (", valueName(operation.Operands[0]), valueName(operation.Operands[1]), operation.ArrayIndexSigned)
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
}

func (e *emitter) emitArrayExtract(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if err := e.emitResult(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.array.extract\"(%s, %s) <{action = %s, bounds_kind = %s, bounds_proof = %s}> : (",
		valueName(operation.Operands[0]), valueName(operation.Operands[1]), mlirString(string(operation.ArrayActions[0])),
		mlirString(string(operation.ArrayCheckKind)), mlirString(string(operation.ArrayProofKind)))
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
}

func (e *emitter) emitArrayReplace(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if err := e.emitResult(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.array.replace\"(%s, %s, %s) <{bounds_kind = %s, bounds_proof = %s}> : (",
		valueName(operation.Operands[0]), valueName(operation.Operands[1]), valueName(operation.Operands[2]),
		mlirString(string(operation.ArrayCheckKind)), mlirString(string(operation.ArrayProofKind)))
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
}

// The four helpers below implement the schema-v9 struct operations specified
// by rules/mlir/dialect-versions/sec_mlir_dialect_v9.md sections 7-13.
func (e *emitter) emitStructConstruct(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Results) != 1 || len(operation.StructOrigins) != len(operation.Operands) || len(operation.StructActions) != len(operation.Operands) {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	e.out.WriteString("\"sec.struct.construct\"(")
	for index, operand := range operation.Operands {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(valueName(operand))
	}
	e.out.WriteString(") <{field_actions = [")
	for index, action := range operation.StructActions {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(string(action)))
	}
	e.out.WriteString("], field_origins = [")
	for index, origin := range operation.StructOrigins {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(string(origin)))
	}
	e.out.WriteString("]}> : (")
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
}

func (e *emitter) emitStructSpreadFields(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 1 || len(operation.Results) != len(operation.StructActions) {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResults(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.struct.spread_fields\"(%s) <{actions = [", valueName(operation.Operands[0]))
	for index, action := range operation.StructActions {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(string(action)))
	}
	e.out.WriteString("]}> : (")
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	if err := e.emitResultTypes(operation.Results); err != nil {
		return err
	}
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

func (e *emitter) emitStructExtract(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 1 || len(operation.Results) != 1 || len(operation.StructActions) != 1 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.struct.extract\"(%s) <{action = %s, field = %d : i32}> : (", valueName(operation.Operands[0]), mlirString(string(operation.StructActions[0])), operation.StructField)
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
}

func (e *emitter) emitStructReplaceField(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 2 || len(operation.Results) != 1 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.struct.replace_field\"(%s, %s) <{field = %d : i32}> : (", valueName(operation.Operands[0]), valueName(operation.Operands[1]), operation.StructField)
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
}

func (e *emitter) emitUnionConstruct(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Results) != 1 || len(operation.PayloadActions) != len(operation.Operands) {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	e.out.WriteString("\"sec.union.construct\"(")
	for index, operand := range operation.Operands {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(valueName(operand))
	}
	fmt.Fprintf(&e.out, ") <{fieldNames = [")
	for index, field := range operation.UnionFields {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(field))
	}
	e.out.WriteString("], payloadActions = [")
	for index, action := range operation.PayloadActions {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(mlirString(string(action)))
	}
	fmt.Fprintf(&e.out, "], variant = %d : i32}> : (", operation.UnionVariant)
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	return e.finishResultOperation(operation)
}

func (e *emitter) emitUnionUnary(operation semantic.Operation, name string, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 1 || len(operation.Results) != 1 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	operandType, err := e.valueTypeText(operation.Operands[0], values)
	if err != nil {
		return err
	}
	resultType, err := e.typeText(operation.Results[0].Type)
	if err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"%s\"(%s) <{variant = %d : i32}> ", name, valueName(operation.Operands[0]), operation.UnionVariant)
	e.emitOperationAttributes(operation, false)
	fmt.Fprintf(&e.out, ": (%s) -> %s", operandType, resultType)
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

func (e *emitter) emitUnionUnwrap(operation semantic.Operation, name string, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 1 || len(operation.Results) != 1 || len(operation.PayloadActions) != 1 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	operandType, err := e.valueTypeText(operation.Operands[0], values)
	if err != nil {
		return err
	}
	resultType, err := e.typeText(operation.Results[0].Type)
	if err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"%s\"(%s) <{", name, valueName(operation.Operands[0]))
	if operation.Kind == semantic.OpUnionUnwrapField {
		fmt.Fprintf(&e.out, "field = %s, ", mlirString(operation.UnionField))
	}
	fmt.Fprintf(&e.out, "payloadAction = %s, variant = %d : i32}> ", mlirString(string(operation.PayloadActions[0])), operation.UnionVariant)
	e.emitOperationAttributes(operation, false)
	fmt.Fprintf(&e.out, ": (%s) -> %s", operandType, resultType)
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

func (e *emitter) emitCoreErrorIsVariant(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 1 || len(operation.Results) != 1 || operation.Variant == "" {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	operandType, err := e.valueTypeText(operation.Operands[0], values)
	if err != nil {
		return err
	}
	resultType, err := e.typeText(operation.Results[0].Type)
	if err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.core_error.is_variant\"(%s) <{variant = %s}> ", valueName(operation.Operands[0]), mlirString(operation.Variant))
	e.emitTryHandlerAttributes(operation)
	fmt.Fprintf(&e.out, ": (%s) -> %s", operandType, resultType)
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

func (e *emitter) emitTryHandlerAttributes(operation semantic.Operation) {
	if operation.TryHandlerKind == "" {
		e.extraAttributes = nil
		return
	}
	fmt.Fprintf(&e.out, "{sec.try_handler_kind = %s, sec.try_handler_index = %d : i32", mlirString(string(operation.TryHandlerKind)), operation.TryHandlerIndex)
	if operation.TryHandlerExhaustive {
		e.out.WriteString(", sec.try_handler_exhaustive = true")
	}
	if operation.TryHandlerGuarded {
		e.out.WriteString(", sec.try_handler_guarded = true")
	}
	if operation.TryResidualPropagates {
		e.out.WriteString(", sec.try_handler_residual = true")
	}
	if operation.Variant != "" {
		fmt.Fprintf(&e.out, ", sec.try_handler_variant = %s", mlirString(operation.Variant))
	}
	for _, attribute := range e.extraAttributes {
		e.out.WriteString(", " + attribute)
	}
	e.extraAttributes = nil
	e.out.WriteString("} ")
}

// sensitiveAction is the ownership action of an operation's single result when
// that result is ownership-sensitive on schema 13, and "" otherwise.
func (e *emitter) sensitiveAction(results []semantic.Value) string {
	if e.schemaVersion < 13 || len(results) != 1 {
		return ""
	}
	if action := semantic.OwnershipActionOf(e.module, results[0].Type); action != "copy" {
		return action
	}
	return ""
}

func (e *emitter) sensitiveOperandAction(id semantic.ValueID, values map[semantic.ValueID]semantic.Value) string {
	value, known := values[id]
	if e.schemaVersion < 13 || !known {
		return ""
	}
	if action := semantic.OwnershipActionOf(e.module, value.Type); action != "copy" {
		return action
	}
	return ""
}

// successorActions lists, per successor, the ownership action of each forwarded
// operand when any of them is ownership-sensitive (dialect v13 § 26).
func (e *emitter) successorActions(successors []semantic.BranchTarget, values map[semantic.ValueID]semantic.Value) []string {
	if e.schemaVersion < 13 {
		return nil
	}
	sensitive := false
	lists := make([]string, len(successors))
	for index, successor := range successors {
		actions := make([]string, len(successor.Arguments))
		for position, argument := range successor.Arguments {
			action := semantic.OwnershipActionOf(e.module, values[argument].Type)
			sensitive = sensitive || action != "copy"
			actions[position] = mlirString(action)
		}
		lists[index] = "[" + strings.Join(actions, ", ") + "]"
	}
	if !sensitive {
		return nil
	}
	return []string{"sec.successor_actions = [" + strings.Join(lists, ", ") + "]"}
}

func (e *emitter) emitUnarySemanticOperation(operation semantic.Operation, name string, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Operands) != 1 || len(operation.Results) != 1 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	operandType, err := e.valueTypeText(operation.Operands[0], values)
	if err != nil {
		return err
	}
	resultType, err := e.typeText(operation.Results[0].Type)
	if err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"%s\"(%s) ", name, valueName(operation.Operands[0]))
	e.emitOperationAttributes(operation, false)
	fmt.Fprintf(&e.out, ": (%s) -> %s", operandType, resultType)
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

func (e *emitter) emitResultConstructor(operation semantic.Operation, name string, values map[semantic.ValueID]semantic.Value) error {
	if len(operation.Results) != 1 || len(operation.Operands) > 1 {
		return fmt.Errorf("invalid %s", operation.Kind)
	}
	if err := e.emitResult(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"%s\"(", name)
	if len(operation.Operands) == 1 {
		e.out.WriteString(valueName(operation.Operands[0]))
	}
	e.out.WriteString(") : (")
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	resultType, err := e.typeText(operation.Results[0].Type)
	if err != nil {
		return err
	}
	e.out.WriteString(resultType)
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

func (e *emitter) emitSemanticIntegerOperation(operation semantic.Operation, name, attributeName, attributeValue string, values map[semantic.ValueID]semantic.Value) error {
	if err := e.emitResults(operation); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"%s\"(", name)
	for index, operand := range operation.Operands {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(valueName(operand))
	}
	e.out.WriteByte(')')
	if attributeName != "" {
		fmt.Fprintf(&e.out, " <{%s = %s}>", attributeName, mlirString(attributeValue))
	}
	if operation.TryHandlerKind != "" || operation.MatchID != 0 || operation.ConversionProof != nil || operation.FloatSemantics.SourceType != 0 || len(e.extraAttributes) != 0 {
		e.out.WriteByte(' ')
		e.emitOperationAttributes(operation, false)
	}
	e.out.WriteString(" : (")
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	if err := e.emitResultTypes(operation.Results); err != nil {
		return err
	}
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

func (e *emitter) emitResults(operation semantic.Operation) error {
	if len(operation.Results) == 0 {
		return fmt.Errorf("%s requires results", operation.Kind)
	}
	for index, result := range operation.Results {
		if index > 0 {
			e.out.WriteString(", ")
		}
		e.out.WriteString(valueName(result.ID))
	}
	e.out.WriteString(" = ")
	return nil
}

func (e *emitter) emitResult(operation semantic.Operation) error {
	if len(operation.Results) != 1 {
		return fmt.Errorf("%s requires one result", operation.Kind)
	}
	e.out.WriteString(valueName(operation.Results[0].ID))
	e.out.WriteString(" = ")
	return nil
}

func (e *emitter) emitOptionalResult(operation semantic.Operation) error {
	if len(operation.Results) > 1 {
		return &UnsupportedLoweringError{Feature: "multi-result call"}
	}
	if len(operation.Results) == 1 {
		return e.emitResult(operation)
	}
	return nil
}

func (e *emitter) finishResultOperation(operation semantic.Operation) error {
	typeText, err := e.typeText(operation.Results[0].Type)
	if err != nil {
		return err
	}
	e.out.WriteString(typeText)
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

func (e *emitter) emitOperandTypes(operands []semantic.ValueID, values map[semantic.ValueID]semantic.Value) error {
	for index, operand := range operands {
		if index > 0 {
			e.out.WriteString(", ")
		}
		typeText, err := e.valueTypeText(operand, values)
		if err != nil {
			return err
		}
		e.out.WriteString(typeText)
	}
	return nil
}

func (e *emitter) emitResultTypes(results []semantic.Value) error {
	if len(results) == 0 {
		e.out.WriteString("()")
		return nil
	}
	if len(results) == 1 {
		typeText, err := e.typeText(results[0].Type)
		if err != nil {
			return err
		}
		e.out.WriteString(typeText)
		return nil
	}
	e.out.WriteByte('(')
	for index, result := range results {
		if index > 0 {
			e.out.WriteString(", ")
		}
		typeText, err := e.typeText(result.Type)
		if err != nil {
			return err
		}
		e.out.WriteString(typeText)
	}
	e.out.WriteByte(')')
	return nil
}

func (e *emitter) valueTypeText(id semantic.ValueID, values map[semantic.ValueID]semantic.Value) (string, error) {
	value, ok := values[id]
	if !ok {
		return "", fmt.Errorf("missing value %d", id)
	}
	return e.typeText(value.Type)
}

// typeText preserves canonical semantic type identity in high-level MLIR;
// schema-12 slices retain their element/authority wrapper, never a descriptor.
// Rules: rules/mlir/sec_mlir_lowering.md — v12.1,22–24,29;
// rules/compiler/semantic_ir.md — §20.
func (e *emitter) typeText(id semantic.TypeID) (string, error) {
	if text, ok := e.types[id]; ok {
		return text, nil
	}
	if e.visiting[id] {
		return "", fmt.Errorf("cyclic Semantic IR type %d", id)
	}
	typeValue, ok := e.module.Types.Lookup(id)
	if !ok {
		return "", fmt.Errorf("missing Semantic IR type %d", id)
	}
	e.visiting[id] = true
	defer delete(e.visiting, id)
	var text string
	switch typeValue.Kind {
	case semantic.TypeNever:
		text = "!sec.never"
	case semantic.TypeBool:
		text = "i1"
	case semantic.TypeByte:
		text = "ui8"
	case semantic.TypeChar:
		text = "!sec.char"
	case semantic.TypeRune:
		text = "!sec.rune"
	case semantic.TypeString:
		text = "!sec.string"
	case semantic.TypeUnitDimension:
		text = "!sec.unit_dimension"
	case semantic.TypeRawPointer:
		// raw_pointers.md §§ 32-33: an unchecked address carrying its pointee
		// interpretation only; schema 20 is the first to admit it.
		if e.schemaVersion < 20 {
			return "", &UnsupportedLoweringError{Feature: "raw-pointer types require schema 20"}
		}
		// RawPtr[void] has no pointee interpretation (§ 3(3)).
		if e.isVoid(typeValue.Element) || e.selfPointers()[id] {
			text = "!sec.raw_ptr<none>"
			break
		}
		element, err := e.typeText(typeValue.Element)
		if err != nil {
			return "", err
		}
		text = "!sec.raw_ptr<" + element + ">"
	case semantic.TypeAtomic:
		if e.schemaVersion < atomicSchema {
			return "", &UnsupportedLoweringError{Feature: fmt.Sprintf("atomic objects require schema %d", atomicSchema)}
		}
		element, err := e.typeText(typeValue.Element)
		if err != nil {
			return "", err
		}
		text = "!sec.atomic<" + element + ">"
	case semantic.TypeCSignature:
		if e.schemaVersion < callABISchema {
			return "", &UnsupportedLoweringError{Feature: fmt.Sprintf("C function pointers require schema %d", callABISchema)}
		}
		text = "!sec.c_signature<" + mlirString(typeValue.Identity) + ">"
	case semantic.TypeCallable:
		if e.schemaVersion < callableSchema {
			return "", &UnsupportedLoweringError{Feature: fmt.Sprintf("function values require schema %d", callableSchema)}
		}
		text = "!sec.callable<" + mlirString(typeValue.Identity) + ">"
	case semantic.TypeInterface:
		if e.schemaVersion < interfaceSchema {
			return "", &UnsupportedLoweringError{Feature: fmt.Sprintf("interface views require schema %d", interfaceSchema)}
		}
		text = "!sec.interface<" + mlirString(typeValue.Identity) + ">"
	case semantic.TypeDynamicArray:
		if e.schemaVersion < 14 {
			return "", &UnsupportedLoweringError{Feature: "dynamic-array types require schema 14"}
		}
		element, err := e.typeText(typeValue.Element)
		if err != nil {
			return "", err
		}
		text = "!sec.dynamic_array<" + element + ">"
	case semantic.TypeArena, semantic.TypeAllocationContext:
		// P19 sections 105-107: one Arena type and the internal capability.
		if e.schemaVersion < 15 {
			return "", &UnsupportedLoweringError{Feature: "Arena and allocation-context types require schema 15"}
		}
		text = "!sec.arena"
		if typeValue.Kind == semantic.TypeAllocationContext {
			text = "!sec.alloc_context"
		}
	case semantic.TypeStringView:
		if e.schemaVersion < 12 {
			return "", &UnsupportedLoweringError{Feature: "StringView types require schema 12"}
		}
		text = "!sec.string_view"
	case semantic.TypeDecimal:
		text = "!sec.decimal"
	case semantic.TypeDecimal128:
		text = "!sec.decimal128"
	case semantic.TypeInt:
		if typeValue.TargetSize || typeValue.Name == "int" {
			text = "!sec.int"
		} else if validFixedIntegerWidth(typeValue.BitWidth) && typeValue.Signed {
			text = fmt.Sprintf("si%d", typeValue.BitWidth)
		}
	case semantic.TypeUint:
		if typeValue.TargetSize || typeValue.Name == "uint" {
			text = "!sec.uint"
		} else if validFixedIntegerWidth(typeValue.BitWidth) {
			text = fmt.Sprintf("ui%d", typeValue.BitWidth)
		}
	case semantic.TypeFloat:
		if typeValue.TargetSize || typeValue.Name == "float" {
			text = "!sec.float"
		} else if typeValue.BitWidth == 32 || typeValue.BitWidth == 64 {
			text = fmt.Sprintf("f%d", typeValue.BitWidth)
		} else if typeValue.BitWidth == 80 || typeValue.BitWidth == 128 {
			// C long double in x87 or binary128 (dialect v25 § 17).
			if e.schemaVersion < callableSchema {
				return "", &UnsupportedLoweringError{Feature: fmt.Sprintf("C long double requires schema %d", callableSchema)}
			}
			text = fmt.Sprintf("f%d", typeValue.BitWidth)
		}
	case semantic.TypeRegister:
		text = fmt.Sprintf("!sec.register<%s>", mlirString(typeValue.Identity))
	case semantic.TypeHardwareInstance:
		if register, ok := e.module.Types.Lookup(typeValue.Element); ok && register.Kind == semantic.TypeRegister {
			text = fmt.Sprintf("!sec.hw_instance<%s>", mlirString(register.Identity))
		}
	case semantic.TypeNamed:
		base, err := e.typeText(typeValue.Base)
		if err != nil {
			return "", err
		}
		text = fmt.Sprintf("!sec.named<%s, %s>", mlirString(typeValue.Identity), base)
	case semantic.TypeArithmeticFailureReason:
		text = "!sec.arithmetic_failure_reason"
	case semantic.TypeCoreError:
		text = fmt.Sprintf("!sec.core_error<%s>", mlirString(typeValue.Identity))
	case semantic.TypeResult:
		// Dialect v5 § 6: the void-success convention spells void as `none`.
		success := "none"
		if successType, ok := e.module.Types.Lookup(typeValue.Success); !ok || successType.Kind != semantic.TypeVoid {
			var err error
			if success, err = e.typeText(typeValue.Success); err != nil {
				return "", err
			}
		}
		failure, err := e.typeText(typeValue.Error)
		if err != nil {
			return "", err
		}
		text = fmt.Sprintf("!sec.result<%s, %s>", success, failure)
	case semantic.TypeEnum:
		definition, ok := e.enumDefinition(id)
		if !ok {
			return "", fmt.Errorf("missing enum definition for semantic type %d", id)
		}
		underlying, err := e.enumUnderlyingText(definition.Underlying)
		if err != nil {
			return "", err
		}
		var cases strings.Builder
		cases.WriteByte('[')
		for index, enumCase := range definition.Cases {
			if index > 0 {
				cases.WriteString(", ")
			}
			fmt.Fprintf(&cases, "#sec.enum_case<ordinal = %d, name = %s, value = %s>", enumCase.ID, mlirString(enumCase.Name), mlirString(enumCaseText(enumCase)))
		}
		cases.WriteByte(']')
		representation := string(definition.RepresentationKind)
		if definition.ForeignABI != "" {
			representation = "open-integer"
		}
		text = fmt.Sprintf("!sec.enum<identity = %s, underlying = %s, representation = %s, bitWidth = %d, cases = %s>", mlirString(typeValue.Identity), underlying, mlirString(representation), definition.BitWidth, cases.String())
	case semantic.TypeUnion:
		definition, ok := e.unionDefinition(id)
		if !ok {
			return "", fmt.Errorf("missing union definition for semantic type %d", id)
		}
		var arguments strings.Builder
		arguments.WriteByte('[')
		for index, argument := range definition.TypeArguments {
			if index > 0 {
				arguments.WriteString(", ")
			}
			argumentText, err := e.typeText(argument)
			if err != nil {
				return "", err
			}
			arguments.WriteString(argumentText)
		}
		arguments.WriteByte(']')
		variants, err := e.unionVariantsText(definition)
		if err != nil {
			return "", err
		}
		text = fmt.Sprintf("!sec.union<identity = %s, typeArguments = %s, variants = %s>", mlirString(typeValue.Identity), arguments.String(), variants)
	case semantic.TypeStruct:
		definition, ok := e.structDefinition(id)
		if !ok {
			return "", fmt.Errorf("missing struct definition for semantic type %d", id)
		}
		arguments, err := e.typeArgumentsText(definition.TypeArguments)
		if err != nil {
			return "", err
		}
		fields, err := e.structFieldsText(definition)
		if err != nil {
			return "", err
		}
		text = fmt.Sprintf("!sec.struct<identity = %s, typeArguments = %s, fields = %s>", mlirString(typeValue.Identity), arguments, fields)
	case semantic.TypeArray:
		if err := e.validateArrayLengthForPlan(typeValue.Length); err != nil {
			return "", err
		}
		element, err := e.typeText(typeValue.Element)
		if err != nil {
			return "", err
		}
		text = fmt.Sprintf("!sec.array<%s, %s>", element, mlirString(typeValue.Length))
	case semantic.TypePlace, semantic.TypeReference:
		placeReference, err := e.placeReferenceTypeText(typeValue)
		if err != nil {
			return "", err
		}
		text = placeReference
	case semantic.TypeSharedSlice, semantic.TypeMutableSlice:
		if e.schemaVersion < 12 {
			return "", &UnsupportedLoweringError{Feature: "slice types require schema 12"}
		}
		element, err := e.typeText(typeValue.Element)
		if err != nil {
			return "", err
		}
		name := "slice"
		if typeValue.Kind == semantic.TypeMutableSlice {
			name = "slice_mut"
		}
		text = fmt.Sprintf("!sec.%s<%s>", name, element)
	case semantic.TypeVoid:
		return "", fmt.Errorf("void has no MLIR value type")
	}
	if text == "" {
		return "", &UnsupportedLoweringError{Feature: "semantic type " + string(typeValue.Kind)}
	}
	e.types[id] = text
	return text, nil
}

// validateArrayLengthForPlan applies the schema-v10 CompilationPlan boundary
// without converting the canonical arbitrary-precision length to a host-sized
// integer.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 10 and 60
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v10.md — sections 1 and 15
func (e *emitter) validateArrayLengthForPlan(length string) error {
	value, ok := new(big.Int).SetString(length, 10)
	if !ok || value.Sign() < 0 {
		return fmt.Errorf("invalid fixed-array length %q", length)
	}
	maximum := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(e.plan.PointerWidthBits)), big.NewInt(1))
	if value.Cmp(maximum) > 0 {
		return fmt.Errorf("fixed-array length %s overflows target uint%d", length, e.plan.PointerWidthBits)
	}
	return nil
}

func (e *emitter) enumDefinition(id semantic.TypeID) (semantic.EnumDefinition, bool) {
	for _, definition := range e.module.Enums {
		if definition.TypeID == id {
			return definition, true
		}
	}
	return semantic.EnumDefinition{}, false
}

func (e *emitter) unionDefinition(id semantic.TypeID) (semantic.UnionDefinition, bool) {
	for _, definition := range e.module.Unions {
		if definition.TypeID == id {
			return definition, true
		}
	}
	return semantic.UnionDefinition{}, false
}

func (e *emitter) structDefinition(id semantic.TypeID) (semantic.StructDefinition, bool) {
	for _, definition := range e.module.Structs {
		if definition.TypeID == id {
			return definition, true
		}
	}
	return semantic.StructDefinition{}, false
}

func (e *emitter) typeArgumentsText(arguments []semantic.TypeID) (string, error) {
	var out strings.Builder
	out.WriteByte('[')
	for index, argument := range arguments {
		if index > 0 {
			out.WriteString(", ")
		}
		text, err := e.typeText(argument)
		if err != nil {
			return "", err
		}
		out.WriteString(text)
	}
	out.WriteByte(']')
	return out.String(), nil
}

// structFieldsText preserves declaration ordinals and open tag metadata per
// rules/mlir/dialect-versions/sec_mlir_dialect_v9.md sections 3, 4, and 25.
func (e *emitter) structFieldsText(definition semantic.StructDefinition) (string, error) {
	var out strings.Builder
	out.WriteByte('[')
	for index, field := range definition.Fields {
		if index > 0 {
			out.WriteString(", ")
		}
		typeText, err := e.typeText(field.Type)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "#sec.struct_field<ordinal = %d, name = %s, type = %s, tags = [", field.ID, mlirString(field.Name), typeText)
		for tagIndex, tag := range field.Tags {
			if tagIndex > 0 {
				out.WriteString(", ")
			}
			fmt.Fprintf(&out, "#sec.struct_tag<key = %s, value = %s>", mlirString(tag.Key), mlirString(tag.Value))
		}
		out.WriteString("]>")
	}
	out.WriteByte(']')
	return out.String(), nil
}

func (e *emitter) enumUnderlyingText(id semantic.TypeID) (string, error) {
	typ, ok := e.module.Types.Lookup(id)
	if !ok {
		return "", fmt.Errorf("missing enum underlying type %d", id)
	}
	if typ.Kind == semantic.TypeUint && typ.BitWidth >= 1 && typ.BitWidth <= 256 && !typ.TargetSize {
		return fmt.Sprintf("ui%d", typ.BitWidth), nil
	}
	return e.typeText(id)
}

func (e *emitter) unionVariantsText(definition semantic.UnionDefinition) (string, error) {
	var out strings.Builder
	out.WriteByte('[')
	for index, variant := range definition.Variants {
		if index > 0 {
			out.WriteString(", ")
		}
		fmt.Fprintf(&out, "#sec.union_variant<index = %d, name = %s, kind = %s", variant.Index, mlirString(variant.Name), mlirString(string(variant.Kind)))
		if variant.Payload != 0 {
			payload, err := e.typeText(variant.Payload)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, ", payload = %s", payload)
		}
		out.WriteString(", fields = [")
		for fieldIndex, field := range variant.PayloadFields {
			if fieldIndex > 0 {
				out.WriteString(", ")
			}
			fieldType, err := e.typeText(field.Type)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "#sec.union_field<name = %s, type = %s>", mlirString(field.Name), fieldType)
		}
		out.WriteString("]>")
	}
	out.WriteByte(']')
	return out.String(), nil
}

func validFixedIntegerWidth(width uint16) bool {
	switch width {
	case 8, 16, 32, 64, 128, 256:
		return true
	default:
		return false
	}
}

func (e *emitter) scalarKind(id semantic.TypeID) (string, bool) {
	typeValue, ok := e.module.Types.Lookup(id)
	if !ok || typeValue.Kind == semantic.TypeNamed {
		return "", false
	}
	switch typeValue.Kind {
	case semantic.TypeBool:
		return "bool", true
	case semantic.TypeByte:
		return "byte", true
	case semantic.TypeChar:
		return "char", true
	case semantic.TypeRune:
		return "rune", true
	case semantic.TypeString:
		return "string", true
	case semantic.TypeDecimal:
		return "decimal", true
	case semantic.TypeDecimal128:
		return "decimal128", true
	case semantic.TypeFloat:
		return typeValue.Name, typeValue.Name == "float" || typeValue.Name == "float32" || typeValue.Name == "float64" || typeValue.Name == "c::float" || typeValue.Name == "c::double" || typeValue.Name == "c::long_double"
	case semantic.TypeInt, semantic.TypeUint:
		return typeValue.Name, typeValue.Name != ""
	default:
		return "", false
	}
}

func (e *emitter) isVoid(id semantic.TypeID) bool {
	typeValue, ok := e.module.Types.Lookup(id)
	return ok && typeValue.Kind == semantic.TypeVoid
}

func (e *emitter) emitLocation(location semantic.Location) {
	if location.Line <= 0 || location.Column <= 0 {
		e.out.WriteString(" loc(unknown)")
		return
	}
	fmt.Fprintf(&e.out, " loc(%s:%d:%d)", mlirString(location.File), location.Line, location.Column)
}

func collectValues(function *semantic.Function) map[semantic.ValueID]semantic.Value {
	values := map[semantic.ValueID]semantic.Value{}
	for _, parameter := range function.Parameters {
		values[parameter.Value.ID] = parameter.Value
	}
	var walk func([]*semantic.Block)
	walk = func(blocks []*semantic.Block) {
		for _, block := range blocks {
			for _, parameter := range block.Parameters {
				values[parameter.ID] = parameter
			}
			for _, operation := range block.Operations {
				for _, result := range operation.Results {
					values[result.ID] = result
				}
				if operation.Region != nil {
					walk(operation.Region.Blocks)
				}
			}
		}
	}
	walk(function.Blocks)
	return values
}

func orderedBlocks(function *semantic.Function) (*semantic.Block, []*semantic.Block, error) {
	var entry *semantic.Block
	for _, block := range function.Blocks {
		if block.ID == function.Entry {
			entry = block
			break
		}
	}
	if entry == nil {
		return nil, nil, fmt.Errorf("missing entry block %d", function.Entry)
	}
	ordered := []*semantic.Block{entry}
	for _, block := range function.Blocks {
		if block != entry {
			ordered = append(ordered, block)
		}
	}
	return entry, ordered, nil
}

func valueName(id semantic.ValueID) string {
	if id >= firstPointerView {
		return "%p" + strconv.FormatUint(uint64(id-firstPointerView), 10)
	}
	return "%v" + strconv.FormatUint(uint64(id), 10)
}

func storageName(id semantic.StorageID) string { return "%s" + strconv.FormatUint(uint64(id), 10) }

func mlirString(value string) string {
	var out strings.Builder
	out.WriteByte('"')
	for index := 0; index < len(value); index++ {
		current := value[index]
		if current >= 0x20 && current <= 0x7e && current != '"' && current != '\\' {
			out.WriteByte(current)
			continue
		}
		fmt.Fprintf(&out, "\\%02X", current)
	}
	out.WriteByte('"')
	return out.String()
}

// staticSymbol is the module-level symbol of one static storage location. A
// shared location has the same symbol in every module's object, derived from
// its canonical identity alone.
// Rules: rules/compiler/linking.md — §§ 9, 19, 24.
func (e *emitter) staticSymbol(id semantic.StaticID) string {
	for _, static := range e.module.Statics {
		if static.ID == id && static.Shared {
			return fmt.Sprintf("sec_shared_%x", sha256.Sum256([]byte(static.Name)))
		}
	}
	return fmt.Sprintf("sec_static_%d", id)
}

// emitStaticGlobal publishes one static-duration storage location with its
// exact compile-time initial value (semantic_ir.md § 28; static.md). It
// carries the explicit StaticID, and an address-taken static the marker its
// Place roots require (MD-116 §§ 2(4), 4(3)).
func (e *emitter) emitStaticGlobal(static semantic.Static) error {
	typ, err := e.typeText(static.Type)
	if err != nil {
		return err
	}
	var initial string
	components := ""
	switch {
	case static.Initializer.Aggregate || static.Initializer.Register != 0:
		// A struct's fields or a fixed array's elements, recursively
		// (compile_time_evaluation.md § 32).
		initial = "aggregate"
		components = "sec.static_initializer = " + e.staticComponentsText(static.Initializer) + ", "
	case static.Initializer.Integer != nil:
		initial = static.Initializer.Integer.String()
	case static.Initializer.Bool != nil:
		initial = fmt.Sprintf("%t", *static.Initializer.Bool)
	case static.Initializer.Float != nil:
		// P20 §§ 74, 76: the canonical payload, never a lexeme.
		initial = staticFloatLeaf(*static.Initializer.Float)
	case static.Initializer.Dimension != nil || static.Initializer.Decimal != nil || static.Initializer.Variant != nil || static.Initializer.Enum != nil || static.Initializer.String != nil:
		// A tagged value, enum case or string keeps its typed tree
		// (compile_time_evaluation.md § 32(3); SVV-2).
		initial = staticInitialKind(static.Initializer)
		components = "sec.static_initializer = " + e.staticComponentsText(static.Initializer) + ", "
	default:
		return &UnsupportedLoweringError{Feature: "static storage without a scalar constant initializer"}
	}
	addressTaken := ""
	if static.AddressTaken {
		addressTaken = "sec.address_taken = true, "
	}
	if static.Shared {
		addressTaken += "sec.shared_static = true, "
	}
	fmt.Fprintf(&e.out, "  \"sec.static.global\"() <{initial = %s, is_mutable = %t, sym_name = %s, type = %s}> {%s%ssec.source_name = %s, sec.static_id = %d : i32} : () -> ()\n",
		mlirString(initial), static.Mutable, mlirString(e.staticSymbol(static.ID)), typ, addressTaken, components, mlirString(static.Name), static.ID)
	return nil
}

// staticComponentsText prints a static aggregate initializer as a nested
// array of typed leaves in declaration or index order.
// Rules: rules/compiler/compile_time_evaluation.md — §32;
// rules/mlir/sec_mlir_dialect.md — §44(3).
func (e *emitter) staticComponentsText(initializer semantic.StaticInitializer) string {
	switch {
	case initializer.Aggregate:
		parts := make([]string, len(initializer.Components))
		for index, component := range initializer.Components {
			parts[index] = e.staticComponentsText(component)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case initializer.Register != 0:
		return e.registerBytesText(initializer)
	case initializer.Integer != nil:
		return mlirString(initializer.Integer.String())
	case initializer.Bool != nil:
		return mlirString(fmt.Sprintf("%t", *initializer.Bool))
	case initializer.Float != nil:
		return mlirString(staticFloatLeaf(*initializer.Float))
	case initializer.Dimension != nil:
		return "{dimension = " + unitDimensionAxesText(initializer.Dimension) + "}"
	case initializer.Decimal != nil:
		return staticDecimalText(*initializer.Decimal)
	case initializer.Variant != nil:
		if initializer.Variant.Payload == nil {
			return "{variant = " + mlirString(initializer.Variant.Name) + "}"
		}
		return "{payload = " + e.staticComponentsText(*initializer.Variant.Payload) + ", variant = " + mlirString(initializer.Variant.Name) + "}"
	case initializer.Enum != nil:
		return "{enum = " + mlirString(*initializer.Enum) + "}"
	case initializer.String != nil:
		return "{string = " + mlirString(*initializer.String) + "}"
	}
	return mlirString("")
}

// registerBytesText prints a register value as its stored bytes, in the
// register's declared byte order or else the target's.
// Rules: rules/memory/layout.md — § 17(6)-(8); rules/declarations/registers.md — § 8.
func (e *emitter) registerBytesText(initializer semantic.StaticInitializer) string {
	bigEndian, width := string(e.plan.Endianness) == "big", 0
	for _, definition := range e.module.Registers {
		if definition.TypeID == initializer.Register {
			width = int(definition.Width)
			if definition.ByteOrder != "" {
				bigEndian = definition.ByteOrder == "big-endian"
			}
		}
	}
	bytes := initializer.Integer.FillBytes(make([]byte, (width+7)/8))
	if !bigEndian {
		slices.Reverse(bytes)
	}
	parts := make([]string, len(bytes))
	for index, value := range bytes {
		parts[index] = mlirString(strconv.Itoa(int(value)))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// staticInitialKind names a static's tree initializer kind in `initial`.
// Rules: rules/mlir/sec_mlir_dialect.md — v11.41, §44(3).
func staticInitialKind(initializer semantic.StaticInitializer) string {
	switch {
	case initializer.Dimension != nil:
		return "dimension"
	case initializer.Decimal != nil:
		return "decimal"
	case initializer.Variant != nil:
		return "variant"
	case initializer.Enum != nil:
		return "enum"
	case initializer.String != nil:
		return "string"
	}
	return "aggregate"
}

// emitHardwareBinding writes one register.hw.bind root as a module-level
// sec.hw.binding record (dialect v11.41.5, MD-077 § 19(5)): every resolved
// identity, the exact decimal domain extent and the transfer widths survive.
// Schemas before 11 have no binding root and reject the module.
func (e *emitter) emitHardwareBinding(binding semantic.HardwareBinding) error {
	if e.schemaVersion < 11 {
		return &UnsupportedLoweringError{Feature: "hardware register binding " + binding.Symbol + " before schema 11", SchemaVersion: e.schemaVersion}
	}
	instance, err := e.typeText(binding.Instance)
	if err != nil {
		return err
	}
	widths := func(values []*big.Int) (string, error) {
		parts := make([]string, len(values))
		for index, value := range values {
			if !value.IsInt64() {
				return "", &UnsupportedLoweringError{Feature: "hardware transfer width beyond 64 bits on " + binding.Symbol}
			}
			parts[index] = value.String()
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	}
	reads, err := widths(binding.ReadWidths)
	if err != nil {
		return err
	}
	writes, err := widths(binding.WriteWidths)
	if err != nil {
		return err
	}
	alignment := "1"
	if binding.Alignment != nil {
		alignment = binding.Alignment.String()
	}
	fmt.Fprintf(&e.out, "  \"sec.hw.binding\"() <{address = %s, alias = %t, alignment = %s, domain = %s, endpoint_id = %s, endpoint_kind = %s, hardware_binding_id = %d : i32, hardware_resource_id = %s, instance_type = %s, is_mutable = %t, read_widths = %s, region_id = %s, size = %s, sym_name = %s, write_widths = %s}> : () -> ()\n",
		mlirString(binding.Address.String()), binding.Alias, mlirString(alignment), mlirString(binding.Domain), mlirString(binding.Endpoint), mlirString(binding.EndpointKind), binding.ID,
		mlirString(binding.Resource), instance, binding.Mutable, reads, mlirString(binding.Region), mlirString(binding.Size.String()), mlirString(binding.Symbol), writes)
	return nil
}

// emitCheckedNumericConversion writes the float form of
// sec.numeric.convert_checked, sec.decimal.to_integer or sec.decimal.to_float
// with its rounding (units.md § 30, core-library.md § 10.6), or
// sec.decimal.convert: candidate, failed and one reason flag per failure named,
// in priority order, by the failures attribute.
func (e *emitter) emitCheckedNumericConversion(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if err := e.emitResults(operation); err != nil {
		return err
	}
	names := make([]string, len(operation.ConversionFailures))
	for index, failure := range operation.ConversionFailures {
		names[index] = mlirString(failure)
	}
	if operation.Kind == semantic.OpDecimalToInteger {
		fmt.Fprintf(&e.out, "\"sec.decimal.to_integer\"(%s) <{failures = [%s], mode = %s}> : (", valueName(operation.Operands[0]), strings.Join(names, ", "), mlirString(operation.RoundingMode))
	} else if operation.Kind == semantic.OpDecimalToFloat {
		fmt.Fprintf(&e.out, "\"sec.decimal.to_float\"(%s) <{failures = [%s], mode = %s}> : (", valueName(operation.Operands[0]), strings.Join(names, ", "), mlirString(operation.RoundingMode))
	} else if operation.Kind == semantic.OpDecimalConvert {
		fmt.Fprintf(&e.out, "\"sec.decimal.convert\"(%s) <{failures = [%s]}> : (", valueName(operation.Operands[0]), strings.Join(names, ", "))
	} else {
		fmt.Fprintf(&e.out, "\"sec.numeric.convert_checked\"(%s) <{failures = [%s]}> : (", valueName(operation.Operands[0]), strings.Join(names, ", "))
	}
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	if err := e.emitResultTypes(operation.Results); err != nil {
		return err
	}
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

// emitUnitConversion prints sec.unit.convert, sec.unit.to_integer or
// sec.unit.round with the explicit plan: exact factor and offset, the proof or rounding mode and
// failures, and the source and target quantity identities.
// Rules: rules/compiler/semantic_ir.md — § 20(5)-(6); rules/types/units.md — §§ 28-30.
func (e *emitter) emitUnitConversion(operation semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	facts := operation.UnitConversion
	if facts == nil || len(operation.Operands) != 1 {
		return fmt.Errorf("unit conversion without a plan")
	}
	if err := e.emitResults(operation); err != nil {
		return err
	}
	attributes := []string{"factor = " + mlirString(facts.Factor), "offset = " + mlirString(facts.Offset)}
	name := "sec.unit.convert"
	if operation.Kind != semantic.OpUnitConvert {
		name = "sec.unit.to_integer"
		if operation.Kind == semantic.OpUnitRound {
			name = "sec.unit.round"
		}
		failures := make([]string, len(operation.ConversionFailures))
		for index, failure := range operation.ConversionFailures {
			failures[index] = mlirString(failure)
		}
		attributes = append(attributes, "failures = ["+strings.Join(failures, ", ")+"]", "mode = "+mlirString(operation.RoundingMode))
	} else {
		attributes = append(attributes, "proof = "+mlirString(facts.Proof))
	}
	if facts.FixedScale != nil {
		attributes = append(attributes, fmt.Sprintf("fixed_scale = %d : i32", *facts.FixedScale))
	}
	if facts.Source != "" {
		attributes = append(attributes, "source = "+mlirString(facts.Source))
	}
	if facts.Target != "" {
		attributes = append(attributes, "target = "+mlirString(facts.Target))
	}
	sort.Strings(attributes)
	fmt.Fprintf(&e.out, "\"%s\"(%s) <{%s}> : (", name, valueName(operation.Operands[0]), strings.Join(attributes, ", "))
	if err := e.emitOperandTypes(operation.Operands, values); err != nil {
		return err
	}
	e.out.WriteString(") -> ")
	if err := e.emitResultTypes(operation.Results); err != nil {
		return err
	}
	e.emitLocation(operation.Location)
	e.out.WriteByte('\n')
	return nil
}

// staticFloatLeaf spells a static float as its canonical bit pattern,
// "bits:<unsigned decimal>", distinct from an integer leaf.
// Rules: rules/mlir/packages/sec-mlir-dialect_package20.md — §§ 74, 76.
func staticFloatLeaf(value semantic.FloatConstant) string {
	if value.High != 0 {
		wide := new(big.Int).Lsh(new(big.Int).SetUint64(value.High), 64)
		return "bits:" + wide.Or(wide, new(big.Int).SetUint64(value.Bits)).String()
	}
	return fmt.Sprintf("bits:%d", value.Bits)
}
