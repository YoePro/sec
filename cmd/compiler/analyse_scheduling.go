package main

import (
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// addSchedulingPoints presents compiler-resolved scheduling properties without
// classifying function names or manufacturing runtime progress/safety proofs.
// Rules: rules/concurrency/scheduling.md §§15,50,55; rules/tooling/cli.md §5.4.
func (r *analyseReport) addSchedulingPoints(analyzer *sema.Analyzer, inSelection func(lexer.Token) bool) {
	section := r.section("scheduling points")
	for _, fact := range analyzer.SchedulingPoints() {
		if !inSelection(fact.Source) {
			continue
		}
		if fact.TaskSchedulingPoint && fact.CurrentCancellationPoint {
			section.add("logical task scheduling and cancellation point at %s", analysePosition(fact.Source))
		} else if fact.PhysicalSchedulerHint {
			section.add("physical thread scheduler hint at %s (not a task scheduling or cancellation point)", analysePosition(fact.Source))
		}
	}
	waits := r.section("waiting execution")
	facts, err := analyzer.WaitExecutions()
	if err != nil {
		waits.add("unproven: invalid selected wait contracts: %s", err)
		return
	}
	for _, fact := range facts {
		if !inSelection(fact.Site.Source) {
			continue
		}
		context := string(fact.Context)
		if context == "" {
			context = "unresolved execution"
		}
		switch fact.Contract.Realization {
		case layout.WaitTaskSuspension:
			waits.add("%s in %s may suspend the logical task without blocking its worker at %s", fact.Site.Operation, context, analysePosition(fact.Site.Source))
		case layout.WaitPhysicalBlocking:
			waits.add("%s in %s may physically block the thread/worker at %s", fact.Site.Operation, context, analysePosition(fact.Site.Source))
		case layout.WaitUnsupported:
			waits.add("%s in %s has no supported wait realization at %s: %s", fact.Site.Operation, context, analysePosition(fact.Site.Source), fact.Contract.Reason)
		default:
			waits.add("unproven wait realization in %s at %s: %s", context, analysePosition(fact.Site.Source), fact.Missing)
		}
	}
}
