package semantic

import (
	"fmt"
	"sec/internal/sema"
)

// DeferredEffectFacts retain the canonical body's may and unknown effect sets,
// with causal witnesses. Registration/action/scope/order remain on CleanupFacts;
// the body CFG, not the set order, determines actual conditional execution.
// These analysis facts never authorize reordering or prove a missing domain free.
// Rules: rules/control-flow/defer.md — §§24,29–30;
// rules/compiler/semantic_ir.md — §44(2–3).
type DeferredEffectFacts struct {
	Invocation, Body string
	May, Unknown     []string
	Causes           []DeferredEffectCause
	ResourceSites    []DeferredResourceSite
}

// DeferredResourceSite names one future direct lifecycle operation on an owned
// root. Binding/root are canonical identities; Name is display-only. The defer
// body CFG still owns reachability, order and runtime registration multiplicity.
// Rules: rules/control-flow/defer.md — §§9,13,24,29–30;
// rules/compiler/semantic_ir.md — §44(2).
type DeferredResourceSite struct {
	Kind, Resource, Body, Name string
	Binding, Root              uint32
	Source                     Location
}

// DeferredEffectCause preserves one canonical introducing site and its same-stack
// call path, including unknown boundaries. It does not import Sema AST or types.
// Rules: rules/analysis/effect_analysis.md — "Effect causes";
// rules/analysis/call_graph.md — "Same-stack effect transfer".
type DeferredEffectCause struct {
	Domain, Callable, Fact string
	Source                 Location
	Unknown                bool
	Path                   []DeferredEffectCall
}

// DeferredEffectCall retains a resolved call witness, distinct from an effect
// happening at registration and from execution of a spawned child's body.
// Rules: rules/analysis/call_graph.md — "Same-stack effect transfer", "Spawn effect transfer".
type DeferredEffectCall struct {
	Site, Caller, Dispatch, Execution string
	Targets                           []string
	Source                            Location
}

// deferredEffectFacts copies Sema's linked callable summary without deriving
// effects from emitted operations or guessing a callee from a source spelling.
// Rules: rules/compiler/semantic_ir.md — §§3,44(2);
// rules/analysis/effect_analysis.md — "Transitive effects".
func deferredEffectFacts(plan sema.ResolvedDeferPlan) *DeferredEffectFacts {
	result := &DeferredEffectFacts{Invocation: string(plan.Invocation), Body: string(plan.Body)}
	for _, domain := range plan.Effects.Effects {
		result.May = append(result.May, string(domain))
	}
	for _, domain := range plan.Effects.UnknownEffects {
		result.Unknown = append(result.Unknown, string(domain))
	}
	for _, cause := range plan.Effects.Causes {
		item := DeferredEffectCause{Domain: string(cause.Domain), Callable: string(cause.Callable), Fact: cause.Fact, Source: location(cause.Source), Unknown: cause.Unknown}
		for _, call := range cause.Path {
			edge := DeferredEffectCall{Site: string(call.ID), Caller: string(call.Caller), Dispatch: string(call.Dispatch), Execution: string(call.Execution), Source: location(call.Source)}
			for _, target := range call.Targets {
				edge.Targets = append(edge.Targets, string(target))
			}
			item.Path = append(item.Path, edge)
		}
		result.Causes = append(result.Causes, item)
	}
	for _, site := range plan.ResourceSites {
		result.ResourceSites = append(result.ResourceSites, DeferredResourceSite{Kind: site.Kind, Resource: site.Resource, Body: string(site.Body), Name: site.Place.Root, Binding: uint32(site.Binding), Root: uint32(site.Place.RootID), Source: location(site.Source)})
	}
	return result
}

// verifyDeferredEffectFacts rejects malformed analysis metadata without claiming
// complete resource/ownership coverage or interpreting an empty set as no effects.
// Rules: rules/compiler/semantic_ir.md — §§3,44(2),65;
// rules/analysis/effect_analysis.md — "Summary may-effects".
func verifyDeferredEffectFacts(facts *DeferredEffectFacts) error {
	if facts.Invocation == "" || facts.Body == "" || facts.Invocation == facts.Body {
		return fmt.Errorf("deferred effects require distinct invocation and body identities")
	}
	seenResourceSites := map[DeferredResourceSite]bool{}
	for _, site := range facts.ResourceSites {
		if seenResourceSites[site] {
			return fmt.Errorf("duplicate deferred resource site")
		}
		seenResourceSites[site] = true
		if site.Body != facts.Body || site.Binding == 0 || site.Root == 0 || site.Source.Line == 0 {
			return fmt.Errorf("invalid deferred resource site identity")
		}
		if site.Kind == "close" {
			if !oneOf(site.Resource, []string{"file", "directory"}) {
				return fmt.Errorf("invalid deferred close resource")
			}
		} else if site.Kind == "join" {
			if !oneOf(site.Resource, []string{"task", "thread"}) {
				return fmt.Errorf("invalid deferred join resource")
			}
		} else {
			return fmt.Errorf("invalid deferred resource operation")
		}
	}
	valid := func(domain string) bool {
		return oneOf(domain, []string{"MayPanic", "MayAllocate", "MayBlock", "MaySuspend", "MaySpawn", "MayIO", "MayAccessVolatile", "MayMutateExternalState", "MayUseNondeterministicInput"})
	}
	for _, domains := range [][]string{facts.May, facts.Unknown} {
		seen := map[string]bool{}
		for _, domain := range domains {
			if !valid(domain) || seen[domain] {
				return fmt.Errorf("invalid or duplicate deferred effect domain %q", domain)
			}
			seen[domain] = true
		}
	}
	for _, cause := range facts.Causes {
		if !valid(cause.Domain) || cause.Callable == "" {
			return fmt.Errorf("invalid deferred effect cause")
		}
		domains := facts.May
		if cause.Unknown {
			domains = facts.Unknown
		}
		if !oneOf(cause.Domain, domains) {
			return fmt.Errorf("deferred effect cause is absent from its summary domain")
		}
		for _, call := range cause.Path {
			if call.Site == "" || call.Caller == "" || call.Execution == "" {
				return fmt.Errorf("invalid deferred effect call witness")
			}
		}
	}
	return nil
}
