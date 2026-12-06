package sema

import (
	"fmt"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportUnassignedUse reports a read, borrow or capture of a variable that has
// no value on the current path, with the declaration as related location.
// declaration may be nil; the visible symbol of name is used then.
// Rules: rules/compiler/compiler_analysis.md — § 32 "Definite initialization";
// rules/tooling/diagnostics.md — §§ 9, 12.
func (a *Analyzer) reportUnassignedUse(token lexer.Token, name string, declaration *lexer.Token, format string, args ...any) {
	help := fmt.Sprintf("Assign %s on every path before this use, or give it a value where it is declared.", name)
	endLine, endColumn := token.EndPosition()
	diagnostic := Error{
		ID: diagnostics.UnassignedUse, Severity: diagnostics.SeverityError,
		Message: fmt.Sprintf(format, args...), Help: help,
		File: token.File, Line: token.Line, Column: token.Column,
		EndLine: endLine, EndColumn: endColumn,
	}
	if declaration == nil {
		if symbol, ok := a.symbols.lookup(name); ok {
			declaration = &symbol.Token
		}
	}
	if declaration != nil && declaration.Line > 0 {
		diagnostic.PreviousFile, diagnostic.PreviousLine, diagnostic.PreviousColumn = declaration.File, declaration.Line, declaration.Column
		diagnostic.RelatedLabel = "declared here without a value"
	}
	a.appendError(diagnostic)
}

// reportDiscardWithoutValue reports `discard` without an operand or with `_`.
// Rules: rules/control-flow/discard.md — §§ 2, 5; rules/tooling/diagnostics.md — § 12.
func (a *Analyzer) reportDiscardWithoutValue(token lexer.Token, message string) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.DiscardWithoutValue,
		"`discard` ends a named value, a place or an expression result: write `discard name` or `discard Call()`; `_` names no value.",
		"%s", message)
}

// reportUnresolvedLifecycleDiscard reports discarding a Task or Thread handle
// whose lifecycle is still unresolved; it is a non-discardable value.
// Rules: rules/control-flow/discard.md — §§ 15, 18; rules/tooling/diagnostics.md — § 12.
func (a *Analyzer) reportUnresolvedLifecycleDiscard(token lexer.Token, valueType Type) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.NonDiscardableValue,
		"A Task or Thread handle must be resolved: await or join it to use its result, or detach it (with `discard` for a non-void result) to let it run on.",
		"cannot discard unresolved %s; await, join or detach it explicitly", typeDisplayName(valueType))
}

// reportDetachWithoutResultDiscard reports detaching a handle whose non-void
// eventual result would be abandoned without the explicit `discard` modifier.
// Rules: rules/control-flow/discard.md — §§ 14–16; rules/tooling/diagnostics.md — § 12.
func (a *Analyzer) reportDetachWithoutResultDiscard(token lexer.Token, valueType Type) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.UnhandledMustUseResult,
		"Detaching relinquishes the eventual result. Write `detach handle discard` to abandon it explicitly, or await or join the handle to use it.",
		"detaching %s with non-void result requires explicit discard", typeDisplayName(valueType))
}

// reportTemporaryPayloadBorrow reports a `ref` payload binding whose subject
// is a temporary: a borrow needs storage that outlives the arm.
// Rules: rules/memory/borrowing.md — § 5.3; rules/tooling/diagnostics.md — § 12.
func (a *Analyzer) reportTemporaryPayloadBorrow(token lexer.Token, message string) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.BorrowNonAddressable,
		"A temporary has no storage that outlives the match. Bind the value to a local first and match the local, or bind the payload by value.",
		"%s", message)
}
