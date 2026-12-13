package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// buildStructEquality lowers a derived struct `==` / `!=` from Sema's
// field plan: both operands are evaluated once, left to right; the stored
// fields are then compared in declaration order with each field's own
// equality (a nested struct field recursively), and the first unequal field
// branches straight to the result (short-circuit). No padding, address or
// metadata is read, and the comparison cannot fail.
//
// Rules:
//   - rules/declarations/struct.md — § 13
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
	if err := fb.compareStructFields(plan, left.id, right.id, BranchTarget{Block: merge.ID, Arguments: []ValueID{unequal.id}}, boolType, infix); err != nil {
		return builtValue{}, err
	}
	allEqual := fb.result(Operation{Kind: OpConstBool, Bool: &trueLiteral, Location: loc}, boolType)
	fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: merge.ID, Arguments: []ValueID{allEqual.id}}}, Location: loc})
	fb.current = merge
	if resolved.Kind == sema.ResolvedStructCompareNE {
		return fb.result(Operation{Kind: OpBoolNot, Operands: []ValueID{equal.ID}, Location: loc}, boolType), nil
	}
	return builtValue{id: equal.ID, typ: boolType}, nil
}

// compareStructFields emits the field comparisons of one plan; every field
// that compares unequal leaves through unequal, every equal field continues
// in a fresh block.
// Rules: rules/foundations/operators.md — § 51(5).
func (fb *functionBuilder) compareStructFields(plan sema.ResolvedStructEquality, left, right ValueID, unequal BranchTarget, boolType TypeID, infix *ast.InfixExpression) error {
	loc := location(infix.Token)
	for _, field := range plan.Fields {
		fieldType, err := fb.owner.internType(field.Type)
		if err != nil {
			return err
		}
		extract := func(value ValueID) builtValue {
			return fb.result(Operation{Kind: OpStructExtractField, Operands: []ValueID{value}, StructField: StructFieldID(field.Index),
				StructActions: []StructFieldAction{StructActionCopyTrivial}, Location: loc}, fieldType)
		}
		leftField, rightField := extract(left), extract(right)
		if field.Nested != nil {
			if err := fb.compareStructFields(*field.Nested, leftField.id, rightField.id, unequal, boolType, infix); err != nil {
				return err
			}
			continue
		}
		if field.Leaf == nil {
			return fb.unsupported("derived struct equality (field "+field.Name+" has no equality plan)", infix.Token)
		}
		same, err := fb.fieldEquality(*field.Leaf, leftField, rightField, fieldType, boolType, infix)
		if err != nil {
			return err
		}
		next := fb.newBlock()
		fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{same.id}, Successors: []BranchTarget{{Block: next.ID}, unequal}, Location: loc})
		fb.current = next
	}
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
	op := Operation{Operands: []ValueID{left.id, right.id}, Location: loc, Operator: "=="}
	if !semanticOperatorKind(leaf, &op) {
		return builtValue{}, fb.unsupported("derived struct equality over field operator "+string(leaf.Kind), infix.Token)
	}
	if op.Kind == OpFloatCompare {
		op.FloatSemantics = resolvedFloatSemantics(fb.owner.module.Types, fieldType, op)
	}
	return fb.result(op, boolType), nil
}
