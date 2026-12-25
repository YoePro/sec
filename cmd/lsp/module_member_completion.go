package main

import (
	"slices"
	"strings"

	"sec/internal/ast"
	defaultactions "sec/internal/lsp/features/defaults"
	"sec/internal/sema"
)

// moduleMemberCompletionItems lists what `module.` offers: the functions,
// types and variables that the imported module lets this file use, and where one type is expected, only values of it. Linking
// already gave the qualifier, or its alias, the module's unique name.
// Rules: rules/projects/modules.md — §§ 7–12; rules/tooling/lsp.md — § 11.
func moduleMemberCompletionItems(analyzer *sema.Analyzer, target ast.Expression, prefix, sourceFile string, expected *sema.Type) []completionItem {
	module, ok := target.(*ast.Identifier)
	if !ok {
		return nil
	}
	items := []completionItem{}
	fits := func(typ sema.Type) bool { return expected == nil || completionTypeMatches(analyzer, *expected, typ) }
	add := func(name string, kind int, detail string) {
		if name != "" && !strings.HasPrefix(name, "_") && !strings.Contains(name, ".") && completionLabelMatches(name, prefix) {
			items = append(items, completionItem{Label: name, Kind: kind, Detail: detail})
		}
	}
	for name, overloads := range analyzer.Functions() {
		member, inside := strings.CutPrefix(name, module.Value+".")
		overloads = sourceVisibleFunctionOverloads(analyzer, overloads, sourceFile)
		if inside && len(overloads) != 0 && !initializerOverloads(overloads) && !internalCompilerOverloads(overloads) &&
			slices.ContainsFunc(overloads, func(function sema.Function) bool { return fits(function.ReturnType) }) {
			add(member, 3, functionCompletionDetail(overloads))
		}
	}
	for name, typ := range analyzer.Types() {
		if member, inside := strings.CutPrefix(name, module.Value+"."); inside {
			add(member, typeCompletionKind(typ), defaultactions.CompletionDetail(typ))
		}
	}
	for name, symbol := range analyzer.ModuleVariables(module.Value) {
		if fits(symbol.Type) {
			add(name, 6, lspTypeName(symbol.Type))
		}
	}
	sortCompletionItems(items)
	return items
}

// qualifiedOwnerType resolves the type that `module.Type.` or
// `Type[int].` names, whose static members and cases complete.
// Rules: rules/tooling/lsp.md — § 11; rules/declarations/static.md — §§ 8, 14.
func qualifiedOwnerType(analyzer *sema.Analyzer, target ast.Expression) (sema.Type, bool) {
	if indexed, ok := target.(*ast.IndexExpression); ok {
		target = indexed.Left
	}
	path := ""
	switch target := target.(type) {
	case *ast.Identifier:
		path = target.Value
	case *ast.MemberExpression:
		if module, ok := target.Object.(*ast.Identifier); ok && target.Property != nil {
			path = module.Value + "." + target.Property.Value
		}
	}
	typ, ok := analyzer.Types()[path]
	return typ, ok
}
