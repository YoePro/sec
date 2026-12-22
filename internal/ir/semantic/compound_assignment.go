package semantic

import (
	"fmt"
	"sec/internal/ast"
	"sec/internal/sema"
	"strings"
)

// buildCompoundAssignment lowers `local op= value` for an integer mutable
// local: the destination is read once, the source evaluated once, the
// Sema-resolved underlying operator applied with its checks, and the result
// written once only after the checks pass. A `try` source (`x += try e`) is
// evaluated after the destination read (operators.md § 84(3)); its failure
// edge leaves through the try's propagation or handler before the operator
// and the write, so no mutation commits (§ 87(3)). The compound operator's
// own arithmetic failure follows the underlying operator (§ 87(1)). Other
// targets remain an explicit boundary.
//
// Rules:
//   - rules/foundations/operators.md — "Compound assignment", "Compound arithmetic failure", "Increment and decrement aliases"
//   - rules/compiler/semantic_ir.md — § 31 "Storage operations", § 58 "Arithmetic"
func (fb *functionBuilder) buildCompoundAssignment(stmt *ast.AssignmentStatement) error {
	resolved, ok := fb.owner.analyzer.ResolvedCompoundAssignmentOf(stmt)
	if !ok || fb.owner.maxPackage < 13 {
		return fb.unsupported("compound assignment "+stmt.Operator, stmt.Token)
	}
	id, ok := fb.staticTargetName(stmt.Target)
	if !ok {
		return fb.unsupported("compound assignment to a non-local place", stmt.Token)
	}
	if static, isStatic, err := fb.staticOfIdentifier(id); isStatic {
		if err != nil {
			return err
		}
		return fb.buildStaticCompoundAssignment(stmt, resolved, static)
	}
	fact, ok := fb.owner.analyzer.ResolvedBindingOf(id)
	if !ok {
		return fmt.Errorf("missing resolved assignment binding")
	}
	bind, ok := fb.bindings[fact.ID]
	if !ok || bind.storage == 0 && bind.capture == 0 {
		return fmt.Errorf("assignment target has no semantic storage")
	}
	leftType, err := fb.owner.internType(resolved.LeftType)
	if err != nil {
		return err
	}
	if leftType != bind.typ {
		return fmt.Errorf("compound assignment type does not match its storage")
	}
	loc := location(stmt.Token)
	current := fb.readBindingPlace(bind, loc)
	updated, err := fb.buildCompoundValue(stmt, resolved, current)
	if err != nil {
		return err
	}
	fb.writeBindingPlace(bind, updated.id, loc)
	return nil
}

// buildCompoundValue consumes an already evaluated/read destination and Sema's
// numeric operator plan. It evaluates the RHS once and returns only on the
// arithmetic-success path; the caller commits to the original Place/storage.
// Rules: rules/foundations/operators.md — § 17(7)-(11), "Compound assignment", "Compound arithmetic failure";
// rules/compiler/semantic_ir.md — §58 "Arithmetic".
func (fb *functionBuilder) buildCompoundValue(stmt *ast.AssignmentStatement, resolved sema.ResolvedOperator, current builtValue) (builtValue, error) {
	fixedScale := resolved.Decimal != nil && resolved.Decimal.FixedScale != nil
	if len(resolved.LeftType.Contracts) > 0 && !fixedScale {
		return builtValue{}, fb.unsupported("compound assignment to constrained type "+resolved.LeftType.Name+" without a contract check", stmt.Token)
	}
	leftType, err := fb.owner.internType(resolved.LeftType)
	if err != nil {
		return builtValue{}, err
	}
	if resolved.RightType == nil {
		return builtValue{}, fmt.Errorf("compound assignment lacks a right operand type")
	}
	rightType, err := fb.owner.internType(*resolved.RightType)
	if err != nil {
		return builtValue{}, err
	}
	resultType, err := fb.owner.internType(resolved.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	if current.typ != leftType || current.typ != resultType {
		return builtValue{}, fmt.Errorf("compound assignment type does not match its destination")
	}
	if resolved.Decimal != nil && resolved.Decimal.FixedScale != nil {
		// MD-049 § 12(5): T op= T computes the checked T value first; the
		// caller stores it only on success, so a failure leaves the
		// destination unchanged.
		if err := fixedScaleContractBoundary(resolved, false); err != nil {
			return builtValue{}, fb.unsupported(err.Error(), stmt.Token)
		}
		value, err := fb.buildExpr(stmt.Value, rightType)
		if err != nil {
			return builtValue{}, err
		}
		return fb.emitFixedScaleDecimal(resolved, []builtValue{current, value}, strings.TrimSuffix(stmt.Operator, "="), location(stmt.Token), nil, nil, nil)
	}
	widenInteger := false
	if resolved.Decimal != nil && resolved.Decimal.IntegerOperand == 2 {
		// operators.md § 17(9a): `d op= n` widens the typed integer n exactly
		// to d's plain decimal type at scale 0 before the operation.
		types := fb.owner.module.Types
		if !isPlainDecimalType(types, leftType) || integerCarrierOf(types, leftType) != leftType {
			return builtValue{}, fb.unsupported("decimal compound assignment with an integer operand and a named or unit-bearing decimal", stmt.Token)
		}
		// An integer whose values are not all exact stays raw; the
		// operation widens it and fails with PrecisionExhausted.
		widenInteger = true
	} else if resolved.Decimal != nil && ((rightType != leftType && resolved.OperandType == nil) || !isPlainDecimalType(fb.owner.module.Types, leftType)) {
		return builtValue{}, fb.unsupported("decimal compound assignment with a mixed-width or named-decimal operand", stmt.Token)
	}
	value, err := fb.buildExpr(stmt.Value, rightType)
	if err != nil {
		return builtValue{}, err
	}
	rawIntegerOperand := 0
	if widenInteger && resolved.Decimal.IntegerOperandExact {
		value = fb.result(Operation{Kind: OpDecimalConvert, Operands: []ValueID{value.id}, Location: location(stmt.Token)}, leftType)
	} else if widenInteger {
		rawIntegerOperand = 2
	}
	if resolved.OperandType != nil {
		operandType, err := fb.owner.internType(*resolved.OperandType)
		if err != nil {
			return builtValue{}, err
		}
		if operandType != resultType {
			return builtValue{}, fmt.Errorf("compound common type cannot be stored in its destination")
		}
		current, value = fb.widenOperand(current, operandType, location(stmt.Token)), fb.widenOperand(value, operandType, location(stmt.Token))
	}
	op := Operation{Operands: []ValueID{current.id, value.id}, Location: location(stmt.Token), Operator: strings.TrimSuffix(stmt.Operator, "="), DecimalIntegerOperand: rawIntegerOperand}
	if !semanticOperatorKind(resolved, &op) {
		return builtValue{}, fb.unsupported("compound assignment "+stmt.Operator, stmt.Token)
	}
	if resolved.RuntimeCheck || resolved.ShiftCountProven {
		return fb.emitCheckedOperator(op, resultType, nil, nil, nil)
	}
	return fb.result(op, resultType), nil
}

// readBindingPlace loads local storage, or a defer body's capture Place.
func (fb *functionBuilder) readBindingPlace(bind binding, loc Location) builtValue {
	if bind.capture != 0 {
		return fb.result(Operation{Kind: OpPlaceRead, Operands: []ValueID{bind.capture}, Location: loc}, bind.typ)
	}
	return fb.result(Operation{Kind: OpStorageLoad, Storage: bind.storage, Location: loc}, bind.typ)
}

// writeBindingPlace stores to local storage, or a defer body's capture Place.
func (fb *functionBuilder) writeBindingPlace(bind binding, value ValueID, loc Location) {
	if bind.capture != 0 {
		fb.emit(Operation{Kind: OpPlaceWrite, Operands: []ValueID{bind.capture, value}, Location: loc})
		return
	}
	fb.emit(Operation{Kind: OpStorageStore, Storage: bind.storage, Operands: []ValueID{value}, Location: loc})
}
