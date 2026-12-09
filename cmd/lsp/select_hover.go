package main

import (
	"fmt"
	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// selectKeywordMember presents the ordinary join/await keyword rule using
// accepted Sema branch facts. It reuses virtual rule documentation, never
// inventing a select-only function or reporting runtime commit as proven.
// Rules: rules/concurrency/select.md — §§58–59; rules/concurrency/await.md — TaskOutcome;
// rules/concurrency/tasks.md — join; rules/concurrency/threads.md — §35.
func selectKeywordMember(program *ast.Program, analyzer *sema.Analyzer, token lexer.Token) (sema.CompilerKnownMember, bool) {
	for _, node := range astNodesInProgram(program) {
		branch, ok := node.(*ast.SelectBranch)
		if !ok {
			continue
		}
		fact, accepted := analyzer.SelectBranchInfoOf(branch)
		if !accepted {
			continue
		}
		if branch.Kind == ast.SelectJoinBranch && sameSourceToken(branch.Token, token) {
			return sema.CompilerKnownMember{ID: "keyword-select-join", Name: "join", Kind: sema.CompilerKnownValueExpression, Result: fact.Result,
				BoundReceiver: lspTypeName(fact.Handle), Signature: "join handle", Rule: "rules/concurrency/select.md §§58–59; rules/concurrency/tasks.md; rules/concurrency/threads.md §35",
				Documentation: fmt.Sprintf("Selected join of `%s` consumes its one-shot join capability while preserving the handle and its owner's terminal inspection/payload rules. A non-selected join consumes nothing. This is the ordinary join keyword, not a select-only API.", lspTypeName(fact.Handle))}, true
		}
		awaited, ok := branch.Value.(*ast.AwaitExpression)
		if branch.Kind == ast.SelectOperationBranch && ok && sameSourceToken(awaited.Token, token) {
			return sema.CompilerKnownMember{ID: "keyword-select-await", Name: "await", Kind: sema.CompilerKnownValueExpression, Result: fact.Result,
				BoundReceiver: lspTypeName(fact.Result), Signature: "await task", Rule: "rules/concurrency/select.md §§58–59; rules/concurrency/await.md",
				Documentation: "Selected await has its ordinary TaskOutcome result and consumes the task handle. A non-selected await does not consume it. Cancellation and runtime waiting support retain their ordinary contracts."}, true
		}
	}
	return sema.CompilerKnownMember{}, false
}
