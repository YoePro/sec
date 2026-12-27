package semantic

import (
	"math/big"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// contractElementEqualityCarrier admits represented direct equality and the
// existing nominal integer/binary-float carrier read. It never uses object bytes
// or recursively applies uniqueness to nested elements. Other nominal carriers
// retain their explicit representation boundary.
// Rules: rules/types/contracts.md — §9(8);
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§14,16,25;
// rules/compiler/semantic_ir.md — §7(4).
func contractElementEqualityCarrier(types *TypeTable, element TypeID) (TypeID, bool) {
	if types == nil {
		return 0, false
	}
	carrier := integerCarrierOf(types, element)
	if !membershipScalarType(types, carrier) {
		return 0, false
	}
	if carrier != element && !isIntegerCarrierType(types, carrier) && !typeHasKind(types, carrier, TypeFloat) {
		return 0, false
	}
	return carrier, true
}

// buildFixedArrayUniqueCheck compares every pair of direct elements of a
// fixed array with their own equality, a represented scalar directly and any
// other element through Sema's equality plan, in index
// order (i < j), and branches to violation at the first equal pair
// (contracts.md § 9(8)). Two nested bounded loops keep the IR linear in size
// for any extent; each element read is a guarded extract.
// Rules: rules/types/contracts.md — §§ 9(8), 13.1; rules/collections/collections.md — § 10.
func (fb *functionBuilder) buildFixedArrayUniqueCheck(array builtValue, equality *sema.ResolvedStructEqualityField, violation *Block, token lexer.Token, loc Location) error {
	definition, known := fb.owner.module.Types.Lookup(array.typ)
	if !known || definition.Kind != TypeArray {
		return fb.unsupported("unique contract check on a non-fixed-array carrier", token)
	}
	element := definition.Element
	carrier, comparable := contractElementEqualityCarrier(fb.owner.module.Types, element)
	if !comparable && equality == nil {
		return fb.unsupported("unique contract without represented direct-element semantic equality", token)
	}
	action := ArrayActionCopyTrivial
	if !comparable {
		carrier = element
		if !package14TrivialValue(fb.owner.module, element) {
			action = ArrayActionObserve
		}
	}
	count, ok := new(big.Int).SetString(definition.Length, 10)
	if !ok {
		return fb.unsupported("unique contract check without a fixed extent", token)
	}
	boolean, err := fb.boolType()
	if err != nil {
		return err
	}
	indexType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return err
	}
	constant := func(value *big.Int) builtValue {
		return fb.result(Operation{Kind: OpConstInt, Integer: value, Location: loc}, indexType)
	}
	length := constant(count)
	one := constant(big.NewInt(1))
	read := func(index builtValue) builtValue {
		guard := fb.result(Operation{Kind: OpArrayIndexInBounds, Operands: []ValueID{array.id, index.id}, Location: loc}, boolean)
		inBounds, failure := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: inBounds.ID}, {Block: failure.ID}}, Location: loc})
		fb.current = failure
		fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "fixed-array-index", Location: loc})
		fb.current = inBounds
		value := fb.result(Operation{Kind: OpArrayExtract, Operands: []ValueID{array.id, index.id}, ArrayActions: []ArrayTransferAction{action},
			ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc}, element)
		if carrier != element {
			value = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, carrier)
		}
		return value
	}
	outer, outerBody, inner, innerBody, innerNext, done := fb.newBlock(), fb.newBlock(), fb.newBlock(), fb.newBlock(), fb.newBlock(), fb.newBlock()
	i := fb.newValue(indexType, OwnershipImmediate, loc)
	outer.Parameters = []Value{i}
	j := fb.newValue(indexType, OwnershipImmediate, loc)
	inner.Parameters = []Value{j}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: outer.ID, Arguments: []ValueID{constant(new(big.Int)).id}}}, Location: loc})
	// outer: for i in 0..<length
	fb.current = outer
	left := builtValue{id: i.ID, typ: indexType}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{fb.forCompare(IntegerCompareLT, left, length, boolean, loc).id},
		Successors: []BranchTarget{{Block: outerBody.ID}, {Block: done.ID}}, Location: loc})
	fb.current = outerBody
	first := read(left)
	start, err := fb.forAdd(left, one, indexType, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: inner.ID, Arguments: []ValueID{start.id}}}, Location: loc})
	// inner: for j in i+1..<length
	fb.current = inner
	right := builtValue{id: j.ID, typ: indexType}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{fb.forCompare(IntegerCompareLT, right, length, boolean, loc).id},
		Successors: []BranchTarget{{Block: innerBody.ID}, {Block: innerNext.ID}}, Location: loc})
	fb.current = innerBody
	second := read(right)
	advance := fb.newBlock()
	if comparable {
		equal := fb.membershipScalarEquality(first, second, boolean, loc)
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{{Block: violation.ID}, {Block: advance.ID}}, Location: loc})
	} else {
		source := &ast.InfixExpression{Token: token, Operator: "=="}
		if err := fb.comparePart(*equality, first, second, BranchTarget{Block: advance.ID}, boolean, source); err != nil {
			return err
		}
		// Elements without parts, such as empty structs, are always equal, so
		// the loop's next step keeps an edge that is never taken.
		always := true
		same := fb.result(Operation{Kind: OpConstBool, Bool: &always, Location: loc}, boolean)
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{same.id}, Successors: []BranchTarget{{Block: violation.ID}, {Block: advance.ID}}, Location: loc})
	}
	fb.current = advance
	nextJ, err := fb.forAdd(right, one, indexType, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: inner.ID, Arguments: []ValueID{nextJ.id}}}, Location: loc})
	fb.current = innerNext
	nextI, err := fb.forAdd(left, one, indexType, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: outer.ID, Arguments: []ValueID{nextI.id}}}, Location: loc})
	fb.current = done
	return nil
}
