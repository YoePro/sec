package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/sema"
)

// OpDecimalRescale changes the representation scale of a decimal or
// decimal128 value exactly: its results are the rescaled value, whether the
// rescale failed, and whether a failure is PrecisionExhausted (the exact
// coefficient overflows) rather than PrecisionLoss (dropped digits are not
// zero). It never rounds; on failure the value result is unspecified and
// the caller keeps its receiver unchanged.
// Rules: rules/library/core-library.md — §§ 10.1, 10.4, "PrecisionError";
// rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 2(4), 8(5).
const OpDecimalRescale OpKind = "decimal.rescale"

// verifyDecimalRescale checks (decimal, int32) -> (decimal, bool, bool).
// Rules: rules/library/core-library.md — § 10.1.
func verifyDecimalRescale(types *TypeTable, op Operation, values map[ValueID]Value) error {
	if len(op.Operands) != 2 || len(op.Results) != 3 {
		return fmt.Errorf("decimal.rescale takes a value and a scale and yields value, failed and exhausted")
	}
	valueType := values[op.Operands[0]].Type
	if !isPlainDecimalType(types, valueType) || op.Results[0].Type != valueType ||
		!isIntegerCarrierType(types, values[op.Operands[1]].Type) ||
		!typeHasKind(types, op.Results[1].Type, TypeBool) || !typeHasKind(types, op.Results[2].Type, TypeBool) {
		return fmt.Errorf("invalid decimal.rescale operand or result types")
	}
	return nil
}

// lowerDecimalScaleWrite lowers `try value.Scale = scale` (MD-066): the
// receiver is read once, the requested scale evaluated, and decimal.rescale
// applied. The success edge stores the rescaled value back through the
// ordinary assignment of the receiver place; the failure edge materializes
// PrecisionError.PrecisionExhausted or PrecisionLoss and propagates it or
// enters the statement's local handlers, leaving the receiver unchanged.
//
// Rules:
//   - rules/library/core-library.md — § 10.1
//   - rules/errors/errorhandling.md — §§ 23, 24
//   - rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 2(4), 8(5)
func (fb *functionBuilder) lowerDecimalScaleWrite(stmt *ast.TryAssignmentStatement, fact sema.ResolvedTryAssignment) (bool, error) {
	if !fb.owner.analyzer.IsDecimalScaleWrite(stmt.Assignment) {
		return false, nil
	}
	member, ok := stmt.Assignment.Target.(*ast.MemberExpression)
	if !ok {
		return true, fb.unsupported("decimal Scale setter on a non-member target", stmt.Token)
	}
	compound := stmt.Assignment.Operator != "="
	var resolved sema.ResolvedOperator
	if compound {
		if resolved, ok = fb.owner.analyzer.ResolvedCompoundAssignmentOf(stmt.Assignment); !ok {
			return true, fb.unsupported("decimal Scale compound update without a resolved operator", stmt.Token)
		}
	}
	if fact.Kind == sema.ResolvedTryAssignmentHandled && !lowerableTryPlan(fact.HandlerPlan) {
		return true, fb.unsupported("non-exhaustive decimal Scale setter handler plan", stmt.Token)
	}
	receiver, err := fb.buildExpr(member.Object, 0)
	if err != nil {
		return true, err
	}
	if !isPlainDecimalType(fb.owner.module.Types, receiver.typ) {
		return true, fb.unsupported("decimal Scale setter on a named decimal type (its contracts are checked after the rescale)", stmt.Token)
	}
	// The requested scale is the setter's int32 parameter (core-library.md
	// § 10.1); an integer literal takes that context.
	scaleType, err := fb.owner.internType(sema.Type{Name: "int32", Kind: sema.IntType})
	if err != nil {
		return true, err
	}
	var scale builtValue
	if compound {
		// `try value.Scale op= n` reads the current int32 scale once,
		// applies the ordinary checked int32 operator and requests the
		// result (properties.md § 7: getter, operator, then setter).
		current := fb.result(Operation{Kind: OpDecimalScale, Operands: []ValueID{receiver.id}, Location: location(member.Property.Token)}, scaleType)
		scale, err = fb.buildCompoundValue(stmt.Assignment, resolved, current)
	} else {
		scale, err = fb.buildExpr(stmt.Assignment.Value, scaleType)
	}
	if err != nil {
		return true, err
	}
	boolType, err := fb.owner.internType(sema.Type{Name: "bool", Kind: sema.BoolType})
	if err != nil {
		return true, err
	}
	errorType, err := fb.owner.internType(fact.ErrorType)
	if err != nil {
		return true, err
	}
	definition, ok := fb.owner.enumDefinition(errorType)
	if !ok {
		return true, fb.unsupported("PrecisionError enum definition", stmt.Token)
	}
	exhaustedCase, haveExhausted := enumCaseIDByName(definition, "PrecisionExhausted")
	lossCase, haveLoss := enumCaseIDByName(definition, "PrecisionLoss")
	if !haveExhausted || !haveLoss {
		return true, fb.unsupported("PrecisionError.PrecisionExhausted/PrecisionLoss", stmt.Token)
	}
	loc := location(stmt.Token)
	rescaled := fb.newValue(receiver.typ, OwnershipImmediate, loc)
	failed := fb.newValue(boolType, OwnershipImmediate, loc)
	exhausted := fb.newValue(boolType, OwnershipImmediate, loc)
	fb.emit(Operation{Kind: OpDecimalRescale, Operands: []ValueID{receiver.id, scale.id}, Results: []Value{rescaled, failed, exhausted}, Location: loc})

	classify, success := fb.newBlock(), fb.newBlock()
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{failed.ID}, Successors: []BranchTarget{{Block: classify.ID}, {Block: success.ID}}, Location: loc})
	fb.current = classify
	exhaustedBlock, lossBlock, failure := fb.newBlock(), fb.newBlock(), fb.newBlock()
	errorValue := fb.newValue(errorType, OwnershipImmediate, loc)
	failure.Parameters = []Value{errorValue}
	fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{exhausted.ID}, Successors: []BranchTarget{{Block: exhaustedBlock.ID}, {Block: lossBlock.ID}}, Location: loc})
	for _, edge := range []struct {
		block *Block
		kind  EnumCaseID
	}{{exhaustedBlock, exhaustedCase}, {lossBlock, lossCase}} {
		fb.current = edge.block
		caseValue := fb.result(Operation{Kind: OpEnumConstant, EnumCase: edge.kind, Location: loc}, errorType)
		fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: failure.ID, Arguments: []ValueID{caseValue.id}}}, Location: loc})
	}

	// Success: store the rescaled value through the receiver's own place.
	fb.current = success
	store := &ast.AssignmentStatement{Token: stmt.Assignment.Token, Target: member.Object, Operator: "=", Value: stmt.Assignment.Value}
	if fb.prebuilt == nil {
		fb.prebuilt = map[ast.Expression]builtValue{}
	}
	fb.prebuilt[store.Value] = builtValue{id: rescaled.ID, typ: rescaled.Type}
	err = fb.buildAssignment(store)
	delete(fb.prebuilt, store.Value)
	if err != nil {
		return true, err
	}
	after := fb.current

	fb.current = failure
	failureValue := builtValue{id: errorValue.ID, typ: errorType}
	if fact.Kind == sema.ResolvedTryAssignmentHandled {
		voidType, err := fb.owner.internType(sema.Type{Name: "void", Kind: sema.VoidType})
		if err != nil {
			return true, err
		}
		join := fb.newBlock()
		if after != nil {
			fb.current = after
			fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: join.ID}}, Location: loc})
			fb.current = failure
		}
		handlers := &ast.TryExpression{Token: stmt.Token, Handlers: stmt.Handlers}
		_, err = fb.buildLocalTryHandlers(handlers, fact.HandlerPlan, join, builtValue{typ: voidType}, failure, failureValue)
		return true, err
	}
	if fact.TestBoundary {
		if err := fb.failAtTestBoundary(failureValue, Operation{Location: loc}); err != nil {
			return true, err
		}
	} else {
		enclosing, err := fb.owner.internType(fact.EnclosingResultType)
		if err != nil {
			return true, err
		}
		enclosingType, ok := fb.owner.module.Types.Lookup(enclosing)
		if !ok || enclosingType.Kind != TypeResult || enclosingType.Error != errorType {
			return true, fb.unsupported("decimal Scale setter propagation with error widening", stmt.Token)
		}
		propagated := fb.result(Operation{Kind: OpResultErr, Operands: []ValueID{errorValue.ID}, Location: loc}, enclosing)
		fb.emit(Operation{Kind: OpReturn, Operands: []ValueID{propagated.id}, Location: loc})
	}
	fb.current = after
	return true, nil
}
