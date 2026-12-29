package sema

import (
	"sort"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// staticWriteFacts are the facts the final body analysis records for
// writes to mutable static storage through calls: per callable (keyed by its
// declaration token) the statics it writes or mutably borrows directly and
// its known callees, and every known call made while the caller held a live
// borrow of a mutable static.
type staticWriteFacts struct {
	direct  map[sourceTokenKey]map[string]bool
	callees map[sourceTokenKey]map[sourceTokenKey]bool
	pending []pendingStaticWriteCall
}

type pendingStaticWriteCall struct {
	callee     sourceTokenKey
	calleeName string
	token      lexer.Token
	place      Place
	record     borrowRecord
}

// staticWriteTracking reports whether the current position belongs to a
// callable's own final body analysis. Summary passes and lambda bodies (which
// run when the closure is invoked) are excluded.
// Rules: rules/memory/borrowing.md — § 28(7), (10).
func (a *Analyzer) staticWriteTracking() (sourceTokenKey, bool) {
	if a.summaryPass || a.inLambda || !a.inFunctionBody || a.currentFunctionMetadata.Token.Line == 0 {
		return sourceTokenKey{}, false
	}
	return sourceTokenLocation(a.currentFunctionMetadata.Token), true
}

// recordStaticWrite notes that the current function body writes or mutably
// borrows module-level or type-associated mutable static storage.
// Rules: rules/declarations/static.md — § 17; rules/memory/borrowing.md — §§ 6, 15.
func (a *Analyzer) recordStaticWrite(place Place) {
	key, tracking := a.staticWriteTracking()
	if !tracking || place.RootKind != PlaceRootStatic {
		return
	}
	symbol, ok := a.symbols.lookup(place.Root)
	if !ok || !callerVisibleMutableStatic(symbol) {
		return
	}
	if a.staticWriteFacts.direct == nil {
		a.staticWriteFacts.direct = map[sourceTokenKey]map[string]bool{}
	}
	if a.staticWriteFacts.direct[key] == nil {
		a.staticWriteFacts.direct[key] = map[string]bool{}
	}
	a.staticWriteFacts.direct[key][place.Root] = true
}

// callerVisibleMutableStatic reports module-level or type-associated mutable
// static (or thread-local) storage that callers can also name and borrow;
// function-local statics are invisible outside their function.
// Rules: rules/declarations/static.md — §§ 3-4, 17.
func callerVisibleMutableStatic(symbol Symbol) bool {
	return symbol.Mutable && !symbol.Local && (symbol.Storage == StorageOriginStatic || symbol.Storage == StorageOriginThreadLocal)
}

// recordCalleeStaticWrites records a resolved call to a known callee: the
// call-graph edge for the transitive write sets, and the caller's live
// borrows of mutable statics at the call, checked once every callee's
// writes are known (reportCalleeStaticWriteConflicts).
// Rules: rules/declarations/static.md — § 17; rules/memory/borrowing.md — §§ 6, 15, 28.
func (a *Analyzer) recordCalleeStaticWrites(callee Function, token lexer.Token) {
	caller, tracking := a.staticWriteTracking()
	if !tracking || callee.Token.Line == 0 || callee.Extern {
		return
	}
	target := sourceTokenLocation(callee.Token)
	if a.staticWriteFacts.callees == nil {
		a.staticWriteFacts.callees = map[sourceTokenKey]map[sourceTokenKey]bool{}
	}
	if a.staticWriteFacts.callees[caller] == nil {
		a.staticWriteFacts.callees[caller] = map[sourceTokenKey]bool{}
	}
	a.staticWriteFacts.callees[caller][target] = true
	roots := make([]string, 0, len(a.borrows))
	for root := range a.borrows {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	for _, root := range roots {
		symbol, ok := a.symbols.lookup(root)
		if !ok || !callerVisibleMutableStatic(symbol) {
			continue
		}
		place, ok := a.rootPlace(root)
		if !ok {
			continue
		}
		for _, record := range a.borrows[root] {
			if isDeferredUseKind(record.Kind) || !borrowRecordMayOverlap(place, record) {
				continue
			}
			a.staticWriteFacts.pending = append(a.staticWriteFacts.pending, pendingStaticWriteCall{
				callee: target, calleeName: callee.Name, token: token, place: clonePlace(place), record: record,
			})
			break
		}
	}
}

// reportCalleeStaticWriteConflicts closes the per-callable write sets over
// the call graph and rejects every recorded call whose callee may write a
// mutable static the caller still borrowed at the call, as a direct write
// there would be. Indirect, foreign and unknown callees wait for MD158-000001
// and MD158-000002 (governance frontend.borrowing).
// Rules: rules/declarations/static.md — § 17; rules/memory/borrowing.md — §§ 6, 15, 28(7)-(11).
func (a *Analyzer) reportCalleeStaticWriteConflicts() {
	facts := a.staticWriteFacts
	if len(facts.pending) == 0 {
		return
	}
	writes := map[sourceTokenKey]map[string]bool{}
	for key, names := range facts.direct {
		writes[key] = map[string]bool{}
		for name := range names {
			writes[key][name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for caller, callees := range facts.callees {
			for callee := range callees {
				for name := range writes[callee] {
					if writes[caller] == nil {
						writes[caller] = map[string]bool{}
					}
					if !writes[caller][name] {
						writes[caller][name] = true
						changed = true
					}
				}
			}
		}
	}
	reported := map[sourceTokenKey]bool{}
	for _, call := range facts.pending {
		key := sourceTokenLocation(call.token)
		if reported[key] || !writes[call.callee][call.place.Root] {
			continue
		}
		reported[key] = true
		kind := "shared borrowed"
		if call.record.Kind == mutableBorrow {
			kind = "mutably borrowed"
		}
		a.addBorrowAuthorityConflict(call.place, call.token, call.record, diagnostics.BorrowMutationConflict,
			"cannot call %s, which may write %s while it is %s", call.calleeName, call.place.String(), kind)
	}
}
