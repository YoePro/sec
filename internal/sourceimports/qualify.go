package sourceimports

import (
	"strings"

	"sec/internal/ast"
)

// QualifyModule gives the declarations of one imported module their module
// identity: every top-level function, type and unit is renamed to
// `module.Name`, and every reference to one of them inside the module follows.
// The walk is reflective, so it reaches every node kind (init bodies,
// `new T(...)`, switch cases, defer, nested lambdas, patterns, unit factors).
// A name that already holds a qualifier is never a local name, so the pass is
// idempotent. Module `let` names stay as written; Sema scopes them by module.
//
// The compiler and the language server both assemble imported sources with
// this function.
// Rules: rules/projects/modules.md — §§3,5,7–9,17 (module = directory, names
// resolve in the declaring module); rules/types/units.md — Unit identity.
func QualifyModule(statements []ast.Statement, module string) {
	if module == "" {
		return
	}
	functions, types := map[string]bool{}, map[string]bool{}
	var declarations []*ast.Identifier
	declare := func(name *ast.Identifier, into map[string]bool) {
		if name != nil && !strings.Contains(name.Value, ".") {
			into[name.Value] = true
			declarations = append(declarations, name)
		}
	}
	for _, statement := range statements {
		if function, ok := statement.(*ast.FunctionDeclaration); ok && function != nil {
			declare(function.Name, functions)
			continue
		}
		declare(declaredTypeName(statement), types)
	}
	ownerQualified := func(name string) (string, bool) {
		if owner, _, _ := strings.Cut(name, "."); types[owner] {
			return module + "." + name, true
		}
		return name, false
	}
	qualifyIdentifier := func(identifier *ast.Identifier, known ...map[string]bool) {
		if identifier == nil {
			return
		}
		for _, names := range known {
			if names[identifier.Value] {
				setIdentifier(identifier, module+"."+identifier.Value)
				return
			}
		}
	}
	for _, statement := range statements {
		ast.Visit(statement, func(node any) bool {
			switch node := node.(type) {
			case *ast.TypeReference:
				if name, ok := ownerQualified(node.Name); ok {
					owner, _, _ := strings.Cut(node.Name, ".")
					node.Token.Lexeme = module + "." + owner
					node.Name = name
				}
			case *ast.CallExpression:
				qualifyIdentifier(node.Function, functions, types)
			case *ast.MemberExpression:
				owner := node.Object
				if indexed, ok := owner.(*ast.IndexExpression); ok && len(node.OwnerGenericArguments) > 0 {
					// `Counter[T].Count`: the parser keeps the owner as an index.
					owner = indexed.Left
				}
				if object, ok := owner.(*ast.Identifier); ok {
					qualifyIdentifier(object, types)
				}
			case *ast.IndexExpression:
				// A specialized function value, `Same[Point]` or
				// `Same[Box[Point]]`, holds its type argument as an index.
				index := node.Index
				for {
					inner, ok := index.(*ast.IndexExpression)
					if !ok {
						break
					}
					index = inner.Left
				}
				if argument, ok := index.(*ast.Identifier); ok {
					qualifyIdentifier(argument, types)
				}
			case *ast.MatchPattern:
				if separator := strings.LastIndex(node.Name, "."); separator > 0 && types[node.Name[:separator]] {
					node.Name = module + "." + node.Name
				}
			case *ast.UnitExpression:
				if node.Kind == ast.UnitExpressionName && types[node.Name] {
					node.Name = module + "." + node.Name
				}
			}
			return true
		})
	}
	for _, name := range declarations {
		if !strings.Contains(name.Value, ".") {
			setIdentifier(name, module+"."+name.Value)
		}
	}
}

// declaredTypeName returns the name a top-level statement declares in the
// module's type namespace, or nil.
// Rules: rules/projects/modules.md — §5.
func declaredTypeName(statement ast.Statement) *ast.Identifier {
	switch statement := statement.(type) {
	case *ast.TypeDeclStatement:
		if statement != nil {
			return statement.Name
		}
	case *ast.UnitDeclStatement:
		if statement != nil {
			return statement.Name
		}
	case *ast.EnumDeclaration:
		if statement != nil {
			return statement.Name
		}
	case *ast.InterfaceDeclaration:
		if statement != nil {
			return statement.Name
		}
	case *ast.StructStatement:
		if statement != nil {
			return statement.Name
		}
	}
	return nil
}

func setIdentifier(identifier *ast.Identifier, name string) {
	identifier.Value = name
	identifier.Token.Lexeme = name
}
