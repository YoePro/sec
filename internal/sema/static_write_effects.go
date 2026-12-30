package sema

import (
	"fmt"
	"sort"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// staticWriteFacts are the facts the final body analysis records for writes
// to mutable static storage through calls: what each callable writes or
// mutably borrows itself, where it runs code the compiler cannot name, which
// calls it makes, and the calls made while a mutable static was borrowed.
// The targets of a call come from the call graph once it is complete.
// Rules: rules/memory/borrowing.md — § 28(7)-(10).
type staticWriteFacts struct {
	direct  map[CallableID][]staticWriteSite
	unknown map[CallableID][]unknownStaticWriteSite
	calls   map[CallableID]map[sourceTokenKey]lexer.Token
	pending []pendingStaticWriteCall
}

// constraintCallReason explains a call that each type argument answers.
const constraintCallReason = "the type argument supplies this operation"

type staticWriteSite struct {
	place Place
	token lexer.Token
}

// unknownStaticWriteSite is code that may write every mutable static.
type unknownStaticWriteSite struct {
	token  lexer.Token
	reason string
}

// pendingStaticWriteCall is one call made while record borrowed place, a
// whole mutable static. diagnostic is the conflict as it reads at the call,
// where the borrow's holder and its later uses are in scope.
type pendingStaticWriteCall struct {
	caller     CallableID
	name       string
	token      lexer.Token
	place      Place
	record     borrowRecord
	diagnostic Error
}

// staticWriteTracking reports whether the current position belongs to the
// final analysis of a callable body. A lambda body is its own callable: it
// contributes when the closure is called, not where it is built.
// Rules: rules/memory/borrowing.md — § 28(7), (10).
func (a *Analyzer) staticWriteTracking() bool {
	return !a.summaryPass && a.inFunctionBody && a.currentCallable != "" && a.callGraph != nil
}

// recordStaticWrite notes that the current callable body writes or mutably
// borrows mutable static storage. A write to a parameter is noted for the
// variants a match on it proves (emptied_variants.go).
// Rules: rules/declarations/static.md — § 17; rules/memory/borrowing.md — §§ 6, 15, 28(7).
func (a *Analyzer) recordStaticWrite(place Place, token lexer.Token) {
	if a.staticWriteTracking() && place.RootKind != PlaceRootStatic {
		a.noteChangedOwner(place)
	}
	if !a.staticWriteTracking() || place.RootKind != PlaceRootStatic {
		return
	}
	symbol, ok := a.symbols.lookup(place.Root)
	if !ok || !mutableStaticStorage(symbol) {
		return
	}
	if a.staticWriteFacts.direct == nil {
		a.staticWriteFacts.direct = map[CallableID][]staticWriteSite{}
	}
	a.staticWriteFacts.direct[a.currentCallable] = append(a.staticWriteFacts.direct[a.currentCallable],
		staticWriteSite{place: clonePlace(place), token: token})
}

// mutableStaticStorage reports mutable static or thread-local storage. A
// function-local static counts too: a call may reach its function again.
// Rules: rules/declarations/static.md — §§ 3-4, 17; rules/memory/borrowing.md — § 28(9).
func mutableStaticStorage(symbol Symbol) bool {
	return symbol.Mutable && (symbol.Storage == StorageOriginStatic || symbol.Storage == StorageOriginThreadLocal)
}

// noteUnknownStaticWrites records that caller runs code at token whose
// writes the compiler cannot bound.
// Rules: rules/memory/borrowing.md — § 28(8)-(9).
func (a *Analyzer) noteUnknownStaticWrites(caller CallableID, token lexer.Token, reason string) {
	if a.summaryPass || caller == "" {
		return
	}
	if a.staticWriteFacts.unknown == nil {
		a.staticWriteFacts.unknown = map[CallableID][]unknownStaticWriteSite{}
	}
	a.staticWriteFacts.unknown[caller] = append(a.staticWriteFacts.unknown[caller], unknownStaticWriteSite{token: token, reason: reason})
}

// noteStaticWriteCall records an invocation the call graph describes at
// token, with the borrows of mutable statics that are live there. They are
// checked when every target is known (reportCalleeStaticWriteConflicts).
// Rules: rules/declarations/static.md — § 17; rules/memory/borrowing.md — §§ 6, 15, 28(7)-(11).
func (a *Analyzer) noteStaticWriteCall(name string, token lexer.Token) {
	if !a.staticWriteTracking() || !a.callGraphPathReachable || token.Line <= 0 {
		return
	}
	facts := &a.staticWriteFacts
	if facts.calls == nil {
		facts.calls = map[CallableID]map[sourceTokenKey]lexer.Token{}
	}
	if facts.calls[a.currentCallable] == nil {
		facts.calls[a.currentCallable] = map[sourceTokenKey]lexer.Token{}
	}
	facts.calls[a.currentCallable][sourceTokenLocation(token)] = token
	roots := make([]string, 0, len(a.borrows))
	for root := range a.borrows {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	for _, root := range roots {
		symbol, ok := a.symbols.lookup(root)
		if !ok || !mutableStaticStorage(symbol) {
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
			before := len(a.errors)
			a.addBorrowAuthorityConflict(place, token, record, diagnostics.BorrowMutationConflict, "cannot call %s", name)
			if len(a.errors) == before {
				continue
			}
			diagnostic := a.errors[before]
			a.dropErrorsFrom(before)
			facts.pending = append(facts.pending, pendingStaticWriteCall{
				caller: a.currentCallable, name: name, token: token, place: clonePlace(place), record: record, diagnostic: diagnostic,
			})
		}
	}
}

// closureVisibleBorrows removes the enclosing function's borrows of mutable
// statics from a lambda body, except those a captured reference holds: the
// body runs at the call, which is checked against the borrows live there.
// Rules: rules/memory/borrowing.md — § 28(10).
func (a *Analyzer) closureVisibleBorrows(captured map[string]bool) {
	for root, records := range a.borrows {
		symbol, ok := a.symbols.lookup(root)
		if !ok || !mutableStaticStorage(symbol) {
			continue
		}
		var kept []borrowRecord
		for _, record := range records {
			if captured[record.Holder] {
				kept = append(kept, record)
			}
		}
		if len(kept) == 0 {
			delete(a.borrows, root)
		} else {
			a.borrows[root] = kept
		}
	}
}

// staticWriteSearch walks the finished call graph from one call.
type staticWriteSearch struct {
	analyzer *Analyzer
	sites    map[CallableID][]CallSite
	declared map[sourceTokenKey][]staticWriteSite
}

// reportCalleeStaticWriteConflicts rejects every recorded call that may
// write a mutable static the caller still borrowed there, as a direct write
// would be. A closed target set contributes the union of its bodies and
// their callees; code the compiler cannot name may write every one.
// Rules: rules/declarations/static.md — § 17; rules/memory/borrowing.md — §§ 6, 15, 28(7)-(11);
// rules/analysis/call_graph.md — §§ 43, 46, 48-49.
func (a *Analyzer) reportCalleeStaticWriteConflicts() {
	facts := a.staticWriteFacts
	if len(facts.pending) == 0 {
		return
	}
	search := staticWriteSearch{analyzer: a, sites: map[CallableID][]CallSite{}, declared: map[sourceTokenKey][]staticWriteSite{}}
	for _, site := range a.callGraph.sites {
		search.sites[site.Caller] = append(search.sites[site.Caller], site)
	}
	// A generic specialization runs the writes of its template, which is
	// declared at the same token.
	for id, writes := range facts.direct {
		if node, ok := a.callGraph.Node(id); ok && node.Kind == CallableBodyNamedFunction && node.Declaration.Line > 0 {
			key := sourceTokenLocation(node.Declaration)
			search.declared[key] = append(search.declared[key], writes...)
		}
	}
	reported := map[sourceTokenKey]bool{}
	for _, call := range facts.pending {
		key := sourceTokenLocation(call.token)
		if reported[key] {
			continue
		}
		write, unknown := search.find(call)
		if write == nil && unknown == nil {
			continue
		}
		reported[key] = true
		state := "shared borrowed"
		if call.record.Kind == mutableBorrow {
			state = "mutably borrowed"
		}
		diagnostic := call.diagnostic
		if write != nil {
			diagnostic.Message = fmt.Sprintf("cannot call %s, which may write %s while it is %s", call.name, call.place.String(), state)
			diagnostic.Related = append(diagnostic.Related, relatedToken(write.token, "the call may write "+write.place.String()+" here"))
		} else {
			diagnostic.Message = fmt.Sprintf("cannot call %s while %s is %s: the call may write any mutable static", call.name, call.place.String(), state)
			diagnostic.Related = append(diagnostic.Related, relatedToken(unknown.token, unknown.reason))
		}
		a.appendError(diagnostic)
	}
}

// relatedToken points a diagnostic at one more source position.
// Rules: rules/tooling/diagnostics.md — § 9.
func relatedToken(token lexer.Token, label string) RelatedLocation {
	endLine, endColumn := token.EndPosition()
	return RelatedLocation{File: token.File, Line: token.Line, Column: token.Column, EndLine: endLine, EndColumn: endColumn, Label: label}
}

// find is the nearest write that may conflict with the call's borrow, or the
// nearest code that may write anything.
// Rules: rules/memory/borrowing.md — § 28(7)-(9).
func (s staticWriteSearch) find(call pendingStaticWriteCall) (*staticWriteSite, *unknownStaticWriteSite) {
	facts := s.analyzer.staticWriteFacts
	var unknown *unknownStaticWriteSite
	note := func(site unknownStaticWriteSite) {
		if unknown == nil {
			unknown = &site
		}
	}
	seen := map[CallableID]bool{}
	var queue []CallableID
	follow := func(site CallSite) {
		if reason := openCallReason(site); reason != "" {
			note(unknownStaticWriteSite{token: site.Source, reason: reason})
		}
		for _, target := range site.Targets {
			if node, ok := s.analyzer.callGraph.Node(target); ok && node.Extern {
				note(unknownStaticWriteSite{token: site.Source, reason: "the foreign function " + node.Name + " may call back into code that writes it"})
				continue
			}
			if !seen[target] {
				seen[target] = true
				queue = append(queue, target)
			}
		}
	}
	const unresolved = "the targets of this call are not known"
	at, found := sourceTokenLocation(call.token), false
	for _, site := range s.sites[call.caller] {
		if sourceTokenLocation(site.Source) == at {
			found = true
			follow(site)
		}
	}
	for _, site := range facts.unknown[call.caller] {
		if sourceTokenLocation(site.token) == at {
			found = true
			note(site)
		}
	}
	if !found {
		note(unknownStaticWriteSite{token: call.token, reason: unresolved})
	}
	for len(queue) != 0 {
		id := queue[0]
		queue = queue[1:]
		writes := facts.direct[id]
		if node, ok := s.analyzer.callGraph.Node(id); ok && node.Kind == CallableBodyNamedFunction && node.Declaration.Line > 0 {
			writes = s.declared[sourceTokenLocation(node.Declaration)]
		}
		for index := range writes {
			if staticWriteMayConflict(writes[index], call) {
				return &writes[index], nil
			}
		}
		described := map[sourceTokenKey]bool{}
		for _, site := range s.sites[id] {
			described[sourceTokenLocation(site.Source)] = true
			follow(site)
		}
		for _, site := range facts.unknown[id] {
			described[sourceTokenLocation(site.token)] = true
			note(site)
		}
		if unknown == nil {
			missing := make([]lexer.Token, 0)
			for key, token := range facts.calls[id] {
				if !described[key] {
					missing = append(missing, token)
				}
			}
			sort.Slice(missing, func(i, j int) bool { return tokenBefore(missing[i], missing[j]) })
			if len(missing) != 0 {
				note(unknownStaticWriteSite{token: missing[0], reason: unresolved})
			}
		}
	}
	return nil, unknown
}

// openCallReason explains why a call may reach code outside its known
// targets; it is empty for a closed target set.
// Rules: rules/analysis/call_graph.md — §§ 43, 46, 48-49.
func openCallReason(site CallSite) string {
	switch {
	case site.TargetSet.IsClosed && !site.TargetSet.HasOpenContract:
		return ""
	case site.Dispatch == CallDispatchInterface:
		return "this interface call may reach any implementation"
	default:
		return "this function value may be any function of its type"
	}
}

// staticWriteMayConflict compares a write in another body with the caller's
// borrow. Only the leading fields of the written Place mean the same thing in
// both bodies; an index names a value of the body that evaluates it.
// Rules: rules/memory/borrowing.md — § 28(11).
func staticWriteMayConflict(write staticWriteSite, call pendingStaticWriteCall) bool {
	if sourceTokenLocation(write.place.RootToken) != sourceTokenLocation(call.place.RootToken) {
		return false
	}
	candidate := clonePlace(call.place)
	for _, projection := range write.place.Projections {
		if projection.Kind != PlaceField || projection.Overlapping {
			break
		}
		candidate.Projections = append(candidate.Projections, clonePlaceProjection(projection))
	}
	return borrowRecordMayOverlap(candidate, call.record)
}
