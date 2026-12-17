package sema

import (
	"math/big"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// DecimalPlanOperand is one resolved source operand, in evaluation order. It
// owns its exact compact value and copy facts, never a mutable AST reference.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§25–26;
// rules/foundations/operators.md — Evaluation order; rules/memory/copy_move.md — §3.
type DecimalPlanOperand struct {
	Type     Type
	Location lexer.Token
	Lexeme   string
	Decimal  *DecimalValue
	Integer  *big.Int
	Copy     CopyClassification
}

// ResolvedDecimalOperatorPlan is the detached P21 projection of the canonical
// resolved operator, preserving its scale/rounding/failure decision unchanged.
// Effects list the ordinary failure obligations before enclosing try handling.
// RuntimeCheck is the producer's contract; Guard classifies constant evidence
// without deleting the operation's failure semantics or source try eligibility.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§16–20,26;
// rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§3–7.
type ResolvedDecimalOperatorPlan struct {
	Kind            ResolvedOperatorKind
	ScalePolicyID   string
	Operands        []DecimalPlanOperand
	ResultType      Type
	ResultCopy      CopyClassification
	Semantics       ResolvedDecimalOperation
	Representation  DecimalConversionRepresentation
	Location        lexer.Token
	ErrorType       Type
	RuntimeCheck    bool
	Guard           string
	Effects         []EffectKind
	MutatesReceiver bool
}

// ResolvedDecimalMemberPlan retains the resolved member identity and source
// order (receiver first), exact declared error channel, copy/effect facts and
// existing fixed-scale contract plan. Ordinary core methods keep their selected
// declaration rather than inventing a compiler-known identity. EffectsKnown is
// false for an ordinary call whose effects keep their canonical call-graph owner.
// Scale writes commit only on success and preserve the receiver on failure.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§21–26;
// rules/library/core-library.md — §§10.1–10.7; rules/types/contracts.md — §13.
type ResolvedDecimalMemberPlan struct {
	MemberID, Name                 string
	Declaration                    lexer.Token
	Operands                       []DecimalPlanOperand
	ResultType, ErrorType          Type
	ResultCopy                     CopyClassification
	Representation                 DecimalConversionRepresentation
	Location                       lexer.Token
	ScalePolicyID                  string
	Policy                         string
	RoundingMode                   string
	RoundingArgument               int // argument index, excluding receiver; -1 when absent
	AssignmentOperator             string
	ScaleUpdate                    *ResolvedOperator
	Effects                        []EffectKind
	EffectsKnown                   bool
	FixedScale                     *FixedScaleMemberPlan
	MutatesReceiver, Transactional bool
}

// decimalPlanRepresentation captures canonical carrier and selected layout
// identity once during production, leaving a missing plan unresolved.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§25–26.
func (a *Analyzer) decimalPlanRepresentation(typ Type) DecimalConversionRepresentation {
	r := a.DecimalRepresentationPlanOf(dereferenceType(typ))
	result := DecimalConversionRepresentation{Kind: r.Kind, CoefficientBits: r.CoefficientBits, ScaleBits: r.ScaleBits, LayoutRequirement: r.LayoutRequirement}
	if r.Layout != nil {
		result.LayoutPlan = r.Layout.Plan
	}
	return result
}

// decimalPlanOperand captures mathematical and type evidence while lexical
// binding facts are still available. Queries never revisit popped scopes.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func (a *Analyzer) decimalPlanOperand(expr ast.Expression, typ Type) DecimalPlanOperand {
	result := DecimalPlanOperand{Type: typ, Location: expressionToken(expr), Copy: CopyClassificationOf(typ)}
	switch node := expr.(type) {
	case *ast.IntegerLiteral:
		result.Lexeme = node.Token.Lexeme
	case *ast.FloatLiteral:
		result.Lexeme = node.Token.Lexeme
	}
	if value, known := a.exactQuantityDecimalValue(expr); dereferenceType(typ).Kind == DecimalType && known {
		result.Decimal = &value
	}
	if isIntegerType(typ) {
		if value, known := a.integerConstantValue(expr); known && a.numericConstantExpressionImmutable(expr) {
			result.Integer = value
		}
	}
	return result
}

// recordDecimalOperatorPlan copies an existing operator decision, including
// constants, guards, exact named-grid checks and ordinary panic obligations.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§16–20,26.
func (a *Analyzer) recordDecimalOperatorPlan(node ast.Node, resolved ResolvedOperator, operands []ast.Expression, location lexer.Token, compound bool) {
	if resolved.Decimal == nil {
		return
	}
	plan := ResolvedDecimalOperatorPlan{ScalePolicyID: "SEC-MLIR-P21-D1", Kind: resolved.Kind, ResultType: resolved.ResultType, ResultCopy: CopyClassificationOf(resolved.ResultType), Semantics: *resolved.Decimal, Location: location, RuntimeCheck: resolved.RuntimeCheck, MutatesReceiver: compound, Guard: "total"}
	types := []Type{resolved.LeftType}
	if resolved.RightType != nil {
		types = append(types, *resolved.RightType)
	}
	for index, operand := range operands {
		plan.Operands = append(plan.Operands, a.decimalPlanOperand(operand, types[index]))
	}
	carrier := resolved.LeftType
	if !decimalTarget(dereferenceType(carrier)) && resolved.RightType != nil {
		carrier = *resolved.RightType
	}
	plan.Representation = a.decimalPlanRepresentation(carrier)
	if resolved.RuntimeCheck {
		plan.ErrorType = a.types["ArithmeticError"]
		plan.Guard = "runtime-check"
		plan.Effects = append(plan.Effects, EffectMayPanicArithmetic)
		if resolved.Decimal.Constant != nil {
			plan.Guard = "constant-success"
		}
		if resolved.Decimal.ConstantFailure != "" {
			plan.Guard = "constant-failure"
		}
	}
	if resolved.Decimal.ContractChecked {
		plan.Effects = append(plan.Effects, EffectMayPanicContract)
	}
	if a.resolvedDecimalOperatorPlans == nil {
		a.resolvedDecimalOperatorPlans = map[ast.Node]ResolvedDecimalOperatorPlan{}
	}
	a.resolvedDecimalOperatorPlans[node] = cloneDecimalOperatorPlan(plan)
}

// recordDecimalExpressionPlans publishes successful operator/member facts at
// the existing final expression inference boundary, invalidating stale records.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func (a *Analyzer) recordDecimalExpressionPlans(expr ast.Expression, result Type) {
	delete(a.resolvedDecimalOperatorPlans, expr)
	delete(a.resolvedDecimalMemberPlans, expr)
	if result.Kind == InvalidType {
		return
	}
	if resolved, ok := a.resolvedOperators[expr]; ok && resolved.Decimal != nil {
		switch node := expr.(type) {
		case *ast.InfixExpression:
			a.recordDecimalOperatorPlan(expr, resolved, []ast.Expression{node.Left, node.Right}, node.Token, false)
		case *ast.PrefixExpression:
			a.recordDecimalOperatorPlan(expr, resolved, []ast.Expression{node.Right}, node.Token, false)
		}
	}
	if prefix, ok := expr.(*ast.PrefixExpression); ok && prefix.Operator == "+" && decimalTarget(dereferenceType(result)) {
		operand, known := a.ResolvedTypeOf(prefix.Right)
		if known {
			facts := ResolvedDecimalOperation{CoefficientBits: int(decimalCoefficientBits(dereferenceType(result))), PreferredScale: DecimalPreferredOperandScale}
			if value, exact := a.exactQuantityDecimalValue(prefix.Right); exact {
				facts.Constant = &value
			}
			identity := ResolvedOperator{Kind: ResolvedOperatorKind("decimal-unary-plus"), LeftType: operand, ResultType: result, Decimal: &facts, FailureBehavior: OperatorDoesNotFail}
			a.recordDecimalOperatorPlan(expr, identity, []ast.Expression{prefix.Right}, prefix.Token, false)
		}
	}
	var selector *ast.MemberExpression
	var arguments []ast.Expression
	switch node := expr.(type) {
	case *ast.MemberExpression:
		selector = node
	case *ast.CallExpression:
		selector, _ = node.Callee.(*ast.MemberExpression)
		arguments = node.Arguments
	default:
		return
	}
	if selector == nil || selector.Property == nil {
		return
	}
	receiver, known := a.ResolvedTypeOf(selector.Object)
	if !known || dereferenceType(receiver).Kind != DecimalType {
		return
	}
	member, known := a.compilerKnownMemberFacts[sourceTokenLocation(selector.Property.Token)]
	plan := ResolvedDecimalMemberPlan{Name: selector.Property.Value, ResultType: result, ResultCopy: CopyClassificationOf(result), Location: expressionToken(expr), Representation: a.decimalPlanRepresentation(receiver), RoundingArgument: -1}
	if known && (strings.HasPrefix(member.ID, "CKM-DECIMAL-") || strings.HasPrefix(member.ID, "CKM-DECIMAL128-")) {
		if _, call := expr.(*ast.CallExpression); !call && member.Kind != CompilerKnownProperty {
			return
		}
		plan.MemberID, plan.Name = member.ID, member.Name
		plan.ScalePolicyID = "SEC-MLIR-P21-D1"
		plan.Policy = member.Rule
		plan.Effects, plan.EffectsKnown = member.Effects, true
		if method, exists := decimalCoreMethods[member.Name]; exists {
			if len(arguments) > len(method.required) && len(method.optional) > 0 {
				plan.RoundingArgument = len(arguments) - 1
				if selected, ok := arguments[plan.RoundingArgument].(*ast.MemberExpression); ok {
					if enum, known := a.ResolvedEnumCaseOf(selected); known {
						plan.RoundingMode = enum.Name
					}
				}
			} else if member.Name == "Round" || member.Name == "RoundTo" || strings.HasPrefix(member.Name, "ToFloat") {
				plan.RoundingMode = "NearestEven"
			}
		}
		if plan.RoundingArgument < 0 {
			switch member.Name {
			case "Floor":
				plan.RoundingMode = "Floor"
			case "Ceiling":
				plan.RoundingMode = "Ceil"
			case "Truncate":
				plan.RoundingMode = "TowardZero"
			}
		}
		if call, ok := expr.(*ast.CallExpression); ok {
			if fixed, exists := a.fixedScaleMemberPlans[call]; exists {
				plan.FixedScale = &fixed
				if !fixed.Proven && !fixed.Selection {
					plan.Effects = append(append([]EffectKind(nil), plan.Effects...), EffectMayPanicArithmetic)
					if len(fixed.Checks) > 0 {
						plan.Effects = append(plan.Effects, EffectMayPanicContract)
					}
				}
			}
		}
	} else if call, ok := expr.(*ast.CallExpression); ok {
		selected, found := a.ResolvedCallTarget(call)
		if !found {
			return
		}
		plan.Name, plan.Declaration = selector.Property.Value, selected.Function.Token
		plan.Policy = "rules/declarations/impl.md — resolved member declaration"
	} else {
		return
	}
	if result.Kind == ResultType && len(result.TypeArgs) == 2 {
		plan.ErrorType = result.TypeArgs[1]
	}
	plan.Operands = append(plan.Operands, a.decimalPlanOperand(selector.Object, receiver))
	for _, argument := range arguments {
		typ, ok := a.ResolvedTypeOf(argument)
		if !ok {
			return
		}
		plan.Operands = append(plan.Operands, a.decimalPlanOperand(argument, typ))
	}
	if a.resolvedDecimalMemberPlans == nil {
		a.resolvedDecimalMemberPlans = map[ast.Node]ResolvedDecimalMemberPlan{}
	}
	a.resolvedDecimalMemberPlans[expr] = cloneDecimalMemberPlan(plan)
}

// recordDecimalScaleSetterPlan captures the accepted receiver before assignment
// ownership invalidates its old value facts. Final validation publishes the RHS.
// Rules: rules/library/core-library.md — §10.1; rules/errors/errorhandling.md — §24.
func (a *Analyzer) recordDecimalScaleSetterPlan(stmt *ast.AssignmentStatement, selector *ast.MemberExpression, receiver Type) {
	member, _ := compilerKnownMember(dereferenceType(receiver), "Scale", false)
	plan := ResolvedDecimalMemberPlan{ScalePolicyID: "SEC-MLIR-P21-D1", MemberID: member.ID, Name: "Scale", Operands: []DecimalPlanOperand{a.decimalPlanOperand(selector.Object, receiver)}, ResultType: builtinType("void"), ResultCopy: CopyClassificationOf(builtinType("void")), ErrorType: decimalCoreErrorType("PrecisionError"), Representation: a.decimalPlanRepresentation(receiver), Location: stmt.Token, Policy: member.Rule, RoundingArgument: -1, MutatesReceiver: true, Transactional: true, EffectsKnown: true, AssignmentOperator: stmt.Operator}
	if declared, ok := a.types["PrecisionError"]; ok {
		plan.ErrorType = declared
	}
	if a.resolvedDecimalMemberPlans == nil {
		a.resolvedDecimalMemberPlans = map[ast.Node]ResolvedDecimalMemberPlan{}
	}
	a.resolvedDecimalMemberPlans[stmt] = cloneDecimalMemberPlan(plan)
}

// finishDecimalAssignmentPlans publishes only fully validated assignments,
// before mutation invalidation discards useful source evidence.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26;
// rules/library/core-library.md — §10.1; rules/foundations/operators.md — Compound assignment.
func (a *Analyzer) finishDecimalAssignmentPlans(stmt *ast.AssignmentStatement, valid bool) {
	if !valid {
		delete(a.resolvedDecimalOperatorPlans, stmt)
		delete(a.resolvedDecimalMemberPlans, stmt)
		return
	}
	if resolved, ok := a.resolvedCompoundAssignments[stmt]; ok && resolved.Decimal != nil && stmt.Operator != "=" && stmt.Operator != "<-" {
		a.recordDecimalOperatorPlan(stmt, resolved, []ast.Expression{stmt.Target, stmt.Value}, stmt.Token, true)
	}
	if plan, ok := a.resolvedDecimalMemberPlans[stmt]; ok && plan.Transactional {
		typ, known := a.ResolvedTypeOf(stmt.Value)
		if !known || typ.Kind == InvalidType {
			delete(a.resolvedDecimalMemberPlans, stmt)
			return
		}
		if update, ok := a.resolvedCompoundAssignments[stmt]; ok && stmt.Operator != "=" && stmt.Operator != "<-" {
			plan.ScaleUpdate = &update
		}
		plan.Operands = append(plan.Operands, a.decimalPlanOperand(stmt.Value, typ))
		a.resolvedDecimalMemberPlans[stmt] = cloneDecimalMemberPlan(plan)
	}
}

// ResolvedDecimalOperatorPlanOf reads an already recorded, detached operator
// fact; it performs no inference, scale evaluation, scope lookup or parsing.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func (a *Analyzer) ResolvedDecimalOperatorPlanOf(node ast.Node) (ResolvedDecimalOperatorPlan, bool) {
	if a == nil || node == nil {
		return ResolvedDecimalOperatorPlan{}, false
	}
	switch node.(type) {
	case *ast.InfixExpression, *ast.PrefixExpression, *ast.AssignmentStatement:
	default:
		return ResolvedDecimalOperatorPlan{}, false
	}
	plan, ok := a.resolvedDecimalOperatorPlans[node]
	if !ok {
		return ResolvedDecimalOperatorPlan{}, false
	}
	return cloneDecimalOperatorPlan(plan), true
}

// ResolvedDecimalMemberPlanOf reads a detached member/property-write record.
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §26.
func (a *Analyzer) ResolvedDecimalMemberPlanOf(node ast.Node) (ResolvedDecimalMemberPlan, bool) {
	if a == nil || node == nil {
		return ResolvedDecimalMemberPlan{}, false
	}
	switch node.(type) {
	case *ast.MemberExpression, *ast.CallExpression, *ast.AssignmentStatement:
	default:
		return ResolvedDecimalMemberPlan{}, false
	}
	plan, ok := a.resolvedDecimalMemberPlans[node]
	if !ok {
		return ResolvedDecimalMemberPlan{}, false
	}
	return cloneDecimalMemberPlan(plan), true
}
