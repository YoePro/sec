package sema

import (
	"math/big"

	"sec/internal/ast"
)

// arenaPayloadWalker holds query-local closed-helper evidence and recursion
// guards. Its capacity is the caller's known backing, never a callee request.
// Keys reuse the resolved declaration and parameter-domain identities.
// Rules: rules/memory/arena.md — §§84–87,114A(3),(5),(11);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§76,79–81.
type arenaPayloadWalker struct {
	analyzer *Analyzer
	visiting map[sourceTokenKey]bool
	callees  map[arenaDemandParameter]arenaPayloadCondition
}

// closedCall composes a closed, non-generic helper over one Arena-reference
// parameter. Only a simple argument with the caller domain is accepted; no
// evaluation or substitution is invented for argument expressions. A Result
// call must be unwrapped by bodyless try. Boolean conditions additionally
// evaluate the terminal boolean expression, including its effects; truth is not
// guessed from a signature.
// Recursive/open/unavailable targets cannot turn a conservative reservation
// bound into a payload lower-bound witness.
// Rules: rules/memory/arena.md — §§68,85–87,89,114A(3),(5);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §81.
func (w *arenaPayloadWalker) closedCall(call *ast.CallExpression, domain string, capacity *big.Int, protected bool, boolean bool) (arenaPayloadCondition, bool) {
	a := w.analyzer
	resolved, found := a.ResolvedCallTarget(call)
	if !found || (resolved.Kind != ResolvedDirectCall && resolved.Kind != ResolvedStaticMethodCall) || resolved.Arguments != nil || len(call.Arguments) != 1 {
		return arenaPayloadCondition{}, false
	}
	// Static selection must not conceal evaluation of an effectful receiver.
	switch callee := call.Callee.(type) {
	case *ast.Identifier:
	case *ast.MemberExpression:
		if _, simple := callee.Object.(*ast.Identifier); !simple {
			return arenaPayloadCondition{}, false
		}
	default:
		return arenaPayloadCondition{}, false
	}
	fn := resolved.Function
	key := sourceTokenLocation(fn.Token)
	declaration := a.arenaDemandBodies[key]
	if declaration == nil || declaration.Body == nil || fn.Extern || len(fn.GenericParameters) != 0 || fn.InstantiationIdentity != "" || len(declaration.Parameters) != 1 || w.visiting[key] {
		return arenaPayloadCondition{}, false
	}
	argument := call.Arguments[0]
	if a.resolvedArenaArgumentDomain(argument) != domain {
		return arenaPayloadCondition{}, false
	}
	simple := argument
	if reference, ok := simple.(*ast.RefExpression); ok {
		simple = reference.Value
	}
	if _, ok := simple.(*ast.Identifier); !ok {
		return arenaPayloadCondition{}, false
	}
	result := fn.ReturnType
	returnsResult := result.Kind == ResultType && len(result.TypeArgs) == 2
	success := result
	if returnsResult {
		success = result.TypeArgs[0]
	}
	expected := VoidType
	if boolean {
		expected = BoolType
	}
	if success.Kind != expected || returnsResult && !protected {
		return arenaPayloadCondition{}, false
	}
	binding, found := a.ResolvedBindingOf(declaration.Parameters[0].Name)
	if !found || !isArenaReferenceType(binding.Type) {
		return arenaPayloadCondition{}, false
	}
	parameterDomain := arenaArgumentDomain(binding.Type)
	if parameterDomain == "" {
		return arenaPayloadCondition{}, false
	}
	cacheKey := arenaDemandParameter{Declaration: key, Domain: parameterDomain}
	if cached, ok := w.callees[cacheKey]; ok {
		return cached, true
	}
	w.visiting[key] = true
	defer delete(w.visiting, key)
	flow, known := w.payloadCallableBlock(declaration.Body, returnsResult, boolean, parameterDomain, capacity)
	if !known || flow.continuing != nil && (returnsResult || boolean) {
		return arenaPayloadCondition{}, false
	}
	if flow.continuing != nil {
		implicit := arenaPayloadCondition{windows: *flow.continuing}
		flow.returned = alternativeArenaPayloadReturns(flow.returned, &implicit)
	}
	if flow.returned == nil {
		return arenaPayloadCondition{}, false
	}
	summary := *flow.returned
	w.callees[cacheKey] = summary
	return summary, true
}

// payloadReturn composes terminal success effects for ordinary/Ok returns and
// direct Result or bodyless return-try forwarding. Only caller success continues
// beyond the helper; forwarded failure contributes no later caller allocation.
// Local handlers, carrier transforms and unavailable/recursive targets remain
// proof boundaries. The enclosing closedCall keeps its recursion guard active.
// Rules: rules/errors/errorhandling.md — §§5,26;
// rules/memory/arena.md — §§82–87,114A(3),(5); P19 §§79–81.
func (w *arenaPayloadWalker) payloadReturn(statement *ast.ReturnStatement, result, boolean bool, domain string, capacity *big.Int) (arenaPayloadCondition, bool) {
	if result {
		expression := statement.Value
		if attempt, ok := expression.(*ast.TryExpression); ok {
			if len(attempt.Handlers) != 0 {
				return arenaPayloadCondition{}, false
			}
			expression = attempt.Expression
		}
		if call, ok := expression.(*ast.CallExpression); ok {
			return w.closedCall(call, domain, capacity, true, boolean)
		}
	}
	value, valid := arenaPayloadReturnValue(statement, result)
	if !valid {
		return arenaPayloadCondition{}, false
	}
	if boolean {
		return w.payloadCondition(value, domain, capacity)
	}
	return arenaPayloadCondition{windows: emptyArenaPayloadWindows()}, value == nil
}

// arenaPayloadReturnValue extracts only a terminal ordinary return or canonical
// Ok payload. Error returns, pack results and alternate exits are not inferred.
// Rules: rules/errors/errorhandling.md — §§15–16; P19 §§79–81.
func arenaPayloadReturnValue(statement *ast.ReturnStatement, result bool) (ast.Expression, bool) {
	if !result {
		return statement.Value, true
	}
	success, ok := statement.Value.(*ast.OkExpression)
	if !ok {
		return nil, false
	}
	if len(success.Arguments) > 1 {
		return nil, false
	}
	if success.Value != nil {
		return success.Value, true
	}
	if len(success.Arguments) == 1 {
		return success.Arguments[0], true
	}
	return nil, true
}
