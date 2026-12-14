package sema

import (
	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// reportUnusedGenericParameters rejects a generic parameter of a function or
// method with a body that occurs nowhere in its declaration: not in a
// parameter or result type, another parameter's constraint, nor anywhere in
// the body (S3106, owner decision 2026-12-09). A generic parameter of a
// nominal type (struct, union, enum, interface, named type) is never
// reported: it contributes to canonical identity even as a phantom. Methods
// of an impl that implements interfaces are exempt (the requirement fixes
// the signature, § 22(7)); extern declarations have no body, and a generic
// `main` belongs to the program-entry contract (§ 22(2)). Only user
// sources are reported.
// Rules: rules/tooling/diagnostics.md — §§ 22(2), 22(5a), 22(7); rules/declarations/generics.md — phantom parameters; rules/compiler/monomorphization.md — § 4.3.
func (a *Analyzer) reportUnusedGenericParameters(program *ast.Program) {
	for _, statement := range program.Statements {
		switch statement := statement.(type) {
		case *ast.FunctionDeclaration:
			// A generic entry point is diagnosed by the program-entry contract.
			if statement != nil && statement.Name != nil && statement.Name.Value == "main" {
				continue
			}
			a.reportUnusedGenericsOf(statement)
		case *ast.ImplStatement:
			if statement == nil || len(statement.Implements) != 0 {
				continue
			}
			for _, member := range statement.Members {
				if function, ok := member.(*ast.FunctionDeclaration); ok {
					a.reportUnusedGenericsOf(function)
				}
			}
		}
	}
}

// reportUnusedGenericsOf checks one function body for mandatory unused generic diagnostics and exemptions.
// Rules: rules/tooling/diagnostics.md §§22(2),22(5a),22(7); rules/declarations/generics.md — phantom parameters.
func (a *Analyzer) reportUnusedGenericsOf(function *ast.FunctionDeclaration) {
	if function == nil || function.Body == nil || function.Extern || len(function.GenericParameters) == 0 || function.Name == nil {
		return
	}
	for _, generic := range function.GenericParameters {
		if generic == nil || generic.Name == nil || !a.userSource(generic.Name.Token) {
			continue
		}
		declaration := sourceTokenLocation(generic.Name.Token)
		used := false
		walk.Tokens(function, func(token lexer.Token) {
			if token.Line > 0 && token.Lexeme == generic.Name.Value && sourceTokenLocation(token) != declaration {
				used = true
			}
		})
		if used {
			continue
		}
		a.addErrorAtTokenWithMetadata(generic.Name.Token, diagnostics.UnusedGenericParameter,
			"Remove `"+generic.Name.Value+"` from the generic parameter list, or use it in the signature or body.",
			"generic parameter %s of %s is never used", generic.Name.Value, function.Name.Value)
	}
}
