package sema

import "sec/internal/ast"

// testingEqualityPlan publishes the comparison of a validated equality
// expectation as an ordinary `==` expression: the bool result type and the
// resolved operator are recorded from the operand types already published
// (including literal shaping), so the operands are not analyzed again.
// Rules: rules/tooling/testing.md — §§ 18.5-18.6, 19.4.
func (a *Analyzer) testingEqualityPlan(comparison *ast.InfixExpression) *TestingEqualityPlan {
	boolType := a.types["bool"]
	a.expressionTypes[comparison] = boolType
	a.recordResolvedOperator(comparison, boolType)
	a.recordResolvedOperatorEffect(comparison)
	return &TestingEqualityPlan{Comparison: comparison, OperandType: a.expressionTypes[comparison.Left]}
}
