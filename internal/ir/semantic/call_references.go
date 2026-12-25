package semantic

import (
	"fmt"
	"slices"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// firstCallBorrow starts the borrow identities the builder gives call-bounded
// references, above every identity Sema assigns.
const firstCallBorrow = 1 << 28

// callReference is one argument validated for the duration of its call: the
// reference it was checked through, and how many operations that may end an
// epoch the function had emitted by then.
type callReference struct {
	argument ValueID
	operand  ValueID
	source   builtValue
	metadata *ReferenceMetadata
	endings  int
	loc      Location
}

// callBoundary is what one call shows its callee and gets back: the operands,
// the ones that lend an Arena the callee keeps valid, and the result type.
// callee and first, the operand of its first declared parameter, are set when
// its return summary maps to these operands.
type callBoundary struct {
	arguments []ValueID
	preserved []int
	returned  TypeID
	callee    *sema.Function
	first     int
}

// buildCallReference builds one reference argument or receiver of a call, so
// that a dynamic-epoch reference named by expr itself becomes a call-bounded
// one.
// Rules: rules/memory/reference_model.md — § 45(6).
func (fb *functionBuilder) buildCallReference(expr ast.Expression, expected TypeID) (builtValue, error) {
	outer := fb.callArgument
	fb.callArgument = expr
	value, err := fb.buildExpr(expr, expected)
	fb.callArgument = outer
	if err != nil {
		return value, err
	}
	return fb.boundReferenceValue(value, expected, locationFromExpression(expr))
}

// boundReferenceValue validates a dynamic-epoch reference no holder names, such
// as the result of another call, for the call it is an argument of.
// Rules: rules/memory/reference_model.md — § 45(6).
func (fb *functionBuilder) boundReferenceValue(value builtValue, expected TypeID, loc Location) (builtValue, error) {
	metadata, known := fb.valueReference(value.id)
	source, isReference := referenceType(fb.owner.module.Types, value.typ)
	if !known || !isReference || metadata.Validity != ReferenceDynamicEpoch {
		return value, nil
	}
	if _, err := fb.validateReference(value, metadata, loc); err != nil {
		return builtValue{}, err
	}
	target, typed := referenceType(fb.owner.module.Types, expected)
	return fb.boundReference(value.id, value, metadata, source.Element, source.Mutable && (!typed || target.Mutable), loc), nil
}

// isCallArgument reports a borrow that is the argument or receiver being
// built, written out or implied at the call.
// Rules: rules/memory/reference_model.md — § 45(6).
func (fb *functionBuilder) isCallArgument(reference *ast.RefExpression) bool {
	return fb.callArgument != nil && (ast.Expression(reference) == fb.callArgument || reference.Value == fb.callArgument)
}

// boundReference derives the reference a callee receives for a dynamic-epoch
// one that was just validated: a reborrow of operand, proven for the call and
// never kept past it.
//
// Rules:
//   - rules/memory/reference_model.md — § 45(6)
//   - rules/memory/borrowing.md — § 11.3
func (fb *functionBuilder) boundReference(operand ValueID, source builtValue, metadata *ReferenceMetadata, element TypeID, mutable bool, loc Location) builtValue {
	bounded := *metadata
	fb.callBorrows++
	bounded.Borrow = firstCallBorrow + fb.callBorrows
	bounded.Lifetime = bounded.Borrow
	bounded.SourceBorrow = metadata.Borrow
	bounded.Validity, bounded.ProofProvenance = ReferenceProven, sema.ReferenceProofCallBounded
	bounded.InvalidationDomain, bounded.EpochDependency = 0, 0
	kind, ownership := OpReferenceReborrowShared, OwnershipSharedReference
	if mutable {
		kind, ownership = OpReferenceReborrowMutable, OwnershipMutableReference
	}
	referenceType := fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: element, Mutable: mutable})
	value := fb.newValue(referenceType, ownership, loc)
	fb.emit(Operation{Kind: kind, Operands: []ValueID{operand}, Results: []Value{value}, Reference: &bounded, Location: loc})
	fb.recordReference(value.ID, &bounded)
	fb.callReferences = append(fb.callReferences, callReference{argument: value.ID, operand: operand, source: source, metadata: metadata, endings: fb.epochEndings, loc: loc})
	return builtValue{id: value.ID, typ: referenceType}
}

// settleCallReferences completes the arguments validated for a call that is
// about to be emitted. A reference is validated again when a
// later argument may have ended its epoch. One validation covers the call only
// if the callee cannot end the epoch itself, so another argument that lets it
// reach an Arena is refused unless preserved lists it as one the callee is
// proven not to reset, and so is a result that could keep the reference.
//
// Rules:
//   - rules/memory/reference_model.md — § 45(6)
//   - rules/memory/arena.md — § 132(7)
func (fb *functionBuilder) settleCallReferences(call callBoundary, token lexer.Token) error {
	var bounded, others []callReference
	for _, reference := range fb.callReferences {
		if slices.Contains(call.arguments, reference.argument) {
			bounded = append(bounded, reference)
		} else {
			others = append(others, reference)
		}
	}
	if len(bounded) == 0 {
		return nil
	}
	fb.callReferences = others
	validated := map[ValueID]bool{}
	for _, reference := range bounded {
		if reference.endings != fb.epochEndings && !validated[reference.source.id] {
			validated[reference.source.id] = true
			if _, err := fb.validateReference(reference.source, reference.metadata, reference.loc); err != nil {
				return err
			}
		}
		for position, argument := range call.arguments {
			typ, _ := fb.valueType(argument)
			if argument != reference.argument && !slices.Contains(call.preserved, position) && fb.mayEndEpoch(typ, map[TypeID]bool{}) {
				return fb.unsupported("a call that receives an Arena reference together with an Arena it could reset", token)
			}
		}
	}
	if !fb.typeHoldsReference(call.returned, map[TypeID]bool{}) {
		return nil
	}
	return fb.checkReturnedArgument(call, bounded, token)
}

// checkReturnedArgument accepts a direct reference returned by a call that
// received call-bounded ones, when the callee's return summary tells what it
// refers to: only other storage, or only the referent of one such argument.
// The caller then keeps that argument's domain and epoch for the result.
//
// Rules:
//   - rules/memory/reference_model.md — § 45(6)
//   - rules/memory/lifetime_analysis.md — § 28
func (fb *functionBuilder) checkReturnedArgument(call callBoundary, bounded []callReference, token lexer.Token) error {
	returned, _ := fb.owner.module.Types.Lookup(call.returned)
	if call.callee == nil || returned.Kind != TypeReference {
		return fb.unsupported("a call that receives an Arena reference and returns a value that may hold it", token)
	}
	summary, known := fb.owner.analyzer.ReturnReferenceSummaryOf(*call.callee)
	if !known || summary.Unknown {
		return fb.unsupported("a call that receives an Arena reference and returns a reference of unknown origin", token)
	}
	var source ValueID
	for index, origin := range summary.Origins {
		position := 0
		if origin.Kind == sema.ReturnOriginParameter {
			position = call.first + origin.Parameter
		}
		if origin.Pack || position >= len(call.arguments) {
			return fb.unsupported("a call that receives an Arena reference and returns a reference of unknown origin", token)
		}
		var argument ValueID
		if origin.Kind != sema.ReturnOriginStatic && slices.ContainsFunc(bounded, func(reference callReference) bool { return reference.argument == call.arguments[position] }) {
			argument = call.arguments[position]
		}
		if index > 0 && argument != source {
			return fb.unsupported("a call that may return an Arena reference or another one", token)
		}
		source = argument
	}
	return nil
}

// preservedArenas lists the operands of a call that lend the callee an Arena
// Sema's summary proves it does not reset. first is the operand of the first
// declared parameter; a call whose operands do not follow the parameters one
// by one lists none.
//
// Rules:
//   - rules/memory/reference_model.md — § 45(6)
//   - rules/memory/arena.md — §§ 44, 132(7)
func preservedArenas(callee sema.Function, first, operands int) []int {
	if callee.Extern || operands != first+len(callee.Parameters) {
		return nil
	}
	var preserved []int
	for index := range callee.Parameters {
		if sema.LendsMutableArena(callee, index) && !slices.Contains(callee.ArenaParameterResets, index) {
			preserved = append(preserved, first+index)
		}
	}
	return preserved
}

// verifyPreservedArenas checks that every operand a call claims to preserve
// lends a mutable Arena to a Sec callee.
// Rules: rules/memory/reference_model.md — § 45(6).
func verifyPreservedArenas(types *TypeTable, op Operation, values map[ValueID]Value) error {
	for index, position := range op.PreservedArenas {
		if op.Kind != OpDirectCall || position < 0 || position >= len(op.Operands) || index > 0 && position <= op.PreservedArenas[index-1] {
			return fmt.Errorf("invalid preserved Arena operand %d", position)
		}
		reference, ok := referenceType(types, values[op.Operands[position]].Type)
		if !ok || !reference.Mutable || !typeHasKind(types, reference.Element, TypeArena) {
			return fmt.Errorf("preserved operand %d is not a mutable Arena reference", position)
		}
	}
	return nil
}

// secondCallReference derives another reference for a second call from the
// source an argument was validated through, such as the getter of a compound
// property update. ok is false for an ordinary argument.
// Rules: rules/memory/reference_model.md — § 45(6); rules/declarations/properties.md — § 7.
func (fb *functionBuilder) secondCallReference(argument builtValue, mutable bool) (builtValue, bool) {
	for _, reference := range fb.callReferences {
		if reference.argument == argument.id {
			typ, _ := fb.owner.module.Types.Lookup(argument.typ)
			return fb.boundReference(reference.operand, reference.source, reference.metadata, typ.Element, mutable, reference.loc), true
		}
	}
	return builtValue{}, false
}

// mayEndEpoch reports whether a value of the type gives its receiver an Arena
// to reset, release or destroy. A shared reference does not; a kind not known
// to be harmless does.
// Rules: rules/memory/arena.md — §§ 38, 132(7).
func (fb *functionBuilder) mayEndEpoch(id TypeID, seen map[TypeID]bool) bool {
	return fb.reachesType(id, seen, func(typ Type) (bool, bool) {
		switch typ.Kind {
		case TypeArena:
			return true, true
		case TypeReference, TypeSharedSlice:
			return false, typ.Kind == TypeSharedSlice || !typ.Mutable
		case TypeNamed, TypeResult, TypeUnion, TypeStruct, TypeArray, TypeDynamicArray, TypeMutableSlice, TypePlace:
			return false, false
		case TypeVoid, TypeNever, TypeBool, TypeByte, TypeChar, TypeRune, TypeString, TypeStringView, TypeDecimal, TypeDecimal128,
			TypeInt, TypeUint, TypeFloat, TypeArithmeticFailureReason, TypeCoreError, TypeEnum, TypeRegister, TypeAllocationContext,
			TypeCSignature, TypeHardwareInstance, TypeAtomic, TypeUnitDimension, TypeRawPointer:
			return false, true
		}
		return true, true
	})
}

// typeHoldsReference reports whether a value of the type may carry a reference.
// Rules: rules/memory/reference_model.md — § 45(6).
func (fb *functionBuilder) typeHoldsReference(id TypeID, seen map[TypeID]bool) bool {
	return fb.reachesType(id, seen, func(typ Type) (bool, bool) {
		switch typ.Kind {
		case TypeReference, TypeSharedSlice, TypeMutableSlice, TypeStringView:
			return true, true
		}
		return false, false
	})
}

// reachesType walks the types a value holds until found decides one. found
// returns its answer and whether that answer is final for the type.
// Rules: rules/memory/reference_model.md — § 45(6).
func (fb *functionBuilder) reachesType(id TypeID, seen map[TypeID]bool, found func(Type) (bool, bool)) bool {
	typ, known := fb.owner.module.Types.Lookup(id)
	if !known || seen[id] {
		return false
	}
	seen[id] = true
	if answer, final := found(typ); final {
		return answer
	}
	reaches := func(next TypeID) bool { return next != 0 && fb.reachesType(next, seen, found) }
	if reaches(typ.Base) || reaches(typ.Element) || reaches(typ.Success) || reaches(typ.Error) {
		return true
	}
	if definition, ok := structDefinition(fb.owner.module, id); ok {
		for _, field := range definition.Fields {
			if reaches(field.Type) {
				return true
			}
		}
	}
	for _, definition := range fb.owner.module.Unions {
		if definition.TypeID != id {
			continue
		}
		for _, variant := range definition.Variants {
			if reaches(variant.Payload) {
				return true
			}
			for _, field := range variant.PayloadFields {
				if reaches(field.Type) {
					return true
				}
			}
		}
	}
	return false
}

// endsEpochs reports whether an operation may end an Arena epoch.
// Rules: rules/memory/arena.md — § 132(7).
func endsEpochs(kind OpKind) bool {
	switch kind {
	case OpDirectCall, OpForeignCall, OpArenaReset, OpArenaRelease, OpArenaDestroy, OpStorageAdvanceEpoch, OpStorageEndDomain, OpStorageReclaim:
		return true
	}
	return false
}

// dereferencedSource finds the reference a Place built in this function was
// dereferenced from.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — § 78.
func (fb *functionBuilder) dereferencedSource(place ValueID) (builtValue, bool) {
	for {
		op, ok := fb.definitionOf(place)
		if !ok || len(op.Operands) == 0 {
			return builtValue{}, false
		}
		if op.Kind == OpReferenceDerefPlace {
			typ, known := fb.valueType(op.Operands[0])
			return builtValue{id: op.Operands[0], typ: typ}, known
		}
		if op.Kind != OpPlaceField && op.Kind != OpPlaceArrayElement && op.Kind != OpDynamicArrayElementPlace && op.Kind != OpPlaceUnionPayload {
			return builtValue{}, false
		}
		place = op.Operands[0]
	}
}

// definitionOf finds the operation of this function that defines a value.
// Rules: rules/compiler/semantic_ir.md — § 96(5).
func (fb *functionBuilder) definitionOf(id ValueID) (Operation, bool) {
	for _, block := range fb.fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				if result.ID == id {
					return op, true
				}
			}
		}
	}
	return Operation{}, false
}

// referenceCallResult emits a call whose result is a reference with the
// caller-side facts Sema instantiated for it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 61-62.
func (fb *functionBuilder) referenceCallResult(op Operation, ret TypeID, returned sema.Type, facts sema.ReferenceFacts) builtValue {
	ownership := OwnershipSharedReference
	if returned.ReferenceMutable {
		ownership = OwnershipMutableReference
	}
	metadata := referenceMetadataOf(facts)
	value := fb.newValue(ret, ownership, op.Location)
	op.Results = []Value{value}
	op.Reference = metadata
	fb.emit(op)
	fb.recordReference(value.ID, metadata)
	return builtValue{id: value.ID, typ: ret}
}
