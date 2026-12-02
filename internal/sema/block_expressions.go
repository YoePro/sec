package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// blockExpressionFrame is one active block expression result boundary: the
// result type established by its first value return (or supplied by the
// expected type), and the complete flow state captured at every return that
// completes it, which together form the state of the expression's
// continuation.
type blockExpressionFrame struct {
	open     lexer.Token
	end      lexer.Token
	expected *Type
	result   Type
	resolved bool
	edges    []loopEdgeState
	// pending holds the channel checks of unhandled tries reached before
	// any return established the block's result type; they run once the
	// body is analyzed (grammar.md § 67A(4)–(5)).
	pending   []pendingBlockTry
	replaying bool
	// cleanupEntry is the cleanup scope enclosing the block: a result
	// edge leaves every scope inside it.
	cleanupEntry CleanupScopeID
}

// pendingBlockTry is one deferred channel check with the cleanup scope and
// handler depth of its try.
type pendingBlockTry struct {
	check        func()
	cleanupScope CleanupScopeID
	handlerDepth int
}

// inferBlockExpression analyzes a Sec 0.1.1 block expression. Its body is an
// ordinary lexical scope evaluated synchronously in the enclosing callable
// (all effects and context requirements stay there); its value comes only
// from explicit value returns that complete it. Every continuing path must
// return a compatible value, so a final expression or reachable fallthrough
// is an error. After the body, the continuation's flow state is the join of
// the states at its returns: an outer Place moved on any returning path is
// unavailable afterwards, definite assignment is the intersection, and
// borrows held by the block's own bindings end with the block.
//
// An unhandled bodyless try or fallible assignment in the body propagates
// through the block result's Result/Option channel, never past it: the
// channel is the block's expected type or the result an earlier return
// established, or else the result its later returns establish (the check is
// deferred to the end of the body), and without one the try is an error. A legal break or
// continue leaving the block keeps its ordinary loop target, records its
// cleanup jump and supplies no result; only the block's returns form its
// continuation. Inside defer, the block's channel is local to the deferred
// body, so the defer restrictions on other transfers are unchanged.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(1)–(6)
//   - rules/corrections/applied/grammar-block-expressions-MD-157-correction-2026-11-30-20261130.md — §§ 4–6
func (a *Analyzer) inferBlockExpression(expr *ast.BlockExpression) (Type, expressionValue) {
	display := expressionValue{Display: expr.String()}
	if expr.Body == nil {
		return Type{Kind: InvalidType}, display
	}
	frame := &blockExpressionFrame{open: expr.Open, end: expr.Body.EndToken, cleanupEntry: a.currentCleanupScope}
	if expected, ok := a.expectedExpressionTypes[expr]; ok && expected.Kind != InvalidType {
		frame.expected = &expected
	}

	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousUnsafe := a.inUnsafe
	previousReachable := a.callGraphPathReachable
	previousReturn := a.currentFunctionReturn
	// grammar.md § 67A(5), errorhandling.md § 12 amendment: a bodyless try
	// in the body propagates through this block's result channel only.
	a.currentFunctionReturn = Type{Kind: InvalidType}
	if frame.expected != nil {
		a.currentFunctionReturn = *frame.expected
	}
	a.symbols = previousSymbols.child()
	a.constInts = copyConstInts(previousConstInts)
	a.assigned = copyAssigned(previousAssigned)
	unsafeBlock := expr.Unsafe.Type != ""
	if unsafeBlock {
		a.enterUnsafeContext(&ast.UnsafeStatement{Token: expr.Unsafe, Body: expr.Body})
		a.inUnsafe = true
	}
	a.blockExpressionFrames = append(a.blockExpressionFrames, frame)

	a.analyzeBlockStatements(expr.Body)
	a.replayPendingBlockTries(frame)

	a.blockExpressionFrames = a.blockExpressionFrames[:len(a.blockExpressionFrames)-1]
	if unsafeBlock {
		a.leaveUnsafeContext()
	}
	fallsThrough := a.blockCanFallThrough(expr.Body)
	a.symbols = previousSymbols
	a.restoreConstInts(previousConstInts)
	a.inUnsafe = previousUnsafe
	a.callGraphPathReachable = previousReachable
	a.currentFunctionReturn = previousReturn

	if fallsThrough {
		a.addErrorAtToken(expr.Body.EndToken,
			"block expression can reach its end without returning a value; every continuing path must end with an explicit return, and a final expression is not a result")
	}
	if len(frame.edges) == 0 {
		a.assigned = previousAssigned
		if !fallsThrough && !frame.resolved {
			if frame.expected != nil {
				// Every path leaves through break, continue or a panic:
				// the block never completes, and its context supplies
				// the type of the unreachable result (§ 67A(5)).
				return *frame.expected, display
			}
			a.addErrorAtToken(expr.Token, "block expression has no path that returns a value, so its result type cannot be inferred")
		}
		return Type{Kind: InvalidType}, display
	}
	a.applyBlockExpressionContinuation(frame, previousAssigned)
	if !frame.resolved {
		return Type{Kind: InvalidType}, display
	}
	return frame.result, display
}

// deferTryToBlockChannel defers the channel check of an unhandled try in a
// block expression whose result type no return or binding has established
// yet: the block's later explicit returns decide the channel (grammar.md
// § 67A(4)), so the check runs once with that type after the body, in the
// try's own cleanup scope, without analyzing the body twice. It reports
// whether the check was deferred.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4)–(5)
//   - rules/errors/errorhandling.md — § 12 amendment (block expressions)
func (a *Analyzer) deferTryToBlockChannel(check func()) bool {
	if !a.insideBlockExpressionBody() || a.currentFunctionReturn.Kind != InvalidType {
		return false
	}
	frame := a.blockExpressionFrames[len(a.blockExpressionFrames)-1]
	if frame.replaying || frame.resolved || frame.expected != nil {
		return false
	}
	frame.pending = append(frame.pending, pendingBlockTry{check: check, cleanupScope: a.currentCleanupScope, handlerDepth: a.tryHandlerDepth})
	return true
}

// replayPendingBlockTries runs the deferred channel checks against the
// block's established result type, or reports that none exists.
// Rules: rules/foundations/grammar.md — § 67A(4)–(5).
func (a *Analyzer) replayPendingBlockTries(frame *blockExpressionFrame) {
	if len(frame.pending) == 0 {
		return
	}
	previousReturn, previousScope, previousDepth := a.currentFunctionReturn, a.currentCleanupScope, a.tryHandlerDepth
	a.currentFunctionReturn = Type{Kind: InvalidType}
	if frame.resolved {
		a.currentFunctionReturn = frame.result
	}
	frame.replaying = true
	for _, pending := range frame.pending {
		a.currentCleanupScope, a.tryHandlerDepth = pending.cleanupScope, pending.handlerDepth
		pending.check()
	}
	frame.replaying = false
	a.currentFunctionReturn, a.currentCleanupScope, a.tryHandlerDepth = previousReturn, previousScope, previousDepth
}

// applyBlockExpressionContinuation sets the flow state after the block to
// the join of its return edges and ends what the block's own bindings held.
// Rules: rules/foundations/grammar.md — § 67A(5)–(6).
func (a *Analyzer) applyBlockExpressionContinuation(frame *blockExpressionFrame, previousAssigned map[string]bool) {
	moved := map[string]lexer.Token{}
	reasons := placeAvailabilityStates{}
	closed := []map[string]lexer.Token{}
	borrows := []map[string][]borrowRecord{}
	origins := []map[string]localReferenceOrigin{}
	generations := copyArenaGenerations(a.arenaGenerations)
	assigned := map[string]bool{}
	for name := range previousAssigned {
		assigned[name] = previousAssigned[name]
	}
	for name := range a.assigned {
		if _, outer := a.symbols.lookup(name); !outer {
			continue
		}
		definite := true
		for _, edge := range frame.edges {
			definite = definite && edge.assigned[name]
		}
		if definite {
			assigned[name] = true
		}
	}
	for _, edge := range frame.edges {
		mergeMoveStateInto(moved, reasons, edge.moved, edge.availabilityStates)
		closed = append(closed, edge.closedResources)
		borrows = append(borrows, edge.borrows)
		origins = append(origins, edge.localRefContainers)
		mergeArenaGenerationMaxInto(generations, edge.arenaGenerations)
	}
	a.moved, a.availabilityStates = moved, reasons
	a.assigned = assigned
	a.closedResources = intersectTokenStates(closed...)
	a.borrows = mergeBorrowStates(borrows...)
	a.localRefContainers = mergeReferenceOriginStates(origins...)
	a.arenaGenerations = generations
	for root, records := range a.borrows {
		for _, record := range records {
			if _, visible := a.symbols.lookup(record.Holder); record.Holder != "" && !visible {
				a.dropBorrowsHeldBy(record.Holder)
			}
		}
		_ = root
	}
	for name := range a.localRefContainers {
		if _, visible := a.symbols.lookup(name); !visible {
			delete(a.localRefContainers, name)
		}
	}
}

// analyzeBlockExpressionReturn types one return that completes the block
// expression opened at its BlockTarget: the first value return establishes
// the result type (an expected type supplies context), later returns must be
// assignable to it, a bare return supplies no value, a reference to a binding
// that ends with the block cannot be the result, and the returned owned value
// transfers out. The complete flow state is captured as a continuation edge.
// Rules: rules/foundations/grammar.md — § 67A(4), (6).
func (a *Analyzer) analyzeBlockExpressionReturn(stmt *ast.ReturnStatement) {
	frame := a.blockExpressionFrameFor(stmt.BlockTarget)
	if frame == nil {
		return
	}
	defer func() { frame.edges = append(frame.edges, a.captureLoopEdgeState()) }()
	if stmt.Value == nil {
		a.addErrorAtToken(stmt.Token, "a bare return cannot supply the value of a block expression")
		return
	}
	if !frame.resolved && frame.expected == nil && spawnReturnNeedsContext(stmt.Value) {
		site := expressionToken(stmt.Value)
		if site.Line == 0 {
			site = stmt.Token
		}
		a.addErrorAtTokenWithMetadata(site, "",
			"Give the block's binding an explicit type, for example `let result: Result[int, ReadError] := { ... }`, or return a value with a resolvable type first.",
			"cannot infer the result type of this block expression from %s", stmt.Value.String())
		return
	}
	var valueType Type
	switch {
	case frame.resolved:
		valueType, _ = a.inferExpressionWithExpected(stmt.Value, frame.result)
	case frame.expected != nil:
		valueType, _ = a.inferExpressionWithExpected(stmt.Value, *frame.expected)
	default:
		valueType, _ = a.inferExpression(stmt.Value)
	}
	if valueType.Kind == InvalidType {
		return
	}
	if !frame.resolved {
		if frame.expected != nil && a.canInitialize(*frame.expected, valueType, stmt.Value) {
			frame.result = *frame.expected
		} else {
			frame.result = valueType
		}
		frame.resolved = true
		if top := a.blockExpressionFrames; len(top) > 0 && top[len(top)-1] == frame && a.currentFunctionReturn.Kind == InvalidType && blockResultChannel(frame.result) {
			// A later bodyless try propagates through the result channel
			// this return established.
			a.currentFunctionReturn = frame.result
		}
	} else if !a.canInitialize(frame.result, valueType, stmt.Value) {
		a.addTypeMismatchError(expressionToken(stmt.Value), frame.result, valueType, stmt.Value,
			"block expression returns %s here but %s on an earlier path", typeDisplayName(valueType), typeDisplayName(frame.result))
		return
	}
	if typeCarriesReferenceOrigin(valueType) {
		if name, _, _, _, _ := a.referenceOriginForExpression(stmt.Value); name != "" {
			if symbol, ok := a.symbols.lookup(name); ok && tokenWithin(symbol.Token, frame.open, frame.end) {
				a.addErrorAtToken(expressionToken(stmt.Value), "block expression cannot return a reference to %s, which ends with the block", name)
				return
			}
		}
	}
	a.markMoveSource(stmt.Value)
	// The result edge runs the cleanup of every scope it leaves before the
	// enclosing expression continues (grammar.md § 67A(6)).
	a.recordCleanupExit(CleanupExitBlockResult, stmt.Token, a.currentCleanupScope, a.cleanupScopeChain(a.currentCleanupScope, frame.cleanupEntry), false, stmt.Value, "block-result")
}

// blockExpressionFrameFor finds the active frame a return targets.
// Rules: rules/foundations/grammar.md — § 67A(4).
func (a *Analyzer) blockExpressionFrameFor(target lexer.Token) *blockExpressionFrame {
	for index := len(a.blockExpressionFrames) - 1; index >= a.blockFrameBase; index-- {
		if sourceTokenLocation(a.blockExpressionFrames[index].open) == sourceTokenLocation(target) {
			return a.blockExpressionFrames[index]
		}
	}
	return nil
}

// tokenWithin reports a token positioned inside [open, end] of one file.
// Rules: rules/foundations/grammar.md — § 67A(6).
func tokenWithin(token, open, end lexer.Token) bool {
	if token.File != open.File {
		return false
	}
	after := token.Line > open.Line || token.Line == open.Line && token.Column >= open.Column
	before := end.Line == 0 || token.Line < end.Line || token.Line == end.Line && token.Column <= end.Column
	return after && before
}

// statementBlockExpressionBodies returns the bodies of the block expressions
// that statement evaluates directly in its own expressions: not those in its
// nested statement blocks, loops (including a loop statement's own header)
// or nested callables, which have their own owners.
// Rules: rules/foundations/grammar.md — § 67A(5).
func statementBlockExpressionBodies(statement ast.Statement) []*ast.BlockStatement {
	var bodies []*ast.BlockStatement
	ast.Visit(statement, func(node any) bool {
		switch node := node.(type) {
		case *ast.BlockExpression:
			if node.Body != nil {
				bodies = append(bodies, node.Body)
			}
			return false
		case *ast.BlockStatement, *ast.LambdaExpression, *ast.SpawnExpression, *ast.FunctionDeclaration,
			*ast.ForStatement, *ast.WhileStatement:
			// A loop's header belongs to that loop's own break owner.
			return false
		}
		return true
	})
	return bodies
}

// blockResultChannel reports a block result type that can carry a bodyless
// try's failure: a complete Result or Option.
// Rules: rules/errors/errorhandling.md — § 12 amendment (block expressions).
func blockResultChannel(typ Type) bool {
	return typ.Kind == ResultType && len(typ.TypeArgs) == 2 || typ.Kind == UnionType && typ.Name == "Option" && len(typ.TypeArgs) == 1
}

// insideBlockExpressionBody reports analysis of a block expression body of
// the current callable (lambdas hide the frames of their enclosing blocks).
// Rules: rules/foundations/grammar.md — § 67A(4)–(5).
func (a *Analyzer) insideBlockExpressionBody() bool {
	return len(a.blockExpressionFrames) > a.blockFrameBase
}

// tryPropagationLeavesDefer reports a bodyless try or fallible assignment
// whose propagation would leave a deferred body: inside defer and not inside
// a block expression opened within that same deferred body, whose result
// channel is local to it.
// Rules:
//   - rules/control-flow/defer.md — §15 "Error propagation and fallible exits"
//   - rules/foundations/grammar.md — § 67A(5)
func (a *Analyzer) tryPropagationLeavesDefer() bool {
	return a.inDeferBlock && !a.insideBlockExpressionBody()
}
