package sourceimports

import (
	"strings"

	"sec/internal/ast"
)

// QualifyRemainingLocalReferences completes the module qualification of an
// imported module's merged statements. The frontends rename the module's
// top-level declarations to `module.Name` and rewrite references through
// hand-written walkers; this reflective pass reaches every remaining node
// kind (init bodies, `new T(...)`, switch cases, defer, nested lambdas,
// ...), so an unqualified reference to a sibling declaration resolves in its
// declaring module from every source file of that module. Already-qualified
// names never match a local name, so the pass is idempotent.
//
// localFunctions and localTypes are the module's own unqualified top-level
// function and type names.
// Rules: rules/projects/modules.md — §§3,8–9 (module = directory, names
// resolve in the declaring module).
func QualifyRemainingLocalReferences(statements []ast.Statement, module string, localFunctions, localTypes map[string]bool) {
	if module == "" {
		return
	}
	qualify := func(name string, known map[string]bool) (string, bool) {
		if name == "" || strings.Contains(name, ".") || !known[name] {
			return name, false
		}
		return module + "." + name, true
	}
	for _, stmt := range statements {
		ast.Visit(stmt, func(node any) bool {
			switch node := node.(type) {
			case *ast.TypeReference:
				if name, ok := qualify(node.Name, localTypes); ok {
					node.Name = name
					node.Token.Lexeme = name
				}
			case *ast.CallExpression:
				if node.Function != nil {
					if name, ok := qualify(node.Function.Value, localFunctions); ok {
						node.Function.Value = name
						node.Function.Token.Lexeme = name
					} else if name, ok := qualify(node.Function.Value, localTypes); ok {
						node.Function.Value = name
						node.Function.Token.Lexeme = name
					}
				}
			case *ast.MemberExpression:
				if ident, isIdent := node.Object.(*ast.Identifier); isIdent {
					if name, ok := qualify(ident.Value, localTypes); ok {
						ident.Value = name
						ident.Token.Lexeme = name
					}
				}
			}
			return true
		})
	}
}
