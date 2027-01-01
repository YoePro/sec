package sema

import (
	"fmt"
	"reflect"

	"sec/internal/ast"
)

// The facts lowering needs to treat a lambda body as a function and a call
// through a function value as a call of a known signature. Nothing here infers
// or resolves; every accessor reads what the analysis recorded.

// lambdaParameter states a lambda parameter as an ordinary function parameter.
// Rules: rules/declarations/lambda-functions.md — § 4;
// rules/declarations/functions.md — § 9.
func lambdaParameter(parameter *ast.Parameter, typ Type) FunctionParameter {
	return FunctionParameter{
		Name: parameter.Name.Value, Type: typ, Token: parameter.Name.Token,
		Ref:        typ.Kind == ReferenceType,
		MutableRef: typ.Kind == ReferenceType && typ.ReferenceMutable,
		Consuming:  parameter.Consuming, Variadic: parameter.Variadic,
	}
}

// ResolvedLambdaFunctionOf states a lambda body as a function of its own: its
// signature, and the call-graph node every summary of the body is filed under.
// It reports false for a lambda Sema did not accept.
// Rules: rules/declarations/lambda-functions.md — §§ 3–5, 44;
// rules/analysis/call_graph.md — "Callable node identity".
func (a *Analyzer) ResolvedLambdaFunctionOf(lambda *ast.LambdaExpression) (Function, bool) {
	if a == nil || lambda == nil {
		return Function{}, false
	}
	identity, known := a.resolvedCallableIdentities[lambda]
	typ, typed := a.expressionTypes[lambda]
	if !known || !typed || typ.Kind != FunctionType || typ.FunctionReturnType == nil || len(typ.FunctionParameterTypes) != len(lambda.Parameters) {
		return Function{}, false
	}
	node, known := a.callGraph.Node(CallableID(identity.Body))
	if !known {
		return Function{}, false
	}
	function := Function{
		Name: fmt.Sprintf("lambda@%d:%d", lambda.Token.Line, lambda.Token.Column), Module: node.Module, Token: lambda.Token,
		ReturnType: *typ.FunctionReturnType, Static: true, Lambda: node.ID,
	}
	for index, parameter := range lambda.Parameters {
		function.Parameters = append(function.Parameters, lambdaParameter(parameter, typ.FunctionParameterTypes[index]))
	}
	return function, true
}

// NamedFunctionValueOf returns the function a function name in value position
// was resolved to.
// Rules: rules/declarations/lambda-functions.md — § 12;
// rules/declarations/functions.md — § 25.
func (a *Analyzer) NamedFunctionValueOf(expr ast.Expression) (Function, bool) {
	if a == nil || expr == nil {
		return Function{}, false
	}
	function, ok := a.namedFunctionTargets[expr]
	return function, ok
}

// FunctionValueCallOf returns the callable type a call goes through. It
// reports false for a call that selected a declaration.
// Rules: rules/declarations/lambda-functions.md — §§ 7–8;
// rules/compiler/semantic_ir.md — § 62(1)–(2).
func (a *Analyzer) FunctionValueCallOf(call *ast.CallExpression) (Type, bool) {
	if a == nil || call == nil {
		return Type{}, false
	}
	if _, declared := a.ResolvedCallTarget(call); declared {
		return Type{}, false
	}
	typ, ok := a.ResolvedTypeOf(call.Callee)
	if ok && typ.Kind == ReferenceType && typ.Element != nil {
		typ = *typ.Element
	}
	return typ, ok && typ.Kind == FunctionType && typ.FunctionReturnType != nil
}

// CallableSignatureOf states a callable type as a bodiless function: its
// parameters and result, and that the target may reset every mutable Arena it
// is lent.
// Rules: rules/declarations/lambda-functions.md — §§ 7, 11;
// rules/memory/arena.md — §§ 44, 132(7).
func CallableSignatureOf(typ Type) Function {
	function := callableParameterFunction(typ, &ast.CallExpression{Callee: &ast.Identifier{Value: "function value"}})
	function.Static = true
	function.ArenaParameterResets = mutableArenaParameterIndexes(function)
	return function
}

// LambdaChangesCapture reports whether calls of a lambda may change the value
// it captured under name, so that one call sees what an earlier one stored.
// Rules: rules/declarations/lambda-functions.md — §§ 18, 27.
func (a *Analyzer) LambdaChangesCapture(lambda *ast.LambdaExpression, name string) bool {
	if a == nil || lambda == nil {
		return true
	}
	// A shared callable never changes its environment (§§ 9, 18).
	if typ, typed := a.expressionTypes[lambda]; typed && normalizedCallableCapability(typ.FunctionCapability) == CallableShared {
		return false
	}
	return a.changesCapture(lambda.Body, name)
}

// LambdaRebindsCapture reports whether the body of a lambda assigns the whole
// binding it captured under name. A write through a captured reference, slice or
// view changes its referent and leaves the capture itself alone.
// Rules: rules/declarations/lambda-functions.md — §§ 18-20;
// rules/analysis/closure_analysis.md — § 10.
func (a *Analyzer) LambdaRebindsCapture(lambda *ast.LambdaExpression, name string) bool {
	if a == nil || lambda == nil {
		return true
	}
	rebinds := false
	walkASTValue(reflect.ValueOf(lambda.Body), func(node any) {
		if assignment, ok := node.(*ast.AssignmentStatement); ok && assignment != nil {
			target, whole := assignment.Target.(*ast.Identifier)
			rebinds = rebinds || whole && target != nil && target.Value == name
		}
	})
	return rebinds
}
