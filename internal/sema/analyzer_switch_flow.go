package sema

import (
	"maps"
	"sec/internal/ast"
	"sec/internal/lexer"
	"slices"
)

// ResolvedSwitchClauseFlow is the source-ordered frontend flow summary for one
// switch clause. It preserves explicit fallthrough separately from ordinary
// continuation so later analyses do not infer the edge from statement text.
type ResolvedSwitchClauseFlow struct {
	SourceIndex  int
	Source       lexer.Token
	Tests        []ResolvedSwitchTest
	Default      bool
	ItemCount    int
	FallsThrough bool
	Continues    bool
}

// ResolvedSwitchFlow is the compiler-owned frontend coverage and clause-flow
// fact and canonical dispatch CFG for one analyzed switch. Migrating all
// cross-layer consumers to this plan remains a separate integration point.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §5 "Case evaluation order"
//   - rules/control-flow/flowcontrol_switch.md — §16 "Explicit fallthrough"
//   - rules/control-flow/flowcontrol_switch.md — §32 "Switch termination"
//   - rules/control-flow/flowcontrol_switch.md — §33 "Definite assignment"
//   - rules/corrections/applied/correction24-20260823.md — "Architectural correction"
type ResolvedSwitchFlow struct {
	HasSubject       bool
	SubjectType      Type
	Exhaustive       bool
	HasUnmatchedPath bool
	Clauses          []ResolvedSwitchClauseFlow
	CFG              ResolvedSwitchCFG
	// Equality is how a value case compares with the subject: the subject
	// type's own equality. HasEquality is false when it has no runtime plan.
	Equality    ResolvedStructEqualityField
	HasEquality bool
	// Order holds the subject type's ordered comparisons, keyed by operator,
	// for relational and range cases.
	Order map[string]ResolvedOperator
}

// ResolvedSwitchFlowOf returns a defensive snapshot recorded by completed
// semantic analysis. It performs no inference and never reconstructs enum or
// boolean coverage from AST spelling.
func (a *Analyzer) ResolvedSwitchFlowOf(stmt *ast.SwitchStatement) (ResolvedSwitchFlow, bool) {
	if a == nil || stmt == nil {
		return ResolvedSwitchFlow{}, false
	}
	flow, ok := a.resolvedSwitchFlows[stmt]
	if !ok {
		return ResolvedSwitchFlow{}, false
	}
	flow.Clauses = cloneResolvedSwitchClauses(flow.Clauses)
	flow.SubjectType = semanticSnapshotType(flow.SubjectType)
	flow.CFG.Nodes = slices.Clone(flow.CFG.Nodes)
	flow.CFG.Edges = slices.Clone(flow.CFG.Edges)
	flow.Order = maps.Clone(flow.Order)
	return flow, true
}

// recordResolvedSwitchFlow publishes already resolved switch coverage and
// source-ordered clause edges for return checking and future analyses.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §5 "Case evaluation order"
//   - rules/control-flow/flowcontrol_switch.md — §32 "Switch termination"
//   - rules/compiler/semantic_ir.md — "Control flow"
func (a *Analyzer) recordResolvedSwitchFlow(stmt *ast.SwitchStatement, subjectType Type, hasSubject bool, exhaustive bool, clauses []ResolvedSwitchClauseFlow, valid bool) {
	if a == nil || stmt == nil {
		return
	}
	flow := ResolvedSwitchFlow{
		HasSubject:       hasSubject,
		SubjectType:      semanticSnapshotType(subjectType),
		Exhaustive:       exhaustive,
		HasUnmatchedPath: !exhaustive,
		Clauses:          cloneResolvedSwitchClauses(clauses),
	}
	if valid && hasSubject {
		// rules/control-flow/flowcontrol_switch.md §§ 6, 8, 10, 25: a case
		// uses the ordinary comparison of the subject type.
		equality, unavailable := a.equalityPart(0, "subject", subjectType, 0)
		flow.Equality, flow.HasEquality = equality, unavailable == ""
		if isOrderedSwitchType(subjectType) {
			flow.Order = map[string]ResolvedOperator{}
			for _, operator := range []string{"<", "<=", ">", ">="} {
				if resolved, ok := a.sameTypeComparison(subjectType, operator); ok {
					flow.Order[operator] = resolved
				}
			}
		}
	}
	if valid {
		source := stmt.Token
		if stmt.Subject != nil {
			source = expressionToken(stmt.Subject)
		}
		flow.CFG = buildResolvedSwitchCFG(source, flow.Clauses, exhaustive)
	}
	a.resolvedSwitchFlows[stmt] = flow
}
