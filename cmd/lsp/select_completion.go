package main

import (
	"sec/internal/ast"
	"sec/internal/sema"
)

// selectCandidateMember reports only a selector that is itself the branch's
// waiting operation, not a selector inside its arguments, body or timeout.
// Parser-owned parent relationships keep incomplete edits out of text heuristics.
// Rules: rules/concurrency/select.md — §§54,59.
func selectCandidateMember(program *ast.Program, text string, dot int) bool {
	member, parents := selectorWithParents(program, text, dot)
	if member == nil {
		return false
	}
	var value ast.Expression = member
	for i := len(parents) - 1; i >= 0; i-- {
		switch parent := parents[i].(type) {
		case *ast.CallExpression:
			if parent.Callee != value {
				return false
			}
			value = parent
		case *ast.SelectBranch:
			return parent.Kind == ast.SelectOperationBranch && parent.Value == value
		default:
			return false
		}
	}
	return false
}

// selectMemberCompletionItems filters only primitive waiting-operation position,
// consuming the compiler's receiver-identity contract. Ordinary calls inside
// operands or branch bodies retain their complete ordinary member list.
// Rules: rules/concurrency/select.md — §59(1–3).
func selectMemberCompletionItems(program *ast.Program, text string, dot int, receiver sema.Type, items []completionItem) []completionItem {
	if !selectCandidateMember(program, text, dot) {
		return items
	}
	filtered := make([]completionItem, 0, len(items))
	for _, item := range items {
		if sema.IsSelectableMember(receiver, item.Label) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}
