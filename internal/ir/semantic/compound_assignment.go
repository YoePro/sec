package semantic

import (
	"fmt"
	"sec/internal/ast"
	"sec/internal/lexer"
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
	if update, ok := fb.owner.analyzer.ResolvedConstrainedUpdateOf(stmt); ok {
		return fb.buildConstrainedUpdate(stmt, resolved, update, current)
	}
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
		check, _, _ := fb.constrainedUpdatePoint(stmt)
		return fb.emitFixedScaleDecimal(resolved, []builtValue{current, value}, strings.TrimSuffix(stmt.Operator, "="), location(stmt.Token), nil, nil, check)
	}
	widenInteger := false
	if resolved.Decimal != nil && resolved.Decimal.IntegerOperand == 2 {
		// operators.md § 17(9a): `d op= n` widens the typed integer n exactly
		// to d's plain decimal type at scale 0 before the operation.
		types := fb.owner.module.Types
		carrier := integerCarrierOf(types, leftType)
		if !isPlainDecimalType(types, carrier) || carrier != leftType && quantityIdentity(types, leftType) == "" {
			return builtValue{}, fb.unsupported("decimal compound assignment with an integer operand and a named decimal", stmt.Token)
		}
		// An integer whose values are not all exact stays raw; the
		// operation widens it and fails with PrecisionExhausted.
		widenInteger = true
	} else if types := fb.owner.module.Types; resolved.Decimal != nil && quantityIdentity(types, leftType) == "" &&
		((rightType != leftType && resolved.OperandType == nil) || !isPlainDecimalType(types, leftType)) {
		return builtValue{}, fb.unsupported("decimal compound assignment with a mixed-width or named-decimal operand", stmt.Token)
	}
	value, err := fb.buildExpr(stmt.Value, rightType)
	if err != nil {
		return builtValue{}, err
	}
	value = fb.shiftCount(resolved, value, location(stmt.Token))
	// A quantity computes on its carrier, as in a binary operator, and the
	// result takes the destination's unit (semantic_ir.md § 20(1), (4)).
	destination := resultType
	if types := fb.owner.module.Types; quantityIdentity(types, leftType) != "" {
		current, value = fb.readCarrier(current, location(stmt.Token)), fb.readCarrier(value, location(stmt.Token))
		leftType, resultType = current.typ, integerCarrierOf(types, resultType)
		if current.typ != value.typ && resolved.OperandType == nil && !widenInteger {
			return builtValue{}, fb.unsupported("compound assignment on quantities of different numeric carriers", stmt.Token)
		}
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
		if destination != resultType {
			operandType = integerCarrierOf(fb.owner.module.Types, operandType)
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
	var updated builtValue
	if resolved.RuntimeCheck || resolved.ShiftCountProven {
		if updated, err = fb.emitCheckedOperator(op, resultType, nil, nil, fb.compoundFailureSource(stmt)); err != nil {
			return builtValue{}, err
		}
	} else {
		updated = fb.result(op, resultType)
	}
	return fb.publishCarrier(updated, destination, location(stmt.Token)), nil
}

// buildConstrainedUpdate computes `p op= value` for a constrained named integer
// or float: both operands read as their carrier, the operator runs with its own
// checks, and the result becomes a value of the target only after every
// contract passed. A violation panics with ContractFailure and a failed
// operator with its arithmetic reason; under `try p op= value` both leave
// through the ContractError edge, the operator's failure first.
// Rules: rules/types/contracts.md — § 12(2)–(3);
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 18, 20, 23.
func (fb *functionBuilder) buildConstrainedUpdate(stmt *ast.AssignmentStatement, resolved sema.ResolvedOperator, update sema.ResolvedConstrainedUpdate, current builtValue) (builtValue, error) {
	if update.Contracts.Unavailable != "" {
		return builtValue{}, fb.unsupported("compound assignment to constrained type "+resolved.LeftType.Name+": "+update.Contracts.Unavailable, stmt.Token)
	}
	target, err := fb.owner.internType(resolved.LeftType)
	if err != nil {
		return builtValue{}, err
	}
	if current.typ != target {
		return builtValue{}, fmt.Errorf("compound assignment type does not match its destination")
	}
	carrier, err := fb.owner.internType(update.Operation.LeftType)
	if err != nil {
		return builtValue{}, err
	}
	loc := location(stmt.Token)
	left := fb.readAs(current, carrier, loc)
	right, err := fb.buildReadAs(stmt.Value, *resolved.RightType, *update.Operation.RightType, loc)
	if err != nil {
		return builtValue{}, err
	}
	op := Operation{Operands: []ValueID{left.id, right.id}, Location: loc, Operator: strings.TrimSuffix(stmt.Operator, "=")}
	check, point, protected := fb.constrainedUpdatePoint(stmt)
	computed, err := fb.emitCarrierOperator(op, update.Operation, carrier, nil, nil, check, stmt.Token)
	if err != nil {
		return builtValue{}, err
	}
	return fb.constructValidated(check, update.Contracts, computed, carrier, target, point, protected)
}

// readAs reads a constrained value as its carrier; any other value is itself.
// Rules: rules/compiler/semantic_ir.md — § 7(4).
func (fb *functionBuilder) readAs(value builtValue, carrier TypeID, loc Location) builtValue {
	if value.typ == carrier {
		return value
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, carrier)
}

// buildReadAs builds an operand in its source type and reads it as its carrier.
// Rules: rules/compiler/semantic_ir.md — § 7(4).
func (fb *functionBuilder) buildReadAs(expr ast.Expression, source, carrier sema.Type, loc Location) (builtValue, error) {
	sourceID, err := fb.owner.internType(source)
	if err != nil {
		return builtValue{}, err
	}
	carrierID, err := fb.owner.internType(carrier)
	if err != nil {
		return builtValue{}, err
	}
	value, err := fb.buildExpr(expr, sourceID)
	if err != nil {
		return builtValue{}, err
	}
	return fb.readAs(value, carrierID, loc), nil
}

// emitCarrierOperator runs the operator of a constrained operation on operands
// already read as their carrier, with the operator's own arithmetic check.
// Rules: rules/foundations/operators.md — § 99(5); rules/compiler/semantic_ir.md — § 58.
func (fb *functionBuilder) emitCarrierOperator(op Operation, operation sema.ResolvedOperator, carrier TypeID, arithmeticTry *sema.ResolvedTry, localTry *ast.TryExpression, source ast.Expression, token lexer.Token) (builtValue, error) {
	if !semanticOperatorKind(operation, &op) {
		return builtValue{}, fb.unsupported("operator "+op.Operator+" on a constrained type", token)
	}
	if operation.RuntimeCheck || operation.ShiftCountProven {
		return fb.emitCheckedOperator(op, carrier, arithmeticTry, localTry, source)
	}
	return fb.result(op, carrier), nil
}

// buildConstrainedOperator computes an operator whose result is a new value of
// a constrained named integer or float: the operands read as their carrier, the
// operator runs with its own check, and the result is validated against every
// contract. A violation panics with ContractFailure, or leaves through the
// ConversionError.Contract point of the enclosing try.
// Rules: rules/foundations/operators.md — §§ 98(2), 99(3)–(5);
// rules/types/contracts.md — § 13.1.
func (fb *functionBuilder) buildConstrainedOperator(expr ast.Expression, resolved sema.ResolvedOperator, plan sema.ResolvedConstrainedUpdate, arithmeticTry *sema.ResolvedTry, localTry *ast.TryExpression) (builtValue, error) {
	token := expressionToken(expr)
	if plan.Contracts.Unavailable != "" {
		return builtValue{}, fb.unsupported("operator result of constrained type "+resolved.ResultType.Name+": "+plan.Contracts.Unavailable, token)
	}
	point, protected := fb.contractFailurePoint(expr)
	if (arithmeticTry != nil || localTry != nil) && !protected && runtimeContracts(plan.Contracts) {
		return builtValue{}, fb.unsupported("contract check of "+resolved.ResultType.Name+" inside a try without its failure point", token)
	}
	target, err := fb.owner.internType(resolved.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	carrier, err := fb.owner.internType(plan.Operation.LeftType)
	if err != nil {
		return builtValue{}, err
	}
	loc := locationFromExpression(expr)
	op := Operation{Location: loc, Operator: operatorSpelling(expr)}
	var leftExpr, rightExpr ast.Expression
	switch expression := expr.(type) {
	case *ast.PrefixExpression:
		leftExpr = expression.Right
	case *ast.InfixExpression:
		leftExpr, rightExpr = expression.Left, expression.Right
	default:
		return builtValue{}, fb.unsupported("operator expression", token)
	}
	left, err := fb.buildReadAs(leftExpr, resolved.LeftType, plan.Operation.LeftType, loc)
	if err != nil {
		return builtValue{}, err
	}
	op.Operands = []ValueID{left.id}
	if rightExpr != nil {
		right, err := fb.buildReadAs(rightExpr, *resolved.RightType, *plan.Operation.RightType, loc)
		if err != nil {
			return builtValue{}, err
		}
		op.Operands = append(op.Operands, right.id)
	}
	computed, err := fb.emitCarrierOperator(op, plan.Operation, carrier, arithmeticTry, localTry, expr, token)
	if err != nil {
		return builtValue{}, err
	}
	if protected {
		fb.failures.routedContracts[expr] = true
	}
	return fb.constructValidated(&ast.CallExpression{Token: token}, plan.Contracts, computed, carrier, target, point, protected)
}

// runtimeContracts reports whether a contract of plan is checked at run time.
// Rules: rules/types/contracts.md — § 13.1.
func runtimeContracts(plan sema.ResolvedNamedContractConversion) bool {
	for _, predicate := range plan.Predicates {
		if !namedContractPredicateProven(plan, predicate) {
			return true
		}
	}
	return false
}

// constrainedUpdatePoint names the contract check of a compound update: its
// ContractError failure point under `try p op= value`, otherwise none.
// Rules: rules/types/contracts.md — § 12(3).
func (fb *functionBuilder) constrainedUpdatePoint(stmt *ast.AssignmentStatement) (*ast.CallExpression, sema.TryFailurePoint, bool) {
	if fb.failures != nil && fb.failures.update == stmt {
		for expression, point := range fb.failures.points {
			if check, ok := expression.(*ast.CallExpression); ok {
				return check, point, true
			}
		}
	}
	return &ast.CallExpression{Token: stmt.Token}, sema.TryFailurePoint{}, false
}

// compoundFailureSource is the failure point a checked operator of a compound
// write leaves through, or nil when its failure panics.
// Rules: rules/types/contracts.md — §§ 12(3), 17.1(3); rules/foundations/operators.md — § 87(4).
func (fb *functionBuilder) compoundFailureSource(stmt *ast.AssignmentStatement) ast.Expression {
	if check, _, protected := fb.constrainedUpdatePoint(stmt); protected {
		return check
	}
	return nil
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
