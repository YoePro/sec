package sema

import "sec/internal/ast"

// inferSwitchRangeBound infers a range bound in the context of the subject
// type, exactly like a value case, so `'a'..'f'` over a char and
// `0<m>..<100<m>` over an int<m> name values of the subject type. A bound with
// a type of its own keeps it, and the compatibility checks still apply.
// Rules: rules/control-flow/flowcontrol_switch.md — §§6, 8, 26;
// rules/types/types.md — numeric literals and contextual typing.
func (a *Analyzer) inferSwitchRangeBound(expr ast.Expression, subject Type) (Type, expressionValue) {
	return a.inferExpressionWithExpected(expr, subject)
}
