package main

import "sec/internal/ast"

// enumDocumentSymbol projects the compiler's parser-owned enum/member boundaries.
// Rules: rules/declarations/enums.md — §§5,8.2,18;
// rules/tooling/lsp.md — "Document symbols", "Shared compiler workspace".
func enumDocumentSymbol(text string, declaration *ast.EnumDeclaration) (documentSymbol, bool) {
	return documentSymbolForStatement(text, declaration)
}
