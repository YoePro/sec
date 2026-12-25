package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// validateNestedTypeNames checks the name of every type declared inside an
// impl. It shares the member namespace of its owner, so it cannot repeat a
// field name (methods, properties and events compare themselves with nested
// types), and it cannot hide a declaration of the module or a generic
// parameter of the owner: inside the impl the short name would then mean two
// things.
// Rules: rules/foundations/names_scopes_visibility.md — §§ 5, 6, 8.
func (a *Analyzer) validateNestedTypeNames(program *ast.Program) {
	fields := map[string]map[string]lexer.Token{}
	parameters := map[string]map[string]lexer.Token{}
	a.withProgramModules(program, func(statement ast.Statement) {
		declaration, ok := statement.(*ast.TypeDeclStatement)
		if !ok || declaration == nil || declaration.Name == nil {
			return
		}
		names := map[string]lexer.Token{}
		for _, parameter := range declaration.GenericParameters {
			if parameter != nil && parameter.Name != nil {
				names[parameter.Name.Value] = parameter.Name.Token
			}
		}
		parameters[declaration.Name.Value] = names
		if declaration.StructType == nil {
			return
		}
		names = map[string]lexer.Token{}
		for _, field := range declaration.StructType.Fields {
			if field != nil && field.Name != nil {
				names[field.Name.Value] = field.Name.Token
			}
		}
		fields[declaration.Name.Value] = names
	})
	a.withProgramModules(program, func(statement ast.Statement) {
		impl, ok := statement.(*ast.ImplStatement)
		if !ok || impl == nil || impl.Target == nil || impl.Target.UnitOnly || !a.userSource(impl.Token) {
			return
		}
		for _, member := range impl.Members {
			if _, unit := member.(*ast.UnitDeclStatement); unit {
				continue // Unit symbols have their own namespace (§ 2).
			}
			name, token, nested := implNestedTypeName(member)
			if !nested {
				continue
			}
			if previous, taken := fields[impl.Target.Name][name]; taken {
				a.addErrorAtTokenWithPreviousID(token, previous, diagnostics.DuplicateDeclaration,
					"nested type %s conflicts with field %s in %s", name, name, impl.Target.Name)
				continue
			}
			if previous, taken := parameters[impl.Target.Name][name]; taken {
				a.addErrorAtTokenWithPreviousID(token, previous, diagnostics.LocalShadowsDeclaration,
					"nested type %s shadows visible generic parameter %s", name, name)
				continue
			}
			if declaration, visible := a.visibleShadowedDeclaration(name, true); visible {
				a.reportShadowing(token, declaration, diagnostics.LocalShadowsDeclaration,
					"nested type %s shadows visible %s %s", name, declaration.Kind, name)
			}
		}
	})
}
