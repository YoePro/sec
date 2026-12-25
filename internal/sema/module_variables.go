package sema

import (
	"strings"

	"sec/internal/ast"
)

// Module variables are module-scoped (names_scopes_visibility.md: a module's
// declarations are visible in that module; another module reaches them only
// through a qualified import). The analyzer keeps them in the shared root
// symbol table for the many readers that look names up there, and makes each
// body and each module-level statement see exactly its own module's
// variables: a variable of another module with the same name is hidden, and
// the module's own one is restored where another module's variable of that
// name took the root entry.
//
// Rules:
//   - rules/foundations/names_scopes_visibility.md — module scope
//   - rules/projects/modules.md — module identity and qualified access

// scopeModuleVariables adjusts a freshly opened child layer to the current
// module's view: other modules' variables are hidden and the module's own
// are visible under their names.
func (a *Analyzer) scopeModuleVariables() {
	if len(a.moduleVariables) == 0 {
		return
	}
	for module, variables := range a.moduleVariables {
		if module == a.currentModule {
			continue
		}
		for name := range variables {
			if current, ok := a.symbols.lookup(name); ok && !current.Local && current.Module == module {
				a.symbols.del(name)
				if completion, known := a.completionSymbols.lookup(name); known && completion.Module == module {
					a.completionSymbols.del(name)
				}
			}
		}
	}
	for name, symbol := range a.moduleVariables[a.currentModule] {
		// A private (`__name`) variable belongs to its source file (§ 12.3).
		if strings.HasPrefix(name, "__") && symbol.Token.File != a.currentSourceFile {
			a.symbols.del(name)
			a.completionSymbols.del(name)
			continue
		}
		if current, ok := a.symbols.lookup(name); !ok || current.Module != a.currentModule || current.Token != symbol.Token {
			a.symbols.set(name, symbol)
			a.completionSymbols.set(name, symbol)
		}
	}
}

// analyzeModuleStatement analyzes one module-level statement in a layer with
// the current module's view, then promotes the module variables it defined
// to the root table and the per-module record.
func (a *Analyzer) analyzeModuleStatement(stmt ast.Statement) {
	a.withModuleVariableLayer(func() { a.analyzeStatement(stmt) })
}

// withModuleVariableLayer runs visit in a layer with the current module's
// view of the module-level variables, and records the variables visit defined
// for that module.
// Rules: rules/declarations/static.md — §§ 3, 16;
// rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) withModuleVariableLayer(visit func()) {
	root, completionRoot := a.symbols, a.completionSymbols
	a.symbols, a.completionSymbols = root.child(), completionRoot.child()
	a.scopeModuleVariables()
	visit()
	layer, completionLayer := a.symbols, a.completionSymbols
	a.symbols, a.completionSymbols = root, completionRoot
	for name, symbol := range layer.local {
		if symbol.Local {
			continue
		}
		if symbol.Module == "" {
			symbol.Module = a.currentModule
		}
		root.set(name, symbol)
		if completion, ok := completionLayer.local[name]; ok {
			completion.Module = symbol.Module
			completionRoot.set(name, completion)
		}
		if a.moduleVariables == nil {
			a.moduleVariables = map[string]map[string]Symbol{}
		}
		if a.moduleVariables[symbol.Module] == nil {
			a.moduleVariables[symbol.Module] = map[string]Symbol{}
		}
		a.moduleVariables[symbol.Module][name] = symbol
	}
}

// importedModulesFirst orders the source files of program so that a module
// follows every module it imports. A module-level initializer may then use the
// variables of those modules, wherever their sources were loaded. A module
// depends on what any of its files imports. Files that
// do not depend on each other keep their order.
// Rules: rules/declarations/static.md — §§ 5, 15-16;
// rules/projects/modules.md — §§ 5, 14 (source order carries no meaning, no import cycles).
func importedModulesFirst(program *ast.Program) *ast.Program {
	type source struct {
		module     string
		statements []ast.Statement
		placed     bool
	}
	var sources []*source
	modules, imports := map[string][]*source{}, map[string][]string{}
	for _, statement := range program.Statements {
		declaration, starts := statement.(*ast.ModuleStatement)
		if starts || len(sources) == 0 {
			current := &source{}
			sources = append(sources, current)
			if starts && declaration != nil {
				current.module = declaration.Path
				modules[current.module] = append(modules[current.module], current)
			}
		}
		current := sources[len(sources)-1]
		current.statements = append(current.statements, statement)
		if imported, ok := statement.(*ast.ImportStatement); ok && imported != nil && imported.ResolvedQualifier != "" {
			imports[current.module] = append(imports[current.module], imported.ResolvedQualifier)
		}
	}
	ordered := *program
	ordered.Statements = make([]ast.Statement, 0, len(program.Statements))
	var place func(*source)
	place = func(current *source) {
		if current.placed {
			return
		}
		current.placed = true
		for _, module := range imports[current.module] {
			for _, dependency := range modules[module] {
				place(dependency)
			}
		}
		ordered.Statements = append(ordered.Statements, current.statements...)
	}
	for _, current := range sources {
		place(current)
	}
	return &ordered
}

// inferModuleVariableMember reads a module-level variable of an imported
// module through its module-qualified name (`linux.STDOUT`). The import
// rewrite has replaced the local qualifier by the module identity, so the
// object names a module whose variables were recorded when its module-level
// statements were analyzed. A module-internal (`_name`) or private
// (`__name`) variable stays invisible to other modules. The property is bound
// to the declaration, so tooling and Semantic IR resolve the same static.
// Rules:
//   - rules/declarations/static.md — § 166 cross-module roots
//   - rules/foundations/names_scopes_visibility.md — §§ 3, 12
func (a *Analyzer) inferModuleVariableMember(expr *ast.MemberExpression) (Type, bool) {
	symbol, ok := a.moduleVariableOnMember(expr)
	if !ok {
		return Type{}, false
	}
	if module := expr.Object.(*ast.Identifier).Value; module != a.currentModule && strings.HasPrefix(expr.Property.Value, "_") {
		a.addErrorAtToken(expr.Property.Token, "%s.%s is not visible outside module %s", module, expr.Property.Value, module)
		return Type{Kind: InvalidType}, true
	}
	a.bindDefinition(expr.Property.Token, symbol.Token)
	return symbol.Type, true
}

// moduleVariableOnMember is the module-level variable that a module-qualified
// name denotes, visible or not. A lexical value of the module's name wins.
// Rules: rules/declarations/static.md — §§ 3, 5A(2);
// rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) moduleVariableOnMember(expr *ast.MemberExpression) (Symbol, bool) {
	module, ok := expr.Object.(*ast.Identifier)
	if !ok || expr.Property == nil {
		return Symbol{}, false
	}
	if symbol, local := a.symbols.lookup(module.Value); local && symbol.Module != module.Value {
		return Symbol{}, false
	}
	symbol, exists := a.moduleVariables[module.Value][expr.Property.Value]
	return symbol, exists
}

// ModuleVariables returns the module variables that importers of the module
// can read, keyed by name. The module is named by its qualifier in the
// analyzed program.
// Rules: rules/projects/modules.md — §§ 7, 9; rules/tooling/lsp.md — § 11.
func (a *Analyzer) ModuleVariables(module string) map[string]Symbol {
	visible := map[string]Symbol{}
	for name, symbol := range a.moduleVariables[module] {
		if !strings.HasPrefix(name, "_") {
			visible[name] = cloneSymbol(symbol)
		}
	}
	return visible
}
