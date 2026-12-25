package sema

import (
	"strings"

	"sec/internal/ast"
)

// reportNoMatchingOverload reports a call that no overload of its arity
// accepts. A single candidate keeps its more precise argument diagnostic, and
// so does a contextual argument, whose payload mismatch has its own report.
//
// Rules:
//   - rules/declarations/functions.md — §§ 18, 19, 44
func (a *Analyzer) reportNoMatchingOverload(expr *ast.CallExpression, name string, candidates []Function, args []ast.Expression, argTypes []Type, receiver methodReceiverInfo, isMethodCall bool) bool {
	if len(candidates) < 2 {
		return false
	}
	actual := make([]string, len(argTypes))
	for index, typ := range argTypes {
		if typ.Kind == InvalidType || a.deferredContextualArguments[args[index]] {
			return false
		}
		actual[index] = typeDisplayName(typ)
	}
	signatures := make([]string, len(candidates))
	for index, candidate := range candidates {
		if isMethodCall {
			candidate = a.instantiateGenericImplMethod(candidate, receiver)
		}
		signatures[index] = overloadSignature(name, candidate)
	}
	a.addErrorAtTokenWithMetadata(expr.Token, "",
		"The arguments are ("+strings.Join(actual, ", ")+"). The candidates are "+strings.Join(signatures, "; ")+".",
		"no matching overload for %s", name)
	return true
}

// overloadSignature spells the parameters a call has to satisfy.
// Rules: rules/declarations/functions.md — §§ 4, 18.
func overloadSignature(name string, function Function) string {
	parameters := make([]string, len(function.Parameters))
	for index, parameter := range function.Parameters {
		spelling := typeDisplayName(parameter.Type)
		if parameter.Variadic {
			spelling = "..." + spelling
		}
		if parameter.Consuming {
			spelling = "->" + parameter.Name + ": " + spelling
		}
		parameters[index] = spelling
	}
	return name + "(" + strings.Join(parameters, ", ") + ")"
}
