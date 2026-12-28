package sema

import (
	"sort"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// nonConvergingTypeHelp explains a type whose instances never end.
const nonConvergingTypeHelp = "Each instance of this type contains one with a larger argument, so the set of types never ends, also behind an array, a list or a reference. Use the same argument in the recursion, as in Node[T] with a Node[T][] field, or store the growing value in a non-generic type."

// typeParameter is one generic parameter of one declared type.
type typeParameter struct {
	template string
	name     string
}

// typeDependency is one use of a generic type inside another's declaration.
type typeDependency struct {
	from, to typeParameter
	argument Type
	token    lexer.Token
}

// rejectNonConvergingTypes finds generic types whose own contents name them
// again with a larger argument, through any number of other types. Every
// instance then contains a new one, so the declaration is reported where the
// larger argument is written. Unchanged and permuted arguments keep the set
// finite, which is what a linked list or a tree has.
// Rules: rules/compiler/monomorphization.md — §§ 18.2–18.6;
// rules/declarations/generics.md — § 24.
func (a *Analyzer) rejectNonConvergingTypes() {
	names := make([]string, 0, len(a.types))
	for name, typ := range a.types {
		if len(typ.GenericParameters) != 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	dependencies := []typeDependency{}
	for _, name := range names {
		a.visitDeclaredParts(name, func(part Type, token lexer.Token) {
			dependencies = append(dependencies, a.typeDependencies(name, part, token)...)
		})
	}
	edges := map[typeParameter][]typeParameter{}
	for _, dependency := range dependencies {
		edges[dependency.from] = append(edges[dependency.from], dependency.to)
	}
	reported := map[string]bool{}
	for _, dependency := range dependencies {
		owner := dependency.from.template
		if reported[owner] || dependency.argument.Kind == GenericType || !specializationReaches(edges, dependency.to, dependency.from) {
			continue
		}
		reported[owner] = true
		a.addErrorAtTokenWithMetadata(dependency.token, diagnostics.NonConvergingSpecialization, nonConvergingTypeHelp,
			"type %s contains %s with %s as %s, which contains %s; the instances never converge",
			owner, dependency.to.template, dependency.to.name, typeDisplayName(dependency.argument), dependency.from.name)
	}
}

// visitDeclaredParts visits the types a declaration names in its fields,
// payloads and representation.
// Rules: rules/declarations/generics.md — §§ 5, 24.
func (a *Analyzer) visitDeclaredParts(name string, visit func(Type, lexer.Token)) {
	typ := a.types[name]
	for _, field := range typ.Fields {
		visit(field.Type, field.Token)
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil {
			visit(*variant.Payload, variant.Token)
		}
		for _, field := range variant.PayloadFields {
			visit(field.Type, field.Token)
		}
	}
	if typ.NamedBase != nil {
		visit(*typ.NamedBase, a.typeDefinitionTokens[name])
	}
}

// typeDependencies lists how the parameters of owner flow into the generic
// types named anywhere in part.
// Rules: rules/compiler/monomorphization.md — §§ 18.5, 18.6.
func (a *Analyzer) typeDependencies(owner string, part Type, token lexer.Token) []typeDependency {
	found := []typeDependency{}
	var walk func(Type)
	walk = func(typ Type) {
		parameters := a.types[typ.Name].GenericParameters
		for index, argument := range typ.TypeArgs {
			if index < len(parameters) {
				for _, source := range genericParameterNames(argument) {
					found = append(found, typeDependency{from: typeParameter{owner, source}, to: typeParameter{typ.Name, parameters[index]}, argument: argument, token: token})
				}
			}
			walk(argument)
		}
		if typ.Element != nil {
			walk(*typ.Element)
		}
		for _, parameter := range typ.FunctionParameterTypes {
			walk(parameter)
		}
		if typ.FunctionReturnType != nil {
			walk(*typ.FunctionReturnType)
		}
	}
	walk(part)
	return found
}
