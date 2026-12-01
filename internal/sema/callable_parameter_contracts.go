package sema

import (
	"fmt"
	"strings"

	"sec/internal/ast"
)

// FunctionParameterIsConsuming reads a callable's parameter contract without
// confusing environment consumption with transfer of an argument. Missing
// entries represent ordinary value modes; trailing native pack elements never
// have a forced-consuming parameter contract.
// Rules: rules/declarations/lambda-functions.md — §§7,8,11;
// rules/declarations/functions.md — §§9,28,36.
func FunctionParameterIsConsuming(typ Type, index int) bool {
	return index >= 0 && index < len(typ.FunctionParameterTypes) && index < len(typ.FunctionParameterConsuming) && typ.FunctionParameterConsuming[index]
}

// sameCallableParameterModes compares invocation shape independently of
// substituted types, execution requirements and environment capability.
// Rules: rules/declarations/lambda-functions.md — §11.
func sameCallableParameterModes(left, right Type) bool {
	if left.FunctionVariadic != right.FunctionVariadic || len(left.FunctionParameterTypes) != len(right.FunctionParameterTypes) {
		return false
	}
	for i := range left.FunctionParameterTypes {
		if FunctionParameterIsConsuming(left, i) != FunctionParameterIsConsuming(right, i) {
			return false
		}
	}
	return true
}

// callableParameterFunction projects a resolved function-value signature into
// the same parameter contract consumed by named-call ownership, borrow and
// spread validators. It creates no declaration, target or call-graph edge.
// Rules: rules/declarations/functions.md — §§9,13,28,37;
// rules/declarations/lambda-functions.md — §§4,11,30.
func callableParameterFunction(typ Type, call *ast.CallExpression) Function {
	function := Function{Name: call.Callee.String(), ReturnType: functionReturnType(typ), Token: expressionToken(call.Callee)}
	if typ.DeclarationToken.Line > 0 {
		function.Token = typ.DeclarationToken
	}
	for i, parameter := range typ.FunctionParameterTypes {
		function.Parameters = append(function.Parameters, FunctionParameter{
			Name: fmt.Sprintf("argument%d", i+1), Type: parameter, Token: function.Token,
			Ref: parameter.Kind == ReferenceType, MutableRef: parameter.Kind == ReferenceType && parameter.ReferenceMutable,
			Consuming: FunctionParameterIsConsuming(typ, i), Variadic: typ.FunctionVariadic && i == len(typ.FunctionParameterTypes)-1,
		})
	}
	return function
}

// callableTypeDisplayName includes forced argument modes separately from the
// callable's capability prefix and native trailing pack shape.
// Rules: rules/declarations/lambda-functions.md — §§7,8,11;
// rules/tooling/lsp.md — Hover, Signature help.
func callableTypeDisplayName(typ Type) string {
	parameters := make([]string, len(typ.FunctionParameterTypes))
	for i, parameter := range typ.FunctionParameterTypes {
		prefix := ""
		if FunctionParameterIsConsuming(typ, i) {
			prefix = "-> "
		}
		if typ.FunctionVariadic && i == len(parameters)-1 {
			prefix = "..."
		}
		parameters[i] = prefix + typeDisplayName(parameter)
	}
	prefix := ""
	switch normalizedCallableCapability(typ.FunctionCapability) {
	case CallableMutable:
		prefix = "mut "
	case CallableConsuming:
		prefix = "-> "
	}
	return prefix + "fn(" + strings.Join(parameters, ", ") + ") " + typeDisplayName(functionReturnType(typ))
}

// callableFieldCallee recognizes a stored function value only after ordinary
// method resolution has found no candidate. Its ordinary member read still
// validates visibility, availability and the canonical field Place.
// Rules: rules/declarations/lambda-functions.md — §§11,36;
// rules/declarations/struct.md — Stored fields, Member access.
func (a *Analyzer) callableFieldCallee(expression ast.Expression) (Type, bool) {
	member, ok := expression.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return Type{}, false
	}
	receiver, known := a.expressionTypes[member.Object]
	if !known {
		return Type{}, false
	}
	for _, field := range dereferenceType(receiver).Fields {
		if field.Name == member.Property.Value && field.Type.Kind == FunctionType {
			typ, _ := a.inferExpression(member)
			return typ, true
		}
	}
	return Type{}, false
}
