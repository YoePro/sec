package semantic

import (
	"fmt"
	"sec/internal/layout"
	"strconv"
	"strings"
)

func Format(module *Module) string {
	if module == nil {
		return "<nil semantic-ir>\n"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "semantic-ir %d\n\nmodule %q {\n", module.Version, module.Identity)
	if facts := module.BoundedMemory; facts.Policy != "" {
		fmt.Fprintf(&out, "  bounded_memory %q provenance=%q\n", facts.Policy, facts.Provenance)
	}
	if facts := module.Ownership; facts.Policy == layout.OwnershipBookkeepingForbidden {
		fmt.Fprintf(&out, "  ownership_bookkeeping %q provenance=%q\n", facts.Policy, facts.Provenance)
	}
	out.WriteString("  sources {\n")
	for _, source := range module.SourceFiles {
		fmt.Fprintf(&out, "    %q\n", source)
	}
	out.WriteString("  }\n\n  types {\n")
	for i, t := range module.Types.All() {
		fmt.Fprintf(&out, "    !%d = %s\n", i+1, formatType(t))
	}
	out.WriteString("  }\n")
	formatLayoutTable(&out, module)
	formatInterfaces(&out, module)
	formatCallABITable(&out, module)
	formatObligationLedger(&out, module)
	if len(module.Enums) > 0 {
		out.WriteString("\n  enums {\n")
		for _, definition := range module.Enums {
			foreign := ""
			if definition.ForeignABI != "" {
				foreign = " extern=" + definition.ForeignABI
			}
			fmt.Fprintf(&out, "    !%d %q underlying=!%d representation=%s width=%d%s {\n", definition.TypeID, definition.SymbolID, definition.Underlying, definition.RepresentationKind, definition.BitWidth, foreign)
			for _, enumCase := range definition.Cases {
				fmt.Fprintf(&out, "      #%d %s = %s %s\n", enumCase.ID, enumCase.Name, enumCase.spelling(), formatLocation(enumCase.Location))
			}
			out.WriteString("    }\n")
		}
		out.WriteString("  }\n")
	}
	if len(module.Unions) > 0 {
		out.WriteString("\n  unions {\n")
		for _, definition := range module.Unions {
			fmt.Fprintf(&out, "    !%d %q copy=%s trivial-destroy=%t {\n", definition.TypeID, definition.SymbolID, definition.CopyClassification, definition.TriviallyDestructible)
			for _, variant := range definition.Variants {
				fmt.Fprintf(&out, "      #%d %s %s", variant.Index, variant.Name, variant.Kind)
				if variant.Payload != 0 {
					fmt.Fprintf(&out, " !%d", variant.Payload)
				}
				for _, field := range variant.PayloadFields {
					fmt.Fprintf(&out, " %s:!%d", field.Name, field.Type)
				}
				fmt.Fprintf(&out, " %s\n", formatLocation(variant.Location))
			}
			out.WriteString("    }\n")
		}
		out.WriteString("  }\n")
	}
	if len(module.Structs) > 0 {
		out.WriteString("\n  structs {\n")
		for _, definition := range module.Structs {
			fmt.Fprintf(&out, "    !%d %q copy=%s trivial-destroy=%t defaultable=%t%s%s {\n", definition.TypeID, definition.SymbolID, definition.CopyClassification, definition.TriviallyDestructible, definition.Defaultable, map[bool]string{true: " explicit-default"}[definition.ExplicitDefault], foreignStructText(definition))
			for _, field := range definition.Fields {
				fmt.Fprintf(&out, "      #%d %s:!%d%s %s\n", field.ID, field.Name, field.Type, map[bool]string{true: " flexible"}[field.Flexible], formatLocation(field.Location))
			}
			formatBitfields(&out, definition)
			out.WriteString("    }\n")
		}
		out.WriteString("  }\n")
	}
	formatRegisters(&out, module.Registers)
	formatHardwareBindings(&out, module.HardwareBindings)
	formatDestructionPlans(&out, module.DestructionPlans)
	formatStatics(&out, module.Statics)
	formatStringLiterals(&out, module.StringLiterals)
	for _, fn := range module.Functions {
		formatFunction(&out, fn)
	}
	out.WriteString("}\n")
	return out.String()
}

// foreignStructText marks a struct declared extern "C".
// Rules: rules/platform/ffi.md — § 50.
func foreignStructText(definition StructDefinition) string {
	switch {
	case definition.Incomplete:
		return " extern=" + definition.ForeignABI + " incomplete"
	case definition.Overlapping:
		return " extern=" + definition.ForeignABI + " union"
	case definition.ForeignABI != "":
		return " extern=" + definition.ForeignABI
	}
	return ""
}

func formatType(t Type) string {
	if t.Kind == TypeRawPointer {
		return fmt.Sprintf("rawptr<!%d>", t.Element)
	}
	if t.Kind == TypeCSignature {
		return formatCSignature(t)
	}
	if t.Kind == TypeCallable {
		return fmt.Sprintf("callable %q", t.Identity)
	}
	if t.Kind == TypeInterface {
		return fmt.Sprintf("interface %q", t.Identity)
	}
	if t.Kind == TypeAtomic {
		return fmt.Sprintf("atomic<!%d>", t.Element)
	}
	if t.Kind == TypeNamed {
		text := fmt.Sprintf("named %q base !%d", t.Identity, t.Base)
		if facts := t.FixedScale; facts != nil {
			text += fmt.Sprintf(" fixed-scale=%d origin=%s", facts.Scale, facts.Origin)
		}
		if len(t.Contracts) > 0 {
			text += " " + formatContractFacts(t.Contracts)
			text += formatContractOrigins(t.Contracts)
		}
		if t.Quantity != nil {
			text += " " + formatQuantityFacts(t.Quantity)
		}
		return text
	}
	if t.Kind == TypeCoreError {
		return fmt.Sprintf("core-error %q", t.Identity)
	}
	if t.Kind == TypeResult {
		return fmt.Sprintf("Result<!%d, !%d>", t.Success, t.Error)
	}
	if t.Kind == TypeEnum {
		return fmt.Sprintf("enum %q underlying !%d", t.Identity, t.Underlying)
	}
	if t.Kind == TypeUnion {
		return fmt.Sprintf("union %q", t.Identity)
	}
	if t.Kind == TypeStruct {
		return fmt.Sprintf("struct %q", t.Identity)
	}
	if t.Kind == TypeRegister {
		return fmt.Sprintf("register %q width=%d", t.Identity, t.BitWidth)
	}
	if t.Kind == TypeHardwareInstance {
		return fmt.Sprintf("hardware-instance<!%d>", t.Element)
	}
	if t.Kind == TypeArray {
		return fmt.Sprintf("array<!%d, %q>", t.Element, t.Length)
	}
	if t.Kind == TypeDynamicArray {
		return fmt.Sprintf("dynamic-array<!%d>", t.Element)
	}
	if t.Kind == TypeSharedSlice || t.Kind == TypeMutableSlice {
		return fmt.Sprintf("%s<!%d>", t.Kind, t.Element)
	}
	if t.Kind == TypePlace || t.Kind == TypeReference {
		return formatPlaceReferenceType(t)
	}
	s := t.Name
	if s == "" {
		s = string(t.Kind)
	}
	if t.TargetSize {
		s += " target-sized"
	}
	if t.BitWidth > 0 {
		s += fmt.Sprintf(" width=%d", t.BitWidth)
	}
	return s
}

// formatFunction presents callable identity and canonical facts, preserving
// authorization independently of guarantees, including external declarations.
// Rules: rules/compiler/semantic_ir.md — §§52,55,109;
// rules/memory/unsafe.md — §§15-18.
func formatFunction(out *strings.Builder, fn *Function) {
	fmt.Fprintf(out, "\n  func %q %s(", fn.ID, fn.Name)
	for i, p := range fn.Parameters {
		if i > 0 {
			out.WriteString(", ")
		}
		fmt.Fprintf(out, "%%%d %s: !%d [%s]", p.Value.ID, p.Name, p.Value.Type, p.Value.Ownership)
		formatReferenceMetadata(out, p.Reference)
		if p.HiddenAllocationContext {
			out.WriteString(" hidden-allocation-context")
		}
		if p.Consuming {
			out.WriteString(" consuming")
		}
	}
	fmt.Fprintf(out, ") -> !%d", fn.ReturnType)
	if fn.RequiresAllocationContext {
		out.WriteString(" requires-allocation-context")
	}
	// unsafe.md §15: authorization and verified guarantees are independent,
	// including a trusted foreign declaration with no body to print.
	if fn.Unsafe {
		out.WriteString(" unsafe")
	}
	if fn.NoAlloc {
		out.WriteString(" noAlloc")
	}
	if fn.NoPanic {
		fmt.Fprintf(out, " noPanic(%s)", fn.NoPanicSource)
	}
	if fn.DefaultFactory {
		out.WriteString(" default-factory")
	}
	if fn.StaticTeardown {
		out.WriteString(" static-teardown")
	}
	if fn.InterfaceAdapterOf != "" {
		fmt.Fprintf(out, " interface-adapter-of=%q", fn.InterfaceAdapterOf)
	}
	if fn.InterfaceTextOf != 0 {
		fmt.Fprintf(out, " interface-text-of=!%d", fn.InterfaceTextOf)
	}
	if fn.CallableAdapterOf != "" {
		fmt.Fprintf(out, " callable-adapter-of=%q", fn.CallableAdapterOf)
	}
	if fn.CallbackOf != "" {
		fmt.Fprintf(out, " callback-of=%q", fn.CallbackOf)
	}
	if fn.CPointerCallee {
		out.WriteString(" c-pointer-callee")
	}
	if fn.Extern {
		if fn.CVariadic {
			out.WriteString(" c-variadic")
		}
		fmt.Fprintf(out, " extern abi=%q link=%q %s\n", fn.ABI, fn.LinkName, formatLocation(fn.Location))
		return
	}
	if len(fn.ReturnOrigins) > 0 {
		out.WriteString(formatReturnOrigins(fn.ReturnOrigins))
	}
	if fn.ReturnsArenaReference {
		out.WriteString(" returns-arena-reference")
	}
	if fn.Specialization != nil {
		out.WriteString(formatSpecializationFacts(fn.Specialization))
	}
	if fn.TypePack != nil {
		out.WriteString(formatTypePackFacts(fn.TypePack))
	}
	if fn.SpecializationOrigin != nil {
		out.WriteString(formatSpecializationOrigin(fn.SpecializationOrigin))
	}
	if fn.CallableSlot != 0 {
		fmt.Fprintf(out, " callable-slot(!%d) %s\n", fn.CallableSlot, formatLocation(fn.Location))
		return
	}
	if facts := fn.InterfaceSlot; facts != nil {
		fmt.Fprintf(out, " interface-slot(!%d, %d)", facts.Interface, facts.Slot)
		for index, guarantee := range facts.Guarantees {
			fmt.Fprintf(out, "%s%s", map[bool]string{true: " declares=", false: ","}[index == 0], guarantee)
		}
		fmt.Fprintf(out, " %s\n", formatLocation(fn.Location))
		return
	}
	if fn.Imported {
		fmt.Fprintf(out, " imported module=%q %s\n", fn.DefiningModule, formatLocation(fn.Location))
		return
	}
	fmt.Fprintf(out, " %s {\n", formatLocation(fn.Location))
	if fn.Test != nil {
		formatTestEntry(out, fn.Test)
	}
	if fn.Subtest != nil {
		failure := fmt.Sprintf("$%d", fn.Subtest.FailureStorage)
		if fn.Subtest.Received {
			failure = fmt.Sprintf("*%%%d", fn.Subtest.FailureReference)
		}
		fmt.Fprintf(out, "    subtest of test #%d site=#%d failure=%s\n", fn.Subtest.Test, fn.Subtest.Site, failure)
	}
	if len(fn.Storages) > 0 {
		out.WriteString("    storage {\n")
		for _, s := range fn.Storages {
			addressTaken := ""
			if s.AddressTaken {
				addressTaken = " address-taken"
			}
			if s.DeferInstance {
				addressTaken += " defer-instance"
			}
			if s.Staged {
				addressTaken += " staged"
			}
			if s.Layout != 0 {
				addressTaken += fmt.Sprintf(" layout=#%d", s.Layout)
			}
			fmt.Fprintf(out, "      $%d %s: !%d mutable=%t class=%s%s %s\n", s.ID, s.Name, s.Type, s.Mutable, s.Class, addressTaken, formatLocation(s.Location))
		}
		out.WriteString("    }\n")
	}
	if len(fn.BlockExpressions) > 0 {
		out.WriteString("    block_expressions {\n")
		for _, record := range fn.BlockExpressions {
			fmt.Fprintf(out, "      @%d merge=^%d result=!%d unsafe=%t %s\n", record.ID, record.MergeBlock, record.ResultType, record.Unsafe, formatLocation(record.Location))
		}
		out.WriteString("    }\n")
	}
	if len(fn.Loops) > 0 {
		out.WriteString("    loops {\n")
		for _, loop := range fn.Loops {
			fmt.Fprintf(out, "      @%d %s condition=^%d body=%s exit=%s", loop.ID, loop.Kind, loop.ConditionBlock, formatOptionalBlock(loop.BodyBlock), formatOptionalBlock(loop.ExitBlock))
			if loop.ExhaustedBlock != 0 {
				fmt.Fprintf(out, " exhausted=^%d", loop.ExhaustedBlock)
			}
			if loop.ConditionKnown {
				fmt.Fprintf(out, " constant=%t", loop.ConditionValue)
			}
			fmt.Fprintf(out, " continues=%t %s\n", loop.ContinuesAfter, formatLocation(loop.Location))
		}
		out.WriteString("    }\n")
	}
	formatMatchInitializationFacts(out, fn.Matches)
	for _, b := range fn.Blocks {
		fmt.Fprintf(out, "    ^%d", b.ID)
		if len(b.Parameters) > 0 {
			out.WriteByte('(')
			for i, p := range b.Parameters {
				if i > 0 {
					out.WriteString(", ")
				}
				fmt.Fprintf(out, "%%%d: !%d [%s]", p.ID, p.Type, p.Ownership)
			}
			out.WriteByte(')')
		}
		out.WriteString(":\n")
		for _, op := range b.Operations {
			out.WriteString("      ")
			formatOperation(out, op)
			out.WriteByte('\n')
		}
	}
	formatStringFacts(out, fn)
	out.WriteString("  }\n")
}

// formatCaptureFrame prints the size and alignment of a closure environment
// that lies in the frame.
// Rules: rules/memory/layout.md — § 23A(4).
func formatCaptureFrame(out *strings.Builder, op Operation) {
	if op.CaptureFrame != nil {
		fmt.Fprintf(out, " frame=%d/%d", op.CaptureFrame.Size, op.CaptureFrame.Align)
	}
}

// formatOperation prints SSA, proof and provenance facts deterministically,
// including exact slice intervals and symbolic range identity without layout.
// Rules: rules/compiler/semantic_ir.md — §§107–108,126.26.
func formatOperation(out *strings.Builder, op Operation) {
	if len(op.Results) > 0 {
		for index, result := range op.Results {
			if index > 0 {
				out.WriteString(", ")
			}
			fmt.Fprintf(out, "%%%d", result.ID)
		}
		out.WriteString(" = ")
	}
	if op.Kind == OpDirectCall && strings.HasPrefix(string(op.Callee), interfaceSlotPrefix) {
		// A direct call of a slot's declaration (semantic_ir.md § 63(6), (8)).
		out.WriteString("interface.call")
	} else if op.Kind == OpDirectCall && strings.HasPrefix(string(op.Callee), callableSlotPrefix) {
		// A direct call of a callable type's declaration (semantic_ir.md § 74(6)).
		out.WriteString("callable.call")
	} else {
		out.WriteString(string(op.Kind))
	}
	switch op.Kind {
	case OpTestEvent:
		if op.TestEvent != nil {
			if op.TestEvent.Subtest != 0 {
				fmt.Fprintf(out, " %s subtest=#%d", op.TestEvent.Kind, op.TestEvent.Subtest)
			} else {
				fmt.Fprintf(out, " %s assertion=#%d", op.TestEvent.Kind, op.TestEvent.Assertion)
			}
		}
		for _, operand := range op.Operands {
			fmt.Fprintf(out, " %%%d", operand)
		}
	case OpUnitDimensionCompare:
		fmt.Fprintf(out, " %%%d %s %%%d", op.Operands[0], op.Operator, op.Operands[1])
	case OpUnitDimensionAxisCount, OpUnitDimensionIsDimensionless:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpSliceBorrowShared, OpSliceBorrowMutable, OpSliceReborrowShared, OpSliceReborrowMutable, OpStringViewBorrow:
		fmt.Fprintf(out, " %%%d, %%%d, %%%d", op.Operands[0], op.Operands[1], op.Operands[2])
		if op.ReferenceGuard != 0 {
			fmt.Fprintf(out, " valid=%%%d", op.ReferenceGuard)
		}
		formatReferenceMetadata(out, op.Reference)
	case OpSliceIndexInBounds, OpSliceElementPlace:
		fmt.Fprintf(out, " %%%d, %%%d signed=%t", op.Operands[0], op.Operands[1], op.ArrayIndexSigned)
		if op.Kind == OpSliceElementPlace {
			fmt.Fprintf(out, " bounds=%s proof=%s guard=%%%d", op.ArrayCheckKind, op.ArrayProofKind, op.ArrayGuard)
		}
		if op.ReferenceGuard != 0 {
			fmt.Fprintf(out, " valid=%%%d", op.ReferenceGuard)
		}
		formatReferenceMetadata(out, op.Reference)
	case OpSliceCopyShared, OpSliceMoveMutable:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
		formatReferenceMetadata(out, op.Reference)
	case OpStringViewDecodeNext:
		fmt.Fprintf(out, " %%%d, %%%d", op.Operands[0], op.Operands[1])
		if op.ReferenceGuard != 0 {
			fmt.Fprintf(out, " valid=%%%d", op.ReferenceGuard)
		}
	case OpDynamicArrayLength:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpAllocationContextFromArena, OpAllocationContextTarget, OpAllocationContextCompilerLocal, OpAllocationContextAbsent:
		for _, operand := range op.Operands {
			fmt.Fprintf(out, " %%%d", operand)
		}
	case OpArenaCreateBorrowed, OpArenaCreateOwnedFixed, OpArenaCreateGrowable, OpArenaCreateDefault, OpArenaNew, OpArenaAlloc, OpArenaReset, OpArenaRelease, OpArenaDestroy, OpArenaHasResetHeadroom:
		formatArenaOperation(out, op)
	case OpDynamicArrayHasBacking, OpDynamicArrayHasCapacity, OpDynamicArrayGrowBacking, OpDynamicArrayAppendPrepared, OpDynamicArrayAppendRangePrepared, OpDynamicArrayAllocate, OpDynamicArrayClear, OpDynamicArrayRemoveAt, OpDynamicArrayMoveLast, OpDynamicArrayPayloadSize, OpDynamicArrayCapacity, OpDynamicArrayDataPointer,
		OpStorageEstablishDomain, OpStorageAdvanceEpoch, OpStorageEndDomain, OpStorageReclaim:
		for index, operand := range op.Operands {
			if index > 0 {
				out.WriteByte(',')
			}
			fmt.Fprintf(out, " %%%d", operand)
		}
		if op.Integer != nil && op.Kind == OpDynamicArrayPayloadSize {
			fmt.Fprintf(out, " stride=%s", op.Integer.String())
		} else if op.Integer != nil {
			fmt.Fprintf(out, " count=%s", op.Integer.String())
		}
		if op.Kind == OpDynamicArrayClear && op.Ownership != nil && op.Ownership.DestructionPlan != "" {
			fmt.Fprintf(out, " element-plan=%q", op.Ownership.DestructionPlan)
		}
		formatBackingMetadata(out, op.Backing)
	case OpDynamicArrayIndexInBounds, OpDynamicArrayElementPlace:
		fmt.Fprintf(out, " %%%d, %%%d signed=%t", op.Operands[0], op.Operands[1], op.ArrayIndexSigned)
		if op.Kind == OpDynamicArrayElementPlace {
			fmt.Fprintf(out, " bounds=%s proof=%s guard=%%%d", op.ArrayCheckKind, op.ArrayProofKind, op.ArrayGuard)
			if op.Integer != nil {
				fmt.Fprintf(out, " index=%s", op.Integer.String())
			}
			if op.Place != nil {
				fmt.Fprintf(out, " {root=#%d storage=#%d backing=#%d}", op.Place.Root, op.Place.Storage, op.Place.BackingDomain)
			}
		}
	case OpSliceFill:
		fmt.Fprintf(out, " %%%d, %%%d", op.Operands[0], op.Operands[1])
		if op.ReferenceGuard != 0 {
			fmt.Fprintf(out, " valid=%%%d", op.ReferenceGuard)
		}
	case OpStringEquals, OpStringCompare, OpStringStartsWith, OpStringEndsWith, OpStringContains, OpStringIndexOf, OpStringLastIndexOf, OpStringByteAt, OpStringDecodeNext:
		fmt.Fprintf(out, " %%%d, %%%d", op.Operands[0], op.Operands[1])
		if op.Kind == OpStringIndexOf {
			fmt.Fprintf(out, " start=%%%d", op.Operands[2])
		}
	case OpInlineAsm:
		fmt.Fprintf(out, " %q", op.InlineAsm.Template)
		for i, operand := range op.Operands {
			fmt.Fprintf(out, " %s(%%%d)", op.InlineAsm.Inputs[i], operand)
		}
		fmt.Fprintf(out, " outputs=%v clobbers=%v", op.InlineAsm.Outputs, op.InlineAsm.Clobbers)
		if op.InlineAsm.Dialect != "" {
			fmt.Fprintf(out, " dialect=%q", op.InlineAsm.Dialect)
		}
		if op.InlineAsm.Calls || op.InlineAsm.RawEncoding {
			fmt.Fprintf(out, " opaque")
		}
	case OpStringDataPointer, OpRawPointerToUint:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpRawPointerRead, OpRawPointerWrite, OpRawPointerOffset, OpRawPointerAddBytes, OpRawPointerDifference, OpRawPointerFromUint, OpRawPointerNull:
		for i, operand := range op.Operands {
			if i > 0 {
				out.WriteString(",")
			}
			fmt.Fprintf(out, " %%%d", operand)
		}
	case OpRawPointerFromPlace:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpRawPointerField:
		fmt.Fprintf(out, " %%%d field=#%d", op.Operands[0], op.StructField)
	case OpRawPointerElement:
		fmt.Fprintf(out, " %%%d[%%%d]", op.Operands[0], op.Operands[1])
	case OpRawPointerCompare:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.IntegerCompare, op.Operands[0], op.Operands[1])
	case OpSliceLength, OpSliceDataPointer, OpStringRuneLength, OpStringViewByteLength, OpStringViewText, OpStringByteLength:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
		if op.ReferenceGuard != 0 {
			fmt.Fprintf(out, " valid=%%%d", op.ReferenceGuard)
		}
	case OpSliceRangeNormalize, OpSliceRangeCheck:
		formatSliceRangeOperation(out, op)
	case OpConstInt:
		fmt.Fprintf(out, " %s", op.Integer.String())
	case OpConstBool:
		fmt.Fprintf(out, " %t", *op.Bool)
	case OpStringMaterialize:
		for _, operand := range op.Operands {
			fmt.Fprintf(out, " %%%d", operand)
		}
		if fact := op.StringMaterialization; fact != nil {
			fmt.Fprintf(out, " mode=%s segments=%v error=!%d panic=%d", fact.Failure, fact.Segments, fact.ErrorType, fact.PanicReasonID)
			if fact.Formatters != nil {
				fmt.Fprintf(out, " formatters=%v", fact.Formatters)
			}
		}
	case OpConstString:
		fmt.Fprintf(out, " %q", op.String)
	case OpConstDecimal:
		fmt.Fprintf(out, " %s coefficient=%s scale=%d", strconv.Quote(op.Decimal.Lexeme), op.Decimal.Coefficient.String(), op.Decimal.Scale)
	case OpConstFloat:
		fmt.Fprintf(out, " %s", op.FloatLexeme)
		if op.Float != nil {
			fmt.Fprintf(out, " bits=0x%s format=binary%d", op.Float.Hex(), op.Float.Format)
		}
	case OpFloatNeg:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpFloatBinary:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.FloatBinary, op.Operands[0], op.Operands[1])
	case OpFloatCompare:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.IntegerCompare, op.Operands[0], op.Operands[1])
	case OpFloatClampChecked:
		fmt.Fprintf(out, " %%%d, min=%%%d, max=%%%d", op.Operands[0], op.Operands[1], op.Operands[2])
	case OpDecimalToInteger, OpDecimalToFloat:
		fmt.Fprintf(out, " %%%d rounding=%s failures=%s", op.Operands[0], op.RoundingMode, strings.Join(op.ConversionFailures, ","))
	case OpDecimalConvert:
		fmt.Fprintf(out, " %%%d failures=%s", op.Operands[0], strings.Join(op.ConversionFailures, ","))
	case OpUnitConvert, OpUnitToInteger, OpUnitRound:
		fmt.Fprintf(out, " %%%d %s", op.Operands[0], formatUnitConversion(op))
	case OpNumericConvertChecked:
		if len(op.ConversionFailures) != 0 {
			fmt.Fprintf(out, " %%%d failures=%s", op.Operands[0], strings.Join(op.ConversionFailures, ","))
		} else {
			fmt.Fprintf(out, " %%%d failure=%s", op.Operands[0], op.ConversionFailure)
		}
	case OpFloatAbs, OpFloatMinimum, OpFloatMaximum, OpFloatClassify, OpFloatRound, OpFloatProperty:
		if op.FloatCore != "" {
			fmt.Fprintf(out, " %s", op.FloatCore)
		}
		for index, operand := range op.Operands {
			separator := " "
			if index > 0 {
				separator = ", "
			}
			fmt.Fprintf(out, "%s%%%d", separator, operand)
		}
	case OpStorageDeclare:
		fmt.Fprintf(out, " $%d", op.Storage)
	case OpStorageInit, OpStorageStore:
		fmt.Fprintf(out, " $%d, %%%d", op.Storage, op.Operands[0])
	case OpStorageLoad, OpStorageInitEmpty, OpStorageIsEmpty, OpStorageAddress:
		fmt.Fprintf(out, " $%d", op.Storage)
	case OpStaticLoad:
		fmt.Fprintf(out, " @%d", op.Static)
	case OpStaticStore:
		fmt.Fprintf(out, " @%d, %%%d", op.Static, op.Operands[0])
	case OpReturn:
		if len(op.Operands) > 0 {
			fmt.Fprintf(out, " %%%d", op.Operands[0])
		}
	case OpDiscardValue:
		if op.Storage != 0 {
			fmt.Fprintf(out, " $%d", op.Storage)
		} else {
			fmt.Fprintf(out, " %%%d", op.Operands[0])
		}
		fmt.Fprintf(out, " provenance=%s trivial=%t", op.DiscardProvenance, op.DiscardTrivial)
	case OpUnreachable:
		fmt.Fprintf(out, " synthesized=%t reason=%q", op.Synthesized, op.Reason)
	case OpPanic:
		fmt.Fprintf(out, " reason=%s#%d", op.PanicReason, op.PanicReasonID)
		if op.PanicHasMessage {
			fmt.Fprintf(out, " message=%q", op.PanicMessage)
		}
	case OpCallableFunction, OpCallableClosure:
		fmt.Fprintf(out, " %q(", op.Callee)
		for index, id := range op.Operands {
			if index > 0 {
				out.WriteString(", ")
			}
			fmt.Fprintf(out, "%%%d[%s]", id, op.CaptureModes[index])
		}
		out.WriteByte(')')
		if len(op.CaptureOffsets) != 0 {
			fmt.Fprintf(out, " offsets=%v", op.CaptureOffsets)
		}
		formatCaptureFrame(out, op)
	case OpCallableCapture:
		fmt.Fprintf(out, " %%%d index=%d", op.Operands[0], op.CaptureIndex)
		if len(op.CaptureOffsets) != 0 {
			fmt.Fprintf(out, " offsets=%v", op.CaptureOffsets)
		}
		if op.CaptureInPlace {
			out.WriteString(" in-place")
		}
		formatCaptureFrame(out, op)
		formatReferenceMetadata(out, op.Reference)
	case OpDirectCall, OpForeignCall:
		fmt.Fprintf(out, " %q(", op.Callee)
		for i, id := range op.Operands {
			if i > 0 {
				out.WriteString(", ")
			}
			fmt.Fprintf(out, "%%%d[%s]", id, op.ArgumentActions[i])
		}
		out.WriteByte(')')
		if op.UnsafeAuthorization != nil {
			fmt.Fprintf(out, " unsafe-direct@%s", formatLocation(*op.UnsafeAuthorization))
		}
		if op.PackForward != nil {
			out.WriteString(formatPackForwardFacts(op.PackForward))
		}
		if op.Property != nil {
			out.WriteString(formatPropertyFacts(op.Property))
		}
		formatReferenceMetadata(out, op.Reference)
	case OpBranch:
		formatTarget(out, op.Successors[0])
	case OpCondBranch:
		if op.AssertCheck {
			out.WriteString(" assert")
		}
		fmt.Fprintf(out, " %%%d,", op.Operands[0])
		formatTarget(out, op.Successors[0])
		out.WriteString(",")
		formatTarget(out, op.Successors[1])
	case OpVarArgPromote:
		fmt.Fprintf(out, " %%%d %s", op.Operands[0], op.Promotion)
	case OpNumericConvertExact:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
		formatConversionProof(out, op.ConversionProof)
	case OpContractCheck:
		formatContractCheck(out, op)
	case OpNamedConstructValidated:
		formatNamedConstructValidated(out, op)
	case OpIntUnaryPlus, OpIntNegChecked, OpIntBitNot, OpBoolNot, OpNamedConvert, OpFloatToBool:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpIntBinaryChecked:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.IntegerBinary, op.Operands[0], op.Operands[1])
	case OpDecimalCompare:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.IntegerCompare, op.Operands[0], op.Operands[1])
		if op.DecimalIntegerOperand != 0 {
			fmt.Fprintf(out, " {integer-operand=%d}", op.DecimalIntegerOperand)
		}
	case OpDecimalWiden, OpDecimalScale:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpDecimalRescale:
		fmt.Fprintf(out, " %%%d, %%%d", op.Operands[0], op.Operands[1])
	case OpDecimalAbs, OpDecimalNormalize:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpDecimalIntegral:
		fmt.Fprintf(out, " %s %%%d", op.RoundingMode, op.Operands[0])
	case OpDecimalRoundTo:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.RoundingMode, op.Operands[0], op.Operands[1])
	case OpDecimalNegChecked, OpDecimalBinaryChecked:
		formatDecimalOperation(out, op)
	case OpIntBitwise:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.IntegerBitwise, op.Operands[0], op.Operands[1])
	case OpIntBitExtract:
		fmt.Fprintf(out, " bits=%s %%%d", op.Integer.String(), op.Operands[0])
	case OpIntShiftChecked:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.IntegerShift, op.Operands[0], op.Operands[1])
	case OpIntCompare:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.IntegerCompare, op.Operands[0], op.Operands[1])
	case OpArithmeticFailure:
		fmt.Fprintf(out, " %%%d %s %q", op.Operands[0], op.FailureCategory, op.Operator)
	case OpArithmeticFailureReasonConstant:
		fmt.Fprintf(out, " %s", op.FailureReason)
	case OpArithmeticErrorFromReason:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpResultOk, OpResultErr:
		if len(op.Operands) == 1 {
			fmt.Fprintf(out, " %%%d", op.Operands[0])
		}
	case OpResultIsErr, OpResultUnwrapOk, OpResultUnwrapErr:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
	case OpCoreErrorIsVariant:
		fmt.Fprintf(out, " %s %%%d", op.Variant, op.Operands[0])
	case OpEnumConstant:
		fmt.Fprintf(out, " case=#%d", op.EnumCase)
	case OpEnumIsDeclared:
		fmt.Fprintf(out, " %%%d enum=%%t%d", op.Operands[0], op.EnumType)
	case OpEnumFromInteger, OpEnumToInteger, OpEnumFromString, OpEnumToString:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
		formatConversionProof(out, op.ConversionProof)
		if len(op.ProvenStrings) != 0 {
			fmt.Fprintf(out, " proven=%q", op.ProvenStrings)
		}
	case OpEnumCompare:
		fmt.Fprintf(out, " %s %%%d, %%%d", op.IntegerCompare, op.Operands[0], op.Operands[1])
	case OpUnionConstruct:
		fmt.Fprintf(out, " variant=#%d", op.UnionVariant)
		for index, operand := range op.Operands {
			field := ""
			if index < len(op.UnionFields) {
				field = op.UnionFields[index] + "="
			}
			fmt.Fprintf(out, " %s%%%d[%s]", field, operand, op.PayloadActions[index])
		}
	case OpUnionIsVariant:
		fmt.Fprintf(out, " %%%d variant=#%d", op.Operands[0], op.UnionVariant)
	case OpUnionUnwrapPayload:
		fmt.Fprintf(out, " %%%d variant=#%d[%s]", op.Operands[0], op.UnionVariant, op.PayloadActions[0])
	case OpUnionUnwrapField:
		fmt.Fprintf(out, " %%%d variant=#%d field=%s[%s]", op.Operands[0], op.UnionVariant, op.UnionField, op.PayloadActions[0])
	case OpStructConstruct:
		for index, operand := range op.Operands {
			fmt.Fprintf(out, " #%d=%%%d[%s,%s]", index, operand, op.StructOrigins[index], op.StructActions[index])
		}
	case OpForeignUnionConstruct:
		fmt.Fprintf(out, " #%d=%%%d", op.StructField, op.Operands[0])
	case OpStructSpreadFields:
		fmt.Fprintf(out, " %%%d", op.Operands[0])
		for index, action := range op.StructActions {
			fmt.Fprintf(out, " #%d[%s]", index, action)
		}
	case OpStructExtractField:
		fmt.Fprintf(out, " %%%d field=#%d[%s]", op.Operands[0], op.StructField, op.StructActions[0])
	case OpStructReplaceField:
		fmt.Fprintf(out, " %%%d field=#%d value=%%%d", op.Operands[0], op.StructField, op.Operands[1])
	case OpRegisterValueExtract, OpRegisterValueUpdate:
		formatRegisterValueOperation(out, op)
	case OpHardwareBind, OpHardwareObserve, OpHardwareRequestWrite, OpHardwareShadowObserve, OpHardwareShadowIntent, OpHardwareCommit, OpHardwareShadowKnown:
		formatHardwareOperation(out, op)
	case OpRegisterValueFitsBits, OpRegisterValueFromBits, OpRegisterValueToBits:
		formatRegisterConversionOperation(out, op)
	case OpOwnCopy, OpOwnMove, OpOwnCopyFromPlace, OpOwnMoveFromPlace,
		OpOwnInitializePlace, OpOwnReplacePlace, OpOwnDiscard, OpOwnDestroyValue, OpOwnDestroyPlace, OpOwnIsAvailable:
		formatOwnershipOperation(out, op)
	case OpCleanupTrackOwned, OpCleanupCancel, OpCleanupRestore, OpCleanupDeferRegister, OpCleanupDeferYield, OpCleanupRunScope, OpCleanupRunFunction:
		formatCleanupOperation(out, op, "      ")
	case OpArrayConstruct:
		fmt.Fprintf(out, " element=!%d length=%q", op.ArrayElementType, op.ArrayLength)
		for index, operand := range op.Operands {
			fmt.Fprintf(out, " #%d=%%%d[%s,%s,%s]", index, operand, op.ArraySegmentKinds[index], op.ArraySegmentLengths[index], op.ArrayActions[index])
		}
	case OpArrayDefaultEach:
		fmt.Fprintf(out, " factory=%s element=!%d length=%q", op.Callee, op.ArrayElementType, op.ArrayLength)
	case OpArrayDefault:
		if len(op.Operands) == 1 {
			fmt.Fprintf(out, " template=%%%d", op.Operands[0])
		}
		fmt.Fprintf(out, " element=!%d length=%q", op.ArrayElementType, op.ArrayLength)
	case OpArrayFill:
		fmt.Fprintf(out, " %%%d element=!%d length=%q", op.Operands[0], op.ArrayElementType, op.ArrayLength)
	case OpArrayLength:
		fmt.Fprintf(out, " %%%d exact=%q", op.Operands[0], op.ArrayLength)
	case OpArrayIndexInBounds:
		fmt.Fprintf(out, " %%%d, %%%d signed=%t", op.Operands[0], op.Operands[1], op.ArrayIndexSigned)
	case OpArrayExtract:
		fmt.Fprintf(out, " %%%d, %%%d bounds=%s proof=%s action=%s", op.Operands[0], op.Operands[1], op.ArrayCheckKind, op.ArrayProofKind, op.ArrayActions[0])
		if op.ArrayGuard != 0 {
			fmt.Fprintf(out, " guard=%%%d", op.ArrayGuard)
		}
	case OpArrayReplace:
		fmt.Fprintf(out, " %%%d, %%%d value=%%%d bounds=%s proof=%s", op.Operands[0], op.Operands[1], op.Operands[2], op.ArrayCheckKind, op.ArrayProofKind)
		if op.ArrayGuard != 0 {
			fmt.Fprintf(out, " guard=%%%d", op.ArrayGuard)
		}
	case OpBoundsFailure:
		fmt.Fprintf(out, " operation=%q", op.ArrayOperation)
	case OpVolatileRead, OpVolatileWrite:
		for _, operand := range op.Operands {
			fmt.Fprintf(out, " %%%d", operand)
		}
		if op.Volatile != nil {
			fmt.Fprintf(out, " member=%s physical-plan=%s", op.Volatile.MemberID, op.Volatile.PhysicalPlan)
			if op.Volatile.AccessBytes != 0 {
				fmt.Fprintf(out, " access-bytes=%d", op.Volatile.AccessBytes)
			}
			fmt.Fprintf(out, " authorization=%s@%s", op.Volatile.Authorization, formatLocation(op.Volatile.AuthorizationLocation))
			if op.UnsafeAuthorization != nil {
				fmt.Fprintf(out, " unsafe-direct@%s", formatLocation(*op.UnsafeAuthorization))
			}
		}
	case OpAtomicFence:
		fmt.Fprintf(out, " order=%s", op.AtomicOrder)
		formatAtomicEvidence(out, op.AtomicEvidence)
	case OpAtomicLoad, OpAtomicStore, OpAtomicReadModifyWrite, OpAtomicCompareExchange:
		for _, operand := range op.Operands {
			fmt.Fprintf(out, " %%%d", operand)
		}
		if facts := op.Atomic; facts != nil {
			fmt.Fprintf(out, " operation=%s element=!%d order=%s", facts.Operation, facts.Element, facts.Order)
			if facts.FailureOrder != "" {
				fmt.Fprintf(out, " failure-order=%s", facts.FailureOrder)
			}
			storage := "unknown"
			if facts.StorageResolved {
				storage = "resolved"
			}
			fmt.Fprintf(out, " storage=%s", storage)
			formatAtomicEvidence(out, op.AtomicEvidence)
			for _, path := range facts.Paths {
				name := path.Variant
				if name == "" {
					name = "normal"
				}
				fmt.Fprintf(out, " path(%s order=%s read=%t modify=%t rmw=%t release-head=%t continues=%t breaks=%t)", name, path.Order, path.ReadsStorage, path.ModifiesStorage, path.ReadModifyWrite, path.StartsReleaseHead, path.ContinuesReleaseSequence, path.BreaksReleaseSequence)
			}
		}
	default:
		if isPlaceReferenceOperation(op.Kind) {
			formatPlaceReferenceOperation(out, op)
		}
	}
	if op.Layout != 0 {
		fmt.Fprintf(out, " layout(#%d)", op.Layout)
	}
	if op.Place != nil && op.Place.Layout != 0 {
		fmt.Fprintf(out, " place-layout(#%d)", op.Place.Layout)
	}
	if op.TryHandlerKind != "" {
		fmt.Fprintf(out, " [handler=%s index=%d", op.TryHandlerKind, op.TryHandlerIndex)
		if op.Variant != "" {
			fmt.Fprintf(out, " variant=%s", op.Variant)
		}
		if op.TryHandlerGuarded {
			out.WriteString(" guarded")
		}
		if op.TryResidualPropagates {
			out.WriteString(" residual-propagates")
		}
		out.WriteByte(']')
	}
	if op.BlockExpressionID != 0 {
		fmt.Fprintf(out, " [block-result=@%d]", op.BlockExpressionID)
	}
	if op.LoopID != 0 {
		fmt.Fprintf(out, " [loop=@%d", op.LoopID)
		if op.LoopEdge != "" {
			fmt.Fprintf(out, " edge=%s", op.LoopEdge)
		}
		out.WriteByte(']')
	}
	if origin, ok := op.TerminalDiscardProvenance(); ok && op.Kind != OpDiscardValue && op.Kind != OpOwnDiscard {
		fmt.Fprintf(out, " discard-provenance=%s", origin)
	}
	formatInitializationOrigin(out, op)
	formatAllocationContext(out, op.AllocationContext)
	out.WriteString(formatUnitMetadata(op.UnitMetadata))
	out.WriteString(formatUnitDimension(op.UnitDimension))
	if len(op.Results) > 0 {
		out.WriteString(" : ")
		for index, result := range op.Results {
			if index > 0 {
				out.WriteString(", ")
			}
			fmt.Fprintf(out, "!%d [%s]", result.Type, result.Ownership)
		}
	}
	out.WriteByte(' ')
	if op.Slice != nil {
		if r := op.Slice.StaticRange; r != nil {
			fmt.Fprintf(out, "range=[%s..<%s] ", r.Start, r.EndExclusive)
		}
		if op.Slice.DynamicRange != 0 {
			fmt.Fprintf(out, "range-id=#%d ", op.Slice.DynamicRange)
		}
	}
	formatFloatSemantics(out, op.FloatSemantics)
	if op.Infallible {
		out.WriteString("infallible ")
	}
	out.WriteString(formatLocation(op.Location))
}
func formatTarget(out *strings.Builder, t BranchTarget) {
	fmt.Fprintf(out, " ^%d", t.Block)
	if len(t.Arguments) > 0 {
		out.WriteByte('(')
		for i, id := range t.Arguments {
			if i > 0 {
				out.WriteString(", ")
			}
			fmt.Fprintf(out, "%%%d", id)
		}
		out.WriteByte(')')
	}
}
func formatOptionalBlock(id BlockID) string {
	if id == 0 {
		return "none"
	}
	return fmt.Sprintf("^%d", id)
}
func formatLocation(l Location) string {
	if l.Line == 0 {
		return "loc(unknown)"
	}
	return fmt.Sprintf("loc(%q:%d:%d)", l.File, l.Line, l.Column)
}

// formatConversionProof prints an exactness proof as `proof=<basis>` and,
// for a plan-specific proof, `plan=<bits>` (semantic_ir.md § 124).
func formatConversionProof(out *strings.Builder, proof *ConversionProof) {
	if proof == nil {
		return
	}
	fmt.Fprintf(out, " proof=%s", proof.Basis)
	if proof.PlanPointerWidthBits != 0 {
		fmt.Fprintf(out, " plan=%d", proof.PlanPointerWidthBits)
	}
}

// formatTestEntry prints a test entry's explicit metadata (testing.md § 33.1).
func formatTestEntry(out *strings.Builder, entry *TestEntry) {
	fmt.Fprintf(out, "    test #%d module=%q path=%q name=%q category=%s failure=$%d %s {\n", entry.ID, entry.Module, entry.Path, entry.Name, entry.Category, entry.FailureStorage, formatLocation(entry.Source))
	for _, assertion := range entry.Assertions {
		message := ""
		if assertion.HasMessage {
			message = fmt.Sprintf(" message=%q", assertion.Message)
		}
		if assertion.RuntimeMessage {
			message = " message=runtime"
		}
		if assertion.ErrorType != "" {
			message += fmt.Sprintf(" error=%q", assertion.ErrorType)
		}
		fmt.Fprintf(out, "      #%d %s%s %s\n", assertion.ID, assertion.Kind, message, formatLocation(assertion.Location))
	}
	for _, subtest := range entry.Subtests {
		name := fmt.Sprintf("%q", subtest.Name)
		if subtest.RuntimeName {
			name = "runtime"
		}
		fmt.Fprintf(out, "      subtest #%d parent=#%d name=%s %s\n", subtest.ID, subtest.Parent, name, formatLocation(subtest.Location))
	}
	out.WriteString("    }\n")
}
