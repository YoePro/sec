package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// spawnBlockHasValueReturn excludes nested callable definitions and spawn
// bodies from the enclosing child's normal return candidates. Defer returns
// remain invalid under ordinary defer validation; they cannot infer a result.
// Rules: rules/concurrency/spawn.md §§3A(3–6); rules/control-flow/defer.md §3.
func spawnBlockHasValueReturn(body *ast.BlockStatement) bool {
	found := false
	ast.Visit(body, func(node any) bool {
		switch n := node.(type) {
		case *ast.LambdaExpression, *ast.FunctionDeclaration, *ast.SpawnExpression, *ast.DeferStatement, *ast.BlockExpression:
			// A block expression's returns complete that block (grammar.md § 67A(4)).
			return false
		case *ast.ReturnStatement:
			found = found || n.Value != nil && n.BlockTarget.Type == ""
		}
		return true
	})
	return found
}

// voidSpawnCallable supplies the established void return contract to the
// ordinary callable analyzer. This is an analysis-only view: the source keeps
// its SpawnExpression/Body and every expression statement remains a discard.
// With no capture clause, enclosing locals are hidden by lambda validation.
// Rules: rules/concurrency/spawn.md §§3A(2–7),16; rules/declarations/lambda-functions.md §§13–21.
func voidSpawnCallable(expr *ast.SpawnExpression) *ast.LambdaExpression {
	return &ast.LambdaExpression{Token: expr.Token,
		ReturnType: &ast.TypeReference{Token: expr.Token, Name: "void"}, Body: expr.Body}
}

// spawnReturnProbe collects the explicit returns that belong to one spawn
// block's own body (not nested callables or spawns) while that body is
// analyzed without a return contract.
type spawnReturnProbe struct {
	lambda *ast.LambdaExpression
	values []spawnReturnCandidate
	bare   []lexer.Token
}

type spawnReturnCandidate struct {
	typ  Type
	expr ast.Expression
}

// recordSpawnReturnCandidate records a return of the probed spawn body
// instead of checking it against a contract.
// Rules: rules/concurrency/spawn.md §§ 3A(1)-(3).
func (a *Analyzer) recordSpawnReturnCandidate(stmt *ast.ReturnStatement) bool {
	probe := a.spawnReturnProbe
	if probe == nil || a.currentLambdaNode != probe.lambda {
		return false
	}
	if stmt.Value == nil {
		probe.bare = append(probe.bare, stmt.Token)
		return true
	}
	typ, _ := a.inferExpression(stmt.Value)
	probe.values = append(probe.values, spawnReturnCandidate{typ: typ, expr: stmt.Value})
	return true
}

// valueSpawnCallable infers the complete normal result type T of a task or
// thread spawn block from the resolved types of its own value-bearing
// returns and returns the stable analysis-only child callable returning T.
// A typed return fixes T; untyped literals are shaped against it, and when
// every return is an untyped literal its ordinary literal type is T. The
// ordinary callable analysis of the child then checks every return and
// path against T (conflicts, bare returns, missing paths), with no coercion,
// wrapper or union. A return value whose type cannot be resolved leaves the
// contract unresolved, never void.
// Rules: rules/concurrency/spawn.md §§ 3A(1)-(7), 25(5); rules/declarations/lambda-functions.md §§ 5, 35.
func (a *Analyzer) valueSpawnCallable(expr *ast.SpawnExpression) (*ast.LambdaExpression, bool) {
	lambda, cached := a.spawnBlockCallables[expr]
	if !cached {
		lambda = &ast.LambdaExpression{Token: expr.Token, Body: expr.Body}
		a.spawnBlockCallables[expr] = lambda
	}
	delete(a.spawnBlockReturnTypes, lambda)
	errorsBefore := len(a.errors)
	previousProbe := a.spawnReturnProbe
	probe := &spawnReturnProbe{lambda: lambda}
	a.spawnReturnProbe = probe
	a.inferLambdaExpression(lambda)
	a.spawnReturnProbe = previousProbe
	probeErrors := len(a.errors) > errorsBefore
	var result Type
	found, typed := false, false
	var contextual []ast.Expression
	for _, candidate := range probe.values {
		// None, Ok(...), Err(...), Some(...) and empty literals are shaped
		// against T; they never establish it.
		if spawnReturnNeedsContext(candidate.expr) {
			contextual = append(contextual, candidate.expr)
			continue
		}
		if candidate.typ.Kind == InvalidType {
			// Keep the probe's diagnostics: the body is not analyzed again.
			if !probeErrors {
				a.addErrorAtToken(expressionToken(candidate.expr), "cannot infer the result type of this spawn block from %s", candidate.expr.String())
			}
			return nil, false
		}
		literal := isUntypedNumericExpression(candidate.expr)
		if !found || !typed && !literal {
			result, found, typed = candidate.typ, true, !literal
		}
	}
	if !found && len(contextual) != 0 {
		a.errors = a.errors[:errorsBefore]
		a.addErrorAtTokenWithMetadata(expressionToken(contextual[0]), "",
			"Return a value with a resolvable type on some path (for example a typed local), or spawn an explicitly typed lambda whose declared return type supplies the context.",
			"cannot infer the result type of this spawn block from %s", contextual[0].String())
		return nil, false
	}
	a.errors = a.errors[:errorsBefore]
	if !found {
		return voidSpawnCallable(expr), true
	}
	a.spawnBlockReturnTypes[lambda] = result
	return lambda, true
}

// lambdaReturnSubject names the callable whose return contract a diagnostic
// describes: a spawn block's inferred child, or an ordinary lambda.
// Rules: rules/concurrency/spawn.md § 3A(4).
func (a *Analyzer) lambdaReturnSubject() string {
	if _, spawnBlock := a.spawnBlockReturnTypes[a.currentLambdaNode]; spawnBlock && a.currentLambdaNode != nil {
		return "spawn block"
	}
	return "lambda"
}

// spawnReturnNeedsContext reports a returned value whose type comes only from
// an expected type: None, Some(...), Ok(...), Err(...) and empty array literals.
// Rules: rules/concurrency/spawn.md § 3A(3); rules/types/types.md § 17.5.
func spawnReturnNeedsContext(expr ast.Expression) bool {
	switch value := expr.(type) {
	case *ast.Identifier:
		return value.Value == "None"
	case *ast.ArrayLiteral:
		return len(value.Elements) == 0
	case *ast.OkExpression, *ast.ErrExpression:
		return true
	case *ast.CallExpression:
		callee, named := value.Callee.(*ast.Identifier)
		return named && (callee.Value == "Some" || callee.Value == "None")
	}
	return false
}

// ResolvedSpawnResult is the result typing of one spawn expression: the
// execution kind, the child's complete normal result T (inferred from the
// explicit returns of a block, declared for a call or typed callable), the
// raw creation Result and the successful handle.
// Rules: rules/concurrency/spawn.md §§ 2(3), 25(5).
type ResolvedSpawnResult struct {
	Kind     string
	Block    bool
	Inferred bool
	Result   Type
	Raw      Type
	Handle   Type
}

// recordSpawnResult publishes a successfully typed spawn for semantic
// queries; only final analysis publishes.
// Rules: rules/concurrency/spawn.md § 25(5).
func (a *Analyzer) recordSpawnResult(expr *ast.SpawnExpression, raw Type) {
	if a.summaryPass || a.spawnResults == nil {
		return
	}
	kind := expr.Kind
	if kind == "" {
		kind = "task"
	}
	handle := raw.TypeArgs[0]
	a.spawnResults[sourceTokenLocation(expr.Token)] = ResolvedSpawnResult{
		Kind: kind, Block: expr.Body != nil, Inferred: expr.Body != nil,
		Result: semanticSnapshotType(handle.TypeArgs[0]), Raw: semanticSnapshotType(raw), Handle: semanticSnapshotType(handle),
	}
}

// SpawnResultAt returns the result typing of the spawn expression whose
// `spawn` keyword starts at the given source position. Type graphs are detached
// on every query so an editor consumer cannot mutate the cached semantic facts.
// Rules: rules/concurrency/spawn.md § 25(5); rules/tooling/lsp.md — "Hover".
func (a *Analyzer) SpawnResultAt(file string, line, column int) (ResolvedSpawnResult, bool) {
	if a == nil {
		return ResolvedSpawnResult{}, false
	}
	result, ok := a.spawnResults[sourceTokenKey{File: file, Line: line, Column: column}]
	if ok {
		result.Result = semanticSnapshotType(result.Result)
		result.Raw = semanticSnapshotType(result.Raw)
		result.Handle = semanticSnapshotType(result.Handle)
	}
	return result, ok
}
