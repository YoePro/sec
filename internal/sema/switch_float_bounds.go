package sema

import "sec/internal/ast"

// inferSwitchRangeBound contextualizes primitive float literals while retaining
// declared bound identities and all existing compatibility checks. Other subject
// families keep their existing inference; no implicit narrowing is invented.
// Rules: rules/control-flow/flowcontrol_switch.md — §§6,8;
// rules/types/types.md — numeric literals and contextual typing.
func (a *Analyzer) inferSwitchRangeBound(expr ast.Expression, subject Type) (Type, expressionValue) {
	if subject.Kind == FloatType && !subject.Named && subject.Unit == "" && subject.Dimension.IsZero() && len(subject.Contracts) == 0 {
		return a.inferExpressionWithExpected(expr, subject)
	}
	return a.inferExpression(expr)
}
