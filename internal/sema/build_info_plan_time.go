package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// planTimeArgumentError explains an inadmissible plan-time expression. The
// reserved BuildInfo.Current spelling cannot be evaluated to select its own
// plan, even when a previous/resolved snapshot is available. It is not a
// runtime-only function: ordinary code and semantic CTE remain legal. This
// pre-resolution check never evaluates calls or resolves arbitrary aliases;
// every other call remains excluded by the restricted plan-time evaluator.
// Rules: rules/compiler/compiler_known_members.md §113B(2)-(3);
// rules/compiler/compile_time_evaluation.md §§4-6;
// rules/foundations/attributes.md — "Compile-time arguments", "@when condition language".
func planTimeArgumentError(attribute string, offending ast.Expression, description string) Error {
	if call, ok := offending.(*ast.CallExpression); ok {
		if member, ok := call.Callee.(*ast.MemberExpression); ok && member.Property != nil && member.Property.Value == "Current" {
			if owner, ok := member.Object.(*ast.Identifier); ok && owner.Value == "BuildInfo" {
				return selectionError(expressionToken(offending), diagnostics.AttributeArgumentNotCompileTime,
					"Use @target selectors or explicit config.<name> project parameters for source selection. BuildInfo.Current() is available in ordinary code and semantic compile-time evaluation after the plan is resolved; it cannot determine its own CompilationPlan.",
					"argument of @%s cannot use BuildInfo.Current(): build metadata depends on the resolved CompilationPlan, so using it to determine that plan would be circular", attribute)
			}
		}
	}
	return selectionError(expressionToken(offending), diagnostics.AttributeArgumentNotCompileTime,
		"Attribute arguments are evaluated while the compilation is planned, before any code runs. Use a literal, a configuration parameter, or a named compile-time constant.",
		"argument of @%s must be known while the compilation is planned; %s needs run-time execution", attribute, description)
}
