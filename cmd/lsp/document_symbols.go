package main

import (
	"sec/internal/ast"
	"sec/internal/compiler/workspace"
)

// documentSymbolsForSource projects shared compiler declaration facts.
// Rules: rules/tooling/lsp.md — "Document symbols", "Shared compiler workspace".
func documentSymbolsForSource(uri, text string) []documentSymbol {
	return documentSymbolsFromIndex(&workspace.DeclarationIndex{}, uri, text)
}

// documentSymbolsFromIndex projects the same source summary used by workspace lookup.
// Rules: rules/tooling/lsp.md — "Shared compiler workspace", "Document symbols".
func documentSymbolsFromIndex(index *workspace.DeclarationIndex, uri, text string) []documentSymbol {
	summary := index.Summarize(pathFromURI(uri), text)
	symbols := make([]documentSymbol, 0, len(summary.Outline))
	for _, declaration := range summary.Outline {
		symbols = append(symbols, projectDocumentDeclaration(text, declaration))
	}
	return symbols
}

// documentSymbolForStatement is the single-statement projection used by recovery
// callers. The compiler owns the declaration extraction, including typed nils.
// Rules: rules/tooling/lsp.md — "Document symbols", "Incomplete-source handling".
func documentSymbolForStatement(text string, statement ast.Statement) (documentSymbol, bool) {
	declaration, ok := workspace.DeclarationOf(statement)
	if !ok {
		return documentSymbol{}, false
	}
	return projectDocumentDeclaration(text, declaration), true
}

// projectDocumentDeclaration maps compiler scalar token positions to LSP UTF-16
// ranges, retaining exact parser boundaries and lexical child containment.
// Rules: rules/tooling/lsp.md — "Document symbols", "Protocol transport and types".
func projectDocumentDeclaration(text string, declaration workspace.Declaration) documentSymbol {
	selection := tokenRange(text, declaration.Selection)
	symbol := documentSymbol{Name: declaration.Name, Detail: declaration.Detail,
		Kind: declarationSymbolKind(declaration.Kind), SelectionRange: selection, Range: selection}
	for _, token := range declaration.RangeTokens {
		symbol.Range = rangeContaining(symbol.Range, tokenRange(text, token))
	}
	for _, child := range declaration.Children {
		symbol.Children = append(symbol.Children, projectDocumentDeclaration(text, child))
	}
	return symbol
}

// declarationSymbolKind is the protocol-only mapping of compiler categories.
// Rules: rules/tooling/lsp.md — "Protocol transport and types", "Document symbols".
func declarationSymbolKind(kind workspace.Kind) int {
	switch kind {
	case workspace.Module:
		return 2
	case workspace.Impl:
		return 3
	case workspace.Type:
		return 5
	case workspace.Method:
		return 6
	case workspace.Property:
		return 7
	case workspace.Field:
		return 8
	case workspace.Initializer, workspace.Destructor:
		return 9
	case workspace.Enum:
		return 10
	case workspace.Interface:
		return 11
	case workspace.Function:
		return 12
	case workspace.Variable, workspace.BindingGroup:
		return 13
	case workspace.Unit:
		return 14
	case workspace.EnumMember, workspace.UnionMember:
		return 22
	case workspace.Struct, workspace.Union:
		return 23
	case workspace.Event:
		return 24
	case workspace.Alias:
		return 26
	default:
		return 1
	}
}
