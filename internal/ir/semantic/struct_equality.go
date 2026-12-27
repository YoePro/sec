package semantic

import (
	"math/big"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildStructEquality lowers a derived struct, union or fixed-array `==` /
// `!=` from Sema's part plan: both operands are evaluated once, left to
// right; the parts are then compared in declaration or index order with each
// part's own equality (a nested aggregate recursively), and the first unequal
// part branches straight to the result (short-circuit). No padding, address
// or metadata is read, and the comparison cannot fail.
//
// Rules:
//   - rules/declarations/struct.md — § 13
//   - rules/declarations/unions.md — § 14
//   - rules/collections/collections.md — § 10
//   - rules/foundations/operators.md — § 51(5)
//   - rules/compiler/semantic_ir.md — §67(2) (typed value-producing merges)
func (fb *functionBuilder) buildStructEquality(expr ast.Expression, resolved sema.ResolvedOperator) (builtValue, error) {
	infix, ok := expr.(*ast.InfixExpression)
	if !ok {
		return builtValue{}, fb.unsupported("struct equality without two operands", expressionToken(expr))
	}
	plan, ok := fb.owner.analyzer.ResolvedStructEqualityOf(infix)
	if !ok {
		return builtValue{}, fb.unsupported("struct equality without a resolved field plan", infix.Token)
	}
	if plan.Unavailable != "" {
		return builtValue{}, fb.unsupported("derived struct equality ("+plan.Unavailable+")", infix.Token)
	}
	structType, err := fb.owner.internType(resolved.LeftType)
	if err != nil {
		return builtValue{}, err
	}
	boolType, err := fb.boolType()
	if err != nil {
		return builtValue{}, err
	}
	left, err := fb.buildExpr(infix.Left, structType)
	if err != nil {
		return builtValue{}, err
	}
	right, err := fb.buildExpr(infix.Right, structType)
	if err != nil {
		return builtValue{}, err
	}
	fb.captureEqualityOperands(expr, left, right)
	loc := location(infix.Token)
	falseLiteral, trueLiteral := false, true
	unequal := fb.result(Operation{Kind: OpConstBool, Bool: &falseLiteral, Location: loc}, boolType)
	merge := fb.newBlock()
	equal := fb.newValue(boolType, OwnershipImmediate, loc)
	merge.Parameters = []Value{equal}
	if err := fb.compareAggregates(plan, left, right, BranchTarget{Block: merge.ID, Arguments: []ValueID{unequal.id}}, boolType, infix); err != nil {
		return builtValue{}, err
	}
	allEqual := fb.result(Operation{Kind: OpConstBool, Bool: &trueLiteral, Location: loc}, boolType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{allEqual.id}}}, Location: loc})
	fb.current = merge
	if infix.Operator == "!=" {
		return fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{equal.ID}, Location: loc}, boolType), nil
	}
	return builtValue{id: equal.ID, typ: boolType}, nil
}

// compareAggregates emits the part comparisons of one plan; every part that
// compares unequal leaves through unequal, and the equal path continues in
// the current block.
// Rules: rules/foundations/operators.md — § 51(5).
func (fb *functionBuilder) compareAggregates(plan sema.ResolvedStructEquality, left, right builtValue, unequal BranchTarget, boolType TypeID, infix *ast.InfixExpression) error {
	loc := location(infix.Token)
	switch {
	case plan.Element != nil:
		return fb.compareArrayElements(plan, left, right, unequal, boolType, infix)
	case len(plan.Variants) != 0:
		return fb.compareUnionVariants(plan, left, right, unequal, boolType, infix)
	}
	for _, field := range plan.Fields {
		fieldType, err := fb.owner.internType(field.Type)
		if err != nil {
			return err
		}
		action := StructActionCopyTrivial
		if !trivialDestruction(fb.owner.module, fieldType) {
			action = StructActionObserve
		}
		extract := func(value builtValue) builtValue {
			return fb.result(Operation{Kind: OpStructExtractField, Operands: []ValueID{value.id}, StructField: StructFieldID(field.Index),
				StructActions: []StructFieldAction{action}, Location: loc}, fieldType)
		}
		if err := fb.comparePart(field, extract(left), extract(right), unequal, boolType, infix); err != nil {
			return err
		}
	}
	return nil
}

// comparePart compares one part of an aggregate: a nested aggregate through
// its own plan, any other type through its normal equality. The equal path
// continues in a fresh block.
// Rules: rules/foundations/operators.md — § 51(5).
func (fb *functionBuilder) comparePart(part sema.ResolvedStructEqualityField, left, right builtValue, unequal BranchTarget, boolType TypeID, infix *ast.InfixExpression) error {
	if part.Nested != nil {
		return fb.compareAggregates(*part.Nested, left, right, unequal, boolType, infix)
	}
	if part.Leaf == nil {
		return fb.unsupported("derived equality (field "+part.Name+" has no equality plan)", infix.Token)
	}
	same, err := fb.fieldEquality(*part.Leaf, left, right, left.typ, boolType, infix)
	if err != nil {
		return err
	}
	next := fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{same.id}, Successors: []BranchTarget{{Block: next.ID}, unequal}, Location: location(infix.Token)})
	fb.current = next
	return nil
}

// compareUnionVariants compares two union values: each variant the left value
// may hold is tested in declaration order, the right value must hold the same
// one, and the payload parts, read only behind both tests, must be equal.
// Rules: rules/declarations/unions.md — § 14.
func (fb *functionBuilder) compareUnionVariants(plan sema.ResolvedStructEquality, left, right builtValue, unequal BranchTarget, boolType TypeID, infix *ast.InfixExpression) error {
	loc := location(infix.Token)
	definition, ok := fb.owner.unionDefinition(left.typ)
	if !ok || len(definition.Variants) != len(plan.Variants) {
		return fb.unsupported("union equality without the concrete union definition", infix.Token)
	}
	equal := fb.newBlock()
	holds := func(value builtValue, variant UnionVariantIndex, matched, other BranchTarget) {
		test := fb.result(Operation{Kind: OpUnionIsVariant, Operands: []ValueID{value.id}, UnionVariant: variant, Location: loc}, boolType)
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{test.id}, Successors: []BranchTarget{matched, other}, Location: loc})
	}
	for position, variant := range plan.Variants {
		index := UnionVariantIndex(variant.Index)
		leftHolds, bothHold := fb.newBlock(), fb.newBlock()
		var next *Block
		other := unequal
		if position+1 < len(plan.Variants) {
			next = fb.newBlock()
			other = BranchTarget{Block: next.ID}
		}
		holds(left, index, BranchTarget{Block: leftHolds.ID}, other)
		fb.current = leftHolds
		holds(right, index, BranchTarget{Block: bothHold.ID}, unequal)
		fb.current = bothHold
		for _, part := range variant.Parts {
			partType, err := fb.owner.internType(part.Type)
			if err != nil {
				return err
			}
			payload := func(value builtValue) builtValue {
				op := Operation{Kind: OpUnionUnwrapPayload, Operands: []ValueID{value.id}, UnionVariant: index,
					PayloadActions: []UnionPayloadAction{UnionPayloadCopyTrivial}, Location: loc}
				if variant.NamedFields {
					op.Kind, op.UnionField = OpUnionUnwrapField, part.Name
				}
				return fb.result(op, partType)
			}
			if err := fb.comparePart(part, payload(left), payload(right), unequal, boolType, infix); err != nil {
				return err
			}
		}
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: equal.ID}}, Location: loc})
		fb.current = next
	}
	fb.current = equal
	return nil
}

// compareArrayElements compares two fixed arrays of one type element by
// element in index order. A bounded loop keeps the IR independent of the
// length, and each element is read behind its own bounds test.
// Rules: rules/collections/collections.md — § 10;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§ 42, 48.
func (fb *functionBuilder) compareArrayElements(plan sema.ResolvedStructEquality, left, right builtValue, unequal BranchTarget, boolType TypeID, infix *ast.InfixExpression) error {
	loc := location(infix.Token)
	length, fixed := sema.FixedArrayLength(plan.Type)
	if !fixed {
		return fb.unsupported("array equality without a fixed length", infix.Token)
	}
	if length.Sign() == 0 {
		return nil
	}
	left, right = fb.readArrayCarrier(left, infix.Token), fb.readArrayCarrier(right, infix.Token)
	indexType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return err
	}
	elementType, err := fb.owner.internType(plan.Element.Type)
	if err != nil {
		return err
	}
	constant := func(value *big.Int) builtValue {
		return fb.result(Operation{Kind: OpConstInt, Integer: value, Location: loc}, indexType)
	}
	action := ArrayActionCopyTrivial
	if !package14TrivialValue(fb.owner.module, elementType) {
		action = ArrayActionObserve
	}
	read := func(array, index builtValue) builtValue {
		guard := fb.result(Operation{Kind: OpArrayIndexInBounds, Operands: []ValueID{array.id, index.id}, Location: loc}, boolType)
		inBounds, failure := fb.newBlock(), fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: inBounds.ID}, {Block: failure.ID}}, Location: loc})
		fb.current = failure
		fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: "fixed-array-index", Location: loc})
		fb.current = inBounds
		return fb.result(Operation{Kind: OpArrayExtract, Operands: []ValueID{array.id, index.id}, ArrayActions: []ArrayTransferAction{action},
			ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc}, elementType)
	}
	end, one, zero := constant(new(big.Int).Set(length)), constant(big.NewInt(1)), constant(new(big.Int))
	header, body, done := fb.newBlock(), fb.newBlock(), fb.newBlock()
	position := fb.newValue(indexType, OwnershipImmediate, loc)
	header.Parameters = []Value{position}
	index := builtValue{id: position.ID, typ: indexType}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: header.ID, Arguments: []ValueID{zero.id}}}, Location: loc})
	fb.current = header
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{fb.forCompare(IntegerCompareLT, index, end, boolType, loc).id},
		Successors: []BranchTarget{{Block: body.ID}, {Block: done.ID}}, Location: loc})
	fb.current = body
	leftElement := read(left, index)
	rightElement := read(right, index)
	if err := fb.comparePart(*plan.Element, leftElement, rightElement, unequal, boolType, infix); err != nil {
		return err
	}
	next, err := fb.forAdd(index, one, indexType, loc)
	if err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: header.ID, Arguments: []ValueID{next.id}}}, Location: loc})
	fb.current = done
	return nil
}

// fieldEquality applies one field type's normal equality to two extracted
// field values: string content equality, bool equality as a typed merge, Duration over its
// nanoseconds, and every other scalar through the operator Sema resolved
// for `field == field`.
// Rules: rules/foundations/operators.md — § 51(5), "Boolean equality"; rules/types/temporal.md — § 5.5.
func (fb *functionBuilder) fieldEquality(leaf sema.ResolvedOperator, left, right builtValue, fieldType, boolType TypeID, infix *ast.InfixExpression) (builtValue, error) {
	loc := location(infix.Token)
	switch leaf.Kind {
	case sema.ResolvedStringCompareEQ:
		// P23 § 12: ordinal content equality of the two string fields; a
		// named string field reads its base first (P23 § 6).
		if fb.owner.maxPackage < stringValuePackage {
			return builtValue{}, fb.unsupported("string field equality", infix.Token)
		}
		left, right = fb.readStringValue(left, infix.Token), fb.readStringValue(right, infix.Token)
		return fb.result(Operation{Kind: OpStringEquals, Operands: []ValueID{left.id, right.id}, Location: loc}, boolType), nil
	case sema.ResolvedBoolCompareEQ:
		left, right = fb.readAs(left, boolType, loc), fb.readAs(right, boolType, loc)
		direct, invert, merge := fb.newBlock(), fb.newBlock(), fb.newBlock()
		result := fb.newValue(boolType, OwnershipImmediate, loc)
		merge.Parameters = []Value{result}
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{left.id}, Successors: []BranchTarget{{Block: direct.ID}, {Block: invert.ID}}, Location: loc})
		fb.current = direct
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{right.id}}}, Location: loc})
		fb.current = invert
		negated := fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{right.id}, Location: loc}, boolType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{negated.id}}}, Location: loc})
		fb.current = merge
		return builtValue{id: result.ID, typ: boolType}, nil
	case sema.ResolvedDurationCompareEQ:
		if len(leaf.LeftType.Fields) != 1 {
			return builtValue{}, fb.unsupported("duration field equality without the core duration struct", infix.Token)
		}
		nanosecondsType, err := fb.owner.internType(leaf.LeftType.Fields[0].Type)
		if err != nil {
			return builtValue{}, err
		}
		operands := make([]ValueID, 0, 2)
		for _, value := range []builtValue{left, right} {
			field := fb.result(Operation{Kind: OpStructExtractField, Operands: []ValueID{value.id}, StructField: 0,
				StructActions: []StructFieldAction{StructActionCopyTrivial}, Location: loc}, nanosecondsType)
			operands = append(operands, field.id)
		}
		return fb.result(Operation{Kind: OpIntCompare, IntegerCompare: IntegerCompareEQ, Operands: operands, Location: loc}, boolType), nil
	}
	if leaf.Decimal != nil && !isPlainDecimalType(fb.owner.module.Types, fieldType) {
		return builtValue{}, fb.unsupported("derived struct equality over a named-decimal field", infix.Token)
	}
	if leaf.Kind == sema.ResolvedCharacterCompareEQ {
		var err error
		if left, err = fb.readCharacterBase(left, leaf.LeftType.Kind, loc); err != nil {
			return builtValue{}, err
		}
		if right, err = fb.readCharacterBase(right, leaf.LeftType.Kind, loc); err != nil {
			return builtValue{}, err
		}
	}
	op := Operation{Operands: []ValueID{left.id, right.id}, Location: loc, Operator: "=="}
	if !semanticOperatorKind(leaf, &op) {
		return builtValue{}, fb.unsupported("derived struct equality over field operator "+string(leaf.Kind), infix.Token)
	}
	if op.Kind == OpFloatCompare {
		op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, fieldType, op)
	}
	return fb.result(op, boolType), nil
}
