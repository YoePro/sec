package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// Slice holder transfers (P16-36; package16 §§ 39–41). Copying a shared slice
// holder is slice.copy-shared: the bounded reference value is duplicated
// under the same borrow, storage, range and epoch, and no element is copied.
// A mutable slice is move-only: `let moved :<- source` is slice.move-mut,
// which transfers the holder obligation; Sema makes the source unavailable.
// Returned slices are separate (P16-27).

// lowerSliceHolderTransfer lowers a named slice holder used as a value. It
// reports false for a non-slice identifier.
func (fb *functionBuilder) lowerSliceHolderTransfer(holder *ast.Identifier) (builtValue, bool, error) {
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(holder)
	if !ok {
		return builtValue{}, false, nil
	}
	held, ok := fb.bindings[fact.ID]
	if !ok {
		return builtValue{}, false, nil
	}
	typ, _ := fb.owner.module.Types.Lookup(held.typ)
	if !boundedView(typ.Kind) {
		return builtValue{}, false, nil
	}
	plan, planned := fb.owner.analyzer.ResolvedTransferPlanOf(holder)
	source, metadata, err := fb.referenceHolder(holder)
	if err != nil {
		return builtValue{}, true, err
	}
	if use, used := fb.owner.referenceUseOf(holder); planned && plan.Site == sema.TransferSiteReturn || used && use.Kind == sema.ReferenceUseReturn {
		// Returning a holder hands over its own bounded reference value: a
		// shared slice is copyable and a mutable one is moved out by the
		// return (package16 § 66; package15 §§ 60-61). The function's
		// return-origin summary is checked by the verifier.
		return source, true, nil
	}
	loc := location(holder.Token)
	kind, ownership := OpSliceCopyShared, OwnershipSharedReference
	if typ.Kind == TypeMutableSlice {
		if !planned || plan.Action != sema.TransferMove {
			return builtValue{}, true, fb.unsupported("mutable slice holder used as a value without a resolved move", holder.Token)
		}
		kind, ownership = OpSliceMoveMutable, OwnershipMutableReference
	} else if planned && plan.Action != sema.TransferCopyTrivial {
		return builtValue{}, true, fb.unsupported("shared slice holder transfer "+string(plan.Action), holder.Token)
	}
	transferred := cloneReferenceMetadata(metadata)
	transferred.SourceBorrow = transferred.Borrow
	value := fb.newValue(source.typ, ownership, loc)
	fb.emit(Operation{Kind: kind, Operands: []ValueID{source.id}, Results: []Value{value}, Reference: transferred, Location: loc})
	fb.recordReference(value.ID, transferred)
	return builtValue{id: value.ID, typ: source.typ}, true, nil
}

// lowerSliceHolderReborrow lowers `ref source` / `ref mut source` over a slice
// holder (MD-061 explicit reborrow) as a reborrow of the holder's complete
// extent under Sema's new borrow. It reports false for a non-slice holder.
func (fb *functionBuilder) lowerSliceHolderReborrow(expr *ast.RefExpression, holder ast.Expression) (builtValue, bool, error) {
	source, resolved := fb.owner.analyzer.ResolvedTypeOf(holder)
	if !resolved || !sourceSliceType(source) {
		return builtValue{}, false, nil
	}
	plan, ok := fb.owner.analyzer.ResolvedReferencePlanOf(expr)
	_, contained := fb.owner.analyzer.ResolvedContainedReadOf(holder)
	if !ok || !plan.Reborrow && !contained || !plan.Facts.Checkable() {
		return builtValue{}, true, fb.unsupported("slice holder reborrow without a resolved reborrow plan", expr.Token)
	}
	value, metadata, err := fb.sliceSourceValue(holder)
	if err != nil {
		return builtValue{}, true, err
	}
	result, err := fb.reborrowWholeSlice(value, metadata, expr.Mutable, plan.Facts, location(expr.Token))
	return result, true, err
}

// moveMutableSliceField moves a mutable slice out of a field of an aggregate
// the function holds as a value: the exclusive holder obligation passes to the
// result, and Sema makes the field unavailable. It reports false when expr is
// not such a move.
// Rules: rules/memory/copy_move.md — § 4; rules/memory/borrowing.md — §§ 12-14;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 39-41.
func (fb *functionBuilder) moveMutableSliceField(expr ast.Expression) (builtValue, bool, error) {
	if plan, planned := fb.owner.analyzer.ResolvedTransferPlanOf(expr); planned && plan.Action != sema.TransferMove {
		return builtValue{}, false, nil
	} else if use, used := fb.owner.referenceUseOf(expr); !planned && !(used && use.Kind == sema.ReferenceUseReturn) {
		return builtValue{}, false, nil
	}
	root, steps := referencePath(expr)
	if root == nil || len(steps) == 0 {
		return builtValue{}, false, nil
	}
	for _, step := range steps {
		if _, field := step.(*ast.MemberExpression); !field {
			return builtValue{}, false, nil
		}
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(root)
	if !ok {
		return builtValue{}, false, nil
	}
	aggregate, ok := fb.bindings[fact.ID]
	if !ok || aggregate.storage != 0 || aggregate.capture != 0 || aggregate.referent != 0 || fb.isOwnedStorage(fact.ID) {
		return builtValue{}, false, nil
	}
	if typ, _ := fb.owner.module.Types.Lookup(aggregate.typ); typ.Kind != TypeStruct {
		return builtValue{}, false, nil
	}
	held, metadata, contained, err := fb.readContainedHolder(expr)
	if !contained || err != nil {
		return builtValue{}, contained, err
	}
	if typ, _ := fb.owner.module.Types.Lookup(held.typ); typ.Kind != TypeMutableSlice {
		return builtValue{}, false, nil
	}
	loc := location(expressionToken(expr))
	transferred := cloneReferenceMetadata(metadata)
	transferred.SourceBorrow = transferred.Borrow
	value := fb.newValue(held.typ, OwnershipMutableReference, loc)
	fb.emit(Operation{Kind: OpSliceMoveMutable, Operands: []ValueID{held.id}, Results: []Value{value}, Reference: transferred, Location: loc})
	fb.recordReference(value.ID, transferred)
	return builtValue{id: value.ID, typ: held.typ}, true, nil
}
