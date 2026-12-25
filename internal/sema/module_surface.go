package sema

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// entryModuleName is the module of an executable entry. No module imports it,
// so it has no external semantic surface.
const entryModuleName = "main"

// validateModuleSurface rejects a public declaration whose signature names a
// type that an importer cannot reach: `fn Open(x: _State)` could be called
// from outside, but its argument could not be written there. It covers
// parameters, results and error types, generic constraints, fields, variant
// payloads, properties, interface requirements and relationships, and the
// type of a public module constant.
// Rules: rules/projects/modules.md — §§ 16, 21;
// rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) validateModuleSurface(program *ast.Program) {
	a.withProgramModules(program, func(statement ast.Statement) {
		if a.currentModule == entryModuleName || !a.userSource(lexer.Token{File: a.currentSourceFile}) {
			return
		}
		a.checkSurfaceDeclaration(statement)
	})
}

// checkSurfaceDeclaration checks one top-level declaration or impl member.
// Rules: rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) checkSurfaceDeclaration(node any) {
	switch node := node.(type) {
	case *ast.FunctionDeclaration:
		if node == nil || !publicName(node.Name) {
			return
		}
		a.checkSurfaceGenerics(node.Name, node.GenericParameters)
		for _, parameter := range node.Parameters {
			if parameter != nil {
				a.checkSurfaceType(node.Name, parameter.Type)
			}
		}
		a.checkSurfaceType(node.Name, node.ReturnType)
	case *ast.InitDeclaration:
		if node == nil {
			return
		}
		name := &ast.Identifier{Value: "init", Token: node.Token}
		for _, parameter := range node.Parameters {
			if parameter != nil {
				a.checkSurfaceType(name, parameter.Type)
			}
		}
		a.checkSurfaceType(name, node.ErrorType)
	case *ast.PropertyDeclaration:
		if node == nil || !publicName(node.Name) {
			return
		}
		a.checkSurfaceType(node.Name, node.Type)
		if node.Setter != nil {
			a.checkSurfaceType(node.Name, node.Setter.ErrorType)
		}
	case *ast.TypeDeclStatement:
		if node == nil || !publicName(node.Name) {
			return
		}
		a.checkSurfaceGenerics(node.Name, node.GenericParameters)
		a.checkSurfaceType(node.Name, node.BaseType)
		a.checkSurfaceType(node.Name, node.AssignedType)
		if node.StructType != nil {
			a.checkSurfaceFields(node.StructType.Fields)
		}
		for _, variant := range node.UnionVariants {
			if variant != nil {
				a.checkSurfaceType(variant.Name, variant.Payload)
				a.checkSurfaceFields(variant.PayloadFields)
			}
		}
	case *ast.InterfaceDeclaration:
		if node == nil || !publicName(node.Name) {
			return
		}
		a.checkSurfaceGenerics(node.Name, node.GenericParameters)
		for _, parent := range node.Implements {
			a.checkSurfaceType(node.Name, parent)
		}
		for _, method := range node.Methods {
			a.checkSurfaceDeclaration(method)
		}
		for _, property := range node.Properties {
			if property != nil && publicName(property.Name) {
				a.checkSurfaceType(property.Name, property.Type)
				a.checkSurfaceType(property.Name, property.SetterErrorType)
			}
		}
		for _, event := range node.Events {
			if event != nil && publicName(event.Name) {
				a.checkSurfaceType(event.Name, event.Payload)
			}
		}
	case *ast.ImplStatement:
		if node == nil || node.Target == nil || inaccessibleOutside(node.Target.Name) {
			return
		}
		target := &ast.Identifier{Value: node.Target.Name, Token: node.Target.Token}
		for _, implemented := range node.Implements {
			a.checkSurfaceType(target, implemented)
		}
		for _, member := range node.Members {
			a.checkSurfaceDeclaration(member)
		}
	case *ast.LetGroupStatement:
		if node != nil {
			for _, let := range node.Lets {
				a.checkSurfaceDeclaration(let)
			}
		}
	case *ast.LetStatement:
		if node == nil || !publicName(node.Name) {
			return
		}
		if node.Type != nil {
			a.checkSurfaceType(node.Name, node.Type)
		} else if symbol, ok := a.moduleVariables[a.currentModule][node.Name.Value]; ok && symbol.Type.Module == a.currentModule && inaccessibleOutside(symbol.Type.Name) {
			a.reportSurfaceType(node.Name, node.Name.Token, symbol.Type.Name)
		}
	}
}

// checkSurfaceGenerics checks the constraints of generic parameters.
// Rules: rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) checkSurfaceGenerics(owner *ast.Identifier, parameters []*ast.GenericParameter) {
	for _, parameter := range parameters {
		if parameter != nil {
			for _, constraint := range parameter.Constraints {
				a.checkSurfaceType(owner, constraint)
			}
		}
	}
}

// checkSurfaceFields checks the types of public stored fields.
// Rules: rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) checkSurfaceFields(fields []*ast.StructField) {
	for _, field := range fields {
		if field != nil && publicName(field.Name) {
			a.checkSurfaceType(field.Name, field.Type)
		}
	}
}

// checkSurfaceType reports every type inside reference, at any depth, that is
// declared in this program and not public.
// Rules: rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) checkSurfaceType(owner *ast.Identifier, reference *ast.TypeReference) {
	if owner == nil || reference == nil {
		return
	}
	ast.Visit(reference, func(node any) bool {
		inner, ok := node.(*ast.TypeReference)
		if !ok || !inaccessibleOutside(inner.Name) {
			return true
		}
		if _, declared := a.types[inner.Name]; declared {
			token := inner.Token
			if inner.ReferentToken.Line != 0 {
				token = inner.ReferentToken
			}
			a.reportSurfaceType(owner, token, inner.Name)
		}
		return true
	})
}

// reportSurfaceType reports one inaccessible type of a public declaration.
// Rules: rules/foundations/names_scopes_visibility.md — § 12.
func (a *Analyzer) reportSurfaceType(owner *ast.Identifier, token lexer.Token, name string) {
	a.addErrorAtTokenWithMetadata(token, diagnostics.PublicSurfaceInaccessibleType,
		"Make the type public, or keep the declaration internal with a leading underscore.",
		"public %s exposes %s, which other modules cannot access", visibilityBaseName(owner.Value), visibilityBaseName(name))
}

// publicName reports a name without the leading underscore of internal names.
// Rules: rules/foundations/names_scopes_visibility.md — § 12.
func publicName(name *ast.Identifier) bool {
	return name != nil && !inaccessibleOutside(name.Value)
}

// inaccessibleOutside reports a module-internal or private name.
// Rules: rules/foundations/names_scopes_visibility.md — §§ 12.2-12.3.
func inaccessibleOutside(name string) bool {
	return strings.HasPrefix(visibilityBaseName(name), "_")
}
