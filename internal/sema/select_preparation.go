package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// preparedSelectBranch separates ordinary operand evaluation from the
// candidate's conditional ownership commit. These are analysis-time actions,
// not runtime readiness registrations or Semantic IR operations.
// Rules: rules/concurrency/select.md — §§7–9,39,42.
type preparedSelectBranch struct {
	branch     *ast.SelectBranch
	result     Type
	selectable bool
	commits    []selectOwnershipCommit
}

type selectOwnershipCommitKind uint8

const (
	selectCommitMove selectOwnershipCommitKind = iota
	selectCommitAwait
	selectCommitJoin
)

// selectOwnershipCommit retains only the canonical ownership action; operand
// expressions are never re-inferred when the selected body is analyzed.
// Rules: rules/concurrency/select.md — §§9,15–24,42.
type selectOwnershipCommit struct {
	kind   selectOwnershipCommitKind
	value  ast.Expression
	source lexer.Token
}

// prepareSelectBranch evaluates one candidate in the common incoming state.
// Nested select statements temporarily replace this preparation context and
// restore it, so their body operations cannot become outer candidate commits.
// Rules: rules/concurrency/select.md — §§7(2–7),9,42(1–4).
func (a *Analyzer) prepareSelectBranch(branch *ast.SelectBranch) *preparedSelectBranch {
	prepared := &preparedSelectBranch{branch: branch}
	previousPreparation, previousOperation := a.selectPreparation, a.selectOperation
	a.selectPreparation, a.selectOperation = prepared, nil
	if branch.Kind == ast.SelectOperationBranch {
		a.selectOperation = branch.Value
	}
	defer func() {
		a.selectPreparation, a.selectOperation = previousPreparation, previousOperation
	}()
	prepared.result, prepared.selectable = a.selectBranchResultType(branch)
	return prepared
}

// validatePreparedSelectOwnership rejects a candidate whose owning source was
// consumed by another operand's ordinary evaluation. Staging a conditional
// candidate cannot authorize transferring an already unavailable source.
// Rules: rules/concurrency/select.md — §§9,41–42;
// rules/memory/copy_move.md — §§9–10.
func (a *Analyzer) validatePreparedSelectOwnership(prepared *preparedSelectBranch) {
	for _, commit := range prepared.commits {
		value := explicitMoveSource(commit.value)
		if place, ok := a.resolvePlace(value); ok && requiresOwnershipTransfer(place.Type) {
			a.checkPlaceAvailableForRead(place, expressionToken(value))
		}
	}
}

// completeConcurrentOwnership applies an ordinary operation's ownership effect,
// or stages that exact candidate effect until its selected control-flow path.
// Effects of calls nested in operands are ordinary, unconditional preparation.
// Rules: rules/concurrency/select.md — §§7–9,15–24,42;
// rules/concurrency/await.md — §17; rules/concurrency/tasks.md — §17;
// rules/concurrency/threads.md — §§34–35.
func (a *Analyzer) completeConcurrentOwnership(operation ast.Expression, kind selectOwnershipCommitKind, value ast.Expression, source lexer.Token) {
	commit := selectOwnershipCommit{kind: kind, value: value, source: source}
	if prepared := a.selectPreparation; prepared != nil &&
		(prepared.branch.Kind == ast.SelectOperationBranch || prepared.branch.Kind == ast.SelectJoinBranch) &&
		prepared.branch.Value == operation {
		prepared.commits = append(prepared.commits, commit)
		return
	}
	a.applyConcurrentOwnership(commit)
}

// applyConcurrentOwnership shares canonical move, await-completion and join
// capability effects between ordinary operations and selected candidate paths.
// It applies no operation result or operand evaluation a second time.
// Rules: rules/concurrency/select.md — §§9,18–24,39;
// rules/concurrency/await.md — §17; rules/concurrency/tasks.md — §17;
// rules/concurrency/threads.md — §§34–35;
// rules/memory/copy_move.md — §§9–10.
func (a *Analyzer) applyConcurrentOwnership(commit selectOwnershipCommit) {
	switch commit.kind {
	case selectCommitMove:
		a.markMoveSource(commit.value)
	case selectCommitAwait:
		a.noteSpawnCompletion(commit.value)
		a.markMoveSource(commit.value)
		a.endSpawnHandleBorrows(commit.value)
	case selectCommitJoin:
		identifier := commit.value.(*ast.Identifier) // Validated by analyzeJoinCommit.
		resource := "thread"
		if symbol, ok := a.symbols.lookup(identifier.Value); ok && isTaskType(symbol.Type) {
			resource = "task"
		}
		a.recordDeferredResourceSite(identifier.Value, "join", resource, commit.source)
		a.resolveResourceLifecycle(identifier.Value, commit.source)
		a.endSpawnHandleBorrows(identifier)
	}
}
