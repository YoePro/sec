package semantic

import (
	"fmt"
	"math/big"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/sema"
)

// buildFixedScaleDecimalOperator lowers T op T (and -T) of a fixed-scale
// decimal type T (MD-049 § 12(3)-(4)): each operand is evaluated once and
// read as its carrier, the checked decimal operation computes the exact
// result directly on T's grid S (an inexact or too-wide coefficient is
// ArithmeticError.PrecisionExhausted, never rounded), T's value contracts
// are checked on that carrier value, and only then is the T value
// published. The result therefore exists only where every check passed.
//
// Rules:
//   - rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(1), 12(3)-(5), 15(4)
//   - rules/foundations/operators.md — § 27
func (fb *functionBuilder) buildFixedScaleDecimalOperator(expr ast.Expression, resolved sema.ResolvedOperator, arithmeticTry *sema.ResolvedTry, localTry *ast.TryExpression) (builtValue, error) {
	var operandExprs []ast.Expression
	switch expression := expr.(type) {
	case *ast.PrefixExpression:
		operandExprs = []ast.Expression{expression.Right}
	case *ast.InfixExpression:
		operandExprs = []ast.Expression{expression.Left, expression.Right}
	default:
		return builtValue{}, fb.unsupported("fixed-scale decimal operator expression", expressionToken(expr))
	}
	_, contractRouted := fb.contractFailurePoint(expr)
	if err := fixedScaleContractBoundary(resolved, (arithmeticTry != nil || localTry != nil) && !contractRouted); err != nil {
		return builtValue{}, fb.unsupported(err.Error(), expressionToken(expr))
	}
	operandType, err := fb.owner.internType(resolved.LeftType)
	if err != nil {
		return builtValue{}, err
	}
	var operands []builtValue
	for _, operand := range operandExprs {
		value, err := fb.buildExpr(operand, operandType)
		if err != nil {
			return builtValue{}, err
		}
		operands = append(operands, value)
	}
	return fb.emitFixedScaleDecimal(resolved, operands, operatorSpelling(expr), locationFromExpression(expr), arithmeticTry, localTry, expr)
}

// fixedScaleContractBoundary rejects a contract-bearing T op T whose
// contract checks cannot be expressed, and one protected by a try path that
// carries no ConversionError.Contract point for it (Sema routes every such
// operator through a failure set, MD-049 § 15(4)).
func fixedScaleContractBoundary(resolved sema.ResolvedOperator, unroutedTry bool) error {
	if !resolved.Decimal.ContractChecked {
		return nil
	}
	if unroutedTry {
		return fmt.Errorf("contract check of fixed-scale decimal type %s inside a try without its ConversionError.Contract failure point (MD-049 § 15(4))", resolved.ResultType.Name)
	}
	if _, unavailable := sema.FixedScaleDecimalChecksOf(resolved.ResultType); unavailable != "" {
		return fmt.Errorf("contract check of fixed-scale decimal type %s: %s", resolved.ResultType.Name, unavailable)
	}
	return nil
}

// emitFixedScaleDecimal applies the fixed-scale operation to operands of T
// already built (an operator's operands or a compound assignment's
// destination and source) and returns the checked T value.
// Rules: rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — §§ 12(4)-(5), 15(4).
func (fb *functionBuilder) emitFixedScaleDecimal(resolved sema.ResolvedOperator, operands []builtValue, operator string, loc Location, arithmeticTry *sema.ResolvedTry, localTry *ast.TryExpression, source ast.Expression) (builtValue, error) {
	resultType, err := fb.owner.internType(resolved.ResultType)
	if err != nil {
		return builtValue{}, err
	}
	carrier := integerCarrierOf(fb.owner.module.Types, resultType)
	if !isPlainDecimalType(fb.owner.module.Types, carrier) {
		return builtValue{}, fmt.Errorf("fixed-scale decimal %s has no decimal carrier", resolved.ResultType.Name)
	}
	op := Operation{Location: loc, Operator: operator}
	for _, operand := range operands {
		if operand.typ != resultType {
			return builtValue{}, fmt.Errorf("fixed-scale decimal operand is not of type %s", resolved.ResultType.Name)
		}
		read := fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{operand.id}, Location: loc}, carrier)
		op.Operands = append(op.Operands, read.id)
	}
	if !semanticOperatorKind(resolved, &op) {
		return builtValue{}, fmt.Errorf("unresolved fixed-scale decimal operator %s", resolved.Kind)
	}
	value, err := fb.emitCheckedOperator(op, carrier, arithmeticTry, localTry, source)
	if err != nil {
		return builtValue{}, err
	}
	if resolved.Decimal.ContractChecked {
		checks, unavailable := sema.FixedScaleDecimalChecksOf(resolved.ResultType)
		if unavailable != "" {
			return builtValue{}, fmt.Errorf("fixed-scale decimal %s: %s", resolved.ResultType.Name, unavailable)
		}
		var contractPoint *sema.TryFailurePoint
		if point, routed := fb.contractFailurePoint(source); routed {
			contractPoint = &point
		}
		if err := fb.emitFixedScaleContractChecks(value, carrier, *resolved.Decimal.FixedScale, checks, contractPoint, source, loc); err != nil {
			return builtValue{}, err
		}
	}
	return fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, resultType), nil
}

// emitFixedScaleContractChecks checks T's value contracts on the carrier
// value at scale S, in declaration order. A violation is the ContractFailure
// panic (contracts.md § 12(2)), or, under a try that recorded the operator's
// contract point, ConversionError.Contract(ContractError.Violation { Kind,
// DeclarationIndex }) routed to that try (MD-049 § 15(4)). Control
// continues where every check passed.
// Rules: rules/types/contracts.md — §§ 4, 5, 12(2), 13.1, 16(4).
func (fb *functionBuilder) emitFixedScaleContractChecks(value builtValue, carrier TypeID, scale int32, checks []sema.FixedScaleDecimalCheck, contractPoint *sema.TryFailurePoint, source ast.Expression, loc Location) error {
	return fb.emitFixedScaleChecksWith(value, carrier, scale, checks, loc, func(check sema.FixedScaleDecimalCheck) error {
		if contractPoint == nil {
			return fb.emitPanic(diagnostics.PanicReasonContractFailure, "", false, loc)
		}
		predicate := sema.ResolvedContractPredicate{Kind: check.Kind, DeclarationIndex: check.DeclarationIndex}
		failure, err := fb.contractViolationError(contractPoint.ErrorType, predicate, contractPoint.Token, loc)
		if err != nil {
			return err
		}
		fb.routeContractFailure(source, failure, loc)
		return nil
	})
}

// emitFixedScaleChecksWith emits T's value-contract checks on the carrier
// value at scale S in declaration order; violate fills the violation block
// of one failed check (a panic or a routed ConversionError.Contract).
// Control continues where every check passed.
// Rules: rules/types/contracts.md — §§ 4, 5, 12(2), 13.1, 16(4).
func (fb *functionBuilder) emitFixedScaleChecksWith(value builtValue, carrier TypeID, scale int32, checks []sema.FixedScaleDecimalCheck, loc Location, violate func(sema.FixedScaleDecimalCheck) error) error {
	boolType, err := fb.boolType()
	if err != nil {
		return err
	}
	bound := func(coefficient *big.Int) builtValue {
		decimal := DecimalConstant{Coefficient: new(big.Int).Set(coefficient), Scale: scale, Lexeme: fmt.Sprintf("%se%d", coefficient, -int64(scale))}
		return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: loc}, carrier)
	}
	compare := func(predicate IntegerComparePredicate, right builtValue) builtValue {
		return fb.result(Operation{Kind: OpDecimalCompare, IntegerCompare: predicate, Operands: []ValueID{value.id, right.id}, Location: loc}, boolType)
	}
	for _, check := range checks {
		violation := fb.newBlock()
		failIf := func(condition builtValue) {
			next := fb.newBlock()
			fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{condition.id}, Successors: []BranchTarget{{Block: violation.ID}, {Block: next.ID}}, Location: loc})
			fb.current = next
		}
		switch check.Kind {
		case "Range":
			if check.Low != nil {
				failIf(compare(IntegerCompareLT, bound(check.Low)))
			}
			if check.High != nil {
				failIf(compare(IntegerCompareGT, bound(check.High)))
			}
		case "In":
			passed := fb.newBlock()
			for _, member := range check.Members {
				equal := compare(IntegerCompareEQ, bound(member))
				next := fb.newBlock()
				fb.emit(Operation{Kind: OpCondBranch, Operands: []ValueID{equal.id}, Successors: []BranchTarget{{Block: passed.ID}, {Block: next.ID}}, Location: loc})
				fb.current = next
			}
			fb.emit(Operation{Kind: OpBranch, Successors: []BranchTarget{{Block: violation.ID}}, Location: loc})
			fb.current = passed
		default:
			return fmt.Errorf("fixed-scale decimal %s contract check", check.Kind)
		}
		passed := fb.current
		fb.current = violation
		if err := violate(check); err != nil {
			return err
		}
		fb.current = passed
	}
	return nil
}
