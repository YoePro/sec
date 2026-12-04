package sema

import (
	"fmt"
	"sort"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// ResolvedWaitExecution separates source may-wait behavior from its target
// realization. Unknown is an open proof obligation, never nonblocking evidence.
// Path is a same-execution cause path; spawn edges cannot transfer waiting
// behavior to their creator. This does not prove readiness or progress.
// Rules: rules/concurrency/scheduling.md §§27–28,47–49;
// rules/concurrency/blocking.md — "Call graph analysis", "FFI".
type ResolvedWaitExecution struct {
	Callable, EffectCallable CallableID
	Context                  layout.ContextID
	Site                     BlockEffectSite
	Path                     []CallableID
	Contract                 layout.SchedulingWaitContract
	Missing                  string
	PlanFingerprint          string
}

// resolveWaitExecution classifies only canonical recorded operations under an
// exact selected-target contract. Foreign/indirect calls are never upgraded
// by a source name, generic runtime capability or physical-thread preemption.
// Rules: rules/concurrency/scheduling.md §§18,27–28,47–48;
// rules/concurrency/blocking.md — "FFI", "Call graph analysis".
func (a *Analyzer) resolveWaitExecution(owner CallableID, site BlockEffectSite, context layout.ContextID) (ResolvedWaitExecution, error) {
	fact := ResolvedWaitExecution{Callable: owner, EffectCallable: owner, Context: context, Site: site, Path: []CallableID{owner}, PlanFingerprint: a.planFingerprints.Plan, Contract: layout.SchedulingWaitContract{Operation: site.Operation, Context: context, Realization: layout.WaitUnknown}}
	switch {
	case site.Kind != BlockEffectOperation:
		fact.Missing = "foreign or indirect callee has no complete wait implementation contract"
	case context == "":
		fact.Missing = "execution context is unresolved"
	case !layout.IsSchedulingWaitOperation(site.Operation):
		fact.Missing = "waiting operation has no represented target-contract family"
	case !a.targetCapabilityPlan.Scheduling.Defined():
		fact.Missing = "selected plan has no wait implementation contracts"
	default:
		contract, err := a.targetCapabilityPlan.SchedulingWait(site.Operation, context)
		if err != nil {
			return ResolvedWaitExecution{}, err
		}
		fact.Contract = contract
		if contract.Realization == layout.WaitUnknown {
			fact.Missing = "selected plan has no exact operation/context wait realization"
		}
	}
	return fact, nil
}

// WaitExecutions reports direct wait sites in each actually reachable execution
// category. Unreached bodies retain an unresolved category. Program/test entry
// is physical Ordinary, never an implicit task. Repeated analyses publish no
// stale cached wait data because this query consumes the current canonical graph.
// Only represented blocking producers are covered; an empty result is not a
// completeness certificate for future operation families or foreign code.
// Rules: rules/concurrency/scheduling.md §§2,27–28,47–48;
// rules/analysis/call_graph.md — "Same-stack execution", "Roots".
func (a *Analyzer) WaitExecutions() ([]ResolvedWaitExecution, error) {
	if a == nil || a.callGraph == nil {
		return nil, nil
	}
	if len(a.callGraph.blockEffects) == 0 {
		return nil, a.validateWaitExecutionAnalysis()
	}
	if err := a.validateWaitExecutionAnalysis(); err != nil {
		return nil, err
	}
	contexts := map[CallableID]map[layout.ContextID]bool{}
	for _, root := range a.callGraph.Roots() {
		var context layout.ContextID
		switch root.Kind {
		case CallRootProgramEntry, CallRootTestEntry:
			context = layout.ContextOrdinary
		case CallRootTaskEntry:
			context = layout.ContextTask
		case CallRootThreadEntry:
			context = layout.ContextThread
		}
		for id := range a.callGraph.sameExecutionReachable(root.Node) {
			if contexts[id] == nil {
				contexts[id] = map[layout.ContextID]bool{}
			}
			contexts[id][context] = true
		}
	}
	var facts []ResolvedWaitExecution
	for _, node := range a.callGraph.Nodes() {
		categories := []layout.ContextID{""}
		if len(contexts[node.ID]) > 0 {
			categories = nil
			if contexts[node.ID][""] {
				categories = append(categories, "")
			}
			for _, context := range layout.ExecutionContexts() {
				if contexts[node.ID][context] {
					categories = append(categories, context)
				}
			}
		}
		for _, site := range a.callGraph.blockEffects[node.ID] {
			for _, context := range categories {
				fact, err := a.resolveWaitExecution(node.ID, site, context)
				if err != nil {
					return nil, err
				}
				facts = append(facts, fact)
			}
		}
	}
	return canonicalWaitExecutions(facts), nil
}

// WaitExecutionSummary follows synchronous/deferred cause paths for one
// explicit invocation context, without merging task and thread invocations or
// importing spawned children. The context parameter is a conditional query,
// not proof that this callable is actually reachable in that execution kind.
// Rules: rules/concurrency/scheduling.md §§27–28,48;
// rules/analysis/call_graph.md — "Same-stack effect transfer".
func (a *Analyzer) WaitExecutionSummary(id CallableID, context layout.ContextID) ([]ResolvedWaitExecution, error) {
	if a == nil || a.callGraph == nil {
		return nil, nil
	}
	if !context.IsCanonical() {
		return nil, fmt.Errorf("wait summary requires a canonical invocation context")
	}
	if _, ok := a.callGraph.nodes[id]; !ok {
		return nil, fmt.Errorf("wait summary has no callable %q", id)
	}
	if err := a.validateWaitExecutionAnalysis(); err != nil {
		return nil, err
	}
	var facts []ResolvedWaitExecution
	for owner := range a.callGraph.sameExecutionReachable(id) {
		path := a.callGraph.synchronousPathTo(id, func(candidate CallableID) bool { return candidate == owner })
		for _, site := range a.callGraph.blockEffects[owner] {
			fact, err := a.resolveWaitExecution(owner, site, context)
			if err != nil {
				return nil, err
			}
			fact.Callable = id
			fact.Path = append([]CallableID(nil), path...)
			facts = append(facts, fact)
		}
	}
	return canonicalWaitExecutions(facts), nil
}

// canonicalWaitExecutions provides deterministic source/context/cause ordering
// and removes repeated inference records of the same direct source operation.
// Rules: rules/compiler/compiler_analysis.md — "Deterministic analysis";
// rules/concurrency/scheduling.md §48.
func canonicalWaitExecutions(facts []ResolvedWaitExecution) []ResolvedWaitExecution {
	sort.SliceStable(facts, func(i, j int) bool {
		l, r := facts[i], facts[j]
		if l.Site.Source.File != r.Site.Source.File {
			return l.Site.Source.File < r.Site.Source.File
		}
		if l.Site.Source.Line != r.Site.Source.Line {
			return l.Site.Source.Line < r.Site.Source.Line
		}
		if l.Site.Source.Column != r.Site.Source.Column {
			return l.Site.Source.Column < r.Site.Source.Column
		}
		if l.Context != r.Context {
			return l.Context < r.Context
		}
		if l.Callable != r.Callable {
			return l.Callable < r.Callable
		}
		if l.EffectCallable != r.EffectCallable {
			return l.EffectCallable < r.EffectCallable
		}
		if l.Site.Kind != r.Site.Kind {
			return l.Site.Kind < r.Site.Kind
		}
		return l.Site.Operation < r.Site.Operation
	})
	type identity struct {
		Caller, Owner CallableID
		Context       layout.ContextID
		Site          BlockEffectSite
	}
	seen := map[identity]bool{}
	out := facts[:0]
	for _, fact := range facts {
		key := identity{fact.Callable, fact.EffectCallable, fact.Context, fact.Site}
		if !seen[key] {
			seen[key] = true
			out = append(out, fact)
		}
	}
	return out

}

// validateWaitExecutionAnalysis keeps partial source recovery and stale target
// declarations from acquiring affirmative physical scheduling proofs.
// Rules: rules/concurrency/scheduling.md §§47–48;
// rules/compiler/compiler_analysis.md — "Proof obligations".
func (a *Analyzer) validateWaitExecutionAnalysis() error {
	for _, issue := range a.errors {
		if issue.Severity == diagnostics.SeverityError || issue.Severity == "" {
			return fmt.Errorf("wait execution analysis requires a source-valid semantic snapshot")
		}
	}
	if a.targetCapabilityPlan.Scheduling.Defined() {
		return a.targetCapabilityPlan.Validate()
	}
	return nil
}
