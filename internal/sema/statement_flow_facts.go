package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// ResolvedStatementFlow is the compiler-owned local continuation fact of an
// analyzed statement. DefinitelyReturns preserves the historical return-checking
// projection, including structured noncontinuations and nonreturning panic paths.
// CanFallThrough describes local sequential
// continuation; TerminatesBlock also accounts for the current loop context.
// This fact is not a cleanup-edge or interprocedural lowering plan.
// Rules: rules/control-flow/flowcontrol_match.md — §§23–24,34;
// rules/control-flow/flowcontrol_if.md — §27; rules/errors/panic.md — §§4,15–16.
type ResolvedStatementFlow struct {
	Source            lexer.Token
	DefinitelyReturns bool
	CanFallThrough    bool
	TerminatesBlock   bool
}

// ResolvedStatementFlowOf reads the completed final-pass fact without inference
// or AST flow reconstruction. Rejected, unseen and summary-only statements do
// not publish a validated result. The value contains no mutable shared storage.
// Rules: rules/compiler/compiler_analysis.md — immutable analysis results;
// rules/control-flow/flowcontrol_match.md — §23.
func (a *Analyzer) ResolvedStatementFlowOf(statement ast.Statement) (ResolvedStatementFlow, bool) {
	if a == nil || statement == nil {
		return ResolvedStatementFlow{}, false
	}
	flow, ok := a.resolvedStatementFlows[statement]
	return flow, ok
}

// recordStatementFlow freezes the canonical local result after child analysis
// and lexical state restoration. Invalid statements and speculative summary
// passes cannot publish validated facts. Loop reanalysis replaces the same site.
// Rules: rules/control-flow/flowcontrol_match.md — §§23–24;
// rules/compiler/compiler_analysis.md — immutable shared analysis results.
func (a *Analyzer) recordStatementFlow(statement ast.Statement, errorsBefore int) {
	if a.summaryPass || statement == nil || len(a.errors) != errorsBefore || a.recoveryInvalid(statement, true) {
		return
	}
	if a.resolvedStatementFlows == nil {
		a.resolvedStatementFlows = map[ast.Statement]ResolvedStatementFlow{}
	}
	a.resolvedStatementFlows[statement] = a.deriveStatementFlow(statement)
}

// statementFlow consumes the published result when available. Pre-analysis
// borrow-liveness queries need a conservative preview: the same producer handles
// structural transfers but does not publish that preview or infer match coverage.
// Rules: rules/memory/borrowing.md — §18(4); rules/control-flow/flowcontrol_match.md — §23.
func (a *Analyzer) statementFlow(statement ast.Statement) ResolvedStatementFlow {
	if !a.summaryPass {
		if flow, ok := a.resolvedStatementFlows[statement]; ok {
			return flow
		}
	}
	return a.deriveStatementFlow(statement)
}

// deriveStatementFlow combines already-resolved child coverage/continuation
// with primitive transfer semantics. No consumer reconstructs match coverage,
// and break/continue/fallthrough stay distinct from function termination.
// Rules: rules/control-flow/flowcontrol_match.md — §§23–24,34;
// rules/control-flow/flowcontrol_switch.md — §§16,32;
// rules/control-flow/flowcontrol_for.md — §§30–33;
// rules/concurrency/select.md — §§4(4),35; rules/errors/panic.md — §§4,15–16;
// rules/platform/inline_assembly.md — §158.4.
func (a *Analyzer) deriveStatementFlow(statement ast.Statement) ResolvedStatementFlow {
	flow := ResolvedStatementFlow{CanFallThrough: true}
	if statement == nil || a.recoveryInvalid(statement, false) {
		return flow
	}
	flow.Source = statementToken(statement)
	switch statement := statement.(type) {
	case *ast.ReturnStatement, *ast.PanicStatement, *ast.UnreachableStatement:
		flow.DefinitelyReturns = true
	case *ast.AsmStatement:
		// No statement runs after noreturn (inline_assembly.md § 158.4).
		flow.DefinitelyReturns = statement.Block != nil && statement.Block.NoReturn != nil
	case *ast.AssertStatement:
		flow.DefinitelyReturns = isBoolLiteral(statement.Condition, false)
	case *ast.CancelStatement, *ast.FallthroughStatement:
		flow.CanFallThrough, flow.TerminatesBlock = false, true
	case *ast.BreakStatement, *ast.ContinueStatement:
		flow.CanFallThrough, flow.TerminatesBlock = false, a.loopDepth > 0
	case *ast.ExpressionStatement:
		flow.DefinitelyReturns = a.isTerminalTestingStatement(statement)
	case *ast.IfStatement:
		if resolved, ok := a.resolvedIfFlows[statement]; ok {
			flow.DefinitelyReturns = !resolved.TruePathContinues && !resolved.FalsePathContinues
			flow.CanFallThrough = !flow.DefinitelyReturns
		} else {
			flow.DefinitelyReturns = statement.Alternative != nil && a.blockDefinitelyReturns(statement.Consequence) && a.blockDefinitelyReturns(statement.Alternative)
			if isBoolLiteral(statement.Condition, true) {
				flow.CanFallThrough = a.blockCanFallThrough(statement.Consequence)
			} else if isBoolLiteral(statement.Condition, false) {
				flow.CanFallThrough = a.blockCanFallThrough(statement.Alternative)
			} else {
				flow.CanFallThrough = a.blockCanFallThrough(statement.Consequence) || a.blockCanFallThrough(statement.Alternative)
			}
		}
	case *ast.MatchStatement:
		flow.DefinitelyReturns = a.matchStatementDefinitelyReturns(statement)
	case *ast.SwitchStatement:
		flow.DefinitelyReturns = a.switchStatementDefinitelyReturns(statement)
		if resolved, ok := a.resolvedSwitchFlows[statement]; ok && resolved.CFG.Validated {
			// Read the canonical boundary without depending on graph node numbering.
			for _, node := range resolved.CFG.Nodes {
				if node.Kind == "continuation" {
					flow.CanFallThrough = node.Reachable
					break
				}
			}
		} else {
			flow.CanFallThrough = !flow.DefinitelyReturns
		}
	case *ast.SelectStatement:
		flow.DefinitelyReturns = a.selectDefinitelyReturns(statement)
		if len(statement.Branches) > 0 {
			flow.CanFallThrough = false
			for _, branch := range statement.Branches {
				if branch == nil || a.blockCanFallThrough(branch.Body) {
					flow.CanFallThrough = true
					break
				}
			}
		}
	case *ast.WhileStatement:
		if resolved, ok := a.resolvedWhileFlows[statement]; ok {
			flow.DefinitelyReturns = !resolved.ContinuesAfterLoop
		} else {
			flow.DefinitelyReturns = isBoolLiteral(statement.Condition, true) && !a.blockHasReachableBreakToCurrentLoop(statement.Body)
		}
	case *ast.ForStatement:
		flow.DefinitelyReturns = len(statement.Bindings) == 0 && statement.Iterable == nil && !a.blockHasReachableBreakToCurrentLoop(statement.Body)
	case *ast.UnsafeStatement:
		flow.DefinitelyReturns = a.blockDefinitelyReturns(statement.Body)
		flow.CanFallThrough = a.blockCanFallThrough(statement.Body)
	}
	if flow.DefinitelyReturns {
		flow.CanFallThrough = false
	}
	flow.TerminatesBlock = flow.TerminatesBlock || flow.DefinitelyReturns
	return flow
}
