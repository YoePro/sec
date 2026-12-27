// The flow state of a loop is the one its iterations settle into.
// Rules: rules/control-flow/flowcontrol_while.md — §§ 28-29;
// rules/control-flow/flowcontrol_for.md — §§ 30-31, 42;
// rules/memory/lifetime_analysis.md — § 11.3.
package sema

import (
	"slices"

	"sec/internal/ast"
)

// loopRoundLimit bounds how many iterations are followed before a holder of
// Arena storage counts as stale.
const loopRoundLimit = 8

// loopFlow is the analysed first iteration of a loop.
type loopFlow struct {
	condition    ast.Expression
	body         *ast.BlockStatement
	entry        loopIterationAnalysisState
	reasons      placeAvailabilityStates
	closed       resourceLifecycleStates
	end          loopEdgeState
	frame        loopBreakFrame
	fallsThrough bool
	// bindings are the names every iteration binds anew.
	bindings []string
}

// loopHeader is the reference state every iteration may start from.
type loopHeader struct {
	borrows     map[string][]borrowRecord
	containers  map[string]localReferenceOrigin
	generations map[string]int
	origins     map[string]Type
}

// backedges lists the edges that reach the next test.
// Rules: rules/control-flow/flowcontrol_while.md — § 28; rules/control-flow/flowcontrol_for.md — § 31.
func backedges(end loopEdgeState, frame loopBreakFrame, fallsThrough bool) []loopEdgeState {
	edges := slices.Clone(frame.continues)
	if fallsThrough {
		edges = append(edges, end)
	}
	return edges
}

// joinLoopHeader joins the entry with every edge that reaches the next test.
// The origins hold only the bindings that differ from the entry.
// Rules: rules/memory/lifetime_analysis.md — § 11.3(1)-(4); rules/memory/arena.md — §§ 38, 44.
func (flow loopFlow) joinLoopHeader(generations map[string]int, edges []loopEdgeState) loopHeader {
	related := relateLoopEdges(generations, append([]loopEdgeState{flow.entry.loopEdgeState}, edges...))
	entry, next := related[0], loopBreakFrame{continues: related[1:]}
	return loopHeader{
		borrows:     flow.withoutEarlierDefers(loopBackedgeBorrowState(entry.borrows, nil, next, false)),
		containers:  loopBackedgeReferenceState(entry.localRefContainers, nil, next, false),
		generations: generations,
		origins:     loopHeaderReferenceOrigins(flow.entry.symbols, entry.referenceOrigins, next),
	}
}

// withoutEarlierDefers drops what defers of earlier iterations read of the
// bindings the body declares: every iteration has its own instances of them.
// Rules: rules/control-flow/defer.md — § 13; rules/memory/lifetime_analysis.md — §§ 11.3, 17.1.
func (flow loopFlow) withoutEarlierDefers(borrows map[string][]borrowRecord) map[string][]borrowRecord {
	for root, records := range borrows {
		if _, outer := flow.entry.symbols.lookup(root); outer {
			continue
		}
		records = slices.DeleteFunc(slices.Clone(records), func(record borrowRecord) bool { return isDeferredUseKind(record.Kind) })
		if len(records) == 0 {
			delete(borrows, root)
		} else {
			borrows[root] = records
		}
	}
	return borrows
}

// settles reports whether another iteration adds nothing to the header.
// Rules: rules/memory/lifetime_analysis.md — § 11.3.
func (header loopHeader) settles(next loopHeader) bool {
	if len(header.origins) != len(next.origins) || !borrowStatesEqual(header.borrows, next.borrows) || !referenceOriginStatesEqual(header.containers, next.containers) {
		return false
	}
	for name, origin := range header.origins {
		other, known := next.origins[name]
		if !known || !sameReferenceOriginType(origin, other) {
			return false
		}
	}
	return true
}

// settleLoop analyses further iterations until their entry state is stable. It
// returns the edges through which the loop may be left with what its bindings
// refer to, in every iteration.
// Rules: rules/memory/lifetime_analysis.md — §§ 11.2-11.3; rules/memory/arena.md — §§ 38, 44;
// rules/control-flow/flowcontrol_while.md — §§ 28-29; rules/control-flow/flowcontrol_for.md — §§ 30-31, 42.
func (a *Analyzer) settleLoop(flow loopFlow) []loopEdgeState {
	next := backedges(flow.end, flow.frame, flow.fallsThrough)
	first := append(slices.Clone(next), flow.frame.breaks...)
	generations := joinedLoopEpochs(append([]loopEdgeState{flow.entry.loopEdgeState}, next...))
	header := flow.joinLoopHeader(generations, next)
	exits := first
	for round := 1; ; round++ {
		errorsBefore := len(a.errors)
		end, frame, analysed := a.checkLoopBackedgeFixedPoint(flow.condition, flow.body, flow.entry, flow.reasons, flow.closed, header)
		if !analysed {
			return exits
		}
		for _, edge := range append(frame.edges(), end) {
			for _, binding := range flow.bindings {
				edge.clearBinding(binding, true)
			}
		}
		again := backedges(end, frame, flow.fallsThrough)
		exits = append(append(slices.Clone(first), again...), frame.breaks...)
		settled := flow.joinLoopHeader(generations, append(slices.Clone(next), again...))
		if len(a.errors) != errorsBefore || header.settles(settled) {
			return exits
		}
		if round == loopRoundLimit {
			return append(exits, exhaustedLoopEdge(exits))
		}
		header, next = settled, append(next, again...)
	}
}

// exhaustedLoopEdge ends the current epoch of every Arena the loop resets, so
// that nothing that refers to them stays usable.
// Rules: rules/memory/arena.md — § 38; rules/compiler/compiler_analysis.md — § 58(3).
func exhaustedLoopEdge(exits []loopEdgeState) loopEdgeState {
	edge := exits[len(exits)-1]
	edge.arenaGenerations = joinedLoopEpochs(exits)
	for domain := range edge.arenaGenerations {
		edge.arenaGenerations[domain]++
	}
	return edge
}

// leaveLoop joins what references depend on over every way out of a loop. The
// caller has restored the state before the loop.
// Rules: rules/memory/lifetime_analysis.md — § 11.3; rules/memory/arena.md — §§ 38, 44.
func (a *Analyzer) leaveLoop(borrows map[string][]borrowRecord, end loopEdgeState, exits []loopEdgeState) {
	skipped := loopEdgeState{
		localRefContainers: a.localRefContainers, arenaGenerations: a.arenaGenerations,
		referenceOrigins: captureReferenceOrigins(a.symbols),
	}
	edges := append([]loopEdgeState{skipped}, exits...)
	generations := joinedLoopEpochs(edges)
	edges = relateLoopEdges(generations, edges)
	branches := make([]branchAnalysis, len(edges))
	containers := make([]map[string]localReferenceOrigin, len(edges))
	for index, edge := range edges {
		branches[index] = branchAnalysis{continues: true, referenceOrigins: edge.referenceOrigins}
		containers[index] = edge.localRefContainers
	}
	a.mergeContinuingReferenceOrigins(branches...)
	a.borrows = mergeLoopBorrowState(borrows, end.borrows, loopBreakFrame{breaks: exits})
	a.localRefContainers = mergeReferenceOriginStates(containers...)
	a.arenaGenerations = generations
}
