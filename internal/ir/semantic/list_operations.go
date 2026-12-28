package semantic

import (
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// buildListSearch lowers `items.Contains(value)`, `items.IndexOf(value)` and
// `items.Remove(value)`: one search for the first equal element, then the
// answer the method gives. Absence is an ordinary result, never a failure.
// Rules: rules/collections/collections.md — §§ 13.7–13.9.
func (fb *functionBuilder) buildListSearch(call *ast.CallExpression, member *ast.MemberExpression, search sema.ResolvedCollectionSearch) (builtValue, error) {
	token := member.Property.Token
	loc := location(token)
	resultSema, ok := fb.owner.analyzer.TypeOf(call)
	if !ok {
		return builtValue{}, fb.unsupported(search.Method+" without a resolved result type", token)
	}
	resultType, err := fb.owner.internType(resultSema)
	if err != nil {
		return builtValue{}, err
	}
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	var hit, miss *Block
	var index Value
	source, handled, err := fb.buildSequenceSearch(search.Membership, sema.Type{Kind: sema.ArrayType, Element: &search.ListType.TypeArgs[0]}, true, func() searchTargets {
		hit, miss = fb.newBlock(), fb.newBlock()
		index = fb.newValue(uintType, OwnershipImmediate, loc)
		hit.Parameters = []Value{index}
		return searchTargets{hit: BranchTarget{Block: hit.ID}, miss: BranchTarget{Block: miss.ID}, withIndex: true}
	})
	if err != nil {
		return builtValue{}, err
	}
	if !handled {
		return builtValue{}, fb.unsupported("list "+search.Method+" over an element whose equality has no native plan", token)
	}
	join := fb.newBlock()
	joined := fb.newValue(resultType, OwnershipImmediate, loc)
	join.Parameters = []Value{joined}
	finish := func(operation Operation) {
		operation.Location = loc
		value := fb.result(operation, resultType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID, Arguments: []ValueID{value.id}}}, Location: loc})
	}
	present, absent := true, false
	found := builtValue{id: index.ID, typ: uintType}
	fb.current = hit
	switch search.Method {
	case "IndexOf":
		some, none, ok := fb.optionVariants(resultType)
		if !ok {
			return builtValue{}, fb.unsupported("IndexOf result without its Option definition", token)
		}
		finish(Operation{Kind: OpUnionConstruct, UnionVariant: some, Operands: []ValueID{found.id}, PayloadActions: []UnionPayloadAction{UnionPayloadCopyTrivial}})
		fb.current = miss
		finish(Operation{Kind: OpUnionConstruct, UnionVariant: none})
	case "Remove", "Contains":
		if search.Method == "Remove" {
			if err := fb.dropElementAt(source, found, search.ListType, loc, token); err != nil {
				return builtValue{}, err
			}
		}
		finish(Operation{Kind: OpConstBool, Bool: &present})
		fb.current = miss
		finish(Operation{Kind: OpConstBool, Bool: &absent})
	default:
		return builtValue{}, fb.unsupported("list search "+search.Method, token)
	}
	fb.current = join
	return builtValue{id: joined.ID, typ: resultType}, nil
}

// guardedIndex emits the bounds predicate of an index that is known to be in
// range, with the standard failure edge, and continues on the valid edge.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 40–45.
func (fb *functionBuilder) guardedIndex(owner, index builtValue, loc Location) (builtValue, error) {
	boolean, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	guard := fb.result(Operation{Kind: OpDynamicArrayIndexInBounds, Operands: []ValueID{owner.id, index.id}, Location: loc}, boolean)
	valid, failure := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: valid.ID}, {Block: failure.ID}}, Location: loc})
	fb.current = failure
	fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: sema.DynamicArrayIndexPanicOperation, Location: loc})
	fb.current = valid
	return guard, nil
}

// dropElementAt removes the element a search found and ends its lifetime; the
// later elements shift left and Len decrements.
// Rules: rules/collections/collections.md — §§ 6.9, 13.7.
func (fb *functionBuilder) dropElementAt(owner, index builtValue, list sema.Type, loc Location, token lexer.Token) error {
	array, dynamic := sema.ResolveDynamicArrayPlan(list)
	if !dynamic || array.ElementCopyClass == sema.CopyConditional {
		return fb.unsupported("Remove of an element with unresolved ownership", token)
	}
	element, err := fb.owner.internType(array.ElementType)
	if err != nil {
		return err
	}
	guard, err := fb.guardedIndex(owner, index, loc)
	if err != nil {
		return err
	}
	ownership := OwnershipImmediate
	owned := array.ElementCopyClass != sema.CopyTrivial || array.ElementRequiresDestruction
	if owned {
		ownership = OwnershipOwned
	}
	removed := fb.newValue(element, ownership, loc)
	fb.emit(Operation{
		Kind: OpDynamicArrayRemoveAt, Operands: []ValueID{owner.id, index.id}, Results: []Value{removed},
		ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc,
	})
	if !owned {
		return nil
	}
	return fb.destroyTemporaries([]pendingTemporary{{value: builtValue{id: removed.ID, typ: element}, typ: array.ElementType, token: token, loops: len(fb.loops), block: fb.current.ID}})
}

// insertPosition evaluates the position of `items.Insert(index, value)`, which
// comes before the value.
// Rules: rules/collections/collections.md — § 13.10.
func (fb *functionBuilder) insertPosition(call *ast.CallExpression, token lexer.Token) (builtValue, bool, error) {
	indexSema, ok := fb.owner.analyzer.TypeOf(call.Arguments[0])
	if !ok || indexSema.Kind != sema.IntType && indexSema.Kind != sema.UintType {
		return builtValue{}, false, fb.unsupported("Insert with a non-built-in integer position", token)
	}
	indexType, err := fb.owner.internType(indexSema)
	if err != nil {
		return builtValue{}, false, err
	}
	position, err := fb.buildExpr(call.Arguments[0], indexType)
	return position, indexSema.Kind == sema.IntType, err
}

// branchOnInsertPosition leaves for rejected unless 0 <= position <= Len, and
// yields the position as uint on the continuing edge.
// Rules: rules/collections/collections.md — § 13.10.
func (fb *functionBuilder) branchOnInsertPosition(owner, position builtValue, signed bool, rejected *Block, loc Location) (builtValue, error) {
	boolean, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, err
	}
	if signed {
		candidate, negative := fb.newValue(uintType, OwnershipImmediate, loc), fb.newValue(boolean, OwnershipImmediate, loc)
		fb.emit(Operation{Kind: OpNumericConvertChecked, Operands: []ValueID{position.id}, Results: []Value{candidate, negative}, ConversionFailure: string(sema.ConversionFailureOutOfRange), Location: loc})
		inRange := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{negative.ID}, Successors: []BranchTarget{{Block: rejected.ID}, {Block: inRange.ID}}, Location: loc})
		fb.current = inRange
		position = builtValue{id: candidate.ID, typ: uintType}
	} else if position.typ != uintType {
		return builtValue{}, &UnsupportedFeatureError{Feature: "Insert with a fixed-width unsigned position", Package: fb.owner.maxPackage, Location: loc}
	}
	length := fb.result(Operation{Kind: OpDynamicArrayLength, Operands: []ValueID{owner.id}, Location: loc}, uintType)
	allowed := fb.forCompare(IntegerCompareLE, position, length, boolean, loc)
	valid := fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{allowed.id}, Successors: []BranchTarget{{Block: valid.ID}, {Block: rejected.ID}}, Location: loc})
	fb.current = valid
	return position, nil
}

// placeInsertedElement moves the element that was just appended to its
// position. The position was at most the previous Len, so it is in bounds now.
// Rules: rules/collections/collections.md — §§ 6.7A(6), 13.10;
// rules/mlir/dialect-versions/sec_mlir_dialect_v14.md — § 13F.
func (fb *functionBuilder) placeInsertedElement(owner, position builtValue, loc Location) error {
	guard, err := fb.guardedIndex(owner, position, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{
		Kind: OpDynamicArrayMoveLast, Operands: []ValueID{owner.id, position.id},
		ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc,
	})
	return nil
}
