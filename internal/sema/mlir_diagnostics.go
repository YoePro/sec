package sema

import (
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// MLIRDiagnostic adapts an owner-classified MLIR finding into the ordinary Sec
// diagnostic consumed by CLI and LSP. It preserves detail and supplied source
// coordinates; it neither parses MLIR nor manufactures unavailable provenance.
// Rules: MD-052 §10(1)-(2); rules/tooling/diagnostics.md §§7-10,14.
func MLIRDiagnostic(id, detail string, context diagnostics.MLIRDiagnosticContext, source lexer.Token) Error {
	endLine, endColumn := source.EndPosition()
	return Error{
		ID: id, Severity: diagnostics.DefaultSeverity(id), Message: detail,
		Arguments: context.Arguments(detail), File: source.File,
		Line: source.Line, Column: source.Column, EndLine: endLine, EndColumn: endColumn,
	}
}
