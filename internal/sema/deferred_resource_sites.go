package sema

import (
	"sort"

	"sec/internal/lexer"
)

// ResolvedDeferredResourceSite is one checked direct lifecycle operation in a
// deferred body's CFG. It names the owned root binding, not its current resource
// value. Presence is not a guarantee of execution: branches and loops stay in
// Body, and guaranteed-exit accounting remains a separate path-sensitive domain.
// Rules: rules/control-flow/defer.md — §§9,13,24,29–30;
// rules/concurrency/tasks.md — §17; rules/concurrency/threads.md — §34.
type ResolvedDeferredResourceSite struct {
	Kind, Resource string
	Body           CallableID
	Binding        BindingID
	Place          Place
	Source         lexer.Token
}

type deferredResourceSiteKey struct {
	Source  sourceTokenKey
	Binding BindingID
	Kind    string
}

// recordDeferredResourceSite retains a validated owned-root Close/join in the
// current deferred callable. It excludes borrowed holders (which do not own the
// referent lifecycle) and deduplicates analysis revisits, not runtime executions.
// It neither changes current lifecycle state nor releases any retention.
// Rules: rules/control-flow/defer.md — §§9,13,24,29;
// rules/memory/ownership.md — §§20–21; rules/concurrency/tasks.md — §17(1–2).
func (a *Analyzer) recordDeferredResourceSite(name, kind, resource string, source lexer.Token) {
	if !a.inDeferBlock || a.currentCallable == "" {
		return
	}
	symbol, exists := a.symbols.lookup(name)
	if !exists || symbol.Type.Kind == ReferenceType {
		return
	}
	place, exists := a.rootPlace(name)
	binding := a.bindingIDs[sourceTokenLocation(symbol.Token)]
	if !exists || binding == 0 {
		return
	}
	if a.deferredResourceSites == nil {
		a.deferredResourceSites = map[CallableID]map[deferredResourceSiteKey]ResolvedDeferredResourceSite{}
	}
	if a.deferredResourceSites[a.currentCallable] == nil {
		a.deferredResourceSites[a.currentCallable] = map[deferredResourceSiteKey]ResolvedDeferredResourceSite{}
	}
	key := deferredResourceSiteKey{Source: sourceTokenLocation(source), Binding: binding, Kind: kind}
	a.deferredResourceSites[a.currentCallable][key] = ResolvedDeferredResourceSite{Kind: kind, Resource: resource, Body: a.currentCallable, Binding: binding, Place: cloneSlicePlanPlace(place), Source: source}
}

// deferredResourceSitesOf returns detached direct sites in deterministic source
// order. Source order is diagnostic order, not a cleanup execution schedule;
// distinct bodies and binding instances never merge by source spelling.
// Rules: rules/control-flow/defer.md — §§9,13,24,30;
// rules/compiler/semantic_ir.md — §44(2).
func (a *Analyzer) deferredResourceSitesOf(body CallableID) []ResolvedDeferredResourceSite {
	var result []ResolvedDeferredResourceSite
	for _, site := range a.deferredResourceSites[body] {
		site.Place = cloneSlicePlanPlace(site.Place)
		result = append(result, site)
	}
	sort.Slice(result, func(i, j int) bool {
		l, r := result[i], result[j]
		if l.Source.File != r.Source.File {
			return l.Source.File < r.Source.File
		}
		if l.Source.Line != r.Source.Line {
			return l.Source.Line < r.Source.Line
		}
		if l.Source.Column != r.Source.Column {
			return l.Source.Column < r.Source.Column
		}
		if l.Kind != r.Kind {
			return l.Kind < r.Kind
		}
		return l.Binding < r.Binding
	})
	return result
}
