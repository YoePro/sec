package sema

import "sec/internal/ast"

// blockDefinitelyReturns derives a block exit from analyzer-owned statement
// flow, including normalized match coverage instead of pattern spellings.
//
// Rules: rules/control-flow/flowcontrol_match.md — §§5,23–24;
// rules/control-flow/flowcontrol_if.md — §27;
// rules/control-flow/flowcontrol_while.md — §§19–20;
// rules/memory/unsafe.md — §4 (lexical block).
func (a *Analyzer) blockDefinitelyReturns(block *ast.BlockStatement) bool {
	if block == nil {
		return false
	}

	for _, stmt := range block.Statements {
		if a.statementDefinitelyReturns(stmt) {
			return true
		}
	}
	return false
}

// statementDefinitelyReturns consumes resolved branch/match/switch/loop
// flow through lexical unsafe blocks, preserving the existing asm return rule.
//
// Rules: rules/control-flow/flowcontrol_match.md — §§5,23–24;
// rules/control-flow/flowcontrol_if.md — §27;
// rules/control-flow/flowcontrol_while.md — §§19–20;
// rules/memory/unsafe.md — §4 (lexical block).
func (a *Analyzer) statementDefinitelyReturns(stmt ast.Statement) bool {
	return a.statementFlow(stmt).DefinitelyReturns
}

// matchStatementDefinitelyReturns requires exhaustive resolved coverage and
// a non-continuing flow for every represented arm.
//
// Rules: rules/control-flow/flowcontrol_match.md — §§5,23–24;
// rules/control-flow/flowcontrol_if.md — §27;
// rules/control-flow/flowcontrol_while.md — §§19–20;
// rules/memory/unsafe.md — §4 (lexical block).
func (a *Analyzer) matchStatementDefinitelyReturns(stmt *ast.MatchStatement) bool {
	if stmt == nil || stmt.Match == nil {
		return false
	}
	// rules/control-flow/flowcontrol_match.md; correction23.md: termination
	// consumes the canonical normalized coverage and arm-flow plan. Rebuilding
	// coverage from pattern spellings loses enum aliases and union domains.
	plan, ok := a.resolvedMatchPlans[stmt.Match]
	if !ok {
		plan, ok = a.matchTerminationPlans[stmt.Match]
	}
	return ok && !plan.CanContinue()
}

// blockCanFallThrough recognizes nested match and resolved conditional exits
// while retaining an ordinary continuation when every statement can continue.
//
// Rules: rules/control-flow/flowcontrol_match.md — §§5,23–24;
// rules/control-flow/flowcontrol_if.md — §27;
// rules/control-flow/flowcontrol_while.md — §§19–20;
// rules/memory/unsafe.md — §4 (lexical block).
func (a *Analyzer) blockCanFallThrough(block *ast.BlockStatement) bool {
	if block == nil {
		return true
	}
	for _, stmt := range block.Statements {
		if !a.statementCanFallThrough(stmt) {
			return false
		}
	}
	return true
}

// statementCanFallThrough queries the resolved continuation of structured
// statements without losing canonical match flow through nested blocks.
//
// Rules: rules/control-flow/flowcontrol_match.md — §§5,23–24;
// rules/control-flow/flowcontrol_if.md — §27;
// rules/control-flow/flowcontrol_while.md — §§19–20;
// rules/memory/unsafe.md — §4 (lexical block).
func (a *Analyzer) statementCanFallThrough(stmt ast.Statement) bool {
	return a.statementFlow(stmt).CanFallThrough
}

// statementTerminatesBlock identifies statements after which the current
// block cannot continue, including defined checked panic paths.
//
// Rules:
//   - rules/errors/panic.md — § 16(2)–(5) "Checked unreachable"
//   - rules/tooling/diagnostics.md — §21(3)–(5) (S3001)
func (a *Analyzer) statementTerminatesBlock(stmt ast.Statement) bool {
	return a.statementFlow(stmt).TerminatesBlock
}
