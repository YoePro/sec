package main

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// interfaceViewHover describes the borrowed view an argument becomes: of a
// concrete object, or of a view as one of its parent interfaces. It reads the
// selected callable and the argument's type only.
// Rules: rules/declarations/interfaces.md — §§ 7.1, 7.2(1), (7); rules/tooling/lsp.md — "Hover".
func interfaceViewHover(program *ast.Program, analyzer *sema.Analyzer, token lexer.Token) string {
	if program == nil || analyzer == nil {
		return ""
	}
	for _, expression := range astExpressionsInProgram(program) {
		call, ok := expression.(*ast.CallExpression)
		if !ok {
			continue
		}
		for index, argument := range call.Arguments {
			if borrowed, ok := argument.(*ast.RefExpression); ok {
				argument = borrowed.Value
			}
			name, ok := argument.(*ast.Identifier)
			if !ok || !sameSourceToken(name.Token, token) {
				continue
			}
			target, resolved := analyzer.ResolvedCallTarget(call)
			source, typed := analyzer.TypeOf(name)
			if !resolved || !typed || index >= len(target.Function.Parameters) {
				return ""
			}
			return interfaceViewText(source, target.Function.Parameters[index].Type)
		}
	}
	return ""
}

// interfaceViewText names the view a parameter type makes of an argument type,
// or nothing when the argument passes unchanged.
// Rules: rules/declarations/interfaces.md — §§ 7.1, 7.2(1), (7).
func interfaceViewText(source, parameter sema.Type) string {
	if parameter.Kind != sema.ReferenceType || parameter.Element == nil || parameter.Element.Kind != sema.InterfaceType {
		return ""
	}
	if source.Kind == sema.ReferenceType && source.Element != nil {
		source = *source.Element
	}
	object, view := lspTypeName(source), lspTypeName(*parameter.Element)
	switch {
	case source.Kind == sema.GenericType || object == view:
		return ""
	case source.Kind == sema.InterfaceType:
		return fmt.Sprintf("\n\n**Borrowed interface view**\n\n- passed on as a view of the parent interface `%s`: the same object and borrow, with the parent's requirements", view)
	}
	return fmt.Sprintf("\n\n**Borrowed interface view**\n\n- `%s` is passed as `%s`: a reference to this object and the dispatch table of `impl %s implements %s`\n- the object is neither copied nor moved, and nothing is allocated", object, lspTypeName(parameter), object, view)
}
