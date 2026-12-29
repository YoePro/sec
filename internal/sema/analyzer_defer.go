package sema

import (
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// analyzeDeferStatement validates a deferred cleanup in an isolated snapshot,
// then registers its outer-Place dependencies on the enclosing flow state.
// Dependencies retain field/index/slice precision when overlap is provable.
//
// Rules:
//   - rules/analysis/call_graph.md — "`defer` bodies", "Recursive `defer`"
//   - rules/control-flow/defer.md — §§8–11 and §29
//   - rules/memory/lifetime_analysis.md — §17 "Defer and delayed lifetime dependencies"
//   - rules/memory/borrowing.md — §21 "Defer and delayed use"
//   - rules/mlir/packages/sec-mlir-dialect_package17.md — §§36,42–44 (semantic site identities)
//   - rules/mlir/packages/sec-mlir-dialect_package17.md — §79 (detached capture plans)
func (a *Analyzer) analyzeDeferStatement(stmt *ast.DeferStatement) {
	if !a.inFunctionBody {
		a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.InvalidDeferredCleanup, "Register defer inside an executable invocation such as a function, method, lambda, accessor or init; a module declaration has no invocation exit on which cleanup can run.", "defer is only valid inside functions")
		return
	}
	if a.rejectDeferInsideFree(stmt.Token) {
		return
	}
	if a.inDeferBlock {
		a.reportInvalidDeferredCleanup(stmt.Token, "defer")
		return
	}
	if stmt.Body == nil {
		a.addErrorAtTokenWithMetadata(stmt.Token, diagnostics.InvalidDeferredCleanup, "Write defer { cleanup statements }; shorthand defer calls are not part of Sec 0.1.", "defer requires a block")
		return
	}
	if a.loopDepth > 0 {
		a.addWarningAtToken(stmt.Token, "defer inside loop registers once per execution and runs at function exit")
	}
	previousCallable := a.currentCallable
	a.currentCallable = a.recordDeferCallable(stmt)
	previousSymbols := a.symbols
	previousConstInts := a.constInts
	previousAssigned := a.assigned
	previousMoveReasons := a.availabilityStates
	previousClosedResources := a.closedResources
	previousBorrows := a.borrows
	previousLocalRefContainers := a.localRefContainers
	previousArenaGenerations := a.arenaGenerations
	previousDeferArenaEntries := a.deferArenaEntries
	previousInDeferBlock := a.inDeferBlock
	previousLoopDepth := a.loopDepth
	previousDeferFactBase := a.deferFactBase
	a.deferFactBase = len(a.activeConditionFacts)
	previousDeferOuterSymbols := a.deferOuterSymbols
	previousDeferCaptures := a.deferCaptures
	deferDomains := a.visibleArenaDomains()
	a.symbols = previousSymbols.child()
	a.constInts = copyConstInts(previousConstInts)
	a.assigned = copyAssigned(previousAssigned)
	a.availabilityStates = copyAvailabilityStates(previousMoveReasons)
	a.closedResources = copyResourceLifecycleStates(previousClosedResources)
	a.borrows = copyBorrows(previousBorrows)
	a.localRefContainers = copyLocalRefContainers(previousLocalRefContainers)
	a.arenaGenerations = copyArenaGenerations(previousArenaGenerations)
	a.enterDeferArenaEpochs(stmt.Token, deferDomains)
	a.inDeferBlock = true
	// Only a loop inside the body can be the target of its break and continue
	// (defer.md § 17).
	a.loopDepth = 0
	restoreDeferredFlow := a.isolateDeferredFlowState()
	previousBlockFrameBase := a.blockFrameBase
	a.blockFrameBase = len(a.blockExpressionFrames)
	a.deferOuterSymbols = previousSymbols
	a.deferCaptures = map[string]borrowRecord{}
	defer func() {
		keys := make([]string, 0, len(a.deferCaptures))
		for key := range a.deferCaptures {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			capture := a.deferCaptures[key]
			previousBorrows[capture.Root] = append(previousBorrows[capture.Root], capture)
		}
		restoreDeferredFlow()
		if a.arenaResetCallables[a.currentCallable] {
			a.arenaResetCallables[previousCallable] = true
		}
		a.currentCallable = previousCallable
		a.symbols = previousSymbols
		a.constInts = previousConstInts
		a.assigned = previousAssigned
		a.availabilityStates = previousMoveReasons
		a.closedResources = previousClosedResources
		a.borrows = previousBorrows
		a.localRefContainers = previousLocalRefContainers
		a.arenaGenerations = previousArenaGenerations
		a.deferArenaEntries = previousDeferArenaEntries
		a.inDeferBlock = previousInDeferBlock
		a.loopDepth = previousLoopDepth
		a.deferFactBase = previousDeferFactBase
		a.blockFrameBase = previousBlockFrameBase
		a.deferOuterSymbols = previousDeferOuterSymbols
		a.deferCaptures = previousDeferCaptures
	}()

	errorsBefore := len(a.errors)
	scope := a.currentCleanupScope
	a.analyzeBlockStatements(stmt.Body)
	if len(a.errors) == errorsBefore {
		// Publish site identity only; execution and registration plans are
		// separate P17 producers. Rules:
		// rules/mlir/packages/sec-mlir-dialect_package17.md — §§36,42–44.
		if a.cleanupDefers == nil {
			a.cleanupDefers = map[*ast.DeferStatement]ResolvedDeferIdentity{}
		}
		identity := a.cleanupIdentities.deferred(scope, stmt.Token)
		if identity.Defer != 0 {
			a.cleanupDefers[stmt] = identity
			a.recordResolvedDeferPlan(stmt, identity, previousCallable, a.currentCallable)
			a.registerDeferredResourceLifecycles(previousClosedResources)
		}
	}
}

// recordDeferCapture retains a direct outer-binding dependency. Nested Place
// traversal is suppressed because the complete member/index/slice expression
// records the narrower canonical Place after successful analysis.
//
// Rules:
//   - rules/memory/lifetime_analysis.md — §17.2 "Place sensitivity"
func (a *Analyzer) recordDeferCapture(name string, symbol Symbol, token lexer.Token) {
	if a.suppressPlaceRootRead != 0 {
		return
	}
	place, ok := a.rootPlace(name)
	if !ok || place.RootToken != symbol.Token {
		return
	}
	a.recordDeferPlace(place, token)
}

// recordDeferPlace records one future deferred use only when its root denotes
// the same outer binding visible when the defer was registered.
//
// Rules:
//   - rules/control-flow/defer.md — §§9–11
//   - rules/memory/borrowing.md — §21(1)–(5)
func (a *Analyzer) recordDeferPlace(place Place, token lexer.Token) {
	if !a.inDeferBlock || a.deferCaptures == nil || a.suppressPlaceRootRead != 0 || place.Root == "" {
		return
	}
	a.recordDeferReferenceHolder(place.ReferenceHolder, token)
	for _, alternative := range place.AlternativeOrigins {
		a.recordDeferReferenceHolder(alternative.ReferenceHolder, token)
	}
	outer, ok := a.deferOuterSymbols.lookup(place.Root)
	if !ok || outer.Token != place.RootToken {
		return
	}
	key := place.String()
	if _, exists := a.deferCaptures[key]; exists {
		return
	}
	a.noteDeferredUse(place, token)
	a.deferCaptures[key] = borrowRecord{
		// One record stands for every deferred use with this path.
		Root: place.Root, Place: withoutSymbolicBounds(place, nil), Holder: "$defer", Kind: deferredUse, Token: token,
	}
}

// recordDeferPropertyBase records the Place whose property or compiler-known
// member, such as Len, a defer body reads: the member itself is no Place.
// Rules: rules/control-flow/defer.md — §§ 9-11; rules/memory/borrowing.md — § 21(1).
func (a *Analyzer) recordDeferPropertyBase(member *ast.MemberExpression) {
	if !a.inDeferBlock || a.suppressPlaceRootRead != 0 {
		return
	}
	for member != nil {
		if place, ok := a.resolvePlace(member.Object); ok {
			a.recordDeferPlace(place, member.Property.Token)
			return
		}
		member, _ = member.Object.(*ast.MemberExpression)
	}
}

// recordDeferReferenceHolder retains the reference value whose authority a
// deferred dereference depends on, separately from the referenced Place. This
// prevents moving, discarding, or rebinding the holder before cleanup while
// still allowing ordinary future value reads to observe later assignments.
//
// Rules:
//   - rules/control-flow/defer.md — §§9–11
//   - rules/memory/borrowing.md — §21(1), §21(4)–(5)
func (a *Analyzer) recordDeferReferenceHolder(name string, token lexer.Token) {
	if name == "" {
		return
	}
	outer, ok := a.deferOuterSymbols.lookup(name)
	if !ok {
		return
	}
	place, ok := a.rootPlace(name)
	if !ok || place.RootToken != outer.Token {
		return
	}
	key := "$reference-holder:" + name
	if _, exists := a.deferCaptures[key]; exists {
		return
	}
	a.deferCaptures[key] = borrowRecord{
		Root: name, Place: place, Holder: "$defer-reference-holder",
		Kind: deferredReferenceHolderUse, Token: token,
	}
}

// recordDeferPlaceExpression records deferred writes and other target uses that
// do not necessarily pass through ordinary expression-read inference.
//
// Rules:
//   - rules/control-flow/defer.md — §29 "Sema and flow-analysis requirements"
func (a *Analyzer) recordDeferPlaceExpression(expr ast.Expression) {
	if place, ok := a.resolvePlace(expr); ok {
		a.recordDeferPlace(place, expressionToken(expr))
	}
}

// checkDeferredUsePlace rejects ownership invalidation only when it overlaps a
// Place needed by a registered defer; proven-disjoint siblings remain usable.
//
// Rules:
//   - rules/memory/lifetime_analysis.md — §17.1–§17.2
//   - rules/memory/borrowing.md — §21(2), §21(5)
func (a *Analyzer) checkDeferredUsePlace(place Place, token lexer.Token, action string) bool {
	for _, candidate := range placeOriginAlternatives(place) {
		for _, record := range a.borrows[candidate.Root] {
			if !isDeferredUseKind(record.Kind) || !borrowRecordMayOverlap(candidate, record) {
				continue
			}
			a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowOwnershipEndConflict, "cannot %s %s while it is required by defer", action, place.String())
			return true
		}
	}
	return false
}

// checkDeferredReferenceHolderUsePlace rejects replacement of a reference
// value retained by defer without applying that restriction to ordinary future
// value reads, whose rulebook semantics deliberately observe later assignment.
//
// Rules:
//   - rules/control-flow/defer.md — §9 "Values are read when the defer executes"
//   - rules/memory/borrowing.md — §21(4) retained reference holders
func (a *Analyzer) checkDeferredReferenceHolderUsePlace(place Place, token lexer.Token, action string) bool {
	for _, record := range a.borrows[place.Root] {
		if record.Kind != deferredReferenceHolderUse || !borrowRecordMayOverlap(place, record) {
			continue
		}
		a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowMutationConflict, "cannot %s %s while it is required as a reference holder by defer", action, place.String())
		return true
	}
	return false
}

// isDeferredUseKind identifies both delayed value dependencies and retained
// reference-holder dependencies as future defer uses for ownership invalidation.
//
// Rules:
//   - rules/memory/borrowing.md — §21 defer and delayed use
func isDeferredUseKind(kind borrowKind) bool {
	return kind == deferredUse || kind == deferredReferenceHolderUse
}
