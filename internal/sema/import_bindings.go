package sema

import (
	"path/filepath"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/sourceimports"
)

// registerImportBindings records the names that each source file's imports
// bind and rejects an import whose name the module already declares. A name
// belongs to the file that imports it, while the declarations of a module are
// visible in all of its files, so a declaration in any file collides.
// Locals and parameters that repeat an import name are reported where they
// are declared (visibleShadowedDeclaration). Only user sources are checked,
// as for unused imports.
// Rules: rules/foundations/names_scopes_visibility.md — §§ 2, 8, 16;
// rules/projects/modules.md — §§ 10-11.
func (a *Analyzer) registerImportBindings(program *ast.Program) {
	a.withProgramModules(program, func(statement ast.Statement) {
		imported, ok := statement.(*ast.ImportStatement)
		if !ok || imported == nil || !a.userSource(imported.Token) {
			return
		}
		name := sourceimports.LocalQualifier(imported)
		token := imported.PathToken
		if imported.Alias != "" && imported.AliasToken.Line != 0 {
			token = imported.AliasToken
		}
		if name == "" {
			return
		}
		file := imported.Token.File
		if a.importBindings[file] == nil {
			a.importBindings[file] = map[string]moduleDeclaration{}
		}
		a.importBindings[file][name] = moduleDeclaration{Name: name, Kind: moduleDeclarationImport, Token: token}
		declaration, declared := a.moduleSurfaces[a.currentModule][name]
		if !declared || declaration.Kind == moduleDeclarationFunction &&
			!a.FunctionVisibleFromSource(Function{Name: name, Token: declaration.Token}, filepath.Clean(file)) {
			return
		}
		a.addErrorAtTokenWithPreviousID(token, declaration.Token, diagnostics.ImportQualifierCollision,
			"import %q binds the name %s, which this module already declares as a %s", imported.Path, name, declaration.Kind)
	})
}
