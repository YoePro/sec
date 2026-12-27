package main

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// matchBindingHover presents the type and the binding mode Sema resolved for
// the payload or field binding whose name is under the cursor. A move is
// described as prospective: it happens when the arm is selected, after a guard
// has succeeded, and a matching pattern alone never moves the subject. It reads
// ResolvedMatchPlan only and never re-derives ownership.
// Rules: rules/tooling/lsp.md — § 20.5(1)–(3);
// rules/control-flow/flowcontrol_match.md — §§ 13–15.
func matchBindingHover(program *ast.Program, analyzer *sema.Analyzer, token lexer.Token) string {
	if program == nil || analyzer == nil {
		return ""
	}
	for _, node := range astNodesInProgram(program) {
		match, ok := node.(*ast.MatchExpression)
		if !ok {
			continue
		}
		plan, found := analyzer.ResolvedMatchPlanOf(match)
		if !found {
			continue
		}
		for _, arm := range plan.Arms {
			if arm.SourceIndex < 0 || arm.SourceIndex >= len(match.Arms) || match.Arms[arm.SourceIndex] == nil {
				continue
			}
			for _, field := range arm.FieldBindings {
				if field.Identifier != nil && sameSourceToken(field.Identifier.Token, token) {
					return matchBindingText(field.Type, field.Action, arm.Guarded)
				}
			}
			if name := armPayloadBinding(match.Arms[arm.SourceIndex].Pattern); name != nil && sameSourceToken(name.Token, token) {
				return matchBindingText(arm.BindingType, arm.BindingAction, arm.Guarded)
			}
		}
	}
	return ""
}

// armPayloadBinding is the name an arm gives the whole payload, either of its
// own pattern or of the error variant it narrows to.
// Rules: rules/control-flow/flowcontrol_match.md — § 14.
func armPayloadBinding(pattern *ast.MatchPattern) *ast.Identifier {
	for ; pattern != nil; pattern = pattern.ErrorPayload {
		if pattern.Binding != nil && pattern.Binding.Name != nil {
			return pattern.Binding.Name
		}
	}
	return nil
}

// matchBindingText spells one resolved binding action.
// Rules: rules/tooling/lsp.md — § 20.5(2)–(3).
func matchBindingText(bound sema.Type, action sema.ResolvedMatchBindingAction, guarded bool) string {
	mode := ""
	switch action {
	case sema.MatchBindingCopyTrivial:
		mode = "copy; the subject keeps its value"
	case sema.MatchBindingConditional:
		mode = "copy or move, decided by the type arguments of each instance"
	case sema.MatchBindingBorrowShared:
		mode = "shared borrow of the subject's payload"
	case sema.MatchBindingBorrowMutable:
		mode = "mutable borrow of the subject's payload"
	case sema.MatchBindingMove:
		mode = "move; moves payload if this arm is selected"
		if guarded {
			mode += ", after its guard succeeds"
		}
	default:
		return ""
	}
	return fmt.Sprintf("\n\n**Match binding**\n\n- type: `%s`\n- binding mode: %s", lspTypeName(bound), mode)
}
