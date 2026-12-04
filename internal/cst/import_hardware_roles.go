package cst

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

const (
	// ImportKeyword marks the `import` keyword of a parser-confirmed import
	// declaration; a grouped declaration has one keyword for all its entries.
	// Rules: rules/tooling/formatter.md — §§ 5, 13.
	ImportKeyword Role = "import-keyword"
	// ImportSelected marks the `import` keyword of an import declaration
	// written after source-selection attributes (@target, @when); such an
	// import keeps its own declaration and position (attributes.md § 16).
	ImportSelected Role = "import-selected"
	// ImportAlias marks the alias identifier of one import entry.
	ImportAlias Role = "import-alias"
	// ImportPath marks the path string of one import entry.
	ImportPath Role = "import-path"
	// HardwareMemberName marks the name of one member of a valid hardware
	// fact declaration (grammar.md HardwareDeclaration, Amendment MD-111).
	HardwareMemberName Role = "hardware-member-name"
)

// applyImportRoles projects each parser-confirmed import entry onto its
// concrete tokens, so import layout reads entries, aliases and paths from the
// CST token tape instead of the AST.
// Rules: rules/tooling/formatter.md — §§ 5(2)–(5), 13; rules/foundations/grammar.md — Import declarations.
func (d *Document) applyImportRoles(node any, mark func(lexer.Token, Role)) {
	statement, ok := node.(*ast.ImportStatement)
	if !ok || statement.PathToken.Type != lexer.STRING {
		return
	}
	mark(statement.Token, ImportKeyword)
	if len(statement.Attributes) > 0 {
		mark(statement.Token, ImportSelected)
	}
	if statement.Alias != "" {
		mark(statement.AliasToken, ImportAlias)
	}
	mark(statement.PathToken, ImportPath)
}

// applyHardwareMemberRoles marks the member names of a valid hardware fact
// declaration, so the formatter renders its members from CST tokens.
// Rules: rules/tooling/formatter.md — § 5(2)–(5); rules/foundations/grammar.md — HardwareDeclaration.
func (d *Document) applyHardwareMemberRoles(node any, mark func(lexer.Token, Role)) {
	declaration, ok := node.(*ast.HardwareDeclaration)
	if !ok || declaration.Invalid {
		return
	}
	for _, member := range declaration.Members {
		if member != nil && member.Name != nil {
			mark(member.Name.Token, HardwareMemberName)
		}
	}
}
