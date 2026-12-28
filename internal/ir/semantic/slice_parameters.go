package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/sema"
)

// Slice parameters (P16-36). A `ref T[]` / `ref mut T[]` parameter is a
// bounded non-owning reference value of the P16 slice type, identified only
// by element and authority; the callee receives the caller-owned borrow with
// Sema's parameter reference facts and an unknown runtime extent.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§39–41, 64–65;
// rules/mlir/semantic-ir/sec_semantic_ir_slice_v1.md — §§1–4.

// parameterType returns the Semantic IR type and ownership of a parameter.
func (b *builder) parameterType(parameter sema.FunctionParameter) (TypeID, OwnershipClass, error) {
	if b.homogeneousPack(parameter) {
		typeID, _, err := b.internSourceSliceType(packViewType(parameter.Type))
		return typeID, OwnershipSharedReference, locateUnsupportedType(err, parameter.Token)
	}
	if b.maxPackage >= sliceLoweringPackage && sourceSliceType(parameter.Type) {
		typeID, mutable, err := b.internSourceSliceType(parameter.Type)
		if err != nil {
			return 0, "", locateUnsupportedType(err, parameter.Token)
		}
		if mutable {
			return typeID, OwnershipMutableReference, nil
		}
		return typeID, OwnershipSharedReference, nil
	}
	typeID, err := b.internType(parameter.Type)
	if err != nil {
		return 0, "", locateUnsupportedType(err, parameter.Token)
	}
	ownership, err := ownershipForParameter(parameter, b.maxPackage, b.lowersOwnership())
	return typeID, ownership, err
}

// internSourceSliceType interns a source `ref T[]` / `ref mut T[]` (or the
// bare slice type) as the P16 slice type of its element and authority.
func (b *builder) internSourceSliceType(t sema.Type) (TypeID, bool, error) {
	mutable, source := false, t
	if t.Kind == sema.ReferenceType && t.Element != nil {
		mutable = t.ReferenceMutable
		t = *t.Element
	}
	if t.Kind != sema.SliceType || t.Element == nil {
		return 0, false, &UnsupportedFeatureError{Feature: "slice type " + t.Name, Package: b.maxPackage}
	}
	element, err := b.internType(*t.Element)
	if err != nil {
		return 0, false, err
	}
	typeID, err := b.module.Types.InternSlice(element, mutable)
	if _, seen := b.semaTypes[typeID]; err == nil && !seen {
		// The descriptor's layout record and call transport are requested for
		// the source type, as for every other interned type.
		b.semaTypes[typeID] = source
	}
	return typeID, mutable, err
}

// sourceTypeOf returns the resolved source type of an interned type. Lowering
// interns the reference types of implicit borrows, such as receivers and
// iterator views, from their element alone; their source type is the reference
// to that element's source type, so they get the same layout record as a
// written `ref T`. A Result interned from its two channels is rebuilt the
// same way.
// Rules: rules/memory/layout.md — § 21(6);
// rules/mlir/packages/sec-mlir-dialect_package26.md — § 7.
func (b *builder) sourceTypeOf(id TypeID) (sema.Type, bool) {
	if source, ok := b.semaTypes[id]; ok {
		return source, true
	}
	typ, ok := b.module.Types.Lookup(id)
	if ok && typ.Kind == TypeResult {
		// A failure operation's own Result, such as the one of a fallible
		// string build, is interned from its two channels.
		success, successOK := b.sourceTypeOf(typ.Success)
		failure, failureOK := b.sourceTypeOf(typ.Error)
		return sema.Type{Name: "Result", Kind: sema.ResultType, TypeArgs: []sema.Type{success, failure}}, successOK && failureOK
	}
	if !ok || typ.Kind != TypeReference {
		return sema.Type{}, false
	}
	element, ok := b.sourceTypeOf(typ.Element)
	if !ok {
		return sema.Type{}, false
	}
	name := "ref " + element.Name
	if typ.Mutable {
		name = "ref mut " + element.Name
	}
	return sema.Type{Name: name, Kind: sema.ReferenceType, Element: &element, ReferenceMutable: typ.Mutable}, true
}

// lowerSliceArgument produces the argument for a slice parameter of type
// param. A fresh slice expression (`ref data[..]`) is built as usual. An
// existing holder is passed as Sema resolved it (§ 65): a shared slice with
// slice.copy-shared under its own borrow, a mutable slice with an implicit
// full-range slice.reborrow-mut under a new borrow, so the caller keeps its
// holder. A mutable holder passed to a shared parameter instead grants a
// full-range shared reborrow; a mutable descriptor is never copied.
// Non-holder mutable slices also use the resolved shared pass, after evaluating
// the original expression once with its own authority and creation/return facts.
// Rules: rules/memory/borrowing.md — §15.3(2)–(3);
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§39–41,64–65.
func (fb *functionBuilder) lowerSliceArgument(arg ast.Expression, param TypeID) (builtValue, error) {
	paramType, _ := fb.owner.module.Types.Lookup(param)
	holder, named := arg.(*ast.Identifier)
	if !named {
		if value, handled, err := fb.reborrowMutableSliceField(arg, param); handled {
			return value, err
		}
		if value, handled, err := fb.borrowWholeOwner(arg, param); handled {
			return value, err
		}
		var value builtValue
		var err error
		if call, ok := arg.(*ast.CallExpression); ok {
			// The pass is applied below to the returned value; evaluating
			// the call must retain its own result facts and mutable type.
			value, err = fb.buildCall(call)
		} else {
			value, err = fb.buildExpr(arg, param)
		}
		if err != nil {
			return builtValue{}, err
		}
		if value.typ != param {
			sourceType, _ := fb.owner.module.Types.Lookup(value.typ)
			if paramType.Kind == TypeSharedSlice && sourceType.Kind == TypeMutableSlice && sourceType.Element == paramType.Element {
				use, ok := fb.owner.referenceUseOf(arg)
				metadata := fb.references[value.id]
				if !ok || use.Kind != sema.ReferenceUsePass || !use.Facts.Checkable() || use.Facts.MutableAuthority || metadata == nil {
					return builtValue{}, fmt.Errorf("mutable slice expression argument has no resolved shared pass")
				}
				return fb.reborrowWholeSlice(value, metadata, false, use.Facts, location(expressionToken(arg)))
			}
			return builtValue{}, fb.unsupported("slice argument whose type differs from its parameter", expressionToken(arg))
		}
		return value, nil
	}
	source, metadata, err := fb.referenceHolder(holder)
	if err != nil {
		return builtValue{}, err
	}
	sourceType, _ := fb.owner.module.Types.Lookup(source.typ)
	loc := location(holder.Token)
	if sharedBoundedView(paramType.Kind) {
		if sourceType.Kind == TypeMutableSlice && sourceType.Element == paramType.Element {
			use, ok := fb.owner.referenceUseOf(holder)
			if !ok || use.Kind != sema.ReferenceUsePass || !use.Facts.Checkable() || use.Facts.MutableAuthority {
				return builtValue{}, fmt.Errorf("mutable slice argument %s has no resolved shared pass", holder.Value)
			}
			return fb.reborrowWholeSlice(source, metadata, false, use.Facts, loc)
		}
		if source.typ != param {
			return builtValue{}, fb.unsupported("passing a mutable slice holder to a shared slice parameter", holder.Token)
		}
		copied := cloneReferenceMetadata(metadata)
		copied.SourceBorrow = copied.Borrow
		value := fb.newValue(param, OwnershipSharedReference, loc)
		fb.emit(Operation{Kind: OpSliceCopyShared, Operands: []ValueID{source.id}, Results: []Value{value}, Reference: copied, Location: loc})
		fb.recordReference(value.ID, copied)
		return builtValue{id: value.ID, typ: param}, nil
	}
	if sourceType.Kind != TypeMutableSlice || source.typ != param {
		return builtValue{}, fb.unsupported("passing a shared slice holder to a mutable slice parameter", holder.Token)
	}
	use, ok := fb.owner.referenceUseOf(holder)
	if !ok || use.Kind != sema.ReferenceUsePass {
		return builtValue{}, fmt.Errorf("mutable slice argument %s has no resolved pass", holder.Value)
	}
	return fb.reborrowWholeSlice(source, metadata, true, use.Facts, loc)
}

// borrowWholeOwner lowers `ref owner` or `ref mut owner` for a slice parameter
// when owner is an owning T[]: the argument's type is written `ref T[]`, the
// slice type itself, so the parameter views every element, exactly like
// `ref owner[..]`. The backing of Arena.FromBuffer is written the same way over
// a fixed byte array (arena.md § 10(1)). It reports false for any other
// argument.
// Rules: rules/types/types.md — § 30(4), (7);
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 16, 33-36.
func (fb *functionBuilder) borrowWholeOwner(arg ast.Expression, param TypeID) (builtValue, bool, error) {
	reference, ok := arg.(*ast.RefExpression)
	if !ok {
		return builtValue{}, false, nil
	}
	if _, view := reference.Value.(*ast.SliceExpression); view {
		return builtValue{}, false, nil
	}
	owner, typed := fb.owner.analyzer.TypeOf(reference.Value)
	if !typed || owner.Kind != sema.ArrayType || owner.Element == nil {
		return builtValue{}, false, nil
	}
	source := sema.SliceSourceDynamicArray
	length, fixed := sema.FixedArrayLength(owner)
	if fixed {
		source = sema.SliceSourceFixedArray
	} else {
		length = nil
	}
	plan, planned := fb.owner.analyzer.ResolvedReferencePlanOf(reference)
	if !planned {
		return builtValue{}, false, nil
	}
	if !fixed && plan.Facts.InvalidationDomain == 0 {
		plan.Facts.InvalidationDomain = fb.owner.analyzer.WholeSliceDomainOf(plan.Place)
	}
	whole := &ast.RefExpression{Token: reference.Token, Mutable: reference.Mutable, Value: &ast.SliceExpression{Token: reference.Token, Left: reference.Value}}
	mode := sema.SliceShared
	if reference.Mutable {
		mode = sema.SliceMutable
	}
	value, err := fb.lowerSliceCreation(whole, sema.ResolvedSliceCreationPlan{
		EvaluationOrder: []sema.SliceOperand{sema.SliceOperandSource}, Mode: mode, SourceKind: source, SourceLength: length,
		ElementType: *owner.Element, SourcePlace: plan.Place, SourceSliceType: owner,
		CheckKind: sema.SliceRangeProvenSafe, ProofKind: "source-open-bound",
		BorrowID: plan.Facts.Borrow, LifetimeID: plan.Facts.Lifetime, ReferenceFacts: plan,
	})
	if err == nil && value.typ != param {
		err = fb.unsupported("whole-owner slice argument whose type differs from its parameter", reference.Token)
	}
	return value, true, err
}

// wholeOwnerView builds the shared `ref owner` of an owning T[] where a value of
// type ref T[] is expected: a slice over every element, like `ref owner[..]`.
// It reports false for any other expression.
// Rules: rules/collections/collections.md — § 7.3; rules/types/types.md — § 30(4), (7).
func (fb *functionBuilder) wholeOwnerView(expr ast.Expression, expected TypeID) (builtValue, bool, error) {
	reference, ok := expr.(*ast.RefExpression)
	if view, known := fb.owner.module.Types.Lookup(expected); !ok || reference.Mutable || !known || view.Kind != TypeSharedSlice {
		return builtValue{}, false, nil
	}
	return fb.borrowWholeOwner(reference, expected)
}

// reborrowMutableSliceField lends a mutable slice stored in an aggregate to a
// call for the duration of the call; the aggregate keeps the slice. It reports
// false for any other argument.
// Rules: rules/memory/borrowing.md — §§ 11.3, 15.3(2)-(3);
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 39-41, 65.
func (fb *functionBuilder) reborrowMutableSliceField(arg ast.Expression, param TypeID) (builtValue, bool, error) {
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(arg)
	if _, contained := fb.owner.analyzer.ResolvedContainedReadOf(arg); !ok || !contained || !sourceSliceType(typ) || !typ.ReferenceMutable {
		return builtValue{}, false, nil
	}
	held, metadata, _, err := fb.readContainedHolder(arg)
	if err != nil {
		return builtValue{}, true, err
	}
	target, _ := fb.owner.module.Types.Lookup(param)
	fb.callBorrows++
	borrow := firstCallBorrow + fb.callBorrows
	value, err := fb.reborrowWholeSlice(held, metadata, target.Kind == TypeMutableSlice, sema.ReferenceFacts{Borrow: sema.BorrowID(borrow), Lifetime: sema.LifetimeID(borrow)}, location(expressionToken(arg)))
	return value, true, err
}

// reborrowWholeSlice reborrows the complete extent of a slice holder under the
// new borrow/lifetime of facts, keeping every other source fact: the holder's
// validity is checked, its length observed, the open range normalized and
// slice.reborrow-shared / slice.reborrow-mut emitted (the form of
// `ref source[..]`).
func (fb *functionBuilder) reborrowWholeSlice(source builtValue, metadata *ReferenceMetadata, mutable bool, facts sema.ReferenceFacts, loc Location) (builtValue, error) {
	sourceType, _ := fb.owner.module.Types.Lookup(source.typ)
	if mutable && sourceType.Kind != TypeMutableSlice {
		return builtValue{}, &UnsupportedFeatureError{Feature: "mutable reborrow of a shared slice", Package: fb.owner.maxPackage, Location: loc}
	}
	typ, err := fb.owner.module.Types.InternSlice(sourceType.Element, mutable)
	if err != nil {
		return builtValue{}, err
	}
	guard, err := fb.validateReference(source, metadata, loc)
	if err != nil {
		return builtValue{}, err
	}
	uintType := fb.owner.module.Types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	extent := fb.result(Operation{Kind: OpSliceLength, Operands: []ValueID{source.id}, ReferenceGuard: guard, Location: loc}, uintType)
	start, length := fb.newValue(uintType, OwnershipImmediate, loc), fb.newValue(uintType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpSliceRangeNormalize, Operands: []ValueID{extent.id}, Results: []Value{start, length},
		SliceRange: &SliceRangeMetadata{ProofKind: SliceRangeProofOpenBound}, Location: loc})
	derived := cloneReferenceMetadata(metadata)
	derived.Borrow, derived.Lifetime, derived.SourceBorrow = uint32(facts.Borrow), uint32(facts.Lifetime), metadata.Borrow
	kind, ownership := OpSliceReborrowShared, OwnershipSharedReference
	if mutable {
		kind, ownership = OpSliceReborrowMutable, OwnershipMutableReference
	}
	value := fb.newValue(typ, ownership, loc)
	slice := SliceFacts{Element: sourceType.Element, Mutable: mutable, Reference: *derived, RuntimeLength: length.ID}
	fb.emit(Operation{Kind: kind, Operands: []ValueID{source.id, start.ID, length.ID}, Results: []Value{value},
		Reference: derived, Slice: &slice, ReferenceGuard: guard, Location: loc})
	fb.recordReference(value.ID, derived)
	return builtValue{id: value.ID, typ: typ}, nil
}

// internSignatureType interns a parameter or result type of a signature: a
// slice is the P16 slice type of its element and authority, any other type
// its ordinary Semantic IR type.
func (b *builder) internSignatureType(t sema.Type) (TypeID, error) {
	if b.maxPackage >= sliceLoweringPackage && sourceSliceType(t) {
		typeID, _, err := b.internSourceSliceType(t)
		return typeID, err
	}
	return b.internType(t)
}
