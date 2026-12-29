package sema

import "sec/internal/ast"

type pendingTypeDeclaration struct {
	declaration *ast.TypeDeclStatement
	module      string
}

// analyzeLayoutTypeDependencies resolves module-level struct/union templates and
// named wrappers in dependency order, before concrete generic instantiation.
// Complete domains and fixed arguments must precede membership and identity checks.
// This gives every acyclic forward field reference its complete semantic field
// shape before later declarations and function bodies consume it. Cyclic
// declarations are left finite during construction and are rejected separately
// by validateStructLayoutCycles.
//
// Rules:
//   - rules/declarations/struct.md — §3 "Struct fields", rules 1 and 3
//   - rules/declarations/struct.md — §20 "Semantic analysis requirements", items 1-2
//   - rules/types/types.md — "Type identity", "Named types"
//   - rules/memory/layout.md — §13(5) "Nested structs"
//   - rules/memory/layout.md — §25(1)-(4) "Recursive layout"
//   - rules/types/contracts.md — Ordered membership; rules/declarations/unions.md — §14 Equality
func (a *Analyzer) analyzeLayoutTypeDependencies(program *ast.Program) map[*ast.TypeDeclStatement]bool {
	resolved := map[*ast.TypeDeclStatement]bool{}
	if program == nil {
		return resolved
	}

	declarations := map[string]pendingTypeDeclaration{}
	order := []string{}
	a.withProgramModules(program, func(statement ast.Statement) {
		declaration, ok := statement.(*ast.TypeDeclStatement)
		if !ok || !isLayoutDeclaration(declaration) || a.invalidTypeDeclaration(declaration.Name.Token) {
			return
		}
		name := declaration.Name.Value
		declarations[name] = pendingTypeDeclaration{declaration: declaration, module: a.currentModule}
		order = append(order, name)
	})

	state := map[string]uint8{}
	var resolve func(string)
	resolve = func(name string) {
		candidate, exists := declarations[name]
		if !exists || state[name] == 2 {
			return
		}
		if state[name] == 1 {
			// The canonical recursive-layout pass owns the diagnostic. Returning
			// here also prevents construction of an infinitely nested host Type.
			return
		}
		state[name] = 1
		resolveDependency := func(dependency string) {
			for _, parameter := range candidate.declaration.GenericParameters {
				if parameter.Name.Value == dependency {
					return
				}
			}
			resolve(dependency)
		}
		if candidate.declaration.StructType != nil {
			for _, field := range candidate.declaration.StructType.Fields {
				if field == nil {
					continue
				}
				for _, dependency := range typeDeclarationDependencies(a.withoutCAliases(field.Type), declarations) {
					resolveDependency(dependency)
				}
			}
		} else if candidate.declaration.Union {
			for _, variant := range candidate.declaration.UnionVariants {
				if variant == nil {
					continue
				}
				for _, dependency := range typeDeclarationDependencies(a.withoutCAliases(variant.Payload), declarations) {
					resolveDependency(dependency)
				}
				for _, field := range variant.PayloadFields {
					if field == nil {
						continue
					}
					for _, dependency := range typeDeclarationDependencies(a.withoutCAliases(field.Type), declarations) {
						resolveDependency(dependency)
					}
				}
			}
		} else {
			for _, dependency := range typeDeclarationDependencies(a.withoutCAliases(layoutDeclarationUnderlying(candidate.declaration)), declarations) {
				resolveDependency(dependency)
			}
		}

		previousModule := a.currentModule
		a.currentModule = candidate.module
		a.analyzeTypeDeclaration(candidate.declaration)
		a.currentModule = previousModule
		state[name] = 2
		resolved[candidate.declaration] = true
	}

	for _, name := range order {
		resolve(name)
	}
	return resolved
}

// typeDeclarationDependencies returns source-declared struct or named-wrapper
// identities nested anywhere in a field/underlying type. Unlike the by-value
// layout graph, this ordering graph also follows indirection and dynamic-
// storage element types: they break layout recursion but their element/member
// shape must still be available to semantic consumers.
//
// Rules:
//   - rules/declarations/struct.md — §20, items 1-2
//   - rules/types/types.md — "Type identity", "Named types"
//   - rules/memory/layout.md — §13(5)
func typeDeclarationDependencies(reference *ast.TypeReference, declarations map[string]pendingTypeDeclaration) []string {
	seen := map[string]bool{}
	result := []string{}
	visitTypeReferenceNames(reference, func(name string) {
		if _, exists := declarations[name]; exists && !seen[name] {
			seen[name] = true
			result = append(result, name)
		}
	})
	return result
}

// visitTypeReferenceNames visits every type name written in a reference.
// Rules: rules/foundations/grammar.md — TypeReference.
func visitTypeReferenceNames(reference *ast.TypeReference, visit func(name string)) {
	if reference == nil || reference.Invalid {
		return
	}
	visit(reference.Name)
	visitTypeReferenceNames(reference.ElementType, visit)
	for _, argument := range reference.TypeArgs {
		visitTypeReferenceNames(argument, visit)
	}
	for _, parameter := range reference.FunctionParameterTypes {
		visitTypeReferenceNames(parameter, visit)
	}
	visitTypeReferenceNames(reference.FunctionReturnType, visit)
}

// isLayoutDeclaration selects declarations whose complete template/base facts
// are needed before nominal wrappers and concrete instantiations can resolve.
// Rules: rules/types/types.md — Named types; declarations/generics.md — Substitution.
func isLayoutDeclaration(declaration *ast.TypeDeclStatement) bool {
	if declaration == nil || declaration.Name == nil {
		return false
	}
	if declaration.Union {
		return true
	}
	if declaration.StructType != nil {
		return true
	}
	return !declaration.Union && declaration.RegisterType == nil && len(declaration.Variants) == 0 && (declaration.BaseType != nil || declaration.AssignedType != nil)
}

// layoutDeclarationUnderlying retains the declared base-type dependency.
// Rules: rules/types/types.md — Named types.
func layoutDeclarationUnderlying(declaration *ast.TypeDeclStatement) *ast.TypeReference {
	if declaration == nil {
		return nil
	}
	if declaration.AssignedType != nil {
		return declaration.AssignedType
	}
	return declaration.BaseType
}
