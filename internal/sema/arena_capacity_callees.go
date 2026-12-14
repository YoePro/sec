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
	callees  map[arenaDemandParameter]arenaPayloadWindows
}

// closedCall composes a closed, non-generic helper over one Arena-reference
// parameter. Only a simple argument with the caller domain is accepted; no
// evaluation or substitution is invented for argument expressions. A Result
// call must be unwrapped by bodyless try. Recursive/open/unavailable targets
// cannot turn a conservative reservation bound into an exact payload witness.
// Rules: rules/memory/arena.md — §§68,85–87,89,114A(3),(5);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §81.
func (w *arenaPayloadWalker) closedCall(call *ast.CallExpression, domain string, capacity *big.Int, protected bool) (arenaPayloadWindows, bool) {
	a := w.analyzer
	resolved, found := a.ResolvedCallTarget(call)
	if !found || (resolved.Kind != ResolvedDirectCall && resolved.Kind != ResolvedStaticMethodCall) || resolved.Arguments != nil || len(call.Arguments) != 1 {
		return arenaPayloadWindows{}, false
	}
	// Static selection must not conceal evaluation of an effectful receiver.
	switch callee := call.Callee.(type) {
	case *ast.Identifier:
	case *ast.MemberExpression:
		if _, simple := callee.Object.(*ast.Identifier); !simple {
			return arenaPayloadWindows{}, false
		}
	default:
		return arenaPayloadWindows{}, false
	}
	fn := resolved.Function
	key := sourceTokenLocation(fn.Token)
	declaration := a.arenaDemandBodies[key]
	if declaration == nil || declaration.Body == nil || fn.Extern || len(fn.GenericParameters) != 0 || fn.InstantiationIdentity != "" || len(declaration.Parameters) != 1 || w.visiting[key] {
		return arenaPayloadWindows{}, false
	}
	argument := call.Arguments[0]
	if arenaArgumentDomain(a.expressionTypes[argument]) != domain {
		return arenaPayloadWindows{}, false
	}
	simple := argument
	if reference, ok := simple.(*ast.RefExpression); ok {
		simple = reference.Value
	}
	if _, ok := simple.(*ast.Identifier); !ok {
		return arenaPayloadWindows{}, false
	}
	result := fn.ReturnType
	returnsResult := result.Kind == ResultType && len(result.TypeArgs) == 2 && result.TypeArgs[0].Kind == VoidType
	if result.Kind != VoidType && (!returnsResult || !protected) {
		return arenaPayloadWindows{}, false
	}
	binding, found := a.ResolvedBindingOf(declaration.Parameters[0].Name)
	if !found || !isArenaReferenceType(binding.Type) {
		return arenaPayloadWindows{}, false
	}
	parameterDomain := arenaArgumentDomain(binding.Type)
	if parameterDomain == "" {
		return arenaPayloadWindows{}, false
	}
	cacheKey := arenaDemandParameter{Declaration: key, Domain: parameterDomain}
	if cached, ok := w.callees[cacheKey]; ok {
		return cached, true
	}
	w.visiting[key] = true
	defer delete(w.visiting, key)
	windows := emptyArenaPayloadWindows()
	returned := false
	for index, statement := range declaration.Body.Statements {
		if terminal, ok := statement.(*ast.ReturnStatement); ok {
			// A terminal Ok() or void return contributes no work. All other
			// returns (including early exits inside a loop) stop refinement.
			if index != len(declaration.Body.Statements)-1 || terminal.BlockTarget.Line != 0 {
				return arenaPayloadWindows{}, false
			}
			if returnsResult {
				success, ok := terminal.Value.(*ast.OkExpression)
				if !ok || success.Value != nil || len(success.Arguments) != 0 {
					return arenaPayloadWindows{}, false
				}
			} else if terminal.Value != nil {
				return arenaPayloadWindows{}, false
			}
			returned = true
			continue
		}
		next, known := w.exactArenaPayloadStatement(statement, parameterDomain, capacity)
		if !known {
			return arenaPayloadWindows{}, false
		}
		windows = joinArenaPayloadWindows(windows, next)
	}
	if returnsResult && !returned {
		return arenaPayloadWindows{}, false
	}
	w.callees[cacheKey] = windows
	return windows, true
}
