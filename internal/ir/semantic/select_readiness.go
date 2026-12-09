package semantic

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/sema"
)

// buildSelectStatement lowers sole-default and proved pure-zero timeout forms
// through ordinary scoped control flow. Other prepared operands/readiness retain
// the explicit capability boundary; source facts alone do not enable waits.
// Rules: rules/compiler/semantic_ir.md — §§6,80(11–12);
// rules/concurrency/select.md — §§7–9,30–37,54–59;
// rules/compiler/compiler_pipeline.md — §§33–34.
func (fb *functionBuilder) buildSelectStatement(stmt *ast.SelectStatement) error {
	plan, ok := fb.owner.analyzer.ResolvedSelectOf(stmt)
	if !ok {
		return fb.unsupported("select without resolved preparation facts for this source snapshot", stmt.Token)
	}
	if len(plan.Candidates) == 1 && plan.Candidates[0].Kind == sema.SelectDefault && plan.DefaultIndex == 0 && !plan.MayWait && !plan.HasTimeout && len(plan.Candidates[0].Operands) == 0 && len(plan.Candidates[0].Ownership) == 0 {
		fb.emit(Operation{Kind: OpSelectDefaultCommit, Location: location(stmt.Token)})
		return fb.buildScope(plan.Candidates[0].Branch.Body)
	}
	if len(plan.Candidates) == 1 && plan.Candidates[0].Kind == sema.SelectAfter && plan.Candidates[0].ZeroDuration && !plan.MayWait && plan.HasTimeout && len(plan.Candidates[0].Ownership) == 0 {
		fb.emit(Operation{Kind: OpSelectZeroTimeoutCommit, Location: location(stmt.Token)})
		return fb.buildScope(plan.Candidates[0].Branch.Body)
	}
	kinds := make([]string, len(plan.Candidates))
	for i, candidate := range plan.Candidates {
		kinds[i] = string(candidate.Kind)
	}
	return fb.unsupported("select ["+strings.Join(kinds, ", ")+"]: preparation, readiness, commit, rollback and cancellation lowering", stmt.Token)
}
