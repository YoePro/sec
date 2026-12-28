package semantic

import (
	"math/big"
	"sec/internal/ast"
	"sec/internal/sema"
)

// membershipScalarType admits only equality operations already represented by
// this track. Strings, decimals and aggregate equality retain their named gates.
// Rules: rules/foundations/operators.md — "Array and slice membership", §A.14.
func membershipScalarType(types *TypeTable, id TypeID) bool {
	typ, ok := types.Lookup(id)
	if !ok {
		return false
	}
	switch typ.Kind {
	case TypeInt, TypeUint, TypeByte, TypeChar, TypeRune, TypeBool, TypeEnum, TypeFloat:
		return true
	}
	return false
}

// membershipScalarEquality reuses ordinary equality: float EQ is ordered
// (NaN never matches), enums retain nominal identity, and bool uses bool flow.
// Rules: rules/foundations/operators.md — "Equality", "Boolean equality", §A.14;
// rules/mlir/packages/sec-mlir-dialect_package20.md — §24.
func (fb *functionBuilder) membershipScalarEquality(left, right builtValue, boolean TypeID, loc Location) builtValue {
	typ, _ := fb.owner.module.Types.Lookup(left.typ)
	kind := OpIntCompare
	switch typ.Kind {
	case TypeFloat:
		kind = OpFloatCompare
	case TypeEnum:
		kind = OpEnumCompare
	case TypeBool:
		invert, merge := fb.newBlock(), fb.newBlock()
		result := fb.newValue(boolean, OwnershipImmediate, loc)
		merge.Parameters = []Value{result}
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{left.id}, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{right.id}}, {Block: invert.ID}}, Location: loc})
		fb.current = invert
		negated := fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{right.id}, Location: loc}, boolean)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{negated.id}}}, Location: loc})
		fb.current = merge
		return builtValue{id: result.ID, typ: boolean}
	}
	op := Operation{Kind: kind, IntegerCompare: IntegerCompareEQ, Operands: []ValueID{left.id, right.id}, Operator: "==", Location: loc}
	if kind == OpFloatCompare {
		op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, left.typ, op)
	}
	return fb.result(op, boolean)
}

// membershipComparable reports whether a search over elements of this type has
// an equality this track represents. An element that needs destruction is not
// read out of its owner, so it keeps its named gate.
// Rules: rules/foundations/operators.md — "Array and slice membership", § 51(5).
func (fb *functionBuilder) membershipComparable(expr *ast.InfixExpression, element TypeID) bool {
	if membershipScalarType(fb.owner.module.Types, element) {
		return true
	}
	return fb.owner.membershipPlanned(expr)
}

// membershipPlanned reports whether Sema's element equality of a search is
// lowered part by part: the emission carries text values, and the element is
// read without owning a resource.
// Rules: rules/foundations/operators.md — "Array and slice membership", § 51(5).
func (b *builder) membershipPlanned(expr *ast.InfixExpression) bool {
	part, ok := b.analyzer.ResolvedMembershipEqualityOf(expr)
	return ok && b.maxPackage >= stringValuePackage && sema.TriviallyDestructible(part.Type)
}

// branchOnMembership compares the needle with one element and leaves for
// matched or other. Scalars use one comparison; text, decimals and derived
// aggregates follow the element equality Sema resolved.
// Rules: rules/foundations/operators.md — "Array and slice membership", § 51(5).
func (fb *functionBuilder) branchOnMembership(expr *ast.InfixExpression, needle, element builtValue, matched, other BranchTarget, boolean TypeID) error {
	loc := location(expr.Token)
	if membershipScalarType(fb.owner.module.Types, element.typ) {
		equal := fb.membershipScalarEquality(needle, element, boolean, loc)
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{matched, other}, Location: loc})
		return nil
	}
	part, ok := fb.owner.analyzer.ResolvedMembershipEqualityOf(expr)
	if !ok {
		return fb.unsupported("membership without a resolved element equality", expr.Token)
	}
	if err := fb.comparePart(part, needle, element, other, boolean, expr); err != nil {
		return err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{matched}, Location: loc})
	return nil
}

// buildSequenceMembership builds constant-size search CFG over a long fixed
// array, a P16 slice, or a P18 dynamic-array owner. Operands run left-to-right
// once; the first match exits. Dynamic owners are observed through their Place
// and canonical backing-domain facts, without copying or consuming the owner.
// Reads preserve the holder and authority. Standard temporal/spatial guards
// protect each read; no new unchecked range proof or allocation is invented.
// The uint increment cannot overflow on the i < length continuation, and still
// uses the track's checked arithmetic instead of an unchecked arithmetic op.
// Rules: rules/foundations/operators.md — "Array and slice membership", §A.14;
// rules/mlir/packages/sec-mlir-dialect_package14.md — §§31–41,82–83;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §§45–58,63.
// rules/foundations/operators.md — §67;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§40–45,110.
func (fb *functionBuilder) buildSequenceMembership(expr *ast.InfixExpression, resolved sema.ResolvedOperator) (builtValue, bool, error) {
	if resolved.RightType == nil {
		return builtValue{}, false, nil
	}
	boolean, err := fb.boolType()
	if err != nil {
		return builtValue{}, true, err
	}
	loc := location(expr.Token)
	var merge *Block
	var result Value
	source, handled, err := fb.buildSequenceSearch(expr, *resolved.RightType, false, func() searchTargets {
		absent, present := false, true
		no := fb.result(Operation{Kind: OpConstBool, Bool: &absent, Location: loc}, boolean)
		yes := fb.result(Operation{Kind: OpConstBool, Bool: &present, Location: loc}, boolean)
		merge = fb.newBlock()
		result = fb.newValue(boolean, OwnershipImmediate, loc)
		merge.Parameters = []Value{result}
		return searchTargets{hit: BranchTarget{Block: merge.ID, Arguments: []ValueID{yes.id}}, miss: BranchTarget{Block: merge.ID, Arguments: []ValueID{no.id}}}
	})
	if !handled || err != nil {
		return builtValue{}, handled, err
	}
	fb.current = merge
	found := builtValue{id: result.ID, typ: boolean}
	if sourceSliceType(*resolved.RightType) {
		if _, temporary := expr.Right.(*ast.RefExpression); temporary {
			if _, err := fb.discardSliceHolder(source, DiscardCompilerTemporary, expressionToken(expr.Right)); err != nil {
				return builtValue{}, true, err
			}
		}
	}
	if resolved.Kind == sema.ResolvedNegatedMembershipCompare {
		found = fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{found.id}, Location: loc}, boolean)
	}
	return found, true, nil
}

// searchTargets names where a search continues. With withIndex the hit block
// takes the uint index of the first match instead of fixed arguments.
type searchTargets struct {
	hit, miss BranchTarget
	withIndex bool
}

// buildSequenceSearch emits the search loop of a membership test or of a list
// search and leaves through the targets, which are created once the operands
// are evaluated. A method call evaluates its receiver before the needle; `in`
// evaluates left to right. The result is the observed source.
// Rules: rules/foundations/operators.md — "Array and slice membership", § 51(5);
// rules/collections/collections.md — §§ 13.7–13.9.
func (fb *functionBuilder) buildSequenceSearch(expr *ast.InfixExpression, sourceType sema.Type, receiverFirst bool, targets func() searchTargets) (builtValue, bool, error) {
	slice := sourceSliceType(sourceType)
	dynamicPlan, dynamic := fb.owner.analyzer.ResolvedDynamicArrayPlanOf(expr.Right)
	elementSource := sourceType.Element
	if slice && sourceType.Kind == sema.ReferenceType {
		elementSource = sourceType.Element.Element
	}
	if elementSource == nil {
		return builtValue{}, false, nil
	}
	element, err := fb.owner.internType(*elementSource)
	if err != nil {
		return builtValue{}, true, err
	}
	if !fb.membershipComparable(expr, element) {
		return builtValue{}, false, nil
	}
	boolean, err := fb.boolType()
	if err != nil {
		return builtValue{}, true, err
	}
	indexType, err := fb.owner.internType(sema.Type{Name: "uint", Kind: sema.UintType})
	if err != nil {
		return builtValue{}, true, err
	}
	loc := location(expr.Token)
	var source, needle, length builtValue
	evaluateNeedle := func() error {
		if needle, err = fb.buildExpr(expr.Left, element); err != nil {
			return err
		}
		if needle.typ != element {
			return fb.unsupported("sequence membership needle type mismatch", expr.Token)
		}
		return nil
	}
	if receiverFirst && !dynamic {
		return builtValue{}, true, fb.unsupported("collection search without a dynamic owner", expr.Token)
	}
	if !receiverFirst {
		if err := evaluateNeedle(); err != nil {
			return builtValue{}, true, err
		}
	}
	var facts *ReferenceMetadata
	var validity ValueID
	var ownerFacts *PlaceMetadata
	if dynamic {
		if dynamicPlan.Owner == nil || dynamicPlan.Owner.AccessDomain == 0 {
			return builtValue{}, true, fb.unsupported("dynamic-array membership without resolved owner/backing-domain facts", expressionToken(expr.Right))
		}
		source, err = fb.dynamicArrayOwnerPlace(expr.Right)
		if err != nil {
			return builtValue{}, true, err
		}
		if receiverFirst {
			if err := evaluateNeedle(); err != nil {
				return builtValue{}, true, err
			}
		}
		ownerFacts = placeMetadataOf(dynamicPlan.Owner.Place)
		ownerFacts.BackingDomain = uint32(dynamicPlan.Owner.AccessDomain)
		length = fb.result(Operation{Kind: OpDynamicArrayLength, Operands: []ValueID{source.id}, Location: loc}, indexType)
	} else if slice {
		source, facts, err = fb.sliceSourceValue(expr.Right)
		if err != nil {
			return builtValue{}, true, err
		}
		validity, err = fb.validateReference(source, facts, loc)
		if err != nil {
			return builtValue{}, true, err
		}
		length = fb.result(Operation{Kind: OpSliceLength, Operands: []ValueID{source.id}, ReferenceGuard: validity, Location: loc}, indexType)
	} else {
		arrayType, e := fb.owner.internType(sourceType)
		if e != nil {
			return builtValue{}, true, e
		}
		source, err = fb.buildExpr(expr.Right, arrayType)
		if err != nil {
			return builtValue{}, true, err
		}
		count, _ := sema.FixedArrayLength(sourceType)
		length = fb.result(Operation{Kind: OpConstInt, Integer: new(big.Int).Set(count), Location: loc}, indexType)
	}
	definition, known := fb.owner.module.Types.Lookup(source.typ)
	if dynamic && known && definition.Kind == TypePlace {
		definition, known = fb.owner.module.Types.Lookup(definition.Element)
	}
	if !known || definition.Element != element || slice && definition.Kind != TypeSharedSlice && definition.Kind != TypeMutableSlice || dynamic && definition.Kind != TypeDynamicArray || !slice && !dynamic && definition.Kind != TypeArray {
		return builtValue{}, true, fb.unsupported("sequence membership source type mismatch", expr.Token)
	}
	zero := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(0), Location: loc}, indexType)
	header, body, next := fb.newBlock(), fb.newBlock(), fb.newBlock()
	leave := targets()
	index := fb.newValue(indexType, OwnershipImmediate, loc)
	header.Parameters = []Value{index}
	if leave.withIndex {
		leave.hit.Arguments = []ValueID{index.ID}
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: header.ID, Arguments: []ValueID{zero.id}}}, Location: loc})
	fb.current = header
	condition := fb.forCompare(IntegerCompareLT, builtValue{id: index.ID, typ: indexType}, length, boolean, loc)
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: body.ID}, leave.miss}, Location: loc})
	fb.current = body
	predicateKind, operation := OpArrayIndexInBounds, "fixed-array-index"
	if slice {
		predicateKind, operation = OpSliceIndexInBounds, "slice-index"
	} else if dynamic {
		predicateKind, operation = OpDynamicArrayIndexInBounds, sema.DynamicArrayIndexPanicOperation
	}
	guard := fb.result(Operation{Kind: predicateKind, Operands: []ValueID{source.id, index.ID}, ReferenceGuard: validity, Location: loc}, boolean)
	read, failure := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{guard.id}, Successors: []BranchTarget{{Block: read.ID}, {Block: failure.ID}}, Location: loc})
	fb.current = failure
	fb.emit(Operation{Kind: OpBoundsFailure, ArrayOperation: operation, Location: loc})
	fb.current = read
	var value builtValue
	access := Operation{Operands: []ValueID{source.id, index.ID}, ArrayCheckKind: ArrayIndexRuntimeCheck, ArrayProofKind: ArrayIndexProofGuarded, ArrayGuard: guard.id, Location: loc}
	if dynamic {
		access.Kind, access.Place = OpDynamicArrayElementPlace, ownerFacts
		ownerType, _ := fb.owner.module.Types.Lookup(source.typ)
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: element, Mutable: ownerType.Mutable})
		place := fb.placeResult(access, placeType)
		value = fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, element)
	} else if slice {
		access.Kind, access.Reference, access.ReferenceGuard = OpSliceElementPlace, cloneReferenceMetadata(facts), validity
		sourceDefinition, _ := fb.owner.module.Types.Lookup(source.typ)
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: element, Mutable: sourceDefinition.Kind == TypeMutableSlice})
		place := fb.placeResult(access, placeType)
		value = fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{place.id}, Location: loc}, element)
	} else {
		access.Kind, access.ArrayActions = OpArrayExtract, []ArrayTransferAction{ArrayActionCopyTrivial}
		value = fb.result(access, element)
	}
	if err := fb.branchOnMembership(expr, needle, value, leave.hit, BranchTarget{Block: next.ID}, boolean); err != nil {
		return builtValue{}, true, err
	}
	fb.current = next
	one := fb.result(Operation{Kind: OpConstInt, Integer: big.NewInt(1), Location: loc}, indexType)
	increment, err := fb.forAdd(builtValue{id: index.ID, typ: indexType}, one, indexType, loc)
	if err != nil {
		return builtValue{}, true, err
	}
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: header.ID, Arguments: []ValueID{increment.id}}}, Location: loc})
	return source, true, nil
}
