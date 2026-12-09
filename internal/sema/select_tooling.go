package sema

import "sec/internal/ast"

// SelectBranchInfo retains an accepted branch's ordinary result and owning
// join-handle type. It contains no runtime readiness or commit proof.
// Rules: rules/concurrency/select.md — §§54,58–59.
type SelectBranchInfo struct {
	Kind   ast.SelectBranchKind
	Result Type
	Handle Type
}

// SelectBranchInfoOf returns detached Sema facts for this analyzed snapshot.
// Invalid/unresolved candidates do not acquire a valid selectable contract.
// Rules: rules/concurrency/select.md — §§54,58–59; rules/tooling/lsp.md — Snapshots.
func (a *Analyzer) SelectBranchInfoOf(branch *ast.SelectBranch) (SelectBranchInfo, bool) {
	if a == nil {
		return SelectBranchInfo{}, false
	}
	info, ok := a.selectBranchFacts[branch]
	if !ok {
		return SelectBranchInfo{}, false
	}
	info.Result = semanticSnapshotType(info.Result)
	info.Handle = semanticSnapshotType(info.Handle)
	return info, true
}
