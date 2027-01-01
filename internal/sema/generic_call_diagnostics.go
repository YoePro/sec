package sema

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// uninferredGenericCall is one generic candidate whose parameters a call did
// not fix, with the argument types it was given.
type uninferredGenericCall struct {
	function  Function
	arguments []Type
}

// reportUninferredGenericCall names the argument or the type parameter a call
// leaves open: a None or an empty literal that has a type only from context,
// two arguments that disagree, or a parameter nothing mentions. Several generic
// overloads have no single parameter to name.
// Rules: rules/declarations/functions.md — § 38A(4)(2), (10)(1);
// rules/declarations/generics.md — §§ 14, 18, 35.
func (a *Analyzer) reportUninferredGenericCall(call *ast.CallExpression, name string, candidates []uninferredGenericCall) {
	parameter, reason, token := "", "", call.Token
	if len(candidates) == 1 {
		parameter, reason = a.openGenericParameter(call, candidates[0])
	}
	help := fmt.Sprintf("Write the type at the call, as in `%s[Type](...)`, or use the result where its type is declared.", name)
	for index, argument := range call.Arguments {
		untyped := a.isBareNoneArgument(argument)
		if literal, ok := argument.(*ast.ArrayLiteral); ok {
			untyped = len(literal.Elements) == 0
		}
		if untyped {
			token = expressionToken(argument)
			reason = fmt.Sprintf("argument %d, %s, has no concrete type of its own", index+1, argument.String())
			help = "Bind the value to a name with a declared type and pass that name."
			break
		}
	}
	message := "cannot infer generic arguments for " + name
	if parameter != "" {
		message = fmt.Sprintf("cannot infer generic parameter %s for %s", parameter, name)
	}
	if reason != "" {
		message += ": " + reason
	}
	a.addErrorAtTokenWithMetadata(token, "", help, "%s", message)
}

// openGenericParameter finds the first type parameter of a candidate that the
// explicit arguments and the call arguments leave open, and why.
// Rules: rules/declarations/generics.md — §§ 18–20.
func (a *Analyzer) openGenericParameter(call *ast.CallExpression, candidate uninferredGenericCall) (string, string) {
	function := candidate.function
	if function.GenericTypePack != "" || len(call.GenericArguments) > len(function.GenericParameters) {
		return "", ""
	}
	substitution := genericInferenceBindings(function)
	for index, reference := range call.GenericArguments {
		typ, ok := a.resolveType(reference)
		if !ok {
			return "", ""
		}
		substitution[function.GenericParameters[index]] = typ
	}
	for index, argument := range candidate.arguments {
		parameter, ok := functionParameterForArgument(function, index)
		if !ok {
			return "", ""
		}
		if isDeferredContextualPlaceholder(argument) {
			continue
		}
		argument = a.conformingViewArgument(parameter.Type, argument, substitution)
		alone := map[string]Type{}
		if !inferGenericArgumentSubstitution(parameter.Type, argument, alone) {
			reason := fmt.Sprintf("argument %d has type %s, which is not of the form %s", index+1, typeDisplayName(argument), typeDisplayName(parameter.Type))
			for _, name := range function.GenericParameters {
				if _, known := substitution[name]; !known && typeMentionsParameterName(parameter.Type, name) {
					return name, reason
				}
			}
			return "", reason
		}
		for _, name := range function.GenericParameters {
			found, gives := alone[name]
			earlier, known := substitution[name]
			if gives && known && !sameConcreteType(found, earlier) {
				return name, fmt.Sprintf("argument %d gives %s, but it is already %s", index+1, typeDisplayName(found), typeDisplayName(earlier))
			}
			if gives {
				substitution[name] = found
			}
		}
	}
	for _, name := range function.GenericParameters {
		if _, known := substitution[name]; !known {
			return name, ""
		}
	}
	return "", ""
}

// typeMentionsParameterName reports whether a type pattern uses one type
// parameter, which a substitution of that parameter alone changes.
// Rules: rules/declarations/generics.md — § 18.
func typeMentionsParameterName(pattern Type, name string) bool {
	return !sameConcreteType(pattern, substituteGenericType(pattern, map[string]Type{name: {Name: "void", Kind: VoidType}}))
}

// genericOperand returns the type parameter an operand is a value of, directly
// or through a reference.
// Rules: rules/declarations/generics.md — § 15.
func genericOperand(operands ...Type) (string, bool) {
	for _, operand := range operands {
		if operand = dereferenceType(operand); operand.Kind == GenericType {
			return operand.Name, true
		}
	}
	return "", false
}

// unguaranteedCapabilityHelp says how a generic declaration gains an operation
// its type parameter does not promise.
// Rules: rules/declarations/generics.md — §§ 11, 15, 35.
func unguaranteedCapabilityHelp(parameter string) string {
	return fmt.Sprintf("A generic body may use only what every type given for %s has. Declare the operation in an interface and require it, as in `[%s: Interface]`.", parameter, parameter)
}

// reportUnguaranteedMember reports a call of a member that no constraint of the
// receiver's type parameter declares.
// Rules: rules/declarations/generics.md — §§ 15, 35.
func (a *Analyzer) reportUnguaranteedMember(token lexer.Token, callee ast.Expression) bool {
	member, ok := callee.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return false
	}
	parameter := ""
	if name, plain := member.Object.(*ast.Identifier); plain {
		if symbol, bound := a.symbols.lookup(name.Value); bound {
			parameter, _ = genericOperand(symbol.Type)
		} else if typ, generic := a.genericTypes[name.Value]; generic && typ.Kind == GenericType {
			parameter = name.Value
		}
	} else if typ, known := a.expressionTypes[member.Object]; known {
		parameter, _ = genericOperand(typ)
	}
	if parameter == "" {
		return false
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.UnknownCallTarget, unguaranteedCapabilityHelp(parameter),
		"generic operation requires capability not guaranteed for %s: no constraint declares %s", parameter, member.Property.Value)
	return true
}
