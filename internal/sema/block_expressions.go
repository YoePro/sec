package sema

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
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
	// returns are the return keywords that complete the block.
	returns []lexer.Token
}

// ResolvedBlockExpression is the analyzed shape of one block expression for
// tooling: its delimiters and unsafe marker, its result type when one was
// established, and the return keywords that complete it.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(4)
//   - rules/tooling/lsp.md — "Amendment block expressions"
type ResolvedBlockExpression struct {
	Open       lexer.Token
	Close      lexer.Token
	Unsafe     lexer.Token
	ResultType Type
	Resolved   bool
	Returns    []lexer.Token
}

// BlockExpressionAt returns the block expression whose opening or closing
// brace, unsafe marker or completing return keyword is at the position.
// Rules: rules/tooling/lsp.md — "Amendment block expressions".
func (a *Analyzer) BlockExpressionAt(file string, line, column int) (ResolvedBlockExpression, bool) {
	if a == nil {
		return ResolvedBlockExpression{}, false
	}
	at := func(token lexer.Token) bool {
		return token.Line == line && token.Column == column && (file == "" || token.File == file)
	}
	for _, block := range a.resolvedBlockExpressions {
		if at(block.Open) || at(block.Close) || block.Unsafe.Line != 0 && at(block.Unsafe) {
			return block, true
		}
		for _, ret := range block.Returns {
			if at(ret) {
				return block, true
			}
		}
	}
	return ResolvedBlockExpression{}, false
}

// recordResolvedBlockExpression retains the tooling facts of an analyzed
// block expression.
// Rules: rules/tooling/lsp.md — "Amendment block expressions".
func (a *Analyzer) recordResolvedBlockExpression(expr *ast.BlockExpression, frame *blockExpressionFrame) {
	if a.resolvedBlockExpressions == nil {
		a.resolvedBlockExpressions = map[sourceTokenKey]ResolvedBlockExpression{}
	}
	fact := ResolvedBlockExpression{Open: expr.Open, Close: expr.Body.EndToken, Unsafe: expr.Unsafe,
		ResultType: frame.result, Resolved: frame.resolved, Returns: append([]lexer.Token(nil), frame.returns...)}
	if !fact.Resolved && frame.expected != nil {
		fact.ResultType, fact.Resolved = *frame.expected, true
	}
	a.resolvedBlockExpressions[sourceTokenLocation(expr.Open)] = fact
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

	defer a.recordResolvedBlockExpression(expr, frame)
	if fallsThrough {
		// correction § 8(5): explain that a final expression is not an
		// implicit return, suggesting `return` only for an apparent result.
		help := "A block expression's value comes only from an explicit return; every path that continues after the block must end with one."
		if count := len(expr.Body.Statements); count > 0 {
			if last, ok := expr.Body.Statements[count-1].(*ast.ExpressionStatement); ok && last.Expression != nil {
				help = "The last statement `" + last.Expression.String() + "` is an expression statement, not the block's value: a final expression is not an implicit return. Write `return " + last.Expression.String() + "` if it is meant to be the result."
			}
		}
		a.addErrorAtTokenWithMetadata(expr.Body.EndToken, "", help,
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

// patchResidualChannel records the block result channel, known only after
// the body, as the enclosing type of a stored partial-handler plan whose
// residual failures propagate through it.
// Rules: rules/errors/errorhandling.md — § 16, § 12 amendment (block expressions).
func (a *Analyzer) patchResidualChannel(expr *ast.TryExpression) {
	if plan, ok := a.resolvedTryPlans[expr]; ok && plan.ResidualPropagates {
		plan.EnclosingResultType = a.currentFunctionReturn
		a.resolvedTryPlans[expr] = plan
	}
}

// addResidualChannelError reports residual failures of partial try handlers
// that cannot propagate. Inside a block expression it names the block result
// instead of the function return, and an unestablished channel as such.
// Rules:
//   - rules/errors/errorhandling.md — § 16, § 30, § 12 amendment (block expressions)
func (a *Analyzer) addResidualChannelError(token lexer.Token, unhandled, help, format string, args ...any) {
	if !a.insideBlockExpressionBody() {
		a.addErrorAtTokenWithMetadata(token, diagnostics.TryResidualUnpropagatable, help, format, args...)
		return
	}
	message := strings.ReplaceAll(fmt.Sprintf(format, args...), "this function returns", "this block expression returns")
	if a.currentFunctionReturn.Kind == InvalidType {
		message = fmt.Sprintf("try handlers leave %s unhandled, but neither the block's binding nor its returns establish a Result or Option result type for them", unhandled)
	}
	a.addErrorAtTokenWithMetadata(token, diagnostics.TryResidualUnpropagatable,
		"Failures that partial try handlers leave unhandled become the block expression's Err or None result, never a return from the enclosing function. Add a catch-all handler, or give the block a compatible Result or Option result type.",
		"%s", message)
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
	var ownershipEdges []branchAnalysis
	closed := []resourceLifecycleStates{}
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
		ownershipEdges = append(ownershipEdges, branchAnalysis{continues: true, moved: edge.moved, availabilityStates: edge.availabilityStates})
		closed = append(closed, edge.closedResources)
		borrows = append(borrows, edge.borrows)
		origins = append(origins, edge.localRefContainers)
		mergeArenaGenerationMaxInto(generations, edge.arenaGenerations)
	}
	a.moved, a.availabilityStates = mergeContinuingMoveState(nil, nil, ownershipEdges...)
	a.assigned = assigned
	a.closedResources = intersectResourceLifecycleStates(closed...)
	a.borrows = mergeBorrowStates(borrows...)
	a.localRefContainers = mergeReferenceOriginStates(origins...)
	a.arenaGenerations = generations
	for root, records := range a.borrows {
		for _, record := range records {
			if _, visible := a.symbols.lookup(record.Holder); record.Holder != "" && !visible && !blockResultHolder(record.Holder) {
				a.dropBorrowsHeldBy(record.Holder)
			}
		}
		_ = root
	}
	for name := range a.localRefContainers {
		if _, visible := a.symbols.lookup(name); !visible && !blockResultHolder(name) {
			delete(a.localRefContainers, name)
		}
	}
	// The result's borrows now belong to the expression that consumes it:
	// a binding takes them over, otherwise they end with the statement.
	a.pendingBlockResultHolders = append(a.pendingBlockResultHolders, frame.holder())
}

// holder is the synthetic borrow holder of the block's result. Braces cannot
// occur in an identifier, so it never collides with a source binding.
// Rules: rules/foundations/grammar.md — § 67A(6); rules/memory/borrowing.md — § 15.
func (frame *blockExpressionFrame) holder() string {
	return fmt.Sprintf("{block %s:%d:%d}", frame.open.File, frame.open.Line, frame.open.Column)
}

// blockResultHolder reports a synthetic block-result borrow holder.
// Rules: rules/foundations/grammar.md — § 67A(6); rules/memory/borrowing.md — § 15.
func blockResultHolder(name string) bool {
	return strings.HasPrefix(name, "{block ")
}

// recordBlockResultBorrows makes the borrows and reference provenance a
// returned value carries (a `ref` of surrounding storage, a reference holder,
// an aggregate containing references) the block result's own, held by the
// block's synthetic holder, and joins the referent Places of every return.
// A reference holder local to the block hands its borrows over before the
// block's bindings end.
//
// Rules:
//   - rules/foundations/grammar.md — § 67A(6)
//   - rules/memory/borrowing.md — §§ 11, 15
//   - rules/memory/reference_model.md — Provenance
func (a *Analyzer) recordBlockResultBorrows(frame *blockExpressionFrame, value ast.Expression, valueType Type) {
	holder := frame.holder()
	a.bindBorrowHoldersFromExpression(value, holder)
	if identifier, ok := value.(*ast.Identifier); ok && identifier.Value != holder {
		// A copied reference holder keeps its own borrows; the result
		// holds the same authority, which must outlive a holder that ends
		// with the block (borrowing.md § 15).
		for root, records := range a.borrows {
			for _, record := range records {
				if record.Holder == identifier.Value {
					copied := record
					copied.Holder = holder
					a.borrows[root] = append(a.borrows[root], copied)
				}
			}
		}
	}
	if _, transferred := value.(*ast.Identifier); transferred {
		if _, moved := a.localRefContainers[holder]; moved {
			return
		}
	}
	origin, hasOrigin := a.localReferenceOriginForExpression(value)
	if !hasOrigin && typeCarriesReferenceOrigin(valueType) {
		origin, hasOrigin = a.directReferenceOrigin(value)
	}
	contained := a.containedReferenceOrigins(value)
	if !hasOrigin && len(contained) == 0 {
		return
	}
	origin.Contained = contained
	if !hasOrigin {
		recomputeContainedOriginSummary(&origin)
	}
	if previous, joined := a.localRefContainers[holder]; joined {
		places := append(localOriginPlaces(previous), localOriginPlaces(origin)...)
		local := previous.Local || origin.Local
		origin = localOriginWithPlaces(previous, places)
		origin.Local = local
	}
	a.localRefContainers[holder] = origin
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
	frame.returns = append(frame.returns, stmt.Token)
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
	if frame.expected != nil && a.rejectImplicitBorrow(*frame.expected, valueType, stmt.Value) ||
		frame.resolved && a.rejectImplicitBorrow(frame.result, valueType, stmt.Value) {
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
	if !a.validateBlockResultTransfer(stmt.Value) {
		return
	}
	a.markMoveSource(stmt.Value)
	a.recordBlockResultBorrows(frame, stmt.Value, valueType)
	// The result edge runs the cleanup of every scope it leaves before the
	// enclosing expression continues (grammar.md § 67A(6)).
	a.recordCleanupExit(CleanupExitBlockResult, stmt.Token, a.currentCleanupScope, a.cleanupScopeChain(a.currentCleanupScope, frame.cleanupEntry), false, stmt.Value, "block-result")
}

// validateBlockResultTransfer records the ownership transfer of a returned
// owned Place into the block's result: a whole owned local or parameter moves
// into the continuation like a branch result (TransferSiteBranch), and an
// explicit `<-x` is relabelled to that site. Constructions keep their own
// operand validation.
// Rules:
//   - rules/foundations/grammar.md — § 67A(6)
//   - rules/memory/ownership.md — § 17
func (a *Analyzer) validateBlockResultTransfer(value ast.Expression) bool {
	if source, explicit := explicitMoveArgument(value); explicit {
		a.relabelTransferSite(source.Right, TransferSiteBranch)
		return true
	}
	place, reusable := a.resolvePlace(value)
	if !reusable || !requiresOwnershipTransfer(place.Type) {
		return true
	}
	return a.validateNamedOwnershipSource(ast.OwnershipMove, value, expressionToken(value), false, false, TransferSiteBranch)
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
