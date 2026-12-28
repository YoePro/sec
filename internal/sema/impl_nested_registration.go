package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// registerImplNestedTypeNames publishes only validated owners' nested names,
// with their defining module, before deeper qualified impl headers are checked.
// Rules: rules/declarations/impl.md §§9–10,22–23.
func (a *Analyzer) registerImplNestedTypeNames(impl *ast.ImplStatement) {
	target := a.types[impl.Target.Name]
	nested := map[string]lexer.Token{}
	for _, member := range impl.Members {
		name, token, ok := implNestedTypeName(member)
		if !ok {
			continue
		}
		if _, isUnit := member.(*ast.UnitDeclStatement); !isUnit {
			a.validateNominalTypeName(&ast.Identifier{Value: name, Token: token})
		}
		if _, exists := nested[name]; exists {
			a.addErrorAtToken(token, "duplicate nested type %q in impl %s", name, impl.Target.Name)
			continue
		}
		nested[name] = token

		qualified := impl.Target.Name + "." + name
		if _, exists := a.types[qualified]; exists {
			a.addErrorAtToken(token, "duplicate nested type %q in impl %s", name, impl.Target.Name)
			continue
		}
		placeholder := Type{Name: qualified, Kind: InvalidType, Module: a.currentModule}
		if _, unit := member.(*ast.UnitDeclStatement); !unit {
			placeholder.GenericParameters = genericParameterNameValues(nestedTypeParameters(member))
			placeholder = ownedNestedType(placeholder, target)
		}
		a.types[qualified] = placeholder
		a.registerTypeDefinition(qualified, token)
	}
}
