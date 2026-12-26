package main

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sourceimports"
)

// importRename is one file-local import binding that a rename request named.
type importRename struct {
	use       lexer.Token
	statement *ast.ImportStatement
	qualifier string
}

// importRenameAt resolves the import binding under pos: its alias, or a
// qualifier before a dot in the same file.
// Rules: rules/projects/modules.md — §§ 11, 23; rules/tooling/lsp.md — § 15.
func importRenameAt(uri string, text string, pos position, overlay sourceOverlay) (importRename, bool) {
	use, ok := sourceTokenAtPosition(uri, text, pos)
	if !ok {
		return importRename{}, false
	}
	program := parseProgramForLSP(uri, text)
	if program == nil {
		return importRename{}, false
	}
	path := pathFromURI(uri)
	for _, imported := range sourceImports(program, path, overlay) {
		qualifier := sourceimports.LocalQualifier(imported)
		if qualifier == "" {
			continue
		}
		if imported.Alias != "" && sameSourceToken(imported.AliasToken, use) {
			return importRename{use: use, statement: imported, qualifier: qualifier}, true
		}
		for _, token := range qualifierUses(text, program, qualifier) {
			rng := tokenRange(text, token)
			if comparePosition(pos, rng.Start) >= 0 && comparePosition(pos, rng.End) < 0 {
				return importRename{use: token, statement: imported, qualifier: qualifier}, true
			}
		}
	}
	return importRename{}, false
}

// sourceImports returns the imports a file writes, with the ModuleName that
// each resolved module declares.
// Rules: rules/projects/modules.md — §§ 9–11.
func sourceImports(program *ast.Program, path string, overlay sourceOverlay) []*ast.ImportStatement {
	imports := []*ast.ImportStatement{}
	for _, statement := range program.Statements {
		imported, ok := statement.(*ast.ImportStatement)
		if !ok || imported == nil || !canonicalLSPImportPath(imported.Path) {
			continue
		}
		if imported.ModuleName == "" {
			for _, source := range sourceIncludePaths(imported.Path, path) {
				if module, ok := parseSourceInclude(source, overlay); ok {
					imported.ModuleName = programModulePath(module)
					break
				}
			}
		}
		imports = append(imports, imported)
	}
	return imports
}

// qualifierUses returns every `qualifier.` in a file, including those inside
// interpolated strings. A member of the same spelling follows a dot and is
// not a qualifier.
// Rules: rules/projects/modules.md — §§ 9–11; rules/tooling/lsp.md — § 15(2).
func qualifierUses(text string, program *ast.Program, qualifier string) []lexer.Token {
	uses, seen := []lexer.Token{}, map[position]bool{}
	scan := func(next func() lexer.Token) {
		previous, current := lexer.Token{}, next()
		for current.Type != lexer.EOF {
			following := next()
			if current.Type == lexer.IDENT && current.Lexeme == qualifier && following.Type == lexer.DOT && previous.Type != lexer.DOT {
				if start := tokenRange(text, current).Start; !seen[start] {
					seen[start] = true
					uses = append(uses, current)
				}
			}
			previous, current = current, following
		}
	}
	scan(lexer.New(text).NextToken)
	ast.Visit(program, func(node any) bool {
		member, ok := node.(*ast.MemberExpression)
		if !ok {
			return true
		}
		if object, ok := member.Object.(*ast.Identifier); ok && object != nil && object.Value == qualifier && object.Token.Line > 0 {
			if start := tokenRange(text, object.Token).Start; !seen[start] {
				seen[start] = true
				uses = append(uses, object.Token)
			}
		}
		return true
	})
	return uses
}

// edits renames the binding in its own file. An import without an alias gets
// one, since the module keeps its declared name.
// Rules: rules/projects/modules.md — §§ 11, 23.
func (rename importRename) edits(text string, program *ast.Program, newName string) []textEdit {
	edits := []textEdit{}
	if rename.statement.Alias != "" {
		edits = append(edits, textEdit{Range: tokenRange(text, rename.statement.AliasToken), NewText: newName})
	} else {
		start := tokenRange(text, rename.statement.PathToken).Start
		edits = append(edits, textEdit{Range: lspRange{Start: start, End: start}, NewText: newName + " "})
	}
	for _, use := range qualifierUses(text, program, rename.qualifier) {
		edits = append(edits, textEdit{Range: tokenRange(text, use), NewText: newName})
	}
	return edits
}

// renameImport answers a rename of an import binding with edits in the one
// file that declares it.
// Rules: rules/projects/modules.md — §§ 11, 23; rules/tooling/lsp.md — § 15.
func renameImport(uri string, text string, rename importRename, newName string, overlay sourceOverlay) (workspaceEdit, error) {
	if err := validateRenameName(rename.qualifier, newName); err != nil {
		return workspaceEdit{}, err
	}
	program := parseProgramForLSP(uri, text)
	if program == nil {
		return workspaceEdit{}, fmt.Errorf("the document cannot be parsed")
	}
	changes := map[string][]textEdit{uri: rename.edits(text, program, newName)}
	if err := rejectRenameErrors(uri, text, changes, rename.qualifier, newName, overlay); err != nil {
		return workspaceEdit{}, err
	}
	return workspaceEdit{Changes: changes}, nil
}
