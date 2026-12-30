package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// LoopForArray is plain by-value iteration over a fixed array T[N].
const LoopForArray LoopKind = "for-array"

// buildFixedArrayFor lowers `for item in values` and `for index, item in
// values` over a fixed array whose elements are trivially copyable plain
// data. Iteration runs from index 0 through N - 1 and copies the current
// element into the binding each iteration. A non-identifier iterable is
// evaluated exactly once before iteration; an identifier is read at each
// element, so the copied element is the source's current element, and so is
// the referent of a reference. A named array is read as the array it names. Each
// read keeps the fixed-array bounds guard, which the loop condition makes
// unreachable. Reference bindings take buildSequenceReferenceFor; an element
// with something to destroy is not implicitly copyable, so Sema rejects a
// plain binding of it.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §§ 4, 5, 12, 15, 19
//   - rules/mlir/packages/sec-mlir-dialect_package14.md — sections 42, 48
func (fb *functionBuilder) buildFixedArrayFor(stmt *ast.ForStatement, source sema.Type) (bool, error) {
	referenced := source.Kind == sema.ReferenceType && source.Element != nil
	if referenced {
		source = *source.Element
	}
	length, fixed := sema.FixedArrayLength(source)
	if !fixed || source.Element == nil || stmt.Step != nil {
		return false, nil
	}
	if len(stmt.Bindings) == 0 || len(stmt.Bindings) > 2 {
		return true, fb.unsupported("fixed-array for binding form", stmt.Token)
	}
	for _, binding := range stmt.Bindings {
		if binding.Mode != ast.ForBindingValue {
			return true, fb.unsupported("fixed-array for with a reference binding", binding.Token)
		}
	}
	arrayType, err := fb.owner.internType(source)
	if err != nil {
		return true, err
	}
	elementType, err := fb.owner.internType(*source.Element)
	if err != nil {
		return true, err
	}
	if !package14TrivialValue(fb.owner.module, elementType) {
		return true, fb.unsupported("fixed-array for over non-trivial elements", stmt.Token)
	}
	boolType, err := fb.boolType()
	if err != nil {
		return true, err
	}
	uintType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return true, err
	}
	loc := location(stmt.Token)
	_, live := stmt.Iterable.(*ast.Identifier)
	var once, referent builtValue
	if referenced {
		// The reference is evaluated once; each element is read through it.
		if referent, err = fb.referentPlace(stmt.Iterable); err != nil {
			return true, err
		}
	} else if !live {
		if once, err = fb.buildExpr(stmt.Iterable, arrayType); err != nil {
			return true, err
		}
		if once.typ != arrayType {
			return true, fb.unsupported("fixed-array for iterable of a different representation", stmt.Token)
		}
		once = fb.readArrayCarrier(once, stmt.Token)
	}
	zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, uintType)
	count := fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(length), Location: loc}, uintType)
	valueBinding := stmt.Bindings[len(stmt.Bindings)-1]
	cursor := fb.forStorage(valueBinding.Name+".cursor", uintType, zero, loc)
	// The index has the binding's resolved integer type (flowcontrol_for.md § 19).
	var index StorageID
	indexType := uintType
	if len(stmt.Bindings) == 2 {
		first := stmt.Bindings[0]
		if fact, ok := fb.owner.analyzer.ResolvedBindingDeclaredAt(first.Token.File, first.Token.Line, first.Token.Column); ok && !first.Discard {
			if indexType, err = fb.owner.internType(fact.Type); err != nil {
				return true, err
			}
		}
		start := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, indexType)
		index = fb.forStorage(first.Name+".index", indexType, start, loc)
	}

	loop := &activeLoop{id: fb.nextLoop}
	fb.nextLoop++
	record := LoopRecord{ID: loop.id, Kind: LoopForArray, ContinuesAfter: true, Location: loc}
	fb.fn.Loops = append(fb.fn.Loops, record)
	recordIndex := len(fb.fn.Loops) - 1
	loop.condition = fb.newBlock()
	record.ConditionBlock = loop.condition.ID
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeEnter, Location: loc})
	fb.current = loop.condition
	position := fb.result(Operation{Kind: OpStorageLoad, Storage: cursor, Location: loc}, uintType)
	more := fb.forCompare(IntegerCompareLT, position, count, boolType, loc)
	body := fb.newBlock()
	record.BodyBlock = body.ID
	exit := fb.loopExit(loop)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{more.id}, Successors: []BranchTarget{{Block: body.ID}, {Block: exit.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeCondition, Location: loc})

	fb.current = body
	array := once
	if referenced {
		array = fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{referent.id}, Location: loc}, arrayType)
	} else if live {
		if array, err = fb.buildExpr(stmt.Iterable, arrayType); err != nil {
			return true, err
		}
		if array.typ != arrayType {
			return true, fb.unsupported("fixed-array for iterable of a different representation", stmt.Token)
		}
	}
	array = fb.readArrayCarrier(array, stmt.Token)
	guard := fb.result(Operation{Kind: OpArrayIndexInBounds, Infallible: true, Operands: []ValueID{array.id, position.id}, Location: loc}, boolType)
	read, failure := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: read.ID}, {Block: failure.ID}}, Location: loc})
	fb.current = failure
	fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "fixed-array-index", Location: loc})
	fb.current = read
	element := fb.result(Operation{
		Kind: OpArrayExtract, Operands: []ValueID{array.id, position.id},
		ArrayActions:   []ArrayTransferAction{ArrayActionCopyTrivial},
		ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc,
	}, elementType)
	one := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(1), Location: loc}, uintType)
	// position < N, so the increment cannot overflow.
	next, err := fb.forAdd(position, one, uintType, loc)
	if err != nil {
		return true, err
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
			return true, err
		}
		step := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(1), Location: loc}, indexType)
		advanced, err := fb.forAdd(current, step, indexType, loc)
		if err != nil {
			return true, err
		}
		fb.emit(Operation{Kind: OpStorageStore, Storage: index, Operands: []ValueID{advanced.id}, Location: loc})
	}
	if err := bind(valueBinding, element); err != nil {
		return true, err
	}
	fb.loops = append(fb.loops, loop)
	err = fb.buildScope(stmt.Body)
	fb.loops = fb.loops[:len(fb.loops)-1]
	if err != nil {
		return true, err
	}
	if fb.current != nil {
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: loop.condition.ID}}, LoopID: loop.id, LoopEdge: LoopEdgeBack, Location: loc})
	}
	record.ExitBlock = loop.exit.ID
	fb.current = loop.exit
	fb.fn.Loops[recordIndex] = record
	return true, nil
}
