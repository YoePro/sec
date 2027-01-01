package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// analyzeDetachStatement requires a successfully created lifecycle owner before
// applying explicit relinquishment of its eventual result observation.
// Rules: rules/control-flow/discard.md §§23–24; rules/concurrency/tasks.md §22;
// rules/concurrency/threads.md §§44–45; rules/types/types.md §22.1(13).
func (a *Analyzer) analyzeDetachStatement(stmt *ast.DetachStatement) {
	if stmt.Value == nil {
		a.addErrorAtToken(stmt.Token, "detach requires task or thread handle")
		return
	}
	valueType, _ := a.inferExpression(stmt.Value)
	if valueType.Kind == InvalidType {
		return
	}
	if _, creation := creationOwnerType(valueType); creation {
		a.addErrorAtTokenWithMetadata(expressionToken(stmt.Value), diagnostics.DetachBeforeCreationHandled,
			"Handle creation failure with try or match first, then detach the successful Task or Thread handle. The discard modifier relinquishes the eventual result; it never handles the creation error.",
			"cannot detach %s before handling creation failure", typeDisplayName(valueType))
		return
	}
	if !isTaskType(valueType) && !isThreadType(valueType) {
		a.addErrorAtToken(expressionToken(stmt.Value), "detach requires Task[T] or Thread[T], got %s", typeDisplayName(valueType))
		return
	}
	carrier, _ := executionHandleCarrier(valueType)
	resultType := carrier.TypeArgs[0]
	if resultType.Kind != VoidType && !stmt.DiscardResult {
		a.reportDetachWithoutResultDiscard(expressionToken(stmt.Value), valueType)
		return
	}
	if a.markMoveSource(stmt.Value) {
		if ident, ok := stmt.Value.(*ast.Identifier); ok {
			a.renameAvailabilityEnd(ident.Value, "detached")
		}
	}
	a.noteDetachSite(stmt.Token)
}
