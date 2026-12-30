package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

const (
	// LoopForSlice is iteration over a bounded slice `ref T[]`.
	LoopForSlice LoopKind = "for-slice"
	// LoopForDynamicArray is iteration over an owning dynamic array `T[]`.
	LoopForDynamicArray LoopKind = "for-dynamic-array"
)

// sequenceSource is the once-evaluated source of one iteration: a slice
// holder with its reference facts, or the Place of a dynamic-array owner with
// the facts of its backing domain.
type sequenceSource struct {
	value    builtValue
	element  TypeID
	mutable  bool
	dynamic  bool
	facts    *ReferenceMetadata
	validity ValueID
	owner    *PlaceMetadata
	// fixed is the element count of a fixed array reached as a Place.
	fixed *big.Int
	// signedIndex reports a position of a signed source integer type.
	signedIndex bool
	// borrow is the element borrow of a `for ref` loop, or nil.
	borrow *sema.ResolvedSequenceLoopBorrow
}

// buildSequenceReferenceFor lowers `for ref item in values` and `for ref mut
// item in values` over a fixed array, a slice or an owning dynamic array:
// each iteration borrows the current element Place, so no element is copied
// or moved and any element type is admitted.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 6–8, 16, 17;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 60–63.
func (fb *functionBuilder) buildSequenceReferenceFor(stmt *ast.ForStatement, typ sema.Type) (bool, error) {
	borrow, ok := fb.owner.analyzer.ResolvedSequenceLoopBorrowOf(stmt)
	if !ok || fb.owner.maxPackage < sliceLoweringPackage || stmt.Step != nil {
		return false, nil
	}
	if !borrow.Element.Facts.Checkable() {
		return true, fb.unsupported("for with an uncheckable element reference", stmt.Token)
	}
	loc := location(stmt.Token)
	if sourceSliceType(typ) {
		source, err := fb.sequenceSourceOf(stmt.Iterable, true, loc)
		if err != nil {
			return true, err
		}
		source.borrow = &borrow
		return true, fb.buildSequenceLoop(stmt, source, loc)
	}
	if typ.Kind == sema.ReferenceType && typ.Element != nil {
		typ = *typ.Element
	}
	if _, dynamic := sema.ResolveDynamicArrayPlan(typ); dynamic {
		source, err := fb.sequenceSourceOf(stmt.Iterable, false, loc)
		if err != nil {
			return true, err
		}
		source.borrow = &borrow
		return true, fb.buildSequenceLoop(stmt, source, loc)
	}
	length, fixed := sema.FixedArrayLength(typ)
	if !fixed || !borrow.HasSource {
		return false, nil
	}
	mutable := borrow.Element.Facts.MutableAuthority
	place, facts, err := fb.fixedSliceSourcePlace(&ast.RefExpression{Token: expressionToken(stmt.Iterable), Mutable: mutable, Value: stmt.Iterable}, borrow.Source)
	if err != nil {
		return true, err
	}
	placeType, _ := fb.owner.module.Types.Lookup(place.typ)
	// A named array has the elements of the array it names (types.md § 22.1).
	arrayType, known := fb.owner.module.Types.Lookup(integerCarrierOf(fb.owner.module.Types, placeType.Element))
	if !known || arrayType.Kind != TypeArray {
		return true, fb.unsupported("for ref source type", stmt.Token)
	}
	source := sequenceSource{value: place, element: arrayType.Element, mutable: placeType.Mutable, facts: facts, owner: placeMetadataOf(borrow.Element.Place), fixed: length, borrow: &borrow}
	if projections := borrow.Element.Place.Projections; len(projections) != 0 {
		source.owner.DynamicIndexID = uint32(projections[len(projections)-1].DynamicIndexID)
	}
	return true, fb.buildSequenceLoop(stmt, source, loc)
}

// buildSequenceFor lowers `for item in values` and `for index, item in
// values` over a slice and an owning dynamic array of trivially copyable
// elements. The source and its length are evaluated once, before iteration:
// Sema rejects a structural mutation while the loop is active, so both hold
// for every iteration. Elements are read in index order through their guarded
// element Place; the loop condition makes the failing bounds edge
// unreachable. The owner is neither moved nor copied.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 4, 5, 8, 12, 16, 17, 19
//   - rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 45–58
//   - rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 40–45
func (fb *functionBuilder) buildSequenceFor(stmt *ast.ForStatement, typ sema.Type) (bool, error) {
	slice := sourceSliceType(typ)
	if !slice && typ.Kind == sema.ReferenceType && typ.Element != nil {
		typ = *typ.Element
	}
	_, dynamic := sema.ResolveDynamicArrayPlan(typ)
	if (!slice && !dynamic) || stmt.Step != nil {
		return false, nil
	}
	if len(stmt.Bindings) == 0 || len(stmt.Bindings) > 2 {
		return true, fb.unsupported("sequence for binding form", stmt.Token)
	}
	for _, binding := range stmt.Bindings {
		if binding.Mode != ast.ForBindingValue {
			return true, fb.unsupported("sequence for with a reference binding", binding.Token)
		}
	}
	loc := location(stmt.Token)
	pending, armDepth := len(fb.temporaries), len(fb.armTemporaries)
	source, err := fb.sequenceSourceOf(stmt.Iterable, slice, loc)
	if err != nil {
		return true, err
	}
	if err := fb.retainLoopTemporaries(pending); err != nil {
		return true, err
	}
	if !package14TrivialValue(fb.owner.module, source.element) {
		return true, fb.unsupported("sequence for over non-trivial elements", stmt.Token)
	}
	if err := fb.buildSequenceLoop(stmt, source, loc); err != nil {
		return true, err
	}
	return true, fb.endArmTemporaries(armDepth)
}

// buildSequenceLoop is the shared index loop over an evaluated sequence.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 4–8, 12, 16, 17, 19;
// rules/compiler/semantic_ir.md — §§ 65–66.
func (fb *functionBuilder) buildSequenceLoop(stmt *ast.ForStatement, source sequenceSource, loc Location) error {
	boolType, err := fb.boolType()
	if err != nil {
		return err
	}
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return err
	}
	lengthKind := OpSliceLength
	kind := LoopForSlice
	if source.dynamic {
		lengthKind, kind = OpDynamicArrayLength, LoopForDynamicArray
	}
	var length builtValue
	if source.fixed != nil {
		kind = LoopForArray
		length = fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(source.fixed), Location: loc}, uintType)
	} else {
		length = fb.result(Operation{Kind: lengthKind, Operands: []ValueID{source.value.id}, ReferenceGuard: source.validity, Location: loc}, uintType)
	}
	zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, uintType)
	valueBinding := stmt.Bindings[len(stmt.Bindings)-1]
	cursor := fb.forStorage(valueBinding.Name+".cursor", uintType, zero, loc)
	// The index has the binding's resolved integer type (flowcontrol_for.md § 19).
	var index StorageID
	indexType := uintType
	if len(stmt.Bindings) == 2 {
		first := stmt.Bindings[0]
		if fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(first.Token.File, first.Token.Line, first.Token.Column); ok && !first.Discard {
			if indexType, err = fb.owner.internType(fact.Type); err != nil {
				return err
			}
		}
		start := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, indexType)
		index = fb.forStorage(first.Name+".index", indexType, start, loc)
	}

	loop := &activeLoop{id: fb.nextLoop}
	fb.nextLoop++
	record := LoopRecord{ID: loop.id, Kind: kind, ContinuesAfter: true, Location: loc}
	fb.fn.Loops = append(fb.fn.Loops, record)
	recordIndex := len(fb.fn.Loops) - 1
	loop.condition = fb.newBlock()
	record.ConditionBlock = loop.condition.ID
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeEnter, Location: loc})
	fb.current = loop.condition
	position := fb.result(Operation{Kind: OpStorageLoad, Storage: cursor, Location: loc}, uintType)
	more := fb.forCompare(IntegerCompareLT, position, length, boolType, loc)
	body := fb.newBlock()
	record.BodyBlock = body.ID
	exit := fb.loopExit(loop)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{more.id}, Successors: []BranchTarget{{Block: body.ID}, {Block: exit.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeCondition, Location: loc})

	fb.current = body
	place := fb.sequenceElementPlace(source, position, boolType, true, loc)
	var element builtValue
	if source.borrow != nil {
		borrow := source.borrow.Element
		reference := &ast.RefExpression{Token: valueBinding.ModeToken, Mutable: borrow.Facts.MutableAuthority}
		if element, err = fb.emitBorrow(reference, borrow, place); err != nil {
			return err
		}
	} else {
		element = fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, source.element)
	}
	one := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(1), Location: loc}, uintType)
	// position < length, so the increment cannot overflow.
	next, err := fb.forAdd(position, one, uintType, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpStorageStore, Storage: cursor, Operands: []ValueID{next.id}, Location: loc})
	bind := func(source ast.ForBinding, value builtValue) error {
		if source.Discard {
			return nil
		}
		fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(source.Token.File, source.Token.Line, source.Token.Column)
		if !ok {
			return fb.unsupported("unresolved for binding "+source.Name, source.Token)
		}
		fb.bindings[fact.ID] = binding{value: value.id, typ: value.typ}
		return nil
	}
	if len(stmt.Bindings) == 2 {
		current := fb.result(Operation{Kind: OpStorageLoad, Storage: index, Location: loc}, indexType)
		if err := bind(stmt.Bindings[0], current); err != nil {
			return err
		}
		step := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(1), Location: loc}, indexType)
		advanced, err := fb.forAdd(current, step, indexType, loc)
		if err != nil {
			return err
		}
		fb.emit(Operation{Kind: OpStorageStore, Storage: index, Operands: []ValueID{advanced.id}, Location: loc})
	}
	if err := bind(valueBinding, element); err != nil {
		return err
	}
	fb.loops = append(fb.loops, loop)
	err = fb.buildScope(stmt.Body)
	fb.loops = fb.loops[:len(fb.loops)-1]
	if err != nil {
		return err
	}
	if fb.current != nil {
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeBack, Location: loc})
	}
	record.ExitBlock = loop.exit.ID
	fb.current = loop.exit
	fb.fn.Loops[recordIndex] = record
	if _, temporary := stmt.Iterable.(*ast.RefExpression); temporary && !source.dynamic && source.fixed == nil {
		// `for item in ref values[a..b]`: the loop owned the only holder.
		if _, err := fb.discardSliceHolder(source.value, DiscardCompilerTemporary, expressionToken(stmt.Iterable)); err != nil {
			return err
		}
	}
	return nil
}

// sequenceSourceOf evaluates a slice or names the Place of a dynamic-array
// owner, exactly once, with the facts every element access needs.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 45–49;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 40–41, 49.
func (fb *functionBuilder) sequenceSourceOf(expr ast.Expression, slice bool, loc Location) (sequenceSource, error) {
	source := sequenceSource{dynamic: !slice}
	var err error
	if slice {
		if source.value, source.facts, err = fb.sliceSourceValue(expr); err != nil {
			return source, err
		}
		if source.validity, err = fb.validateReference(source.value, source.facts, loc); err != nil {
			return source, err
		}
	} else {
		plan, ok := fb.owner.analyzer.ResolvedDynamicArrayPlanOf(expr)
		if !ok || plan.Owner == nil || plan.Owner.AccessDomain == 0 {
			return source, fb.unsupported("dynamic-array iteration without resolved owner/backing-domain facts", expressionToken(expr))
		}
		if source.value, err = fb.dynamicArrayOwnerPlace(expr); err != nil {
			return source, err
		}
		source.owner = placeMetadataOf(plan.Owner.Place)
		source.owner.BackingDomain = uint32(plan.Owner.AccessDomain)
	}
	typ, known := fb.owner.module.Types.Lookup(source.value.typ)
	source.mutable = typ.Kind == TypeMutableSlice
	if source.dynamic && known {
		source.mutable = typ.Mutable
		typ, known = fb.owner.module.Types.Lookup(typ.Element)
	}
	if !known || slice && typ.Kind != TypeSharedSlice && typ.Kind != TypeMutableSlice || !slice && typ.Kind != TypeDynamicArray {
		return source, fb.unsupported("sequence source type", expressionToken(expr))
	}
	source.element = typ.Element
	return source, nil
}

// sequenceElementPlace forms the element Place at a uint position behind its
// bounds guard; the failing edge is the ordinary bounds panic. With inLoop the
// position is that of a loop which has already found it below the length.
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md — §§ 50–58;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 40–41, 74–79.
func (fb *functionBuilder) sequenceElementPlace(source sequenceSource, position builtValue, boolean TypeID, inLoop bool, loc Location) builtValue {
	predicate, access, failureName := OpSliceIndexInBounds, OpSliceElementPlace, "slice-index"
	if source.dynamic {
		predicate, access, failureName = OpDynamicArrayIndexInBounds, OpDynamicArrayElementPlace, sema.DynamicArrayIndexPanicOperation
	}
	if source.fixed != nil {
		predicate, access, failureName = OpPlaceArrayIndexInBounds, OpPlaceArrayElement, "fixed-array-index"
	}
	operands := []ValueID{source.value.id, position.id}
	guard := fb.result(Operation{Kind: predicate, Infallible: inLoop, Operands: operands, ArrayIndexSigned: source.signedIndex, ReferenceGuard: source.validity, Location: loc}, boolean)
	success, failure := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: success.ID}, {Block: failure.ID}}, Location: loc})
	fb.current = failure
	fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: failureName, Location: loc})
	fb.current = success
	placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: source.element, Mutable: source.mutable})
	op := Operation{Kind: access, Operands: operands, ArrayIndexSigned: source.signedIndex, Place: source.owner, ReferenceGuard: source.validity,
		ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc}
	if !source.dynamic && source.fixed == nil {
		op.Reference = cloneReferenceMetadata(source.facts)
	}
	return fb.placeResult(op, placeType)
}
